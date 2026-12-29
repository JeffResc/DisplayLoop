package vnc

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/JeffResc/DisplayLoop/internal/childproc"
	"github.com/JeffResc/DisplayLoop/internal/db"
)

// Manager starts and supervises x11vnc subprocesses, one per screen.
// Each VNC instance is clipped to that screen's region and listens on
// localhost only at port (BasePort + screenID).
type Manager struct {
	mu       sync.RWMutex
	procs    map[int]*vncProc
	basePort int
	closed   bool // set by StopAll; no process may start afterwards
}

type vncProc struct {
	cmd    *exec.Cmd
	cancel context.CancelFunc
	done   chan struct{} // closed when cmd.Wait() returns
	port   int
	screen db.Screen
}

// New creates a Manager. basePort defaults to 5900 if <= 0.
func New(basePort int) *Manager {
	if basePort <= 0 {
		basePort = 5900
	}
	return &Manager{
		procs:    make(map[int]*vncProc),
		basePort: basePort,
	}
}

// Port returns the VNC port for a given screen ID.
func (m *Manager) Port(screenID int) int {
	return m.basePort + screenID
}

// EnsureRunning starts x11vnc for the given screen if it is not already
// running, and returns its port. Safe to call concurrently.
func (m *Manager) EnsureRunning(screen db.Screen) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.closed {
		return 0, errors.New("x11vnc: shutting down")
	}
	port := m.basePort + screen.ID

	if p, ok := m.procs[screen.ID]; ok {
		select {
		case <-p.done:
			// process has exited — fall through to restart
		default:
			return port, nil // still running
		}
	}

	// Refuse to hand out a port we do not own. The proxy in handler/vnc.go
	// dials this port and relays raw bytes both ways, so it must only ever
	// reach an x11vnc we started. If anything already listens here, starting
	// our own x11vnc would fail to bind and the proxy would relay to the
	// foreign service instead — a loopback request-forgery primitive, since
	// the port is basePort+screen.ID and screen IDs are caller-created. We
	// only reach this point when no x11vnc of ours is live for the screen, so
	// a bound port is by definition not ours.
	if portTaken(port) {
		return 0, fmt.Errorf("x11vnc: port %d already in use", port)
	}

	p, err := startX11VNC(screen, port)
	if err != nil {
		return 0, err
	}
	m.procs[screen.ID] = p
	return port, nil
}

// Stop kills the x11vnc process for a screen, if running.
func (m *Manager) Stop(screenID int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stopLocked(screenID)
}

// StopAll kills all managed x11vnc processes for good. Called on app shutdown.
func (m *Manager) StopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	for id := range m.procs {
		m.stopLocked(id)
	}
}

// StartHealthCheck runs a background goroutine that restarts any x11vnc
// processes that have exited unexpectedly.
func (m *Manager) StartHealthCheck(ctx context.Context) {
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				m.mu.Lock()
				for id, p := range m.procs {
					select {
					case <-p.done:
						log.Printf("vnc: x11vnc for screen %d exited, restarting", id)
						np, err := startX11VNC(p.screen, p.port)
						if err != nil {
							log.Printf("vnc: restart screen %d: %v", id, err)
							delete(m.procs, id)
						} else {
							m.procs[id] = np
						}
					default:
					}
				}
				m.mu.Unlock()
			}
		}
	}()
}

// stopLocked kills a proc; must be called with m.mu held.
func (m *Manager) stopLocked(screenID int) {
	p, ok := m.procs[screenID]
	if !ok {
		return
	}
	p.cancel()
	<-p.done
	delete(m.procs, screenID)
}

// portTaken reports whether something already listens on the loopback port.
// Only "address already in use" counts: on a host where basePort is privileged
// (as in tests) the bind is refused for permission, which must not be mistaken
// for an occupied port, or x11vnc would never be allowed to start.
func portTaken(port int) bool {
	var lc net.ListenConfig
	l, err := lc.Listen(context.Background(), "tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return errors.Is(err, syscall.EADDRINUSE)
	}
	_ = l.Close()
	return false
}

// startX11VNC launches x11vnc clipped to the screen's region.
func startX11VNC(screen db.Screen, port int) (*vncProc, error) {
	clip := fmt.Sprintf("%dx%d+%d+%d", screen.Width, screen.Height, screen.X, screen.Y)
	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, "x11vnc",
		"-display", ":0",
		"-nopw",
		// -listen 127.0.0.1 would leave IPv6 open: x11vnc and its library each
		// open an IPv6 port on all interfaces. -localhost restricts the
		// library's port and -no6 turns off x11vnc's own.
		"-localhost",
		"-no6",
		"-rfbport", fmt.Sprintf("%d", port),
		"-clip", clip,
		"-viewonly", // or viewers would move the pointer and click on the TVs
		"-forever",
		"-nossl",
		"-quiet",
	)
	cmd.SysProcAttr = childproc.DieWithParent()
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("x11vnc: %w", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = cmd.Wait()
	}()
	return &vncProc{cmd: cmd, cancel: cancel, done: done, port: port, screen: screen}, nil
}
