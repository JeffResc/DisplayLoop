package display

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/JeffResc/DisplayLoop/internal/fakex"
)

func TestMain(m *testing.M) {
	fakex.Main()
	os.Exit(m.Run())
}

func TestParse(t *testing.T) {
	tests := []struct {
		name, output string
		want         []string // Display.String values
	}{
		{name: "empty"},
		{name: "blank lines", output: "\n\n\n"},
		{name: "error text", output: "Can't open display :0\n"},
		{
			name:   "primary",
			output: "DP-1 connected primary 3840x2160+0+0 (normal)\n",
			want:   []string{"DP-1 3840x2160+0+0"},
		},
		{
			name:   "rotated",
			output: "DP-1 connected 2160x3840+3840+120 left (normal left inverted) 1mm x 1mm\n",
			want:   []string{"DP-1 2160x3840+3840+120"},
		},
		{
			name:   "unplugged but still holding its geometry",
			output: "DP-1 disconnected 3840x2160+0+0 (normal) 0mm x 0mm\nDP-2 connected 3840x2160+3840+0\n",
			want:   []string{"DP-2 3840x2160+3840+0"},
		},
		{
			name:   "connected without a geometry",
			output: "DP-1 connected (normal left inverted right x axis y axis)\n   3840x2160 30.00 +\n",
			want:   []string{"DP-1 0x0+0+0"},
		},
		{
			name:   "unknown connection",
			output: "DP-1 unknown connection 3840x2160+0+0\n",
		},
		{
			name:   "cut inside the geometry",
			output: "DP-1 connected 3840x2160+0+0\nDP-2 connected 3840x2160+38",
			want:   []string{"DP-1 3840x2160+0+0"},
		},
		{
			name:   "modes without an output",
			output: "   3840x2160 30.00*+\nDP-1 connected 3840x2160+0+0",
			want:   []string{"DP-1 3840x2160+0+0"},
		},
		{
			name:   "windows line endings",
			output: "DP-1 connected 3840x2160+0+0\r\n   3840x2160 30.00*+\r\n",
			want:   []string{"DP-1 3840x2160+0+0"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, d := range parse(tt.output) {
				got = append(got, d.String())
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestParseModes(t *testing.T) {
	const output = `DP-1 connected 1920x1080+0+0 (normal) 708mm x 398mm
   3840x2160     30.00 +  25.00
   1920x1080i    60.00*   50.00
   720x480
garbage
   640x480       60.00*
`
	displays := parse(output)
	if len(displays) != 1 || len(displays[0].Modes) != 2 {
		t.Fatalf("got %+v", displays)
	}
	d := displays[0]
	if d.CurrentRate != 60 || !d.Modes[1].Rates[0].Current {
		t.Errorf("current rate not found: %+v", d)
	}
	if m := d.Modes[1]; m.Name != "1920x1080i" || m.Width != 1920 || m.Height != 1080 {
		t.Errorf("interlaced mode: %+v", m)
	}
}

func TestParsePreferredModeNotInUse(t *testing.T) {
	d := parse("DP-1 connected 1920x1080+0+0\n   3840x2160     30.00 +  25.00\n")
	if !d[0].Modes[0].Rates[0].Preferred {
		t.Error("preferred mode not recognised")
	}
}

func FuzzParse(f *testing.F) {
	const valid = "Screen 0: minimum 320 x 200\nDP-1 connected primary 3840x2160+0+0 (normal) 708mm x 398mm\n" +
		"   3840x2160     30.00*+  25.00\nDP-2 disconnected (normal)\nDP-3 connected (normal)\n   1920x1080i 60.00\n"
	// Every truncation of real output.
	for i := range len(valid) + 1 {
		f.Add(valid[:i])
	}
	f.Add("DP-1 connected 99999999999999999999x1+0+0\n   99999999999999999999x1 1.0*")
	f.Add("\x00\xff connected 1x1+0+0")
	f.Fuzz(func(t *testing.T, output string) {
		displays := parse(output)
		placements := make(map[string]Placement)
		for _, d := range displays {
			if d.Name == "" || !strings.Contains(output, d.Name) {
				t.Errorf("made up display %q", d.Name)
			}
			if d.X < 0 || d.Y < 0 || d.Width < 0 || d.Height < 0 {
				t.Errorf("negative geometry: %v", d)
			}
			if d.Active {
				placements[d.Name] = Placement{d.X, d.Y, d.Width, d.Height}
			}
		}
		if len(placements) == len(displays) {
			if args := arrangeCommands(displays, placements); args != nil {
				t.Errorf("moves displays that are in place: %v", args)
			}
		}
	})
}

func TestArrangeReportsFailure(t *testing.T) {
	x := fakex.New(t, fakex.Output{Name: "DP-1", Connected: true, Active: true, Mode: "3840x2160", Modes: []string{"3840x2160"}})
	x.Setenv(t)
	displays, err := Query(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	placements := map[string]Placement{"DP-1": {X: 3840, Width: 3840, Height: 2160}}
	x.SetFault("xrandr", fakex.Fail)
	if got, err := Arrange(t.Context(), displays, placements); err == nil || len(got) != 1 {
		t.Errorf("got %v, %v", got, err)
	}
	x.SetFault("xrandr", "")
	got, err := Arrange(t.Context(), displays, placements)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].X != 3840 {
		t.Errorf("got %v", got)
	}
}
