// Package fakex simulates an X server and the commands DisplayLoop runs against
// it (xrandr, feh, vlc and x11vnc). It is only used by tests.
//
// The fake commands are symlinks to the test binary, so a test package that
// uses New must call Main first thing in TestMain. All processes share one
// directory that holds the simulated X state, an event log, and one locked file
// per long-running process. The lock is released however the process dies, so
// it is a reliable liveness check that is immune to PID reuse.
package fakex

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

const (
	dirEnv  = "FAKEX_DIR"
	bootEnv = "FAKEX_BOOT"
	seedEnv = "DISPLAYLOOP_CHAOS_SEED"

	// maxLifetime bounds fake processes that outlive a crashed test run.
	maxLifetime = 5 * time.Minute
)

// Commands lists the executables that New puts on PATH.
var Commands = []string{"xrandr", "feh", "vlc", "x11vnc"}

// Fault makes a fake command misbehave.
type Fault string

const (
	Fail      Fault = "fail"      // exit 1 immediately
	Hang      Fault = "hang"      // never return
	Empty     Fault = "empty"     // xrandr: succeed without output
	Garbage   Fault = "garbage"   // xrandr: succeed with binary junk
	Truncated Fault = "truncated" // xrandr: succeed with output cut inside the second output
)

// Output is one connector on the simulated graphics card. An output keeps its
// geometry when it is unplugged, as X does until something reconfigures it.
type Output struct {
	Name      string
	Connected bool
	Active    bool // has a geometry
	X, Y      int
	Mode      string
	Modes     []string // the first mode is preferred
	Rejects   bool     // the hardware refuses every mode
}

// State is the simulated X server.
type State struct {
	Boot    int  // counts reboots
	Down    bool // not accepting connections
	Outputs []Output
	Faults  map[string]Fault // by command name
}

// Output returns the named output, or nil.
func (s *State) Output(name string) *Output {
	for i := range s.Outputs {
		if s.Outputs[i].Name == name {
			return &s.Outputs[i]
		}
	}
	return nil
}

// Event records an xrandr change or the start of a long-running command.
type Event struct {
	Command string
	PID     int
	Args    []string
	Outputs []Output // layout right after the event
}

// Proc is a live fake process.
type Proc struct {
	Command string
	PID     int
	Args    []string
}

// Geometry returns the value of feh's --geometry flag, or "".
func (p Proc) Geometry() string {
	i := slices.Index(p.Args, "--geometry")
	if i < 0 || i+1 >= len(p.Args) {
		return ""
	}
	return p.Args[i+1]
}

// File returns the media file a player shows, which is its last argument.
func (p Proc) File() string {
	return p.Args[len(p.Args)-1]
}

// X controls one simulated X server from a test.
type X struct {
	Dir string
	Bin string
	t   testing.TB
}

// New creates a simulated X server. All fake processes are killed at cleanup.
func New(t testing.TB, outputs ...Output) *X {
	t.Helper()
	root := t.TempDir()
	x := &X{Dir: filepath.Join(root, "x"), Bin: filepath.Join(root, "bin"), t: t}
	for _, dir := range []string{x.Bin, filepath.Join(x.Dir, "procs")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range Commands {
		x.Install(name)
	}
	if err := writeState(x.Dir, &State{Outputs: outputs}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Down stops commands that are still starting up from registering.
		x.Update(func(s *State) { s.Down = true })
		x.KillAll()
	})
	return x
}

// Install puts a command on the fake PATH.
func (x *X) Install(name string) {
	x.t.Helper()
	exe, err := os.Executable()
	if err != nil {
		x.t.Fatal(err)
	}
	if err := os.Symlink(exe, filepath.Join(x.Bin, name)); err != nil {
		x.t.Fatal(err)
	}
}

// Uninstall removes a command from the fake PATH.
func (x *X) Uninstall(name string) {
	x.t.Helper()
	if err := os.Remove(filepath.Join(x.Bin, name)); err != nil {
		x.t.Fatal(err)
	}
}

