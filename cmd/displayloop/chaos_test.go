package main

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/JeffResc/DisplayLoop/internal/fakex"
)

func TestUnplugWhileRunning(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	k.settle()
	k.x.Unplug("DP-1", "DP-2", "DP-3", "DP-4")
	k.settle()
	k.x.Plug("DP-1", "DP-2", "DP-3", "DP-4")
	k.settle()
	k.shutdown()
}

func TestPlayersKilledWhileRunning(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	k.upload(k.screens[2], "clip.mp4")
	k.settle()
	k.x.KillAll()
	k.settle()
	k.shutdown()
}

// The X server restarts under the running program and keeps the right layout.
func TestXRestartWhileRunning(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	k.settle()
	k.x.Update(func(s *fakex.State) { s.Down = true })
	k.x.KillAll()
	k.waitLog("exited unexpectedly")
	k.x.Update(func(s *fakex.State) { s.Down = false })
	k.settle()
	k.shutdown()
}

// A replacement TV without the old mode comes up with its own, smaller mode.
func TestSwappedTV(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	k.settle()
	k.x.Unplug("DP-2")
	k.settle()
	k.x.Update(func(s *fakex.State) {
		o := s.Output("DP-2")
		o.Connected, o.Mode, o.Modes = true, "1920x1080", []string{"1920x1080"}
	})
	k.settle()
	resp, err := k.do("POST", k.screens[1].url("/resolution"), "application/x-www-form-urlencoded", strings.NewReader("mode=3840x2160@60.00"))
	if err != nil || resp.StatusCode != 500 {
		t.Errorf("setting a mode the TV lacks: %v, %v", resp, err)
	}
	k.settle()
	k.shutdown()
}

func TestUploadReplacesContent(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	s := k.screens[0]
	for _, name := range []string{"a.png", "b.mp4", "c.png"} {
		k.upload(s, name)
	}
	k.settle()
	for _, p := range k.x.Players() {
		if p.Geometry() == s.geometry() && strings.HasSuffix(p.File(), "menu.png") {
			t.Error("still shows the old content")
		}
	}
	k.shutdown()
}

// TestConcurrentRequests changes every screen through HTTP from several
// goroutines while displays come and go. TestDeleteRacesWithScheduler covers
// deletion.
func TestConcurrentRequests(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.start()
	var wg sync.WaitGroup
	for _, s := range k.screens {
		wg.Go(func() {
			for i := range 5 {
				k.setEnabled(s, false)
				k.setOpen(s, false)
				k.setResolution(s, []string{"1920x1080", "3840x2160"}[i%2])
				k.setEnabled(s, true)
				k.upload(s, []string{"a.png", "b.mp4"}[i%2])
				k.setOpen(s, true)
			}
		})
		wg.Go(func() {
			for range 15 {
				k.x.Unplug(s.port)
				k.get(s.url(""))
				k.get("/")
				k.x.Plug(s.port)
				k.get("/screens/detect")
				k.get("/api/status")
			}
		})
	}
	wg.Wait()
	for _, s := range k.screens {
		// A mode set while the TV was unplugged is not saved.
		k.setResolution(s, "3840x2160")
	}
	k.addScreen("DP-5", 15360)
	k.settle()
	k.shutdown()
}

// TestChaos runs random sequences of events and checks after each burst that
// the kiosk settles in the right state. DISPLAYLOOP_CHAOS_SEED replays one run
// and DISPLAYLOOP_CHAOS_RUNS sets the number of runs.
func TestChaos(t *testing.T) {
	t.Parallel()
	runs := 3
	if os.Getenv("DISPLAYLOOP_CHAOS_SEED") != "" {
		runs = 1
	}
	if v := os.Getenv("DISPLAYLOOP_CHAOS_RUNS"); v != "" {
		var err error
		if runs, err = strconv.Atoi(v); err != nil {
			t.Fatal(err)
		}
	}
	for i := range runs {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			t.Parallel()
			c := &chaos{kiosk: newKiosk(t), rng: rand.New(rand.NewPCG(fakex.Seed(t), 0))}
			c.start()
			for round := range 3 {
				c.Logf("round %d", round)
				c.burst()
				c.heal()
			}
			c.Logf("shutdown")
			c.shutdown()
		})
	}
}

type chaos struct {
	*kiosk
	rng *rand.Rand
}

func (c *chaos) chance(percent int) bool { return c.rng.IntN(100) < percent }

