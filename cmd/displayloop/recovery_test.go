package main

import (
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/JeffResc/DisplayLoop/internal/fakex"
)

func TestXrandrHangsAtBoot(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.x.SetFault("xrandr", fakex.Hang)
	k.start()
	k.x.SetFault("xrandr", "")
	k.settle()
}

func TestXrandrFailsAtBootWithMirroredDisplays(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.x.Update(func(s *fakex.State) {
		for i := range s.Outputs {
			s.Outputs[i].X = 0
		}
	})
	k.x.SetFault("xrandr", fakex.Fail)
	k.start()
	k.x.SetFault("xrandr", "")
	k.settle()
}

func TestXRestartMirrorsDisplays(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	k.settle()
	k.x.Update(func(s *fakex.State) {
		s.Down = true
		for i := range s.Outputs {
			s.Outputs[i].X = 0
		}
	})
	k.x.KillAll()
	k.x.Update(func(s *fakex.State) { s.Down = false })
	k.settle()
}

func TestSchedulerRunWhileUnplugged(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	k.x.Unplug("DP-3")
	k.settle()
	k.setEnabled(k.screens[0], true) // the scheduler also runs every minute
	k.staysSettled()
}

// staysSettled checks the invariants for a while, because a player that should
// not have been started takes a moment to appear.
func (k *kiosk) staysSettled() {
	k.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(25 * time.Millisecond) {
		if err := k.invariants(); err != nil {
			k.Fatal(err)
		}
	}
}

func TestRestartAfterCrash(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("only Linux can kill children along with their parent")
	}
	t.Parallel()
	k := newKiosk(t)
	k.start()
	k.settle()
	old := make(map[int]bool)
	for _, p := range k.x.Players() {
		old[p.PID] = true
	}
	k.signal(syscall.SIGKILL)
	k.start()
	// The old players look settled until the new ones appear, so check for them.
	fakex.Eventually(t, 5*time.Second, func() error {
		for _, p := range k.x.Players() {
			if old[p.PID] {
				return fmt.Errorf("player %d survived the crash", p.PID)
			}
		}
		return nil
	})
	k.settle()
}

func TestUploadFinishesDuringShutdown(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	k.settle()

	body, w := io.Pipe()
	form := multipart.NewWriter(w)
	uploaded := make(chan struct{})
	go func() {
		defer close(uploaded)
		k.submit("/screens/1/upload", form.FormDataContentType(), body)
	}()
	part, err := form.CreateFormFile("media", "new.png")
	if err != nil {
		t.Fatal(err)
	}
	// Larger than any buffer, so the handler is reading the body by now.
	if _, err := part.Write(make([]byte, 8<<20)); err != nil {
		t.Fatal(err)
	}
	if err := k.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	fakex.Eventually(t, settleTimeout, func() error {
		if n := len(k.x.Players()); n > 0 {
			return fmt.Errorf("%d players left", n)
		}
		return nil
	})
	form.Close()
	w.Close()
	<-uploaded
	k.shutdown()
}

func TestDeleteRacesWithScheduler(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for _, s := range k.screens[:2] {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					k.setEnabled(s, true)
				}
			}
		})
	}
	for range 20 {
		s := k.addScreen("DP-5", 15360)
		k.upload(s, "a.png")
		k.post(s.url("/delete"), nil)
		k.screens = k.screens[:4]
	}
	close(stop)
	wg.Wait()
	k.settle()
}

func TestDeleteStopsVNC(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	// Not a WebSocket request, so it fails, but only after starting x11vnc.
	if _, err := k.do("GET", "/screens/1/vnc/ws", "", nil); err != nil {
		t.Fatal(err)
	}
	fakex.Eventually(t, settleTimeout, func() error {
		if len(k.x.Procs("x11vnc")) == 0 {
			return errors.New("x11vnc did not start")
		}
		return nil
	})
	k.post("/screens/1/delete", nil)
	fakex.Eventually(t, 5*time.Second, func() error {
		if len(k.x.Procs("x11vnc")) > 0 {
			return errors.New("x11vnc still runs")
		}
		return nil
	})
}

func TestUploadToDisabledScreen(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	k.setEnabled(k.screens[0], false)
	k.settle()
	k.upload(k.screens[0], "a.png")
	k.staysSettled()
}

func TestOffHoursModeChangeWhileClosed(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	s := k.screens[0]
	k.setOpen(s, false)
	k.settle()
	var body strings.Builder
	form := multipart.NewWriter(&body)
	if err := form.WriteField("off_hours_mode", "none"); err != nil {
		t.Fatal(err)
	}
	form.Close()
	k.submit(s.url("/offhours"), form.FormDataContentType(), strings.NewReader(body.String()))
	s.offMode = "none"
	k.settle()
}

func TestResolutionChangeResizesPlayer(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	k.settle()
	k.setResolution(k.screens[0], "1920x1080")
	k.settle()
	if o := k.x.State().Outputs[0]; o.Mode != "1920x1080" {
		t.Errorf("mode %s", o.Mode)
	}

	// X picks the preferred mode at boot, but the saved size counts.
	k.signal(syscall.SIGTERM)
	k.x.Reboot()
	k.x.Update(func(s *fakex.State) { s.Outputs[0].Mode = "3840x2160" })
	k.start()
	k.settle()
	if o := k.x.State().Outputs[0]; o.Mode != "1920x1080" {
		t.Errorf("mode %s after a reboot", o.Mode)
	}
	k.shutdown()
}
