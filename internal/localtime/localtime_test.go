package localtime

import (
	"testing"
	"time"
)

func TestParseInputAt(t *testing.T) {
	now := time.Date(2026, time.December, 9, 15, 42, 0, 0, time.Local)
	at := func(year int, month time.Month, day, hour, minute int) time.Time {
		return time.Date(year, month, day, hour, minute, 0, 0, time.Local)
	}

	tests := []struct {
		name string
		in   string
		want time.Time
	}{
		{name: "dash with year", in: "2026-12-09 01:05", want: at(2026, 12, 9, 1, 5)},
		{name: "dash with two-digit year", in: "26-12-09 01:05", want: at(2026, 12, 9, 1, 5)},
		{name: "dash without year", in: "12-9 1:5", want: at(2026, 12, 9, 1, 5)},
		{name: "dash date only", in: "12-9", want: at(2026, 12, 9, 0, 0)},
		{name: "time only", in: "1:5", want: at(2026, 12, 9, 1, 5)},
		{name: "slash with year", in: "09/12/2026 01:05", want: at(2026, 12, 9, 1, 5)},
		{name: "slash with two-digit year", in: "09/12/26 01:05", want: at(2026, 12, 9, 1, 5)},
		{name: "slash without year", in: "9/12 1:5", want: at(2026, 12, 9, 1, 5)},
		{name: "slash date only", in: "9/12", want: at(2026, 12, 9, 0, 0)},
		{name: "now", in: "now", want: now},
		{name: "now in another case with spaces", in: "  NOW  ", want: now},
		{name: "stored form with zero minutes", in: "2026-12-09 00:00", want: at(2026, 12, 9, 0, 0)},
		{name: "leap day in a leap year", in: "2024-2-29 1:5", want: at(2024, 2, 29, 1, 5)},
		{name: "two-digit year in this century", in: "99-1-1", want: at(2099, 1, 1, 0, 0)},
		{name: "two-digit year 00", in: "00-1-1", want: at(2000, 1, 1, 0, 0)},
		{name: "extra spaces", in: "2026-12-09   1:5", want: at(2026, 12, 9, 1, 5)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseInputAt(tt.in, now)
			if err != nil {
				t.Fatalf("ParseInputAt(%q): %v", tt.in, err)
			}
			if !got.Equal(tt.want) {
				t.Errorf("ParseInputAt(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestParseInputAtRejects(t *testing.T) {
	now := time.Date(2026, time.December, 9, 15, 42, 0, 0, time.Local)
	for _, in := range []string{
		"", "   ", "tomorrow", "nowhere",
		"2026-13-01", "2026-02-30", "2026-12-09 24:00", "2026-12-09 12:60",
		"2026-12-09 1:2:3", "2026-12-9 1", "2026/12/09",
		"126-1-1", "1-1-1", "12/13", "32/12", "12-9 1:5 2:3",
	} {
		if got, err := ParseInputAt(in, now); err == nil {
			t.Errorf("ParseInputAt(%q) = %v, want an error", in, got)
		}
	}
}