// Env returns the environment that makes a process use this X server until the
// next Reboot. It also removes the second that race-enabled programs sleep
// before they exit.
func (x *X) Env() []string {
	x.t.Helper()
	return []string{
		"PATH=" + x.Bin,
		dirEnv + "=" + x.Dir,
		bootEnv + "=" + strconv.Itoa(x.State().Boot),
		"GORACE=atexit_sleep_ms=0",
	}
}

// Setenv makes the test process itself use this X server.
func (x *X) Setenv(t *testing.T) {
	t.Helper()
	for _, kv := range x.Env() {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}
}

// Update changes the X state.
func (x *X) Update(change func(*State)) {
	x.t.Helper()
	err := locked(x.Dir, func() error {
		s, err := readState(x.Dir)
		if err != nil {
			return err
		}
		change(s)
		return writeState(x.Dir, s)
	})
	if err != nil {
		x.t.Fatal(err)
	}
}

// State returns a snapshot of the X state.
func (x *X) State() State {
	x.t.Helper()
	var snapshot State
	x.Update(func(s *State) { snapshot = *s })
	return snapshot
}

// SetFault makes a command misbehave; an empty fault makes it work again.
func (x *X) SetFault(command string, f Fault) {
	x.t.Helper()
	x.Update(func(s *State) {
		if s.Faults == nil {
			s.Faults = make(map[string]Fault)
		}
		s.Faults[command] = f
	})
}

// Unplug disconnects outputs.
func (x *X) Unplug(names ...string) {
	x.t.Helper()
	x.setConnected(false, names)
}

// Plug connects outputs, which come back with the geometry they had.
func (x *X) Plug(names ...string) {
	x.t.Helper()
	x.setConnected(true, names)
}

func (x *X) setConnected(connected bool, names []string) {
	x.t.Helper()
	x.Update(func(s *State) {
		for _, name := range names {
			s.Output(name).Connected = connected
		}
	})
}

// Events returns everything that happened so far, in order.
func (x *X) Events() []Event {
	x.t.Helper()
	var events []Event
	err := locked(x.Dir, func() error {
		f, err := os.Open(filepath.Join(x.Dir, "events"))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		defer f.Close()
		for dec := json.NewDecoder(f); ; {
			var e Event
			if err := dec.Decode(&e); errors.Is(err, io.EOF) {
				return nil
			} else if err != nil {
				return err
			}
			events = append(events, e)
		}
	})
	if err != nil {
		x.t.Fatal(err)
	}
	return events
}

// Procs returns the live processes for the given commands.
func (x *X) Procs(commands ...string) []Proc {
	x.t.Helper()
	paths, err := filepath.Glob(filepath.Join(x.Dir, "procs", "*.json"))
	if err != nil {
		x.t.Fatal(err)
	}
	var procs []Proc
	for _, path := range paths {
		p, alive, err := probe(path)
		if err != nil {
			x.t.Fatal(err)
		}
		if alive && slices.Contains(commands, p.Command) {
			procs = append(procs, p)
		}
	}
	return procs
}

// Players returns the live feh and vlc processes.
func (x *X) Players() []Proc {
	x.t.Helper()
	return x.Procs("feh", "vlc")
}

// Kill kills live processes and waits until they are gone.
func (x *X) Kill(procs ...Proc) {
	x.t.Helper()
	for _, p := range procs {
		if err := syscall.Kill(p.PID, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			x.t.Errorf("kill %s %d: %v", p.Command, p.PID, err)
		}
	}
	Eventually(x.t, 10*time.Second, func() error {
		for _, live := range x.Procs(Commands...) {
			for _, p := range procs {
				if live.PID == p.PID {
					return fmt.Errorf("%s %d survived SIGKILL", p.Command, p.PID)
				}
			}
		}
		return nil
	})
}

// KillAll kills every live process, as the end of an X session does.
func (x *X) KillAll() {
	x.t.Helper()
	x.Kill(x.Procs(Commands...)...)
}

