package player

import (
	"fmt"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/JeffResc/DisplayLoop/internal/db"
	"github.com/JeffResc/DisplayLoop/internal/fakex"
)

func TestMain(m *testing.M) {
	fakex.Main()
	os.Exit(m.Run())
}

func testScreen(id int) db.Screen {
	return db.Screen{ID: id, X: (id - 1) * 3840, Width: 3840, Height: 2160, OffHoursMode: "black"}
}

func newManager(t *testing.T) (*Manager, *fakex.X) {
	t.Helper()
	x := fakex.New(t)
	x.Setenv(t)
	m := New("black.png", false)
	t.Cleanup(m.StopAll)
	return m, x
}

// waitPlayers waits until exactly the given files are playing.
func waitPlayers(t *testing.T, x *fakex.X, files ...string) {
	t.Helper()
	fakex.Eventually(t, 10*time.Second, func() error {
		var got []string
		for _, p := range x.Players() {
			got = append(got, p.File())
		}
		slices.Sort(got)
		if !slices.Equal(got, files) {
			return fmt.Errorf("playing %v, want %v", got, files)
		}
		return nil
	})
}

// waitExit waits until the manager has noticed that a screen's player exited.
func waitExit(t *testing.T, m *Manager, screenID int) {
	t.Helper()
	m.mu.RLock()
	done := m.entries[screenID].done
	m.mu.RUnlock()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("player did not exit")
	}
}

func play(t *testing.T, m *Manager, id int, file string) {
	t.Helper()
	if err := m.Play(testScreen(id), file, isImageFile(file)); err != nil {
		t.Fatal(err)
	}
}

func TestReplacingContentLeavesOnePlayer(t *testing.T) {
	m, x := newManager(t)
	for i := range 10 {
		play(t, m, 1, fmt.Sprintf("%d.png", i))
	}
	waitPlayers(t, x, "9.png")
	play(t, m, 1, "clip.mp4")
	waitPlayers(t, x, "clip.mp4")
	if err := m.PlayOffHours(testScreen(1)); err != nil {
		t.Fatal(err)
	}
	waitPlayers(t, x, "black.png")
	m.StopAll()
	waitPlayers(t, x)
}

func TestHealthCheckRestartsKilledPlayers(t *testing.T) {
	m, x := newManager(t)
	play(t, m, 1, "a.png")
	play(t, m, 2, "b.mp4")
	waitPlayers(t, x, "a.png", "b.mp4")

	for _, p := range x.Players() {
		if p.File() == "a.png" {
			x.Kill(p)
		}
	}
	waitExit(t, m, 1)
	m.healthCheck()
	waitPlayers(t, x, "a.png", "b.mp4")

	x.KillAll()
	waitExit(t, m, 1)
	waitExit(t, m, 2)
	m.healthCheck()
	waitPlayers(t, x, "a.png", "b.mp4")
}

func TestCrashLoopRecovers(t *testing.T) {
	m, x := newManager(t)
	x.SetFault("feh", fakex.Fail)
	play(t, m, 1, "a.png")
	for range 5 {
		waitExit(t, m, 1)
		m.healthCheck()
	}
	waitExit(t, m, 1) // before the fault clears, or the last attempt may succeed
	x.SetFault("feh", "")
	m.healthCheck()
	waitPlayers(t, x, "a.png")
}

func TestHealthCheckKeepsOffHoursOutOfVLC(t *testing.T) {
	m, x := newManager(t)
	s := testScreen(1)
	s.OffHoursMode, s.OffHoursImagePath = "image", "old.m3u"
	if err := m.PlayOffHours(s); err != nil {
		t.Fatal(err)
	}
	waitPlayers(t, x, "old.m3u")
	x.KillAll()
	waitExit(t, m, 1)
	m.healthCheck()
	waitPlayers(t, x, "old.m3u")
	if n := len(x.Procs("vlc")); n != 0 {
		t.Errorf("%d VLC processes", n)
	}
}

