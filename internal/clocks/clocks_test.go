package clocks

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"noticeboard/internal/db"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	sqlDB, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	return sqlDB
}

// idOf returns the ID of the seeded clock with the given time zone.
func idOf(t *testing.T, sqlDB *sql.DB, timezone string) int64 {
	t.Helper()
	var id int64
	if err := sqlDB.QueryRow(`SELECT id FROM clocks WHERE timezone = ?`, timezone).Scan(&id); err != nil {
		t.Fatalf("id of %s: %v", timezone, err)
	}
	return id
}

// labelsOf returns the labels of cs in order.
func labelsOf(cs []Clock) []string {
	out := make([]string, len(cs))
	for i, c := range cs {
		out[i] = c.Label
	}
	return out
}

// errorFields reports the field names in err, which must be an Errors value.
func errorFields(t *testing.T, err error) []string {
	t.Helper()
	var errs Errors
	if !errors.As(err, &errs) {
		t.Fatalf("error = %v, want Errors", err)
	}
	var fields []string
	for f := range errs {
		fields = append(fields, f)
	}
	return fields
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name            string
		label, timezone string
		wantLabel       string
		wantTimezone    string
		wantFields      []string
	}{
		{name: "trims label and timezone", label: "  Harbour  ", timezone: "  Australia/Sydney ", wantLabel: "Harbour", wantTimezone: "Australia/Sydney"},
		{name: "UTC is allowed", label: "UTC", timezone: "UTC", wantLabel: "UTC", wantTimezone: "UTC"},
		{name: "Etc/UTC is allowed", label: "Etc", timezone: "Etc/UTC", wantLabel: "Etc", wantTimezone: "Etc/UTC"},
		{name: "blank label", label: "   ", timezone: "UTC", wantFields: []string{FieldLabel}},
		{name: "60 characters", label: strings.Repeat("a", 60), timezone: "UTC", wantLabel: strings.Repeat("a", 60), wantTimezone: "UTC"},
		{name: "61 characters", label: strings.Repeat("a", 61), timezone: "UTC", wantFields: []string{FieldLabel}},
		{name: "60 multibyte characters", label: strings.Repeat("é", 60), timezone: "UTC", wantLabel: strings.Repeat("é", 60), wantTimezone: "UTC"},
		{name: "empty timezone", label: "x", timezone: "", wantFields: []string{FieldTimezone}},
		{name: "blank timezone", label: "x", timezone: "   ", wantFields: []string{FieldTimezone}},
		{name: "Local is rejected", label: "x", timezone: "Local", wantFields: []string{FieldTimezone}},
		{name: "unknown timezone", label: "x", timezone: "Not/AZone", wantFields: []string{FieldTimezone}},
		{name: "blank label and bad timezone", label: "", timezone: "Not/AZone", wantFields: []string{FieldLabel, FieldTimezone}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotLabel, gotTimezone, errs := validate(tt.label, tt.timezone)
			if len(tt.wantFields) > 0 {
				if len(errs) != len(tt.wantFields) {
					t.Fatalf("errors = %v, want fields %v", errs, tt.wantFields)
				}
				for _, f := range tt.wantFields {
					if _, ok := errs[f]; !ok {
						t.Errorf("missing error for %s: %v", f, errs)
					}
				}
				return
			}
			if len(errs) != 0 {
				t.Fatalf("unexpected errors: %v", errs)
			}
			if gotLabel != tt.wantLabel || gotTimezone != tt.wantTimezone {
				t.Errorf("validate = (%q, %q), want (%q, %q)", gotLabel, gotTimezone, tt.wantLabel, tt.wantTimezone)
			}
		})
	}
}

func TestListEnabledReturnsTheSeedClocksInOrder(t *testing.T) {
	ctx := context.Background()
	sqlDB := openTestDB(t)

	enabled, err := ListEnabled(ctx, sqlDB)
	if err != nil {
		t.Fatalf("ListEnabled: %v", err)
	}
	var labels []string
	for _, c := range enabled {
		labels = append(labels, c.Label)
	}
	want := "UTC|New Zealand|India|Melbourne/Sydney|China|Canada|Philippines|Russia|Ukraine"
	if got := strings.Join(labels, "|"); got != want {
		t.Errorf("ListEnabled labels = %v, want %v", got, want)
	}
}

func TestCreateWithRejectsDuplicates(t *testing.T) {
	ctx := context.Background()
	sqlDB := openTestDB(t)

	_, err := CreateWith(ctx, sqlDB, Values{Label: "UTC", Timezone: "Asia/Tokyo", Enabled: false, Sort: 42})
	if fields := errorFields(t, err); len(fields) != 1 || fields[0] != FieldLabel {
		t.Errorf("duplicate label: fields = %v, want [label]", fields)
	}

	_, err = CreateWith(ctx, sqlDB, Values{Label: "Tokyo", Timezone: "Asia/Kolkata", Enabled: false, Sort: 42})
	if fields := errorFields(t, err); len(fields) != 1 || fields[0] != FieldTimezone {
		t.Errorf("duplicate timezone: fields = %v, want [timezone]", fields)
	}
}

func TestUpdateWithRejectsDuplicates(t *testing.T) {
	ctx := context.Background()
	sqlDB := openTestDB(t)
	id := idOf(t, sqlDB, "Asia/Kolkata")

	_, err := UpdateWith(ctx, sqlDB, id, Values{Label: "UTC", Timezone: "Asia/Kolkata", Enabled: true, Sort: 30})
	if fields := errorFields(t, err); len(fields) != 1 || fields[0] != FieldLabel {
		t.Errorf("fields = %v, want [label]", fields)
	}
	_, err = UpdateWith(ctx, sqlDB, id, Values{Label: "India", Timezone: "UTC", Enabled: true, Sort: 30})
	if fields := errorFields(t, err); len(fields) != 1 || fields[0] != FieldTimezone {
		t.Errorf("fields = %v, want [timezone]", fields)
	}
}

