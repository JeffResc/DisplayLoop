package main

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/JeffResc/DisplayLoop/internal/db"
	"github.com/JeffResc/DisplayLoop/internal/fakex"
)

// runMainEnv makes the test binary behave as the real displayloop program.
const runMainEnv = "DISPLAYLOOP_TEST_RUN_MAIN"

// The program polls displays and players every 10s. Two periods and some slack
// is long enough for it to notice and repair anything, even on a slow machine.
const settleTimeout = 45 * time.Second

func TestMain(m *testing.M) {
	fakex.Main()
	if os.Getenv(runMainEnv) != "" {
		main()
		os.Exit(0)
	}
	// These tests mostly wait for the program's timers, so run many at once.
	flag.Parse()
	explicit := false
	flag.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "test.parallel" })
	if !explicit {
		_ = flag.Set("test.parallel", "16")
	}
	os.Exit(m.Run())
}

// screen is what a test expects to be configured for one TV.
type screen struct {
	id       int
	port     string
	x        int
	size     string // empty for 3840x2160
	disabled bool
	closed   bool // outside operating hours
	empty    bool // no content
	offMode  string
}

func (s *screen) geometry() string {
	return fmt.Sprintf("%s+%d+0", cmp.Or(s.size, "3840x2160"), s.x)
}

// kiosk runs the real program against a simulated X server.
type kiosk struct {
	*testing.T
	x       *fakex.X
	dir     string
	port    int
	screens []*screen
	cmd     *exec.Cmd
	exited  chan struct{}
}

func tvs(n int) []fakex.Output {
	var outputs []fakex.Output
	for i := range n {
		outputs = append(outputs, fakex.Output{
			Name: fmt.Sprintf("DP-%d", i+1), Connected: true, Active: true, X: i * 3840,
			Mode: "3840x2160", Modes: []string{"3840x2160", "1920x1080"},
		})
	}
	return outputs
}

