package display

import (
	"image"
	"slices"
	"testing"
)

func TestPositionArgs(t *testing.T) {
	// All four displays mirrored at the origin, as X may leave them at startup.
	const mirrored = `Screen 0: minimum 320 x 200, current 3840 x 2160, maximum 16384 x 16384
DP-1 connected primary 3840x2160+0+0 (normal left inverted right x axis y axis) 708mm x 398mm
   3840x2160     30.00*+  25.00
DP-2 connected 3840x2160+0+0 (normal left inverted right x axis y axis) 708mm x 398mm
   3840x2160     30.00*+  25.00
DP-3 disconnected (normal left inverted right x axis y axis)
DP-4 connected 3840x2160+0+0 (normal left inverted right x axis y axis) 1210mm x 680mm
   3840x2160     59.97    30.00*
`
	tests := []struct {
		name      string
		positions map[string]image.Point
		want      []string
	}{
		{
			name: "moves misplaced displays and skips disconnected ones",
			positions: map[string]image.Point{
				"DP-1": {X: 0}, "DP-2": {X: 3840}, "DP-3": {X: 7680}, "DP-4": {X: 11520},
			},
			want: []string{"--output", "DP-2", "--pos", "3840x0", "--output", "DP-4", "--pos", "11520x0"},
		},
		{
			name:      "leaves correct and unsaved displays alone",
			positions: map[string]image.Point{"DP-1": {X: 0}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := positionArgs(parse(mirrored), tt.positions); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