func TestUpdateWithUnknownClock(t *testing.T) {
	_, err := UpdateWith(context.Background(), openTestDB(t), 999, Values{Label: "x", Timezone: "UTC", Enabled: true, Sort: 1})
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("error = %v, want ErrNotFound", err)
	}
}

func TestDelete(t *testing.T) {
	ctx := context.Background()
	sqlDB := openTestDB(t)
	id := idOf(t, sqlDB, "Asia/Kolkata")

	if err := Delete(ctx, sqlDB, id); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if enabled, _ := ListEnabled(ctx, sqlDB); len(enabled) != 8 {
		t.Errorf("enabled clocks after delete = %d, want 8", len(enabled))
	}
	if err := Delete(ctx, sqlDB, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("second Delete: error = %v, want ErrNotFound", err)
	}
}

func TestNextSort(t *testing.T) {
	ctx := context.Background()
	sqlDB := openTestDB(t)
	next, err := NextSort(ctx, sqlDB)
	if err != nil {
		t.Fatalf("NextSort: %v", err)
	}
	if next != 91 {
		t.Errorf("NextSort = %d, want 91", next)
	}
}

func TestCreateWithExplicitValues(t *testing.T) {
	ctx := context.Background()
	sqlDB := openTestDB(t)

	c, err := CreateWith(ctx, sqlDB, Values{Label: "Honolulu", Timezone: "Pacific/Honolulu", Enabled: false, Sort: 42})
	if err != nil {
		t.Fatalf("CreateWith: %v", err)
	}
	if c.Enabled || c.Sort != 42 {
		t.Errorf("created = %+v, want disabled with sort 42", c)
	}

	// A sort value in use by another clock is refused.
	_, err = CreateWith(ctx, sqlDB, Values{Label: "Suva", Timezone: "Pacific/Fiji", Enabled: false, Sort: 10})
	if fields := errorFields(t, err); len(fields) != 1 || fields[0] != FieldSort {
		t.Errorf("clashing sort fields = %v, want [sort]", fields)
	}

	// An enabled clock is refused when nine are already enabled.
	_, err = CreateWith(ctx, sqlDB, Values{Label: "Suva", Timezone: "Pacific/Fiji", Enabled: true, Sort: 43})
	if !errors.Is(err, ErrTooManyClocks) {
		t.Errorf("tenth enabled clock = %v, want ErrTooManyClocks", err)
	}

	// A disabled clock may be added even when the clock limit is reached.
	if _, err := CreateWith(ctx, sqlDB, Values{Label: "Suva", Timezone: "Pacific/Fiji", Enabled: false, Sort: 43}); err != nil {
		t.Errorf("disabled clock with the clock limit reached: %v", err)
	}
}

func TestUpdateWithExplicitValues(t *testing.T) {
	ctx := context.Background()
	sqlDB := openTestDB(t)
	id := idOf(t, sqlDB, "Asia/Kolkata")

	// Free a place, then change every value.
	moscow := idOf(t, sqlDB, "Europe/Moscow")
	if _, err := UpdateWith(ctx, sqlDB, moscow, Values{Label: "Russia", Timezone: "Europe/Moscow", Enabled: false, Sort: 80}); err != nil {
		t.Fatalf("disable Moscow: %v", err)
	}
	c, err := UpdateWith(ctx, sqlDB, id, Values{Label: "Delhi", Timezone: "Asia/Kolkata", Enabled: true, Sort: 77})
	if err != nil {
		t.Fatalf("UpdateWith: %v", err)
	}
	if c.Label != "Delhi" || c.Sort != 77 || !c.Enabled {
		t.Errorf("updated = %+v, want Delhi, sort 77, enabled", c)
	}

	// A sort value in use is refused.
	_, err = UpdateWith(ctx, sqlDB, id, Values{Label: "Delhi", Timezone: "Asia/Kolkata", Enabled: true, Sort: 20})
	if fields := errorFields(t, err); len(fields) != 1 || fields[0] != FieldSort {
		t.Errorf("clashing sort fields = %v, want [sort]", fields)
	}

	// Enabling a tenth clock is refused. Disable UTC and add an enabled clock,
	// then try to enable UTC.
	utc := idOf(t, sqlDB, "UTC")
	if _, err := UpdateWith(ctx, sqlDB, utc, Values{Label: "UTC", Timezone: "UTC", Enabled: false, Sort: 1}); err != nil {
		t.Fatalf("disable UTC: %v", err)
	}
	for _, v := range []Values{
		{Label: "Honolulu", Timezone: "Pacific/Honolulu", Enabled: true, Sort: 42},
		{Label: "Suva", Timezone: "Pacific/Fiji", Enabled: true, Sort: 43},
	} {
		if _, err := CreateWith(ctx, sqlDB, v); err != nil {
			t.Fatalf("create enabled clock %s: %v", v.Label, err)
		}
	}
	_, err = UpdateWith(ctx, sqlDB, utc, Values{Label: "UTC", Timezone: "UTC", Enabled: true, Sort: 1})
	if !errors.Is(err, ErrTooManyClocks) {
		t.Errorf("enabling a tenth clock = %v, want ErrTooManyClocks", err)
	}
}
