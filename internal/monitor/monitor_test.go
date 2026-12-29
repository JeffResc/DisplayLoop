package monitor

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/JeffResc/DisplayLoop/internal/db"
	"github.com/JeffResc/DisplayLoop/internal/fakex"
	"github.com/JeffResc/DisplayLoop/internal/player"
	"github.com/JeffResc/DisplayLoop/internal/scheduler"
)

func TestMain(m *testing.M) {
	fakex.Main()
	os.Exit(m.Run())
}

const screens = 4

func port(id int) string { return fmt.Sprintf("DP-%d", id) }

type fixture struct {
	*testing.T
	ctx     context.Context
	x       *fakex.X
	db      *sql.DB
	players *player.Manager
	sched   *scheduler.Scheduler
	monitor *Monitor
}

// newFixture sets up four TVs side by side, each with a screen showing an image.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	var outputs []fakex.Output
	for id := 1; id <= screens; id++ {
		outputs = append(outputs, fakex.Output{
			Name: port(id), Connected: true, Active: true, X: (id - 1) * 3840,
			Mode: "3840x2160", Modes: []string{"3840x2160", "1920x1080"},
		})
	}
	x := fakex.New(t, outputs...)
	x.Setenv(t)
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })

	f := &fixture{T: t, ctx: t.Context(), x: x, db: database, players: player.New("black.png", false)}
	t.Cleanup(f.players.StopAll)
	f.sched = scheduler.New(database, f.players, "uploads")
	f.monitor = New(database, f.players, f.sched)
	for id := 1; id <= screens; id++ {
		_, err := db.InsertScreen(f.ctx, database, db.Screen{
			Name: port(id), DisplayName: port(id), X: (id - 1) * 3840, Width: 3840, Height: 2160,
			Enabled: true, OffHoursMode: "black", OperatingHours: "{}",
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.InsertMedia(f.ctx, database, db.Media{ScreenID: id, Filename: "menu.png", MediaType: "image"}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetScreenMedia(f.ctx, database, id, &id); err != nil {
			t.Fatal(err)
		}
	}
	f.sched.Evaluate(f.ctx)
	f.wantPlaying(1, 2, 3, 4)
	return f
}

func (f *fixture) check() { f.monitor.Check(f.ctx) }

// wantPlaying waits until exactly the given screens have one player each.
func (f *fixture) wantPlaying(ids ...int) {
	f.Helper()
	want := make(map[string]int)
	for _, id := range ids {
		want[fmt.Sprintf("3840x2160+%d+0", (id-1)*3840)] = 1
	}
	fakex.Eventually(f, 10*time.Second, func() error {
		got := make(map[string]int)
		for _, p := range f.x.Players() {
			got[p.Geometry()]++
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			return fmt.Errorf("players at %v, want %v", got, want)
		}
		return nil
	})
}

func TestUnplugAndReplug(t *testing.T) {
	f := newFixture(t)

	f.x.Unplug(port(2))
	f.check()
	f.wantPlaying(1, 3, 4)
	if got := f.players.GetStatus(2).Status; got != player.StatusDisconnected {
		t.Errorf("status %v", got)
	}
	f.check() // nothing changed
	f.wantPlaying(1, 3, 4)
	f.x.Plug(port(2))
	f.check()
	f.wantPlaying(1, 2, 3, 4)

	f.x.Unplug(port(1), port(2), port(3), port(4))
	f.check()
	f.wantPlaying()
	f.x.Plug(port(1), port(2), port(3), port(4))
	f.check()
	f.wantPlaying(1, 2, 3, 4)
}

func TestFlappingDisplay(t *testing.T) {
	f := newFixture(t)
	for range 10 {
		f.x.Unplug(port(3))
		f.check()
		f.x.Plug(port(3))
		f.check()
	}
	f.wantPlaying(1, 2, 3, 4)

	// A flap between two polls must not disturb the player.
	before := len(f.x.Events())
	f.x.Unplug(port(3))
	f.x.Plug(port(3))
	f.check()
	if after := len(f.x.Events()); after != before {
		t.Errorf("%d commands ran for an unnoticed flap", after-before)
	}
}

func TestFailingXrandrKeepsPlayers(t *testing.T) {
	f := newFixture(t)
	before := len(f.x.Events())
	f.x.SetFault("xrandr", fakex.Fail)
	f.check()
	f.wantPlaying(1, 2, 3, 4)
	f.x.SetFault("xrandr", "")
	f.check()
	f.wantPlaying(1, 2, 3, 4)
	if after := len(f.x.Events()); after != before {
		t.Errorf("%d players restarted", after-before)
	}
}

// A successful query with bad output looks as if displays were unplugged. The
// screens go dark until the next good query; this only checks that they recover.
func TestBadXrandrOutputRecovers(t *testing.T) {
	f := newFixture(t)
	for _, fault := range []fakex.Fault{fakex.Empty, fakex.Garbage, fakex.Truncated} {
		f.x.SetFault("xrandr", fault)
		f.check()
		f.x.SetFault("xrandr", "")
		f.check()
		f.wantPlaying(1, 2, 3, 4)
	}
}

func TestDisabledScreenIgnoresCable(t *testing.T) {
	f := newFixture(t)
	f.setEnabled(2, false)
	f.sched.Evaluate(f.ctx)
	f.x.Unplug(port(2))
	f.check()
	f.x.Plug(port(2))
	f.check()
	f.wantPlaying(1, 3, 4)
	f.setEnabled(2, true)
	f.sched.Evaluate(f.ctx)
	f.wantPlaying(1, 2, 3, 4)
}

func (f *fixture) setEnabled(id int, enabled bool) {
	f.Helper()
	if err := db.UpdateScreenEnabled(f.ctx, f.db, id, enabled); err != nil {
		f.Fatal(err)
	}
}

func TestReplugOfOneDisplayLeavesOthersStopped(t *testing.T) {
	f := newFixture(t)
	f.x.Unplug(port(2), port(3))
	f.check()
	f.wantPlaying(1, 4)
	f.x.Plug(port(2))
	f.check()
	for _, st := range f.players.GetAllStatuses() {
		if st.ScreenID == 3 {
			t.Errorf("%s is unplugged but has a player", port(3))
		}
	}
}

func TestReplugRestoresPosition(t *testing.T) {
	f := newFixture(t)
	f.x.Unplug(port(3))
	f.check()
	f.x.Plug(port(3))
	f.x.Update(func(s *fakex.State) { s.Output(port(3)).X = 0 }) // mirrors DP-1
	f.check()
	if got := f.x.State().Outputs[2].X; got != 2*3840 {
		t.Errorf("%s is at x=%d, so it shows the content of another screen", port(3), got)
	}
	f.wantPlaying(1, 2, 3, 4)
}

// Windows on a display that was moved open again, the others are left alone.
func TestMovedDisplayReopensItsPlayer(t *testing.T) {
	f := newFixture(t)
	pids := func() map[string]int {
		m := make(map[string]int)
		for _, p := range f.x.Players() {
			m[p.Geometry()] = p.PID
		}
		return m
	}
	before := pids()
	f.x.Update(func(s *fakex.State) { s.Output(port(3)).X = 0 })
	f.check()
	f.wantPlaying(1, 2, 3, 4)
	for geometry, pid := range pids() {
		if reopened := pid != before[geometry]; reopened != (geometry == "3840x2160+7680+0") {
			t.Errorf("%s: reopened = %t", geometry, reopened)
		}
	}
}

// One TV that rejects its mode must not keep the others out of place.
func TestRejectedModeDoesNotBlockMoves(t *testing.T) {
	f := newFixture(t)
	f.x.Update(func(s *fakex.State) {
		s.Output(port(2)).X = 0
		o := s.Output(port(4))
		o.Active, o.Rejects = false, true
	})
	f.check()
	f.wantPlaying(1, 2, 3)
	if got := f.x.State().Outputs[1].X; got != 3840 {
		t.Errorf("%s is at x=%d", port(2), got)
	}
}

func TestDisplayWithoutGeometryIsUsed(t *testing.T) {
	f := newFixture(t)
	f.x.Unplug(port(4))
	f.x.Update(func(s *fakex.State) { s.Output(port(4)).Active = false })
	f.check()
	f.x.Plug(port(4))
	f.check()
	f.check()
	f.wantPlaying(1, 2, 3, 4)
}

func TestHungXrandrDoesNotStopMonitor(t *testing.T) {
	f := newFixture(t)
	f.x.SetFault("xrandr", fakex.Hang)
	done := make(chan struct{})
	go func() {
		defer close(done)
		f.check()
	}()
	defer func() {
		f.x.Kill(f.x.Procs("xrandr")...)
		<-done
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Error("check still blocked after 20s")
	}
}

// TestRandomCableChaos runs random cable, enable and xrandr events as fast as
// possible. The end-to-end chaos test in cmd/displayloop covers more events.
func TestRandomCableChaos(t *testing.T) {
	seed := fakex.Seed(t)
	rng := rand.New(rand.NewPCG(seed, 0))
	f := newFixture(t)
	connected := map[int]bool{1: true, 2: true, 3: true, 4: true}
	enabled := map[int]bool{1: true, 2: true, 3: true, 4: true}
	var history []string
	for round := range 40 {
		for range 1 + rng.IntN(6) {
			id := 1 + rng.IntN(screens)
			var event string
			switch rng.IntN(5) {
			case 0:
				event = "unplug"
				connected[id] = false
				f.x.Unplug(port(id))
			case 1:
				event = "plug"
				connected[id] = true
				f.x.Plug(port(id))
			case 2:
				event = "toggle"
				enabled[id] = !enabled[id]
				f.setEnabled(id, enabled[id])
				f.sched.Evaluate(f.ctx)
			case 3:
				event = "check"
				f.check()
			case 4:
				faults := []fakex.Fault{fakex.Fail, fakex.Empty, fakex.Garbage, fakex.Truncated}
				fault := faults[rng.IntN(len(faults))]
				event = string(fault)
				f.x.SetFault("xrandr", fault)
				f.check()
				f.x.SetFault("xrandr", "")
			}
			history = append(history, fmt.Sprintf("%s %d", event, id))
		}
		f.check()

		fakex.Eventually(t, 10*time.Second, func() error {
			count := make(map[string]int)
			for _, p := range f.x.Players() {
				count[p.Geometry()]++
			}
			for id := 1; id <= screens; id++ {
				want := 0
				if connected[id] && enabled[id] {
					want = 1
				}
				got := count[fmt.Sprintf("3840x2160+%d+0", (id-1)*3840)]
				if got != want {
					return fmt.Errorf("round %d: screen %d has %d players, want %d, after: %s",
						round, id, got, want, strings.Join(history, ", "))
				}
			}
			return nil
		})
	}
	f.players.StopAll()
	f.wantPlaying()
}
