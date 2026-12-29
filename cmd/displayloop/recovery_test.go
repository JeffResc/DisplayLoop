package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/gorilla/websocket"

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
	conn, err := k.dialVNC(fmt.Sprintf("http://127.0.0.1:%d", k.port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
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

// dialVNC opens the VNC WebSocket of screen 1 as a page of the given origin.
func (k *kiosk) dialVNC(origin string) (*websocket.Conn, error) {
	conn, resp, err := websocket.DefaultDialer.DialContext(k.Context(),
		fmt.Sprintf("ws://127.0.0.1:%d/screens/1/vnc/ws", k.port), http.Header{"Origin": {origin}})
	if resp != nil {
		resp.Body.Close()
	}
	return conn, err
}

func TestRejectedOriginDoesNotStartVNC(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	if conn, err := k.dialVNC("http://evil.example"); err == nil {
		conn.Close()
		t.Fatal("cross-origin WebSocket was accepted")
	}
	time.Sleep(time.Second)
	if procs := k.x.Procs("x11vnc"); len(procs) > 0 {
		t.Errorf("x11vnc started: %+v", procs)
	}
}

func TestVNCListensOnLoopbackOnly(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	conn, err := k.dialVNC(fmt.Sprintf("http://127.0.0.1:%d", k.port))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fakex.Eventually(t, settleTimeout, func() error {
		procs := k.x.Procs("x11vnc")
		if len(procs) != 1 {
			return fmt.Errorf("%d x11vnc processes", len(procs))
		}
		for _, arg := range []string{"-localhost", "-no6", "-viewonly"} {
			if !slices.Contains(procs[0].Args, arg) {
				t.Errorf("x11vnc runs without %s: %v", arg, procs[0].Args)
			}
		}
		return nil
	})
}

func TestRejectsUnknownHost(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/api/status", k.port), http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "evil.example:8080"
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("got %s", resp.Status)
	}
}

func TestOffHoursRejectsNonImages(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	for name, want := range map[string]int{
		"a.m3u": http.StatusBadRequest,
		"a.mp4": http.StatusBadRequest,
		"a":     http.StatusBadRequest,
		"a.png": http.StatusSeeOther,
	} {
		var body strings.Builder
		form := multipart.NewWriter(&body)
		if err := form.WriteField("off_hours_mode", "image"); err != nil {
			t.Fatal(err)
		}
		if _, err := form.CreateFormFile("off_hours_image", name); err != nil {
			t.Fatal(err)
		}
		form.Close()
		resp, err := k.do(http.MethodPost, "/screens/1/offhours", form.FormDataContentType(), strings.NewReader(body.String()))
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != want {
			t.Errorf("%s: got %s, want %d", name, resp.Status, want)
		}
	}
}

func TestUploadRejectsPlaylistNamedAsVideo(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	k.settle()
	// Each body is something VLC would follow if it reached the player: a plain
	// M3U, an M3U whose bytes 4-8 spell a box type, and a QuickTime reference
	// movie. All must be refused at upload.
	for _, c := range []struct {
		name string
		body []byte
	}{
		{"m3u", []byte("#EXTM3U\nhttp://127.0.0.1/\n")},
		{"m3u ftyp polyglot", []byte("#abcftyp\nhttp://127.0.0.1/\n")},
		{"quicktime reference movie", referenceMovie()},
	} {
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		part, err := form.CreateFormFile("media", "a.mp4")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(c.body); err != nil {
			t.Fatal(err)
		}
		form.Close()
		resp, err := k.do(http.MethodPost, k.screens[0].url("/upload"), form.FormDataContentType(), &body)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s: got %s, want 400", c.name, resp.Status)
		}
	}
	k.staysSettled()
}

// box builds an ISO-BMFF box with the given type and body.
func box(typ string, body []byte) []byte {
	b := make([]byte, 8+len(body))
	binary.BigEndian.PutUint32(b[:4], uint32(8+len(body)))
	copy(b[4:8], typ)
	copy(b[8:], body)
	return b
}

// referenceMovie builds a minimal QuickTime reference movie: a moov carrying an
// rmra/rmda/rdrf reference to an external URL.
func referenceMovie() []byte {
	rdrf := box("rdrf", append([]byte{0, 0, 0, 0, 'u', 'r', 'l', ' '}, []byte("http://127.0.0.1:18931/ref1.mov\x00")...))
	moov := box("moov", append(box("mvhd", make([]byte, 100)), box("rmra", box("rmda", rdrf))...))
	return append(box("ftyp", []byte("qt  \x00\x00\x00\x00qt  ")), moov...)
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