// newKiosk prepares a kiosk with four configured TVs showing images side by
// side, plus a fifth TV without a screen. It does not start the program.
func newKiosk(t *testing.T) *kiosk {
	t.Helper()
	k := &kiosk{T: t, x: fakex.New(t, tvs(5)...), dir: t.TempDir(), port: freePort(t)}
	config := fmt.Sprintf("[server]\nport = %d\nuploads_dir = \"uploads\"\nvnc_base_port = 1\n", k.port)
	if err := os.WriteFile(filepath.Join(k.dir, "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(k.dir, "tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(filepath.Join(k.dir, "displayloop.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	for i := range 4 {
		s := &screen{id: i + 1, port: fmt.Sprintf("DP-%d", i+1), x: i * 3840, offMode: "black"}
		if i == 1 {
			s.offMode = "none"
		}
		k.screens = append(k.screens, s)
		_, err := db.InsertScreen(t.Context(), database, db.Screen{
			Name: s.port, DisplayName: s.port, X: s.x, Width: 3840, Height: 2160,
			Enabled: true, OffHoursMode: s.offMode, OperatingHours: "{}",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.InsertMedia(t.Context(), database, db.Media{ScreenID: s.id, Filename: "menu.png", MediaType: "image"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetScreenMedia(t.Context(), database, s.id, &s.id); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		k.signal(syscall.SIGKILL)
		log := k.log()
		for _, bad := range []string{"DATA RACE", "panic"} {
			if strings.Contains(log, bad) {
				t.Errorf("program log contains %q", bad)
			}
		}
		if t.Failed() {
			t.Logf("program log:\n%s", log[max(0, len(log)-6000):])
		}
	})
	return k
}

// Ports come from below the ephemeral ranges of Linux and macOS, so outgoing
// connections cannot take them between the probe and the program's start.
var nextPort = func() *atomic.Int64 {
	var p atomic.Int64
	p.Store(int64(20000 + os.Getpid()%100*100))
	return &p
}()

func freePort(t *testing.T) int {
	t.Helper()
	for range 100 {
		port := int(nextPort.Add(1))
		l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil {
			l.Close()
			return port
		}
	}
	t.Fatal("no free port")
	return 0
}

func (k *kiosk) log() string {
	data, err := os.ReadFile(filepath.Join(k.dir, "log"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		k.Error(err)
	}
	return string(data)
}

// launch starts the program without waiting for it to become ready.
func (k *kiosk) launch() {
	k.Helper()
	exe, err := os.Executable()
	if err != nil {
		k.Fatal(err)
	}
	log, err := os.OpenFile(filepath.Join(k.dir, "log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		k.Fatal(err)
	}
	defer log.Close()
	k.cmd = exec.Command(exe)
	k.cmd.Dir = k.dir
	k.cmd.Env = append(k.x.Env(), runMainEnv+"=1", "TMPDIR="+filepath.Join(k.dir, "tmp"))
	k.cmd.Stdout, k.cmd.Stderr = log, log
	if err := k.cmd.Start(); err != nil {
		k.Fatal(err)
	}
	k.exited = make(chan struct{})
	go func(cmd *exec.Cmd, exited chan struct{}) {
		_ = cmd.Wait()
		close(exited)
	}(k.cmd, k.exited)
}

func (k *kiosk) start() {
	k.Helper()
	k.launch()
	k.waitHTTP()
}

func (k *kiosk) waitHTTP() {
	k.Helper()
	fakex.Eventually(k, 15*time.Second, func() error {
		resp, err := k.do(http.MethodGet, "/api/status", "", nil)
		if err != nil {
			return err
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("status %s", resp.Status)
		}
		return nil
	})
}

// signal signals the program, if it runs, and waits until it is gone.
func (k *kiosk) signal(sig syscall.Signal) {
	k.Helper()
	if k.cmd == nil {
		return
	}
	select {
	case <-k.exited:
	default:
		_ = k.cmd.Process.Signal(sig)
	}
	select {
	case <-k.exited:
	case <-time.After(15 * time.Second):
		k.Errorf("still running 15s after %v", sig)
		_ = k.cmd.Process.Kill()
		<-k.exited
	}
	if sig == syscall.SIGKILL {
		// The program had no chance to remove its temp file.
		tmp, _ := filepath.Glob(filepath.Join(k.dir, "tmp", "*"))
		for _, path := range tmp {
			_ = os.Remove(path)
		}
	}
}

// shutdown stops the program gracefully and checks that it cleans up.
func (k *kiosk) shutdown() {
	k.Helper()
	k.signal(syscall.SIGTERM)
	if code := k.cmd.ProcessState.ExitCode(); code != 0 {
		k.Errorf("exit code %d after SIGTERM", code)
	}
	if procs := k.x.Procs(fakex.Commands...); len(procs) > 0 {
		k.Errorf("processes left after shutdown: %+v", procs)
	}
	if tmp, _ := filepath.Glob(filepath.Join(k.dir, "tmp", "*")); len(tmp) > 0 {
		k.Errorf("temp files left after shutdown: %v", tmp)
	}
}

// reboot stops the program with sig, ends the X session, and starts both again
// with the given output positions.
func (k *kiosk) reboot(sig syscall.Signal, xs []int) {
	k.Helper()
	k.signal(sig)
	k.x.Reboot()
	k.x.Update(func(s *fakex.State) {
		for i := range s.Outputs {
			s.Outputs[i].X = xs[i]
		}
	})
	k.start()
}

var client = &http.Client{
	Timeout:       20 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (k *kiosk) do(method, path, contentType string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(context.Background(), method, fmt.Sprintf("http://127.0.0.1:%d%s", k.port, path), body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	_, err = io.Copy(io.Discard, resp.Body)
	return resp, err
}

func (k *kiosk) get(path string) {
	k.Helper()
	resp, err := k.do(http.MethodGet, path, "", nil)
	if err != nil {
		k.Error(err)
	} else if resp.StatusCode != http.StatusOK {
		k.Errorf("GET %s: %s", path, resp.Status)
	}
}

// post submits a form, expects a redirect, and returns its target.
func (k *kiosk) post(path string, form url.Values) string {
	k.Helper()
	return k.submit(path, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()))
}

func (k *kiosk) submit(path, contentType string, body io.Reader) string {
	k.Helper()
	resp, err := k.do(http.MethodPost, path, contentType, body)
	if err != nil {
		k.Error(err)
		return ""
	}
	if resp.StatusCode != http.StatusSeeOther {
		k.Errorf("POST %s: %s", path, resp.Status)
	}
	return resp.Header.Get("Location")
}

func (s *screen) url(action string) string { return fmt.Sprintf("/screens/%d%s", s.id, action) }

func (k *kiosk) setEnabled(s *screen, enabled bool) {
	k.Helper()
	k.post(s.url("/enable"), url.Values{"enabled": {fmt.Sprint(enabled)}})
	s.disabled = !enabled
}

func (k *kiosk) setOpen(s *screen, open bool) {
	k.Helper()
	form := url.Values{}
	if open {
		for _, day := range []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"} {
			form.Set(day+"_enabled", "on")
		}
	}
	k.post(s.url("/hours"), form)
	s.closed = !open
}

func (k *kiosk) setResolution(s *screen, mode string) {
	k.Helper()
	k.post(s.url("/resolution"), url.Values{"mode": {mode + "@60.00"}})
	s.size = mode
}

func (k *kiosk) upload(s *screen, filename string) {
	k.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("media", filename)
	if err != nil {
		k.Fatal(err)
	}
	fmt.Fprint(part, "\x00\x00\x00\x10ftypisom\x00\x00\x02\x00") // checked for videos only
	form.Close()
	k.submit(s.url("/upload"), form.FormDataContentType(), &body)
	s.empty = false
}

func (k *kiosk) addScreen(port string, x int) *screen {
	k.Helper()
	location := k.post("/screens", url.Values{
		"name": {port}, "display_name": {port}, "x": {fmt.Sprint(x)}, "y": {"0"}, "width": {"3840"}, "height": {"2160"},
	})
	s := &screen{port: port, x: x, empty: true, offMode: "black"}
	if _, err := fmt.Sscanf(path.Base(location), "%d", &s.id); err != nil {
		k.Fatalf("add screen redirected to %q", location)
	}
	k.screens = append(k.screens, s)
	return s
}

var contentPath = regexp.MustCompile(`^uploads/(\d+)/content/`)

// invariants checks the players and displays against the expected screens.
func (k *kiosk) invariants() error {
	k.Helper()
	players := k.x.Players()
	state := k.x.State()
	matched := 0
	for _, s := range k.screens {
		count, wrong := 0, ""
		for _, p := range players {
			m := contentPath.FindStringSubmatch(p.File())
			if m == nil && p.Geometry() != s.geometry() || m != nil && m[1] != fmt.Sprint(s.id) {
				continue
			}
			count++
			if p.Command == "feh" && p.Geometry() != s.geometry() {
				wrong = strings.Join(p.Args, " ")
			}
			if (m == nil) != s.closed {
				wrong = "wrong content: " + p.File()
			}
		}
		matched += count

		o := state.Output(s.port)
		connected := o.Connected && o.Active
		want := 0
		if !s.disabled && connected && (!s.closed && !s.empty || s.closed && s.offMode != "none") {
			want = 1
		}
		if count != want {
			return fmt.Errorf("screen %d (%s) has %d players, want %d", s.id, s.port, count, want)
		}
		if want == 0 {
			continue
		}
		if wrong != "" {
			return fmt.Errorf("screen %d (%s): %s", s.id, s.port, wrong)
		}
		if o.X != s.x || o.Y != 0 {
			return fmt.Errorf("%s is at +%d+%d, want +%d+0", s.port, o.X, o.Y, s.x)
		}
	}
	if matched != len(players) {
		return fmt.Errorf("%d players belong to no screen: %+v", len(players)-matched, players)
	}
	return nil
}

// settle waits until the invariants hold.
func (k *kiosk) settle() {
	k.Helper()
	fakex.Eventually(k, settleTimeout, k.invariants)
}