func (c *chaos) burst() {
	if c.chance(30) {
		c.changeScreens()
	}
	if c.chance(50) {
		faults := []fakex.Fault{fakex.Fail, fakex.Hang, fakex.Empty, fakex.Garbage, fakex.Truncated}
		fault := faults[c.rng.IntN(len(faults))]
		c.Logf("xrandr fault: %s", fault)
		c.x.SetFault("xrandr", fault)
		if c.chance(50) {
			c.restart(c.randomLayout())
		}
	} else if c.chance(50) {
		c.restart(c.randomLayout())
	}
	if c.chance(30) {
		c.Logf("feh crashes at start")
		c.x.SetFault("feh", fakex.Fail)
	}

	// Each screen gets its own list of events; the lists run concurrently.
	var wg sync.WaitGroup
	for _, s := range c.screens {
		var names []string
		var events []func()
		for range c.rng.IntN(6) {
			name, event := c.randomEvent(s)
			names = append(names, name)
			events = append(events, event)
		}
		c.Logf("%s (screen %d): %s", s.port, s.id, strings.Join(names, ", "))
		wg.Go(func() {
			for _, event := range events {
				event()
			}
		})
	}
	wg.Wait()
}

func (c *chaos) randomLayout() []int {
	xs := make([]int, len(savedLayout))
	for i := range xs {
		xs[i] = savedLayout[c.rng.IntN(len(xs))]
	}
	return xs
}

func (c *chaos) restart(xs []int) {
	sig := []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL}[c.rng.IntN(2)]
	c.Logf("reboot by %v into %v", sig, xs)
	c.reboot(sig, xs)
}

// changeScreens adds a screen for the spare TV, or deletes a screen. Deletion
// must not run concurrently, see TestDeleteRacesWithScheduler.
func (c *chaos) changeScreens() {
	if len(c.screens) < 5 && c.chance(60) {
		used := make(map[string]bool)
		for _, s := range c.screens {
			used[s.port] = true
		}
		for i, x := range savedLayout {
			port := fmt.Sprintf("DP-%d", i+1)
			if !used[port] {
				c.Logf("add screen for %s", port)
				// An output without a screen is not moved at boot, so it may
				// be anywhere. The admin adds it at the position it has.
				c.x.Update(func(s *fakex.State) { s.Output(port).X = x })
				c.upload(c.addScreen(port, x), "new.png")
				return
			}
		}
	}
	if len(c.screens) > 1 {
		i := c.rng.IntN(len(c.screens))
		c.Logf("delete screen %d", c.screens[i].id)
		c.post(c.screens[i].url("/delete"), nil)
		c.screens = append(c.screens[:i:i], c.screens[i+1:]...)
	}
}

func (c *chaos) randomEvent(s *screen) (string, func()) {
	yes := c.chance(50)
	switch c.rng.IntN(8) {
	case 0:
		return "unplug", func() { c.x.Unplug(s.port) }
	case 1:
		// X may bring the TV back anywhere, or not turn it on at all.
		x, on := savedLayout[c.rng.IntN(len(savedLayout))], !yes || c.chance(50)
		return fmt.Sprintf("plug at %d on=%t", x, on), func() {
			c.x.Update(func(st *fakex.State) {
				if o := st.Output(s.port); !o.Connected {
					o.Connected, o.X, o.Active = true, x, on
				}
			})
		}
	case 2:
		return fmt.Sprintf("enabled=%t", yes), func() { c.setEnabled(s, yes) }
	case 3:
		return fmt.Sprintf("open=%t", yes), func() { c.setOpen(s, yes) }
	case 4:
		name := "a.png"
		if yes {
			name = "b.mp4"
		}
		return "upload " + name, func() { c.upload(s, name) }
	case 5:
		return "kill players", func() {
			for _, p := range c.x.Players() {
				if p.Geometry() == s.geometry() {
					c.x.Kill(p)
				}
			}
		}
	case 6:
		return "X restarts mirrored", func() {
			c.x.Update(func(st *fakex.State) {
				for i := range st.Outputs {
					st.Outputs[i].X = 0
				}
			})
			c.x.KillAll()
		}
	default:
		return "browse", func() {
			c.get(s.url(""))
			c.get("/audit")
			c.get("/screens/detect")
		}
	}
}

// heal ends all faults and waits for the kiosk to settle.
func (c *chaos) heal() {
	c.Helper()
	c.x.SetFault("xrandr", "")
	c.x.SetFault("feh", "")
	if len(c.screens) > 0 {
		// Runs the scheduler, which would otherwise take up to a minute.
		s := c.screens[0]
		c.setEnabled(s, !s.disabled)
	}
	c.settle()
	for _, path := range []string{"/", "/audit", "/screens/detect", "/api/status"} {
		c.get(path)
	}
}
