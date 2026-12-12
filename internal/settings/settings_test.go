package settings

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"noticeboard/internal/db"
)

func validSettings() Settings {
	return Settings{
		Title:            "World Clocks",
		RefreshSeconds:   5,
		ColourBackground: "#d9d9d9",
		ColourLabel:      "#4169e1",
		ColourClock:      "#228b22",
		ColourUTC:        "#b22222",
		TablePageSize:    20,
		TablePollSeconds: 5,
		LoginTimeout:     15,
		BaseCurrency:     "NZD",
		CurrencyCodes:    "USD,AUD,CNY,EUR,JPY",
		XratesSchedule:   "01:00",
		ShipsSchedule:    "01:00",
	}
}

func TestValidateTitle(t *testing.T) {
	tests := []struct {
		name    string
		title   string
		want    string
		wantErr bool
	}{
		{name: "trimmed", title: "  Harbour  ", want: "Harbour"},
		{name: "blank is allowed and hides the header", title: "", want: ""},
		{name: "spaces only become blank", title: "   ", want: ""},
		{name: "the maximum length", title: strings.Repeat("a", MaxTitleLength), want: strings.Repeat("a", MaxTitleLength)},
		{name: "the maximum length in multibyte characters", title: strings.Repeat("é", MaxTitleLength), want: strings.Repeat("é", MaxTitleLength)},
		{name: "one character too many", title: strings.Repeat("a", MaxTitleLength+1), wantErr: true},
		{name: "one character too many after trimming", title: "  " + strings.Repeat("a", MaxTitleLength+1) + "  ", wantErr: true},
		{name: "spaces do not count towards the limit", title: strings.Repeat("a", MaxTitleLength) + "   ", want: strings.Repeat("a", MaxTitleLength)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := validSettings()
			in.Title = tt.title
			got, errs := Validate(in)
			if tt.wantErr {
				if _, ok := errs["title"]; !ok {
					t.Fatalf("Validate(title %q): want title error, got %v", tt.title, errs)
				}
				return
			}
			if len(errs) != 0 {
				t.Fatalf("Validate(title %q): unexpected errors %v", tt.title, errs)
			}
			if got.Title != tt.want {
				t.Errorf("Title = %q, want %q", got.Title, tt.want)
			}
		})
	}
}

func TestValidateRefresh(t *testing.T) {
	tests := []struct {
		seconds int
		wantErr bool
	}{
		{seconds: -1, wantErr: true},
		{seconds: 0, wantErr: true},
		{seconds: 1},
		{seconds: 5},
		{seconds: 60},
		{seconds: 61, wantErr: true},
	}
	for _, tt := range tests {
		in := validSettings()
		in.RefreshSeconds = tt.seconds
		_, errs := Validate(in)
		_, hasErr := errs["refresh_seconds"]
		if hasErr != tt.wantErr {
			t.Errorf("refresh %d: error = %v, want error %v (errors: %v)", tt.seconds, hasErr, tt.wantErr, errs)
		}
	}
}

func TestValidateTablePageSize(t *testing.T) {
	tests := []struct {
		size    int
		wantErr bool
	}{
		{size: -1, wantErr: true},
		{size: 0, wantErr: true},
		{size: MinTablePageSize - 1, wantErr: true},
		{size: MinTablePageSize},
		{size: 20},
		{size: MaxTablePageSize},
		{size: MaxTablePageSize + 1, wantErr: true},
	}
	for _, tt := range tests {
		in := validSettings()
		in.TablePageSize = tt.size
		_, errs := Validate(in)
		_, hasErr := errs["table_page_size"]
		if hasErr != tt.wantErr {
			t.Errorf("page size %d: error = %v, want error %v (errors: %v)", tt.size, hasErr, tt.wantErr, errs)
		}
	}
}

