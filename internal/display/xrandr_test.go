package display

import (
	"slices"
	"strings"
	"testing"
)

func TestArrangeCommands(t *testing.T) {
	// All four displays mirrored at the origin, as X may leave them at startup.
	const mirrored = `Screen 0: minimum 320 x 200, current 3840 x 2160, maximum 16384 x 16384
DP-1 connected primary 3840x2160+0+0 (normal left inverted right x axis y axis) 708mm x 398mm
   3840x2160     30.00*+  25.00
DP-2 connected 3840x2160+0+0 (normal left inverted right x axis y axis) 708mm x 398mm
   3840x2160     30.00*+  25.00
DP-3 disconnected (normal left inverted right x axis y axis)
DP-4 connected 3840x2160+0+0 (normal left inverted right x axis y axis) 1210mm x 680mm
   3840x2160     59.97    30.00*
   1920x1080     60.00
DP-5 connected (normal left inverted right x axis y axis)
   4096x2160     60.00 +
   3840x2160     59.97    30.00
`
	at := func(x int) Placement { return Placement{X: x, Width: 3840, Height: 2160} }
	tests := []struct {
		name       string
		placements map[string]Placement
		want       []string
	}{
		{
			name:       "moves share a call and skip disconnected displays",
			placements: map[string]Placement{"DP-1": at(0), "DP-2": at(3840), "DP-3": at(7680), "DP-4": at(11520)},
			want:       []string{"--output DP-2 --pos 3840x0 --output DP-4 --pos 11520x0"},
		},
		{
			name:       "leaves correct and unsaved displays alone",
			placements: map[string]Placement{"DP-1": at(0)},
		},
		{
			name:       "turns on a display in its saved size at the rate of the others",
			placements: map[string]Placement{"DP-2": at(3840), "DP-5": at(15360)},
			want:       []string{"--output DP-2 --pos 3840x0", "--output DP-5 --mode 3840x2160 --rate 30.00 --pos 15360x0"},
		},
		{
			name:       "turns on a display that lacks its saved size",
			placements: map[string]Placement{"DP-5": {X: 1, Width: 800, Height: 600}},
			want:       []string{"--output DP-5 --auto --pos 1x0"},
		},
		{
			name:       "restores a size only if the display has it",
			placements: map[string]Placement{"DP-1": {Width: 1920, Height: 1080}, "DP-4": {Width: 1920, Height: 1080}},
			want:       []string{"--output DP-4 --mode 1920x1080 --pos 0x0"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, args := range arrangeCommands(parse(mirrored), tt.placements) {
				got = append(got, strings.Join(args, " "))
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
