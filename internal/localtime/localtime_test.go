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

func TestParseInputSecondsIn(t *testing.T) {
	now := time.Date(2026, time.December, 9, 15, 42, 17, 0, time.Local)
	at := func(year int, month time.Month, day, hour, minute, second int) time.Time {
		return time.Date(year, month, day, hour, minute, second, 0, time.Local)
	}

	tests := []struct {
		name string
		in   string
		want time.Time
	}{
		{name: "with seconds", in: "2026-12-09 01:05:30", want: at(2026, 12, 9, 1, 5, 30)},
		{name: "without seconds", in: "2026-12-09 01:05", want: at(2026, 12, 9, 1, 5, 0)},
		{name: "time only with seconds", in: "1:5:9", want: at(2026, 12, 9, 1, 5, 9)},
		{name: "now keeps seconds", in: "now", want: now},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseInputSecondsIn(tt.in, now, time.Local)
			if err != nil {
				t.Fatalf("ParseInputSecondsIn(%q): %v", tt.in, err)
			}
			if !got.Equal(tt.want) {
				t.Errorf("ParseInputSecondsIn(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
	for _, in := range []string{"2026-12-09 1:2:60", "2026-12-09 1:2:3:4"} {
		if got, err := ParseInputSecondsIn(in, now, time.Local); err == nil {
			t.Errorf("ParseInputSecondsIn(%q) = %v, want an error", in, got)
		}
	}
}

func TestFormatSeconds(t *testing.T) {
	tm := time.Date(2026, time.December, 9, 1, 5, 30, 0, time.UTC)
	if got, want := FormatSecondsIn(tm, time.UTC), "2026-12-09 01:05:30"; got != want {
		t.Errorf("FormatSecondsIn = %q, want %q", got, want)
	}
	got, err := ParseSecondsIn("2026-12-09 01:05:30", time.UTC)
	if err != nil || !got.Equal(tm) {
		t.Errorf("ParseSecondsIn = %v, %v; want %v", got, err, tm)
	}
}

func TestLocation(t *testing.T) {
	loc, err := Location("")
	if err != nil || loc != time.Local {
		t.Fatalf("Location(\"\") = %v, %v; want time.Local", loc, err)
	}
	loc, err = Location(" Australia/Sydney ")
	if err != nil || loc.String() != "Australia/Sydney" {
		t.Errorf("Location(Australia/Sydney) = %v, %v", loc, err)
	}
	for _, bad := range []string{"Local", "Bad/Zone"} {
		if _, err := Location(bad); err == nil {
			t.Errorf("Location(%q) was accepted", bad)
		}
	}
}

func TestParseInputInUsesZone(t *testing.T) {
	loc := time.FixedZone("UTC-4", -4*3600)
	// 02:30 UTC is the previous day in UTC-4.
	now := time.Date(2026, time.December, 9, 2, 30, 0, 0, time.UTC)

	got, err := ParseInputIn("1:5", now, loc)
	if err != nil {
		t.Fatalf("ParseInputIn time only: %v", err)
	}
	if want := time.Date(2026, time.December, 8, 1, 5, 0, 0, loc); !got.Equal(want) {
		t.Errorf("time-only parse = %v, want %v", got, want)
	}

	got, err = ParseInputIn("now", now, loc)
	if err != nil {
		t.Fatalf("ParseInputIn now: %v", err)
	}
	if want := now.In(loc); !got.Equal(want) {
		t.Errorf("now parse = %v, want %v", got, want)
	}
}
