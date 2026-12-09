package ships

import (
	"strings"
	"testing"
	"time"

	"noticeboard/internal/localtime"
)

// feedFixture is a short copy of the shipping CSV feed, including its section
// titles, repeated header rows, blank lines, trailing commas and ports that
// contain unquoted commas.
const feedFixture = `In Port
Date,Vessel Name,IMO,Arrives,Departs,Berth,Agent,Cargo,Last Port,Next Port,
05/12/2026 17:56,KORIMAKO,9557161,07/10/2026 13:55,31/01/2027 23:59,05,Port of Tauranga Limited,-,TAURANGA,TAURANGA,
05/12/2026 17:56,TAIHUA STAR,9384851,08/12/2026 14:05,13/12/2026 17:00,08,Wilhelmsen Port Services,General Cargo,BINTULU, SARAWAK,NAPIER,
05/12/2026 17:56,MSC NIMISHA III,9315886,10/12/2026 10:30,10/12/2026 19:00,25,MSC,Containers,WELLINGTON,PANAMA, CIUDAD DE,
05/12/2026 17:56,WHERO,9890745,23/11/2026 04:49,23/11/2026 15:46,03,Thompson Port Agency,Containers,DAVAO, MINDANAO,AUCKLAND,

Expected Arrivals
Date,Vessel Name,IMO,Arrives,Departs,Berth,Agent,Cargo,Last Port,Next Port,
05/07/2026 17:56,WINTER,1234567,05/07/2026 17:56,,01,Agent,Cargo,SEA,
05/12/2026 17:56,BAD TIME,7654321,not a date,05/12/2026 10:00,01,Agent,Cargo,SEA,SEA,
05/12/2026 17:56,SHORT ROW,1111111,05/12/2026 10:00
`

func TestParse(t *testing.T) {
	ships, skipped, err := Parse(strings.NewReader(feedFixture), time.Local)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if skipped != 2 {
		t.Errorf("skipped = %d, want 2", skipped)
	}
	if len(ships) != 5 {
		t.Fatalf("ships = %d, want 5", len(ships))
	}

	first := ships[0]
	want := Ship{
		UpdatedAt: localStamp("2026-12-05T04:56:00Z"), // 17:56 NZDT
		ShipName:  "KORIMAKO",
		IMO:       "9557161",
		ArrivesAt: localStamp("2026-10-07T00:55:00Z"),
		DepartsAt: localStamp("2027-01-31T10:59:00Z"),
		Berth:     "05",
		Agent:     "Port of Tauranga Limited",
		Cargo:     "-",
		LastPort:  "TAURANGA",
		NextPort:  "TAURANGA",
	}
	if first != want {
		t.Errorf("first ship = %+v, want %+v", first, want)
	}

	// The feed does not quote ports that contain commas, so these come from
	// the split-at-the-first-comma-followed-by-a-non-space rule.
	ports := []struct{ last, next string }{
		{"BINTULU, SARAWAK", "NAPIER"},
		{"WELLINGTON", "PANAMA, CIUDAD DE"},
		{"DAVAO, MINDANAO", "AUCKLAND"},
	}
	for i, want := range ports {
		got := ships[i+1]
		if got.LastPort != want.last || got.NextPort != want.next {
			t.Errorf("ship %q ports = %q, %q; want %q, %q",
				got.ShipName, got.LastPort, got.NextPort, want.last, want.next)
		}
	}

	// July is NZST (UTC+12), so a different offset from December's NZDT.
	winter := ships[4]
	if winter.ShipName != "WINTER" {
		t.Fatalf("last ship = %q, want WINTER", winter.ShipName)
	}
	wantWinter := localStamp("2026-07-05T05:56:00Z")
	if winter.UpdatedAt != wantWinter {
		t.Errorf("winter updated_at = %q, want %q", winter.UpdatedAt, wantWinter)
	}
	if winter.ArrivesAt != wantWinter || winter.DepartsAt != "" {
		t.Errorf("winter times = %q, %q; want the arrival and a blank departure", winter.ArrivesAt, winter.DepartsAt)
	}
	if winter.LastPort != "SEA" || winter.NextPort != "" {
		t.Errorf("winter ports = %q, %q; want SEA and blank", winter.LastPort, winter.NextPort)
	}
}

func TestParseEmptyInput(t *testing.T) {
	ships, skipped, err := Parse(strings.NewReader(""), time.Local)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(ships) != 0 || skipped != 0 {
		t.Errorf("ships, skipped = %d, %d; want 0, 0", len(ships), skipped)
	}
}

func TestSplitPorts(t *testing.T) {
	tests := []struct {
		name     string
		in       string
		wantLast string
		wantNext string
	}{
		{name: "comma in last port", in: "BINTULU, SARAWAK,NAPIER,", wantLast: "BINTULU, SARAWAK", wantNext: "NAPIER"},
		{name: "comma in next port", in: "WELLINGTON,PANAMA, CIUDAD DE,", wantLast: "WELLINGTON", wantNext: "PANAMA, CIUDAD DE"},
		{name: "comma in both ports", in: "DAVAO, MINDANAO,AUCKLAND,", wantLast: "DAVAO, MINDANAO", wantNext: "AUCKLAND"},
		{name: "plain ports", in: "TAURANGA,AUCKLAND,", wantLast: "TAURANGA", wantNext: "AUCKLAND"},
		{name: "no next port", in: "TAURANGA,", wantLast: "TAURANGA", wantNext: ""},
		{name: "surrounding spaces", in: "  TAURANGA ,AUCKLAND  ", wantLast: "TAURANGA", wantNext: "AUCKLAND"},
		{name: "one port only", in: "TAURANGA", wantLast: "TAURANGA", wantNext: ""},
		{name: "empty", in: "", wantLast: "", wantNext: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			last, next := splitPorts(tt.in)
			if last != tt.wantLast || next != tt.wantNext {
				t.Errorf("splitPorts(%q) = %q, %q; want %q, %q", tt.in, last, next, tt.wantLast, tt.wantNext)
			}
		})
	}
}

func TestParseUsesStoredZone(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	ships, _, err := Parse(strings.NewReader(feedFixture), loc)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	// 05/12/2026 17:56 NZDT is 2026-12-05 04:56 UTC, which is 2026-12-04 23:56
	// in New York.
	want := localtime.FormatIn(time.Date(2026, time.December, 5, 4, 56, 0, 0, time.UTC), loc)
	if ships[0].UpdatedAt != want {
		t.Errorf("updated_at = %q, want %q", ships[0].UpdatedAt, want)
	}
}