func TestHealthCheckLeavesStoppedScreensAlone(t *testing.T) {
	m, x := newManager(t)
	for id := 1; id <= 3; id++ {
		play(t, m, id, fmt.Sprintf("%d.png", id))
	}
	m.Stop(1)
	m.SetDisconnected(2)
	m.healthCheck()
	waitPlayers(t, x, "3.png")
	if got := m.GetStatus(2).Status; got != StatusDisconnected {
		t.Errorf("unplugged screen is %v", got)
	}
}

func TestPlayWithoutPlayerInstalled(t *testing.T) {
	m, x := newManager(t)
	x.Uninstall("feh")
	if err := m.Play(testScreen(1), "a.png", true); err == nil {
		t.Fatal("Play succeeded without feh")
	}
	if got := m.GetStatus(1).Status; got != StatusStopped {
		t.Errorf("status %v, so the scheduler would never retry it", got)
	}
	x.Install("feh")
	play(t, m, 1, "a.png")
	waitPlayers(t, x, "a.png")
}

func TestHealthCheckRetriesFailedRestart(t *testing.T) {
	m, x := newManager(t)
	play(t, m, 1, "a.png")
	waitPlayers(t, x, "a.png")

	x.Uninstall("feh")
	x.KillAll()
	waitExit(t, m, 1)
	m.healthCheck()

	x.Install("feh")
	m.healthCheck()
	waitPlayers(t, x, "a.png")
	if got := m.GetStatus(1).Status; got != StatusPlaying {
		t.Errorf("status %v", got)
	}
}

func TestVLCScreenNumberWithMixedWidths(t *testing.T) {
	m, x := newManager(t)
	m.SetOffsets([]int{5760, 0, 3840, 0, 3840})
	// A 1080p TV to the right of a 4K TV is the second screen.
	if err := m.Play(db.Screen{ID: 1, X: 3840, Width: 1920, Height: 1080}, "a.mp4", false); err != nil {
		t.Fatal(err)
	}
	waitPlayers(t, x, "a.mp4")
	if args, want := x.Players()[0].Args, "--qt-fullscreen-screennumber=1"; !slices.Contains(args, want) {
		t.Errorf("%v lacks %s", args, want)
	}
}

func TestPlayLeavesCurrentContentAlone(t *testing.T) {
	m, x := newManager(t)
	play(t, m, 1, "a.png")
	waitPlayers(t, x, "a.png")
	pid := x.Players()[0].PID
	play(t, m, 1, "a.png")
	if p := x.Players(); len(p) != 1 || p[0].PID != pid {
		t.Errorf("restarted: %+v", p)
	}
	m.StopAll()
	play(t, m, 1, "a.png")
	if got := m.GetStatus(1).Status; got != StatusStopped {
		t.Errorf("status %v, so a player started during shutdown", got)
	}
}

// TestConcurrentChaos hammers the manager from several goroutines while players
// are killed, then checks that no process was leaked.
func TestConcurrentChaos(t *testing.T) {
	const screens = 4
	m, x := newManager(t)
	var wg sync.WaitGroup
	for id := 1; id <= screens; id++ {
		for _, op := range []func(){
			func() { _ = m.Play(testScreen(id), fmt.Sprintf("%d.png", id), true) },
			func() { _ = m.Play(testScreen(id), fmt.Sprintf("%d.mp4", id), false) },
			func() { _ = m.PlayOffHours(testScreen(id)) },
			func() { m.SetDisconnected(id); m.ClearDisconnected(id) },
			func() { m.Stop(id); m.GetAllStatuses(); m.GetStatus(id) },
			func() { m.healthCheck() },
		} {
			wg.Go(func() {
				for range 15 {
					op()
				}
			})
		}
	}
	wg.Go(func() {
		for range 5 {
			x.Kill(x.Players()...)
		}
	})
	wg.Wait()

	var want []string
	for id := 1; id <= screens; id++ {
		play(t, m, id, fmt.Sprintf("%d.png", id))
		want = append(want, fmt.Sprintf("%d.png", id))
	}
	waitPlayers(t, x, want...)
	m.StopAll()
	waitPlayers(t, x)
}
