package settings

import (
	"strconv"
	"strings"
	"testing"
)

// validInput is a form submission that passes validation.
func validInput() Input {
	return Input{
		Title:            " Harbour ",
		RefreshSeconds:   " 12 ",
		ColourBackground: "#AABBCC",
		ColourLabel:      "#010203",
		ColourClock:      "#000000",
		ColourUTC:        "#ffffff",
		TablePageSize:    " 25 ",
		TablePollSeconds: " 7 ",
		LoginTimeout:     " 15 ",
		BaseCurrency:     " nzd ",
		CurrencyCodes:    " usd, aud, USD ",
		XratesSchedule:   " 13:00, 01:00 ",
		ShipsSchedule:    " 14:00, 02:00 ",
	}
}

func TestParseInputAcceptsAndNormalises(t *testing.T) {
	s, errs := ParseInput(validInput())
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if s.Title != "Harbour" || s.RefreshSeconds != 12 || s.ColourBackground != "#aabbcc" {
		t.Errorf("ParseInput = %+v, want trimmed title, parsed refresh and lowercase colour", s)
	}
	if s.TablePageSize != 25 {
		t.Errorf("TablePageSize = %d, want 25", s.TablePageSize)
	}
	if s.TablePollSeconds != 7 {
		t.Errorf("TablePollSeconds = %d, want 7", s.TablePollSeconds)
	}
	if s.LoginTimeout != 15 {
		t.Errorf("LoginTimeout = %v, want 15", s.LoginTimeout)
	}
	if s.BaseCurrency != "NZD" || s.CurrencyCodes != "USD,AUD" || s.XratesSchedule != "01:00,13:00" {
		t.Errorf("exchange-rate settings = %+v, want normalised values", s)
	}
	if s.ShipsSchedule != "02:00,14:00" {
		t.Errorf("ShipsSchedule = %q, want 02:00,14:00", s.ShipsSchedule)
	}
}

func TestParseInputReportsField(t *testing.T) {
	tests := []struct {
		name      string
		mutate    func(*Input)
		wantField string
	}{
		{name: "refresh empty", mutate: func(in *Input) { in.RefreshSeconds = "" }, wantField: FieldRefreshSeconds},
		{name: "refresh not a number", mutate: func(in *Input) { in.RefreshSeconds = "soon" }, wantField: FieldRefreshSeconds},
		{name: "refresh decimal", mutate: func(in *Input) { in.RefreshSeconds = "5.5" }, wantField: FieldRefreshSeconds},
		{name: "refresh zero", mutate: func(in *Input) { in.RefreshSeconds = "0" }, wantField: FieldRefreshSeconds},
		{name: "refresh too large", mutate: func(in *Input) { in.RefreshSeconds = "61" }, wantField: FieldRefreshSeconds},
		{name: "title too long", mutate: func(in *Input) { in.Title = strings.Repeat("x", MaxTitleLength+1) }, wantField: FieldTitle},
		{name: "background not a colour", mutate: func(in *Input) { in.ColourBackground = "grey" }, wantField: FieldColourBackground},
		{name: "label short form", mutate: func(in *Input) { in.ColourLabel = "#abc" }, wantField: FieldColourLabel},
		{name: "clock missing hash", mutate: func(in *Input) { in.ColourClock = "228b22" }, wantField: FieldColourClock},
		{name: "utc not hex", mutate: func(in *Input) { in.ColourUTC = "#zz0000" }, wantField: FieldColourUTC},
		{name: "page size empty", mutate: func(in *Input) { in.TablePageSize = "" }, wantField: FieldTablePageSize},
		{name: "page size not a number", mutate: func(in *Input) { in.TablePageSize = "many" }, wantField: FieldTablePageSize},
		{name: "page size too small", mutate: func(in *Input) { in.TablePageSize = strconv.Itoa(MinTablePageSize - 1) }, wantField: FieldTablePageSize},
		{name: "page size too large", mutate: func(in *Input) { in.TablePageSize = strconv.Itoa(MaxTablePageSize + 1) }, wantField: FieldTablePageSize},
		{name: "poll interval empty", mutate: func(in *Input) { in.TablePollSeconds = "" }, wantField: FieldTablePollSeconds},
		{name: "poll interval not a number", mutate: func(in *Input) { in.TablePollSeconds = "often" }, wantField: FieldTablePollSeconds},
		{name: "poll interval too small", mutate: func(in *Input) { in.TablePollSeconds = strconv.Itoa(MinTablePoll - 1) }, wantField: FieldTablePollSeconds},
		{name: "poll interval too large", mutate: func(in *Input) { in.TablePollSeconds = strconv.Itoa(MaxTablePoll + 1) }, wantField: FieldTablePollSeconds},
		{name: "login timeout empty", mutate: func(in *Input) { in.LoginTimeout = "" }, wantField: FieldLoginTimeout},
		{name: "login timeout not a number", mutate: func(in *Input) { in.LoginTimeout = "soon" }, wantField: FieldLoginTimeout},
		{name: "login timeout too small", mutate: func(in *Input) { in.LoginTimeout = "0.05" }, wantField: FieldLoginTimeout},
		{name: "login timeout too large", mutate: func(in *Input) { in.LoginTimeout = "1441" }, wantField: FieldLoginTimeout},
		{name: "base currency empty", mutate: func(in *Input) { in.BaseCurrency = "" }, wantField: FieldBaseCurrency},
		{name: "currencies empty", mutate: func(in *Input) { in.CurrencyCodes = "" }, wantField: FieldCurrencyCodes},
		{name: "schedule invalid", mutate: func(in *Input) { in.XratesSchedule = "25:00" }, wantField: FieldXratesSchedule},
		{name: "ships schedule invalid", mutate: func(in *Input) { in.ShipsSchedule = "25:00" }, wantField: FieldShipsSchedule},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := validInput()
			tt.mutate(&in)
			_, errs := ParseInput(in)
			if _, ok := errs[tt.wantField]; !ok {
				t.Errorf("errors = %v, want an error for %s", errs, tt.wantField)
			}
			if len(errs) != 1 {
				t.Errorf("errors = %v, want only %s", errs, tt.wantField)
			}
		})
	}
}

