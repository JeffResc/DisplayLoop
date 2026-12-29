package display

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ModeRate represents one refresh rate within a display mode.
type ModeRate struct {
	Rate      float64
	Current   bool // marked with * in xrandr output
	Preferred bool // marked with + in xrandr output
}

// Mode represents a resolution mode available on a display.
type Mode struct {
	Name          string // e.g. "1920x1080" (used as --mode arg to xrandr)
	Width, Height int
	Rates         []ModeRate
}

// Display represents a physical connected display detected via xrandr.
type Display struct {
	Name          string
	Active        bool // turned on; the geometry is zero if not
	X, Y          int
	Width, Height int
	CurrentRate   float64 // active refresh rate (0 if unknown)
	Modes         []Mode  // all available modes/rates
}

// String returns a human-readable summary.
func (d Display) String() string {
	return fmt.Sprintf("%s %dx%d+%d+%d", d.Name, d.Width, d.Height, d.X, d.Y)
}

// commandTimeout bounds every xrandr call, because a stuck X server or driver
// can block it forever.
const commandTimeout = 5 * time.Second

func xrandr(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "xrandr", args...)
	cmd.WaitDelay = time.Second
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("xrandr %v: %w\n%s", args, errors.Join(err, ctx.Err()), stderr.String())
	}
	return string(out), nil
}

// Query returns all connected displays, including those that X has not turned on.
func Query(ctx context.Context) ([]Display, error) {
	out, err := xrandr(ctx, "--query")
	if err != nil {
		return nil, err
	}
	return parse(out), nil
}

// Detect returns all displays in use, with their geometry and modes.
func Detect(ctx context.Context) ([]Display, error) {
	displays, err := Query(ctx)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(displays, func(d Display) bool { return !d.Active }), nil
}

// SetMode applies a resolution and refresh rate to a named output via xrandr.
// modeName is the xrandr mode string (e.g. "1920x1080"). A zero rate omits --rate.
func SetMode(ctx context.Context, output, modeName string, rate float64) error {
	args := []string{"--output", output, "--mode", modeName}
	if rate > 0 {
		args = append(args, "--rate", strconv.FormatFloat(rate, 'f', 2, 64))
	}
	_, err := xrandr(ctx, args...)
	return err
}

// Placement is where a display belongs on the desktop.
type Placement struct {
	X, Y          int
	Width, Height int
}

// Arrange puts displays in their placements, keyed by output name, and turns on
// those that X has not turned on. It returns the displays as they are afterwards
// and only changes displays that are out of place.
func Arrange(ctx context.Context, displays []Display, placements map[string]Placement) ([]Display, error) {
	commands := arrangeCommands(displays, placements)
	if len(commands) == 0 {
		return displays, nil
	}
	var errs []error
	for _, args := range commands {
		if _, err := xrandr(ctx, args...); err != nil {
			errs = append(errs, err)
		}
	}
	arranged, err := Query(ctx)
	if err != nil {
		return displays, errors.Join(append(errs, err)...)
	}
	return arranged, errors.Join(errs...)
}

// arrangeCommands returns the arguments of the xrandr calls that Arrange needs.
// Moves share one call so the desktop is resized to fit them together. Mode
// changes can be rejected by the hardware, so each gets its own call.
func arrangeCommands(displays []Display, placements map[string]Placement) [][]string {
	var moves []string
	var commands [][]string
	for _, d := range displays {
		p, ok := placements[d.Name]
		if !ok {
			continue
		}
		pos := []string{"--pos", fmt.Sprintf("%dx%d", p.X, p.Y)}
		size := fmt.Sprintf("%dx%d", p.Width, p.Height)
		hasSize := slices.ContainsFunc(d.Modes, func(m Mode) bool { return m.Name == size })
		mode := []string{"--output", d.Name, "--mode", size}
		if rate := provenRate(displays, d, size); rate > 0 {
			mode = append(mode, "--rate", strconv.FormatFloat(rate, 'f', 2, 64))
		}
		switch {
		case hasSize && (!d.Active || d.Width != p.Width || d.Height != p.Height):
			commands = append(commands, append(mode, pos...))
		case !d.Active:
			commands = append(commands, append([]string{"--output", d.Name, "--auto"}, pos...))
		case d.X != p.X || d.Y != p.Y:
			moves = append(moves, append([]string{"--output", d.Name}, pos...)...)
		}
	}
	if moves != nil {
		commands = append([][]string{moves}, commands...)
	}
	return commands
}