// Reboot ends every fake process, including those that are still starting up.
func (x *X) Reboot() {
	x.t.Helper()
	x.Update(func(s *State) { s.Boot++ })
	x.KillAll()
}

// Eventually polls check until it returns nil, and fails the test with its last
// error if that does not happen in time.
func Eventually(t testing.TB, timeout time.Duration, check func() error) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		err := check()
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("after %v: %v", timeout, err)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// Seed returns the seed for a randomized test and logs it. Set
// DISPLAYLOOP_CHAOS_SEED to replay a run.
func Seed(t testing.TB) uint64 {
	t.Helper()
	seed := rand.Uint64()
	if v := os.Getenv(seedEnv); v != "" {
		var err error
		if seed, err = strconv.ParseUint(v, 10, 64); err != nil {
			t.Fatalf("%s: %v", seedEnv, err)
		}
	}
	t.Logf("replay with %s=%d", seedEnv, seed)
	return seed
}

// Main turns the current process into a fake command if it was started as one.
func Main() {
	dir, name := os.Getenv(dirEnv), filepath.Base(os.Args[0])
	if dir == "" || !slices.Contains(Commands, name) {
		return
	}
	run := runLongLived
	if name == "xrandr" {
		run = runXrandr
	}
	if err := run(dir, name, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

var errDown = errors.New("Can't open display :0") //nolint:revive,staticcheck // what the real tools print

var errRejected = errors.New("xrandr: Configure crtc 0 failed")

func runLongLived(dir, name string, args []string) error {
	var alive *os.File
	err := locked(dir, func() error {
		s, err := readState(dir)
		if err != nil {
			return err
		}
		if s.Down || os.Getenv(bootEnv) != strconv.Itoa(s.Boot) {
			return errDown
		}
		if err := logEvent(dir, name, args, s); err != nil {
			return err
		}
		if s.Faults[name] == Fail {
			return errors.New("crashed")
		}
		alive, err = register(dir, name, args)
		return err
	})
	if err != nil {
		return err
	}
	defer alive.Close()
	block(dir)
	return nil
}

func runXrandr(dir, name string, args []string) error {
	var fault Fault
	var out string
	var alive *os.File
	err := locked(dir, func() error {
		s, err := readState(dir)
		if err != nil {
			return err
		}
		if s.Down || os.Getenv(bootEnv) != strconv.Itoa(s.Boot) {
			return errDown
		}
		switch fault = s.Faults[name]; fault {
		case Fail:
			return errDown
		case Hang:
			alive, err = register(dir, name, args)
			return err
		}
		if slices.Contains(args, "--query") {
			out = query(s)
			return nil
		}
		if err := apply(s, args); err != nil {
			return err
		}
		if err := writeState(dir, s); err != nil {
			return err
		}
		return logEvent(dir, name, args, s)
	})
	if err != nil {
		return err
	}
	switch fault {
	case Hang:
		defer alive.Close()
		block(dir)
	case Empty:
		out = ""
	case Garbage:
		out = "\x00\xff\x1b[2J connected \n\t9x9 \xfe\n+0+0 connected 1x\n"
	case Truncated:
		if second := strings.Index(out, "DP-2 "); second >= 0 {
			out = out[:second+len("DP-2 conn")]
		}
	}
	fmt.Print(out)
	return nil
}

// query prints the state in the format of `xrandr --query`.
func query(s *State) string {
	var b strings.Builder
	b.WriteString("Screen 0: minimum 320 x 200, current 15360 x 2160, maximum 16384 x 16384\n")
	for i, o := range s.Outputs {
		status := "disconnected"
		if o.Connected {
			status = "connected"
		}
		if i == 0 {
			status += " primary"
		}
		if o.Active {
			status += fmt.Sprintf(" %s+%d+%d", o.Mode, o.X, o.Y)
		}
		fmt.Fprintf(&b, "%s %s (normal left inverted right x axis y axis) 708mm x 398mm\n", o.Name, status)
		if !o.Connected {
			continue
		}
		for j, m := range o.Modes {
			current, preferred := " ", " "
			if o.Active && m == o.Mode {
				current = "*"
			}
			if j == 0 {
				preferred = "+"
			}
			fmt.Fprintf(&b, "   %-13s %6s%s%s\n", m, "60.00", current, preferred)
		}
	}
	return b.String()
}

// apply implements the xrandr flags that change outputs.
func apply(s *State, args []string) error {
	var o *Output
	for i := 0; i < len(args); i++ {
		flag := args[i]
		if flag == "--auto" {
			if o != nil && o.Connected && !o.Active {
				if o.Rejects {
					return errRejected
				}
				o.Active, o.Mode = true, o.Modes[0]
			}
			continue
		}
		i++
		if i >= len(args) {
			return fmt.Errorf("xrandr: %s requires an argument", flag)
		}
		value := args[i]
		switch flag {
		case "--output":
			// The real xrandr warns about an unknown output and ignores it.
			o = s.Output(value)
		case "--mode":
			if o == nil {
				continue
			}
			if !slices.Contains(o.Modes, value) {
				return fmt.Errorf("xrandr: cannot find mode %s", value)
			}
			if o.Rejects {
				return errRejected
			}
			o.Active, o.Mode = true, value
		case "--pos":
			px, py, _ := strings.Cut(value, "x")
			x, errX := strconv.Atoi(px)
			y, errY := strconv.Atoi(py)
			if err := errors.Join(errX, errY); err != nil {
				return fmt.Errorf("xrandr: bad position %q: %w", value, err)
			}
			if o != nil {
				o.X, o.Y = x, y
			}
		case "--rate":
		default:
			return fmt.Errorf("xrandr: unrecognized option '%s'", flag)
		}
	}
	return nil
}

// block keeps a fake process alive until it is killed or its test is gone.
func block(dir string) {
	for end := time.Now().Add(maxLifetime); time.Now().Before(end); time.Sleep(time.Second) {
		if _, err := os.Stat(dir); err != nil {
			return
		}
	}
}

// register publishes this process as alive until it exits or closes the
// returned file. The file is locked before it gets its final name, so a prober
// can never see it unlocked while alive.
func register(dir, name string, args []string) (*os.File, error) {
	path := filepath.Join(dir, "procs", strconv.Itoa(os.Getpid()))
	f, err := os.Create(path + ".tmp")
	if err != nil {
		return nil, err
	}
	if err := flock(f, syscall.LOCK_EX); err != nil {
		return nil, err
	}
	if err := json.NewEncoder(f).Encode(Proc{Command: name, PID: os.Getpid(), Args: args}); err != nil {
		return nil, err
	}
	return f, os.Rename(path+".tmp", path+".json")
}

func probe(path string) (p Proc, alive bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return p, false, err
	}
	defer f.Close()
	err = flock(f, syscall.LOCK_SH|syscall.LOCK_NB)
	if err == nil {
		return p, false, nil
	}
	if !errors.Is(err, syscall.EWOULDBLOCK) {
		return p, false, err
	}
	return p, true, json.NewDecoder(f).Decode(&p)
}

func logEvent(dir, name string, args []string, s *State) error {
	f, err := os.OpenFile(filepath.Join(dir, "events"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(Event{Command: name, PID: os.Getpid(), Args: args, Outputs: s.Outputs})
}

func readState(dir string) (*State, error) {
	data, err := os.ReadFile(filepath.Join(dir, "state"))
	if err != nil {
		return nil, err
	}
	var s State
	return &s, json.Unmarshal(data, &s)
}

// writeState replaces the file, so a process killed halfway cannot corrupt it.
func writeState(dir string, s *State) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "state")
	if err := os.WriteFile(path+".tmp", data, 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

// locked runs fn while holding the lock that serializes access to the X state.
func locked(dir string, fn func() error) error {
	f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := flock(f, syscall.LOCK_EX); err != nil {
		return err
	}
	return fn()
}

func flock(f *os.File, how int) error {
	for {
		err := syscall.Flock(int(f.Fd()), how)
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}
