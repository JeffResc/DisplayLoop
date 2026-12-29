package main

import (
	"errors"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/JeffResc/DisplayLoop/internal/fakex"
)

var savedLayout = []int{0, 3840, 7680, 11520, 15360}

// checkStartup checks the events since the last boot: the layout was changed at
// most once and only if needed, and every player started on a TV that was
// already in its saved position.
func (k *kiosk) checkStartup(events []fakex.Event, wantChanges int) {
	k.Helper()
	changes, players := 0, 0
	for _, e := range events {
		if e.Command == "xrandr" {
			changes++
			if players > 0 {
				k.Errorf("xrandr %v ran after a player started", e.Args)
			}
			continue
		}
		players++
		geometry := e.Args[slices.Index(e.Args, "--geometry")+1]
		for _, s := range k.screens {
			o := (&fakex.State{Outputs: e.Outputs}).Output(s.port)
			if geometry == s.geometry() && o.X != s.x {
				k.Errorf("player for %s started while the TV was at x=%d, want %d", s.port, o.X, s.x)
			}
		}
	}
	if changes != wantChanges {
		k.Errorf("layout changed %d times, want %d", changes, wantChanges)
	}
	if players < len(k.screens) {
		k.Errorf("only %d players started", players)
	}
}

func TestReboot(t *testing.T) {
	t.Parallel()
	layouts := []struct {
		name string
		xs   []int
		want int // layout changes
	}{
		{"correct", savedLayout, 0},
		{"mirrored", []int{0, 0, 0, 0, 0}, 1},
		{"partially mirrored", []int{0, 3840, 0, 3840, 15360}, 1},
		{"shuffled", []int{11520, 0, 3840, 7680, 15360}, 1},
		{"only unconfigured TV moved", []int{0, 3840, 7680, 11520, 0}, 0},
	}
	for _, layout := range layouts {
		for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGKILL} {
			t.Run(layout.name+"/"+sig.String(), func(t *testing.T) {
				t.Parallel()
				k := newKiosk(t)
				k.start()
				k.settle()
				before := len(k.x.Events())
				k.reboot(sig, layout.xs)
				k.settle()
				k.checkStartup(k.x.Events()[before:], layout.want)
				k.shutdown()
			})
		}
	}
}

func TestRepeatedReboots(t *testing.T) {
	t.Parallel()
	seed := fakex.Seed(t)
	rng := rand.New(rand.NewPCG(seed, 0))
	k := newKiosk(t)
	k.start()
	for range 8 {
		k.settle()
		xs := make([]int, len(savedLayout))
		changes := 0
		for i := range xs {
			xs[i] = savedLayout[rng.IntN(len(savedLayout))]
			if i < len(k.screens) && xs[i] != savedLayout[i] {
				changes = 1
			}
		}
		before := len(k.x.Events())
		k.reboot([]syscall.Signal{syscall.SIGTERM, syscall.SIGKILL}[rng.IntN(2)], xs)
		k.settle()
		k.checkStartup(k.x.Events()[before:], changes)
	}
	k.shutdown()
}

func TestDisplayMissingAtBoot(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.x.Unplug("DP-3")
	k.start()
	k.settle()
	k.x.Plug("DP-3")
	k.settle()
	k.shutdown()
}

func TestBadXrandrAtBoot(t *testing.T) {
	t.Parallel()
	for _, fault := range []fakex.Fault{fakex.Fail, fakex.Empty, fakex.Garbage, fakex.Truncated} {
		t.Run(string(fault), func(t *testing.T) {
			t.Parallel()
			k := newKiosk(t)
			k.x.SetFault("xrandr", fault)
			k.start()
			k.x.SetFault("xrandr", "")
			k.settle()
			k.shutdown()
		})
	}
}

func TestStopWhileXrandrHangsAtBoot(t *testing.T) {
	t.Parallel()
	k := newKiosk(t)
	k.x.SetFault("xrandr", fakex.Hang)
	k.launch()
	fakex.Eventually(t, settleTimeout, func() error {
		if len(k.x.Procs("xrandr")) == 0 {
			return errors.New("xrandr did not start")
		}
		return nil
	})
	k.shutdown()
}

func TestPlayersBrokenAtBoot(t *testing.T) {
	t.Parallel()
	t.Run("crashing", func(t *testing.T) {
		t.Parallel()
		k := newKiosk(t)
		k.x.SetFault("feh", fakex.Fail)
		k.start()
		k.waitLog("exited unexpectedly") // a restart was tried and fails too
		k.x.SetFault("feh", "")
		k.settle()
		k.shutdown()
	})
	t.Run("not installed", func(t *testing.T) {
		t.Parallel()
		k := newKiosk(t)
		k.x.Uninstall("feh")
		k.start()
		k.waitLog("start vlc for screen 4")
		k.get("/")
		k.x.Install("feh")
		k.setEnabled(k.screens[0], true) // instead of waiting for the scheduler
		k.settle()
		k.shutdown()
	})
}

func (k *kiosk) waitLog(text string) {
	k.Helper()
	fakex.Eventually(k, settleTimeout, func() error {
		if !strings.Contains(k.log(), text) {
			return errors.New("log lacks " + strconv.Quote(text))
		}
		return nil
	})
}