// provenRate returns a refresh rate that another display already uses at the
// given size and that d has too, or 0. Without a rate, xrandr picks the first
// one listed, which can be more than the cable or adapter can carry.
func provenRate(displays []Display, d Display, size string) float64 {
	for _, other := range displays {
		if other.Name == d.Name || fmt.Sprintf("%dx%d", other.Width, other.Height) != size {
			continue
		}
		for _, m := range d.Modes {
			if m.Name == size && slices.ContainsFunc(m.Rates, func(r ModeRate) bool { return r.Rate == other.CurrentRate }) {
				return other.CurrentRate
			}
		}
	}
	return 0
}

// connected line: "HDMI-1 connected 1920x1080+0+0 ..." or "... connected primary 1920x1080+0+0 ..."
var connectedRE = regexp.MustCompile(
	`^(\S+)\s+connected(?:\s+primary)?\s+(\d+)x(\d+)\+(\d+)\+(\d+)`,
)

// connected but not turned on: "HDMI-1 connected (normal left ..." or "... connected primary (normal left ..."
var inactiveRE = regexp.MustCompile(`^(\S+)\s+connected(?:\s+primary)?\s+\(`)

// mode line (indented): "   1920x1080     60.00*+  50.00"
var modeLineRE = regexp.MustCompile(`^\s+(\d+x\d+i?)\s+(.+)$`)

// individual rate token, tagged with * or a space (current), then + (preferred)
var rateRE = regexp.MustCompile(`(\d+\.\d+)([* ]?\+?)`)

func parse(output string) []Display {
	var displays []Display
	var current *Display

	for line := range strings.SplitSeq(output, "\n") {
		// Non-indented line — new port declaration.
		if len(line) > 0 && line[0] != ' ' && line[0] != '\t' {
			if current != nil {
				displays = append(displays, *current)
				current = nil
			}
			if m := connectedRE.FindStringSubmatch(line); m != nil {
				w, _ := strconv.Atoi(m[2])
				h, _ := strconv.Atoi(m[3])
				x, _ := strconv.Atoi(m[4])
				y, _ := strconv.Atoi(m[5])
				current = &Display{
					Name:   m[1],
					Active: true,
					Width:  w,
					Height: h,
					X:      x,
					Y:      y,
				}
			} else if m := inactiveRE.FindStringSubmatch(line); m != nil {
				current = &Display{Name: m[1]}
			}
			continue
		}

		// Indented line — mode entry for the current display.
		if current == nil {
			continue
		}
		mm := modeLineRE.FindStringSubmatch(line)
		if mm == nil {
			continue
		}
		modeName := mm[1]
		mw, mh := parseModeResolution(modeName)
		mode := Mode{Name: modeName, Width: mw, Height: mh}
		for _, rm := range rateRE.FindAllStringSubmatch(mm[2], -1) {
			rate, _ := strconv.ParseFloat(rm[1], 64)
			flags := rm[2]
			mr := ModeRate{
				Rate:      rate,
				Current:   strings.Contains(flags, "*"),
				Preferred: strings.Contains(flags, "+"),
			}
			if mr.Current {
				current.CurrentRate = rate
			}
			mode.Rates = append(mode.Rates, mr)
		}
		current.Modes = append(current.Modes, mode)
	}

	if current != nil {
		displays = append(displays, *current)
	}
	return displays
}

// parseModeResolution extracts width and height from a mode name like "1920x1080" or "1920x1080i".
func parseModeResolution(name string) (w, h int) {
	name = strings.TrimSuffix(name, "i")
	parts := strings.SplitN(name, "x", 2)
	if len(parts) == 2 {
		w, _ = strconv.Atoi(parts[0])
		h, _ = strconv.Atoi(parts[1])
	}
	return
}