// TestParseInputAcceptsPageSizeBounds checks the ends of the accepted range.
func TestParseInputAcceptsPageSizeBounds(t *testing.T) {
	for _, in := range []string{strconv.Itoa(MinTablePageSize), strconv.Itoa(MaxTablePageSize), " 20 "} {
		form := validInput()
		form.TablePageSize = in
		if _, errs := ParseInput(form); len(errs) != 0 {
			t.Errorf("TablePageSize %q: unexpected errors: %v", in, errs)
		}
	}
}

// TestParseInputAcceptsTablePollBounds checks the ends of the accepted range.
func TestParseInputAcceptsTablePollBounds(t *testing.T) {
	for _, in := range []string{strconv.Itoa(MinTablePoll), strconv.Itoa(MaxTablePoll), " 5 "} {
		form := validInput()
		form.TablePollSeconds = in
		if _, errs := ParseInput(form); len(errs) != 0 {
			t.Errorf("TablePollSeconds %q: unexpected errors: %v", in, errs)
		}
	}
}

// TestParseInputAcceptsFractionalLoginTimeout checks that minutes may have a fraction.
func TestParseInputAcceptsFractionalLoginTimeout(t *testing.T) {
	form := validInput()
	form.LoginTimeout = "1.5"
	s, errs := ParseInput(form)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if s.LoginTimeout != 1.5 {
		t.Errorf("LoginTimeout = %v, want 1.5", s.LoginTimeout)
	}
	if got := s.LoginTimeoutSeconds(); got != 90 {
		t.Errorf("LoginTimeoutSeconds = %d, want 90", got)
	}
}

func TestParseInputAcceptsEmptySchedule(t *testing.T) {
	form := validInput()
	form.XratesSchedule = "  "
	form.ShipsSchedule = "  "
	s, errs := ParseInput(form)
	if len(errs) != 0 {
		t.Fatalf("unexpected errors: %v", errs)
	}
	if s.XratesSchedule != "" || s.ShipsSchedule != "" {
		t.Errorf("schedules = %q, %q; want empty", s.XratesSchedule, s.ShipsSchedule)
	}
}

func TestParseInputRefreshMessageIsSingle(t *testing.T) {
	in := validInput()
	in.RefreshSeconds = "soon"
	_, errs := ParseInput(in)
	if got := errs[FieldRefreshSeconds]; got != refreshMessage() {
		t.Errorf("message = %q, want %q", got, refreshMessage())
	}
}