func TestValidateColours(t *testing.T) {
	tests := []struct {
		name    string
		colour  string
		want    string
		wantErr bool
	}{
		{name: "lowercase", colour: "#aabbcc", want: "#aabbcc"},
		{name: "uppercase is stored lowercase", colour: "#AABBCC", want: "#aabbcc"},
		{name: "mixed case", colour: "#AaBb0C", want: "#aabb0c"},
		{name: "surrounding spaces are trimmed", colour: "  #AABBCC ", want: "#aabbcc"},
		{name: "missing hash", colour: "aabbcc", wantErr: true},
		{name: "short form", colour: "#abc", wantErr: true},
		{name: "too long", colour: "#aabbccd", wantErr: true},
		{name: "not hex", colour: "#gghhii", wantErr: true},
		{name: "empty", colour: "", wantErr: true},
		{name: "named colour", colour: "red", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := validSettings()
			in.ColourClock = tt.colour
			got, errs := Validate(in)
			_, hasErr := errs["colour_clock"]
			if hasErr != tt.wantErr {
				t.Fatalf("colour %q: error = %v, want error %v (errors: %v)", tt.colour, hasErr, tt.wantErr, errs)
			}
			if !tt.wantErr && got.ColourClock != tt.want {
				t.Errorf("ColourClock = %q, want %q", got.ColourClock, tt.want)
			}
		})
	}
}

func TestValidateLocalTimeZone(t *testing.T) {
	in := validSettings()
	in.LocalTimeZone = " Australia/Sydney "
	clean, errs := Validate(in)
	if len(errs) != 0 {
		t.Fatalf("valid zone rejected: %v", errs)
	}
	if clean.LocalTimeZone != "Australia/Sydney" {
		t.Errorf("LocalTimeZone = %q, want the trimmed name", clean.LocalTimeZone)
	}
	for _, bad := range []string{"Local", "Bad/Zone"} {
		in.LocalTimeZone = bad
		if _, errs := Validate(in); errs[FieldLocalTimeZone] == "" {
			t.Errorf("LocalTimeZone %q was accepted, want an error", bad)
		}
	}
}

func TestValidateReportsEachField(t *testing.T) {
	in := Settings{
		Title:            strings.Repeat("x", MaxTitleLength+1),
		RefreshSeconds:   0,
		ColourBackground: "nope",
		ColourLabel:      "#zzzzzz",
		ColourClock:      "#123",
		ColourUTC:        "",
		TablePageSize:    0,
		TablePollSeconds: 0,
		LoginTimeout:     0,
		BaseCurrency:     "",
		CurrencyCodes:    "",
		XratesSchedule:   "25:00",
		ShipsSchedule:    "25:00",
		LocalTimeZone:    "Bad/Zone",
	}
	_, errs := Validate(in)
	for _, field := range []string{
		"title", "refresh_seconds", "colour_background", "colour_label", "colour_clock", "colour_utc",
		"table_page_size", "table_poll_seconds", "login_timeout", "base_currency", "currency_codes", "xrates_schedule",
		"ships_schedule", "local_timezone",
	} {
		if _, ok := errs[field]; !ok {
			t.Errorf("missing error for %s: %v", field, errs)
		}
	}
}

func TestParseCurrencyCodes(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    []string
		wantErr bool
	}{
		{name: "trims, uppercases and keeps order", in: " usd, aud ,USD, eur ", want: []string{"USD", "AUD", "EUR"}},
		{name: "drops empty entries", in: "USD,,AUD,", want: []string{"USD", "AUD"}},
		{name: "empty", in: "", wantErr: true},
		{name: "only separators", in: " , , ", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseCurrencyCodes(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ParseCurrencyCodes(%q) = %v, want an error", tt.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseCurrencyCodes(%q): %v", tt.in, err)
			}
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Errorf("ParseCurrencyCodes(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestParseSchedule(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		want    []string
		wantErr bool
	}{
		{name: "normalises, dedupes and sorts", in: " 13:00, 01:00, 13:00 ", want: []string{"01:00", "13:00"}},
		{name: "bounds", in: "23:59,00:00", want: []string{"00:00", "23:59"}},
		{name: "empty is allowed", in: "", want: nil},
		{name: "separators only is allowed", in: " , ", want: nil},
		{name: "hour out of range", in: "24:00", wantErr: true},
		{name: "minute out of range", in: "13:60", wantErr: true},
		{name: "not a time", in: "soon", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseSchedule(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ParseSchedule(%q) = %v, want an error", tt.in, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseSchedule(%q): %v", tt.in, err)
			}
			if strings.Join(got, ",") != strings.Join(tt.want, ",") {
				t.Errorf("ParseSchedule(%q) = %v, want %v", tt.in, got, tt.want)
			}
		})
	}
}

