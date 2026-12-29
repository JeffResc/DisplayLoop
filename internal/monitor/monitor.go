// Package monitor watches the physical displays via xrandr. It keeps them in
// their saved places and tells the player manager which ones are connected.
package monitor

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/JeffResc/DisplayLoop/internal/db"
	"github.com/JeffResc/DisplayLoop/internal/display"
	"github.com/JeffResc/DisplayLoop/internal/player"
	"github.com/JeffResc/DisplayLoop/internal/scheduler"
)

// Monitor polls xrandr on a regular interval and reconciles the display layout
// and connection state with the saved screens and the player manager.
type Monitor struct {
	mu        sync.Mutex // serializes changes to the display layout
	database  *sql.DB
	players   *player.Manager
	scheduler *scheduler.Scheduler
}

func New(database *sql.DB, players *player.Manager, sched *scheduler.Scheduler) *Monitor {
	return &Monitor{database: database, players: players, scheduler: sched}
}

// Run starts the polling loop. The first check is due after one interval.
func (m *Monitor) Run(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.Check(ctx)
		}
	}
}

// Check restores the display layout and updates which screens are connected.
// Windows are placed at absolute desktop offsets, so it must run before the
// first player starts: X picks its own layout and may mirror every display.
func (m *Monitor) Check(ctx context.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()

	before, err := display.Query(ctx)
	if err != nil {
		log.Printf("monitor: %v", err)
		return
	}
	screens, err := db.ListScreens(ctx, m.database)
	if err != nil {
		log.Printf("monitor: list screens: %v", err)
		return
	}
	placements := make(map[string]display.Placement, len(screens))
	for _, s := range screens {
		placements[s.DisplayName] = display.Placement{X: s.X, Y: s.Y, Width: s.Width, Height: s.Height}
	}
	after, err := display.Arrange(ctx, before, placements)
	if err != nil {
		log.Printf("monitor: arrange displays: %v", err)
	}

	was := make(map[string]string, len(before))
	for _, d := range before {
		was[d.Name] = d.String()
	}
	connected := make(map[string]bool)
	moved := make(map[string]bool)
	var offsets []int
	for _, d := range after {
		if !d.Active {
			continue
		}
		connected[d.Name] = true
		moved[d.Name] = was[d.Name] != d.String()
		offsets = append(offsets, d.X)
	}
	for _, s := range screens {
		offsets = append(offsets, s.X)
	}
	m.players.SetOffsets(offsets)

	evaluate := false
	for _, screen := range screens {
		wasDisconnected := m.players.IsDisconnected(screen.ID)

		switch {
		case !connected[screen.DisplayName]:
			if !wasDisconnected {
				log.Printf("monitor: display %q (%s) disconnected", screen.Name, screen.DisplayName)
				m.players.SetDisconnected(screen.ID)
			}

		case wasDisconnected:
			// Reconnected — clear flag and let the scheduler restart playback.
			log.Printf("monitor: display %q (%s) reconnected", screen.Name, screen.DisplayName)
			m.players.ClearDisconnected(screen.ID)
			evaluate = true

		case moved[screen.DisplayName]:
			// The window manager may have moved the window along with the old
			// layout, so open it again.
			log.Printf("monitor: display %q (%s) restored", screen.Name, screen.DisplayName)
			m.players.Stop(screen.ID)
			evaluate = true
		}
	}
	if evaluate {
		m.scheduler.Evaluate(ctx)
	}
}

// SetMode changes the resolution and refresh rate of a screen's display, and
// saves the new size so its player fills it.
func (m *Monitor) SetMode(ctx context.Context, screen db.Screen, modeName string, rate float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if err := display.SetMode(ctx, screen.DisplayName, modeName, rate); err != nil {
		return err
	}
	displays, err := display.Detect(ctx)
	if err != nil {
		return err
	}
	for _, d := range displays {
		if d.Name != screen.DisplayName {
			continue
		}
		if err := db.UpdateScreenSize(ctx, m.database, screen.ID, d.Width, d.Height); err != nil {
			return fmt.Errorf("save size: %w", err)
		}
	}
	m.scheduler.Evaluate(ctx)
	return nil
}
