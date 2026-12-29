package scheduler

import (
	"testing"
	"time"
)

func TestIsWithinHours(t *testing.T) {
	ws := WeekSchedule{
		"monday":  {Enabled: true, Start: "09:00", End: "17:30"},
		"tuesday": {Enabled: false, Start: "00:00", End: "23:59"},
		"friday":  {Enabled: true, Start: "junk", End: "23:59"},
	}
	tests := []struct {
		now  string
		want bool
	}{
		{"2026-01-05 08:59:59", false}, // Monday
		{"2026-01-05 09:00:00", true},
		{"2026-01-05 17:30:59", true},
		{"2026-01-05 17:31:00", false},
		{"2026-01-06 12:00:00", false}, // Tuesday
		{"2026-01-07 12:00:00", false}, // Wednesday, not in the schedule
		{"2026-01-09 12:00:00", false}, // Friday
	}
	for _, tt := range tests {
		now, err := time.ParseInLocation(time.DateTime, tt.now, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		if got := IsWithinHours(ws, now); got != tt.want {
			t.Errorf("%s: got %t", tt.now, got)
		}
	}
}

func TestAllDayScheduleHasNoGap(t *testing.T) {
	now := time.Date(2026, 1, 5, 23, 59, 59, 500_000_000, time.Local)
	if !IsWithinHours(DefaultWeekSchedule(), now) {
		t.Errorf("closed at %v", now)
	}
}
