package main

import (
	"context"
	"database/sql"
	"flag"
	"fmt"
	"html/template"
	"image"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/JeffResc/DisplayLoop/assets"
	"github.com/JeffResc/DisplayLoop/internal/config"
	"github.com/JeffResc/DisplayLoop/internal/db"
	"github.com/JeffResc/DisplayLoop/internal/display"
	"github.com/JeffResc/DisplayLoop/internal/handler"
	"github.com/JeffResc/DisplayLoop/internal/monitor"
	"github.com/JeffResc/DisplayLoop/internal/player"
	"github.com/JeffResc/DisplayLoop/internal/scheduler"
	"github.com/JeffResc/DisplayLoop/internal/scrubber"
	"github.com/JeffResc/DisplayLoop/internal/vnc"
)

// Build information, injected at link time via -ldflags.
// Example: go build -ldflags "-X main.version=1.0.0 -X main.commit=abc1234"
var (
	version = "dev"
	commit  = "unknown"
)

func main() {
	noVLC := flag.Bool("no-vlc", false, "skip spawning VLC (for UI development)")
	flag.Parse()

	cfg, err := config.Load("config.toml")
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	database, err := db.Open("displayloop.db")
	if err != nil {
		log.Fatalf("open db: %v", err)
	}

	if err := os.MkdirAll(cfg.Server.UploadsDir, 0755); err != nil {
		database.Close()
		log.Fatalf("create uploads dir: %v", err)
	}

	// Extract black.png to a temp file so VLC can read it from the filesystem.
	blackPNGPath, err := extractBlackPNG()
	if err != nil {
		database.Close()
		log.Fatalf("extract black.png: %v", err)
	}

	templateFS, templateFuncs, err := buildTemplateAssets()
	if err != nil {
		database.Close()
		_ = os.Remove(blackPNGPath)
		log.Fatalf("build templates: %v", err)
	}

	// All setup succeeded — register cleanup for normal exit.
	defer database.Close()
	defer os.Remove(blackPNGPath)

	players := player.New(blackPNGPath, *noVLC)
	sched := scheduler.New(database, players, cfg.Server.UploadsDir)
	vncMgr := vnc.New(cfg.Server.VncBasePort)

	app := &handler.App{
		DB:            database,
		Players:       players,
		Scheduler:     sched,
		VNC:           vncMgr,
		UploadsDir:    cfg.Server.UploadsDir,
		TemplateFS:    templateFS,
		TemplateFuncs: templateFuncs,
		Hub:           handler.NewSSEHub(),
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Windows are placed at absolute desktop offsets, so the displays must be in
	// their saved positions before the scheduler starts any players.
	if !*noVLC {
		if err := restoreDisplayPositions(ctx, database); err != nil {
			log.Printf("restore display positions: %v", err)
		}
	}

	players.StartHealthCheck(ctx)
	vncMgr.StartHealthCheck(ctx)
	go sched.Run(ctx)
	go scrubber.New(database, cfg.Server.UploadsDir, cfg.Retention.AuditDays, cfg.Retention.ScrubDays).Run(ctx)
	go monitor.New(database, players, sched).Run(ctx)
	app.StartBroadcaster(ctx)

	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	// Reject cross-origin state-changing requests (CSRF) using
	// Sec-Fetch-Site, falling back to Origin vs Host.
	r.Use(http.NewCrossOriginProtection().Handler)
	// The UI is never framed, so refuse framing to block clickjacking.
	r.Use(middleware.SetHeader("X-Frame-Options", "DENY"))
	r.Use(middleware.SetHeader("X-Content-Type-Options", "nosniff"))

	// Pages
	r.Get("/", app.HandleDashboard)
	r.Get("/screens/detect", app.HandleDetectDisplays)
	r.Post("/screens", app.HandleAddScreen)
	r.Get("/screens/{id}", app.HandleScreenDetail)
	r.Post("/screens/{id}/upload", app.HandleUpload)
	r.Post("/screens/{id}/enable", app.HandleScreenEnable)
	r.Post("/screens/{id}/hours", app.HandleScreenUpdateHours)
	r.Post("/screens/{id}/hours/apply-all", app.HandleScreenApplyHoursAll)
	r.Post("/screens/{id}/offhours", app.HandleScreenUpdateOffHours)
	r.Post("/screens/{id}/offhours/apply-all", app.HandleScreenApplyOffHoursAll)
	r.Post("/screens/{id}/resolution", app.HandleScreenSetResolution)
	r.Get("/screens/{id}/vnc", app.HandleVNCPage)
	r.Get("/screens/{id}/vnc/ws", app.HandleVNCProxy)
	r.Post("/screens/{id}/delete", app.HandleScreenDelete)
	r.Post("/screens/{id}/rollback/{auditID}", app.HandleRollback)
	r.Get("/audit", app.HandleAuditLog)

	// API
	r.Get("/api/status", app.HandleStatusJSON)
	r.Get("/api/status/stream", app.HandleStatusStream)

	// Embedded CSS and JavaScript
	r.Get("/static/*", http.FileServerFS(assets.Static).ServeHTTP)

	// Uploaded media (for image thumbnails)
	r.Get("/media/{id}/{filename}", app.HandleMediaServe)

	addr := fmt.Sprintf("127.0.0.1:%d", cfg.Server.Port)
	srv := &http.Server{
		Addr:    addr,
		Handler: r,
		// ReadHeaderTimeout guards against slow-header attacks.
		// ReadTimeout is intentionally omitted to allow large video uploads.
		// WriteTimeout is intentionally omitted to allow long-lived SSE streams.
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	go func() {
		log.Printf("DisplayLoop listening on http://%s", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("Shutting down…")
	players.StopAll()
	vncMgr.StopAll()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}

// restoreDisplayPositions moves each connected display to the position saved
// for its screen. The X server picks its own layout at startup and may mirror
// every display.
func restoreDisplayPositions(ctx context.Context, database *sql.DB) error {
	screens, err := db.ListScreens(ctx, database)
	if err != nil {
		return fmt.Errorf("list screens: %w", err)
	}
	positions := make(map[string]image.Point, len(screens))
	for _, s := range screens {
		positions[s.DisplayName] = image.Pt(s.X, s.Y)
	}
	return display.ApplyPositions(ctx, positions)
}

// buildTemplateAssets returns the template filesystem and shared func map.
// Templates are NOT pre-parsed here — each handler parses layout + page
// together at request time to keep {{define}} blocks isolated per page.
func buildTemplateAssets() (fs.FS, template.FuncMap, error) {
	sub, err := fs.Sub(assets.Templates, "templates")
	if err != nil {
		return nil, nil, err
	}
	funcs := template.FuncMap{
		"buildVersion": func() string { return version },
		"buildCommit":  func() string { return commit },
		"basename":     filepath.Base,
		"formatTime": func(t time.Time) string {
			return t.Format("Jan 2, 2006 3:04 PM")
		},
		"eventTypeLabel": func(et string) string {
			switch et {
			case "content_uploaded":
				return "Uploaded"
			case "content_changed":
				return "Changed"
			case "rollback":
				return "Rollback"
			case "hours_changed":
				return "Hours updated"
			case "screen_added":
				return "Screen added"
			case "screen_removed":
				return "Screen removed"
			case "screen_configured":
				return "Configured"
			case "off_hours_changed":
				return "Off-hours updated"
			default:
				return et
			}
		},
		"eventTypeClass": func(et string) string {
			switch et {
			case "content_uploaded", "content_changed":
				return "bg-indigo-900 text-indigo-300"
			case "rollback":
				return "bg-yellow-900 text-yellow-300"
			case "screen_added":
				return "bg-green-900 text-green-300"
			case "screen_removed":
				return "bg-red-900 text-red-300"
			default:
				return "bg-gray-800 text-gray-400"
			}
		},
	}
	return sub, funcs, nil
}

func extractBlackPNG() (string, error) {
	data, err := assets.Static.ReadFile("static/black.png")
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp("", "displayloop-black-*.png")
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := f.Write(data); err != nil {
		return "", err
	}
	return filepath.Abs(f.Name())
}