func TestSetRatesKey(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	if err := SetRatesKey(ctx, database, "app-id"); err != nil {
		t.Fatalf("SetRatesKey: %v", err)
	}
	got, err := Get(ctx, database)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.RatesKey != "app-id" {
		t.Errorf("RatesKey = %q, want app-id", got.RatesKey)
	}

	if err := SetRatesKey(ctx, database, ""); err != nil {
		t.Fatalf("clear SetRatesKey: %v", err)
	}
	got, err = Get(ctx, database)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.RatesKey != "" {
		t.Errorf("RatesKey = %q after clear, want empty", got.RatesKey)
	}
}

func TestUpdateStoresLocalTimeZone(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	in := validSettings()
	in.LocalTimeZone = "Australia/Sydney"
	if _, err := Update(ctx, database, in); err != nil {
		t.Fatalf("Update: %v", err)
	}
	got, err := Get(ctx, database)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.LocalTimeZone != "Australia/Sydney" {
		t.Errorf("LocalTimeZone = %q, want Australia/Sydney", got.LocalTimeZone)
	}
}

func TestValidateAcceptsDefaults(t *testing.T) {
	if _, errs := Validate(validSettings()); len(errs) != 0 {
		t.Errorf("defaults rejected: %v", errs)
	}
}

// openTestDB returns a fresh database with the real migrations applied.
func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	sqlDB, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	return sqlDB
}

func TestGetReturnsSeedDefaults(t *testing.T) {
	database := openTestDB(t)
	got, err := Get(context.Background(), database)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != validSettings() {
		t.Errorf("Get = %+v, want seed defaults %+v", got, validSettings())
	}
}

func TestUpdateStoresNormalisedValues(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	in := validSettings()
	in.Title = "  Ports  "
	in.RefreshSeconds = 10
	in.ColourBackground = "#FFFFFF"
	in.BaseCurrency = " usd "
	in.CurrencyCodes = " usd, aud, usd "
	in.XratesSchedule = " 13:00, 01:00 "
	in.ShipsSchedule = " 14:00, 02:00 "
	stored, err := Update(ctx, database, in)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if stored.Title != "Ports" || stored.ColourBackground != "#ffffff" {
		t.Errorf("Update returned %+v, want trimmed title and lowercase colour", stored)
	}
	if stored.BaseCurrency != "USD" || stored.CurrencyCodes != "USD,AUD" || stored.XratesSchedule != "01:00,13:00" {
		t.Errorf("Update returned %+v, want normalised exchange-rate settings", stored)
	}
	if stored.ShipsSchedule != "02:00,14:00" {
		t.Errorf("ShipsSchedule = %q, want 02:00,14:00", stored.ShipsSchedule)
	}

	got, err := Get(ctx, database)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != stored {
		t.Errorf("Get = %+v, want %+v", got, stored)
	}
}

func TestUpdateRejectsInvalidAndLeavesRowUnchanged(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()

	in := validSettings()
	in.RefreshSeconds = 99
	_, err := Update(ctx, database, in)

	var errs Errors
	if !errors.As(err, &errs) {
		t.Fatalf("Update error = %v, want Errors", err)
	}
	if _, ok := errs["refresh_seconds"]; !ok {
		t.Errorf("Errors = %v, want refresh_seconds", errs)
	}

	got, err := Get(ctx, database)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != validSettings() {
		t.Errorf("row changed after rejected update: %+v", got)
	}
}
