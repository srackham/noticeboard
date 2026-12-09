package xrates

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"noticeboard/internal/db"
	"noticeboard/internal/localtime"
)

func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	sqlDB, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	return sqlDB
}

func defaultUpdatedAt() time.Time {
	return time.Date(2024, time.June, 1, 14, 5, 0, 0, time.UTC)
}

// localStamp converts an RFC3339 UTC test instant to the stored local wall time.
func localStamp(rfc3339 string) string {
	t, err := time.Parse(time.RFC3339, rfc3339)
	if err != nil {
		panic(err)
	}
	return localtime.Format(t)
}

func TestReplaceAndAllRates(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()

	if err := Create(ctx, sqlDB, Values{
		UpdatedAt:    localStamp("2024-05-01T00:00:00Z"),
		Rate:         9,
		CurrencyCode: "GBP",
	}); err != nil {
		t.Fatalf("seed Create: %v", err)
	}

	rates := map[string]float64{"USD": 1, "AUD": 0.9, "NZD": 1.5, "EUR": 0.5}
	if err := Replace(ctx, sqlDB, defaultUpdatedAt(), rates, []string{"USD", "AUD"}, "NZD"); err != nil {
		t.Fatalf("Replace: %v", err)
	}

	got, err := AllRates(ctx, sqlDB)
	if err != nil {
		t.Fatalf("AllRates: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("AllRates returned %d rows, want 3 (codes plus base)", len(got))
	}
	for _, code := range []string{"USD", "AUD", "NZD"} {
		r, ok := got[code]
		if !ok {
			t.Errorf("missing rate for %s", code)
			continue
		}
		if r.Rate != rates[code] {
			t.Errorf("%s rate = %v, want %v", code, r.Rate, rates[code])
		}
		if r.UpdatedAt != localStamp("2024-06-01T14:05:00Z") {
			t.Errorf("%s updated_at = %q, want fetch time", code, r.UpdatedAt)
		}
	}
	if _, ok := got["GBP"]; ok {
		t.Error("Replace kept a row that was not in the configured codes")
	}
	if _, ok := got["EUR"]; ok {
		t.Error("Replace stored a fetched code that was not requested")
	}
}

func TestReplaceFailureKeepsOldRows(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()
	seed := Values{UpdatedAt: localStamp("2024-05-01T00:00:00Z"), Rate: 9, CurrencyCode: "USD"}
	if err := Create(ctx, sqlDB, seed); err != nil {
		t.Fatalf("seed Create: %v", err)
	}

	// AUD is missing, so the transaction must roll back after the delete.
	err := Replace(ctx, sqlDB, defaultUpdatedAt(), map[string]float64{"USD": 1}, []string{"USD", "AUD"}, "NZD")
	if err == nil {
		t.Fatal("Replace succeeded with a missing rate")
	}
	got, err := AllRates(ctx, sqlDB)
	if err != nil {
		t.Fatalf("AllRates: %v", err)
	}
	if r, ok := got["USD"]; !ok || r.Rate != 9 || r.UpdatedAt != seed.UpdatedAt {
		t.Errorf("old row changed after failed Replace: %+v", got)
	}
}

func TestCreateGetUpdateDelete(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()

	if err := Create(ctx, sqlDB, Values{
		UpdatedAt:    localStamp("2024-06-01T14:05:00Z"),
		Rate:         1.5,
		CurrencyCode: "nzd",
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	p, err := ListPage(ctx, sqlDB, 1, 20, "", "", false)
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	if len(p.Rates) != 1 {
		t.Fatalf("rates = %d, want 1", len(p.Rates))
	}
	r := p.Rates[0]
	if r.CurrencyCode != "NZD" || r.Rate != 1.5 {
		t.Errorf("created rate = %+v, want NZD 1.5", r)
	}

	got, err := Get(ctx, sqlDB, r.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != r {
		t.Errorf("Get = %+v, want %+v", got, r)
	}

	if err := Update(ctx, sqlDB, r.ID, Values{
		UpdatedAt:    localStamp("2024-06-02T01:00:00Z"),
		Rate:         2.5,
		CurrencyCode: "NZD",
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	got, err = Get(ctx, sqlDB, r.ID)
	if err != nil {
		t.Fatalf("Get after update: %v", err)
	}
	if got.Rate != 2.5 || got.UpdatedAt != localStamp("2024-06-02T01:00:00Z") {
		t.Errorf("updated rate = %+v", got)
	}

	if err := Delete(ctx, sqlDB, r.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := Get(ctx, sqlDB, r.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get after delete = %v, want ErrNotFound", err)
	}
	if err := Delete(ctx, sqlDB, r.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second Delete = %v, want ErrNotFound", err)
	}
}

func TestCreateValidation(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()
	if err := Create(ctx, sqlDB, Values{
		UpdatedAt: localStamp("2024-06-01T14:05:00Z"), Rate: 1, CurrencyCode: "USD",
	}); err != nil {
		t.Fatalf("seed Create: %v", err)
	}

	tests := []struct {
		name      string
		values    Values
		wantField string
	}{
		{name: "updated at empty", values: Values{Rate: 1, CurrencyCode: "NZD"}, wantField: "updated_at"},
		{name: "updated at not a local time", values: Values{UpdatedAt: "soon", Rate: 1, CurrencyCode: "NZD"}, wantField: "updated_at"},
		{name: "rate zero", values: Values{UpdatedAt: localStamp("2024-06-01T14:05:00Z"), Rate: 0, CurrencyCode: "NZD"}, wantField: "rate"},
		{name: "rate negative", values: Values{UpdatedAt: localStamp("2024-06-01T14:05:00Z"), Rate: -1, CurrencyCode: "NZD"}, wantField: "rate"},
		{name: "code too short", values: Values{UpdatedAt: localStamp("2024-06-01T14:05:00Z"), Rate: 1, CurrencyCode: "US"}, wantField: "currency_code"},
		{name: "code not letters", values: Values{UpdatedAt: localStamp("2024-06-01T14:05:00Z"), Rate: 1, CurrencyCode: "US1"}, wantField: "currency_code"},
		{name: "duplicate code", values: Values{UpdatedAt: localStamp("2024-06-01T14:05:00Z"), Rate: 1, CurrencyCode: "USD"}, wantField: "currency_code"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Create(ctx, sqlDB, tt.values)
			var fieldErrs FieldErrors
			if !errors.As(err, &fieldErrs) {
				t.Fatalf("Create error = %v, want FieldErrors", err)
			}
			if _, ok := fieldErrs[tt.wantField]; !ok {
				t.Errorf("errors = %v, want %s", fieldErrs, tt.wantField)
			}
		})
	}
}

func TestListPageAndSearch(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()
	for _, code := range []string{"USD", "AUD", "NZD"} {
		if err := Create(ctx, sqlDB, Values{
			UpdatedAt: localStamp("2024-06-01T14:05:00Z"), Rate: 1, CurrencyCode: code,
		}); err != nil {
			t.Fatalf("Create %s: %v", code, err)
		}
	}

	p, err := ListPage(ctx, sqlDB, 1, 2, "", "", false)
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	if p.Number != 1 || p.Pages != 2 || p.Total != 3 || p.Offset != 0 {
		t.Errorf("page = %+v, want page 1 of 2, total 3, offset 0", p)
	}
	if len(p.Rates) != 2 || p.Rates[0].CurrencyCode != "AUD" || p.Rates[1].CurrencyCode != "NZD" {
		t.Errorf("page 1 rates = %+v, want AUD, NZD", p.Rates)
	}

	p, err = ListPage(ctx, sqlDB, 2, 2, "", "", false)
	if err != nil {
		t.Fatalf("ListPage page 2: %v", err)
	}
	if p.Offset != 2 || len(p.Rates) != 1 || p.Rates[0].CurrencyCode != "USD" {
		t.Errorf("page 2 = %+v, want USD at offset 2", p)
	}

	found, err := ListPage(ctx, sqlDB, 1, 20, "nzd", "", false)
	if err != nil {
		t.Fatalf("ListPage search: %v", err)
	}
	if found.Total != 1 || len(found.Rates) != 1 || found.Rates[0].CurrencyCode != "NZD" {
		t.Errorf("search nzd = %+v, want one NZD row", found)
	}

	none, err := ListPage(ctx, sqlDB, 1, 20, "Nowhere", "", false)
	if err != nil {
		t.Fatalf("ListPage no match: %v", err)
	}
	if none.Total != 0 || len(none.Rates) != 0 || none.Pages != 1 {
		t.Errorf("no match = %+v, want page 1 of 1 with no rows", none)
	}
}

func TestAllRatesEmpty(t *testing.T) {
	sqlDB := newTestDB(t)
	got, err := AllRates(context.Background(), sqlDB)
	if err != nil {
		t.Fatalf("AllRates: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("AllRates = %v, want empty", got)
	}
}

func TestListPageOrdersByColumn(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()

	for code, rate := range map[string]float64{"USD": 1, "AUD": 0.9, "NZD": 1.5, "EUR": 0.5} {
		if err := Create(ctx, sqlDB, Values{
			UpdatedAt: localStamp("2024-06-01T14:05:00Z"), Rate: rate, CurrencyCode: code,
		}); err != nil {
			t.Fatalf("Create %s: %v", code, err)
		}
	}

	p, err := ListPage(ctx, sqlDB, 1, 20, "", "rate", true)
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	want := []string{"NZD", "USD", "AUD", "EUR"}
	for i, code := range want {
		if p.Rates[i].CurrencyCode != code {
			t.Fatalf("rate descending = %+v, want %v", p.Rates, want)
		}
	}
}

func TestCreateAcceptsTypedDateAndTimes(t *testing.T) {
	ctx := t.Context()
	for _, in := range []string{
		"2026-12-9 1:5",
		"26-12-9 1:5",
		"09/12/2026 1:5",
		"9/12/2026 1:5",
	} {
		sqlDB := newTestDB(t)
		if err := Create(ctx, sqlDB, Values{UpdatedAt: in, Rate: 1, CurrencyCode: "NZD"}); err != nil {
			t.Fatalf("Create(%q): %v", in, err)
		}
		got, err := AllRates(ctx, sqlDB)
		if err != nil {
			t.Fatalf("AllRates: %v", err)
		}
		if r := got["NZD"]; r.UpdatedAt != "2026-12-09 01:05" {
			t.Errorf("Create(%q) stored updated_at = %q, want the canonical form", in, r.UpdatedAt)
		}
	}
}

func TestCreateAcceptsNow(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()

	before := time.Now()
	if err := Create(ctx, sqlDB, Values{UpdatedAt: "now", Rate: 1, CurrencyCode: "NZD"}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := AllRates(ctx, sqlDB)
	if err != nil {
		t.Fatalf("AllRates: %v", err)
	}
	stored, err := localtime.Parse(got["NZD"].UpdatedAt)
	if err != nil {
		t.Fatalf("stored updated_at %q: %v", got["NZD"].UpdatedAt, err)
	}
	if d := stored.Sub(before); d < -time.Minute || d > time.Minute {
		t.Errorf("stored now = %v, want within a minute of %v", stored, before)
	}
}

func TestReplaceUsesConfiguredZone(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()
	if _, err := sqlDB.Exec(`UPDATE settings SET local_timezone = 'America/New_York'`); err != nil {
		t.Fatalf("set local_timezone: %v", err)
	}

	if err := Replace(ctx, sqlDB, defaultUpdatedAt(), map[string]float64{"NZD": 1}, []string{"NZD"}, "NZD"); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	got, err := AllRates(ctx, sqlDB)
	if err != nil {
		t.Fatalf("AllRates: %v", err)
	}
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	want := localtime.FormatIn(defaultUpdatedAt(), ny)
	if r := got["NZD"]; r.UpdatedAt != want {
		t.Errorf("updated_at = %q, want %q", r.UpdatedAt, want)
	}
}
