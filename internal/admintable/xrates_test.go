package admintable

import (
	"database/sql"
	"slices"
	"strings"
	"testing"
	"time"

	"noticeboard/internal/localtime"
)

// localStamp converts an RFC3339 UTC test instant to the stored local wall time.
func localStamp(rfc3339 string) string {
	t, err := time.Parse(time.RFC3339, rfc3339)
	if err != nil {
		panic(err)
	}
	return localtime.Format(t)
}

// insertRate adds a row directly, so the adapter tests start from known data.
func insertRate(t *testing.T, sqlDB *sql.DB, updatedAt string, rate float64, code string) {
	t.Helper()
	if _, err := sqlDB.Exec(
		`INSERT INTO xrates (updated_at, rate, currency_code) VALUES (?, ?, ?)`,
		updatedAt, rate, code); err != nil {
		t.Fatalf("insert rate %s: %v", code, err)
	}
}

func TestXratesShape(t *testing.T) {
	tbl := NewXrates(newTestDB(t))
	if tbl.Slug() != "xrates" || tbl.Title() != "Exchange Rates" {
		t.Errorf("Slug/Title = %q/%q", tbl.Slug(), tbl.Title())
	}
	want := []string{"id", "updated_at", "rate", "currency_code"}
	got := tbl.Columns()
	if !slices.Equal(got, want) {
		t.Errorf("columns = %v, want %v", got, want)
	}

	names := make([]string, len(tbl.Fields()))
	for i, f := range tbl.Fields() {
		names[i] = f.Name
	}
	for _, want := range []string{"updated_at", "rate", "currency_code"} {
		if !slices.Contains(names, want) {
			t.Errorf("fields = %v, want %q", names, want)
		}
	}
	if slices.Contains(names, "id") {
		t.Error("the ID column must not be editable")
	}
}

func TestXratesDefaults(t *testing.T) {
	tbl := NewXrates(newTestDB(t))
	values, err := tbl.Defaults(t.Context())
	if err != nil {
		t.Fatalf("Defaults: %v", err)
	}
	if values["rate"] != "1" {
		t.Errorf("default rate = %q, want 1", values["rate"])
	}
	if values["currency_code"] != "" {
		t.Errorf("default currency_code = %q, want empty", values["currency_code"])
	}
	if _, err := localtime.Parse(values["updated_at"]); err != nil {
		t.Errorf("default updated_at = %q, want a local time: %v", values["updated_at"], err)
	}
}

func TestXratesListAndSearch(t *testing.T) {
	sqlDB := newTestDB(t)
	tbl := NewXrates(sqlDB)
	insertRate(t, sqlDB, localStamp("2024-06-01T14:05:00Z"), 1, "USD")
	insertRate(t, sqlDB, localStamp("2024-06-01T14:05:00Z"), 1.5, "NZD")
	insertRate(t, sqlDB, localStamp("2024-06-01T14:05:00Z"), 0.9, "AUD")

	p, err := tbl.List(t.Context(), Paging{Page: 1, Size: 2}, "", Order{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if p.Number != 1 || p.Pages != 2 || p.Total != 3 || p.Offset != 0 {
		t.Errorf("page = %+v, want page 1 of 2, total 3, offset 0", p)
	}
	if len(p.Rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(p.Rows))
	}
	// The adapter orders by currency code.
	want := []string{"3", localStamp("2024-06-01T14:05:00Z"), "0.9", "AUD"}
	if !slices.Equal(p.Rows[0].Cells, want) {
		t.Errorf("first cells = %v, want %v", p.Rows[0].Cells, want)
	}

	found, err := tbl.List(t.Context(), Paging{Page: 1, Size: 20}, "NZD", Order{})
	if err != nil {
		t.Fatalf("List search: %v", err)
	}
	if found.Total != 1 || len(found.Rows) != 1 || found.Rows[0].Cells[3] != "NZD" {
		t.Errorf("search NZD = %+v, want one NZD row", found)
	}

	none, err := tbl.List(t.Context(), Paging{Page: 1, Size: 20}, "Nowhere", Order{})
	if err != nil {
		t.Fatalf("List no match: %v", err)
	}
	if none.Total != 0 || len(none.Rows) != 0 || none.Pages != 1 {
		t.Errorf("no match = %+v, want page 1 of 1 with no rows", none)
	}
}

func TestXratesLoad(t *testing.T) {
	sqlDB := newTestDB(t)
	tbl := NewXrates(sqlDB)
	insertRate(t, sqlDB, localStamp("2024-06-01T14:05:00Z"), 1.5, "NZD")

	p, err := tbl.List(t.Context(), Paging{Page: 1, Size: 20}, "", Order{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	values, err := tbl.Load(t.Context(), p.Rows[0].ID)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Values{"updated_at": localStamp("2024-06-01T14:05:00Z"), "rate": "1.5", "currency_code": "NZD"}
	for name, v := range want {
		if values[name] != v {
			t.Errorf("Load[%s] = %q, want %q", name, values[name], v)
		}
	}

	if _, err := tbl.Load(t.Context(), 999999); err != ErrNotFound {
		t.Errorf("Load unknown = %v, want ErrNotFound", err)
	}
}

func TestXratesCreateUpdateDelete(t *testing.T) {
	sqlDB := newTestDB(t)
	tbl := NewXrates(sqlDB)
	ctx := t.Context()

	if err := tbl.Create(ctx, Values{
		"updated_at":    localStamp("2024-06-01T14:05:00Z"),
		"rate":          "1.5",
		"currency_code": "nzd",
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	var id int64
	var rate float64
	var code string
	if err := sqlDB.QueryRow(`SELECT id, rate, currency_code FROM xrates`).Scan(&id, &rate, &code); err != nil {
		t.Fatalf("read created rate: %v", err)
	}
	if rate != 1.5 || code != "NZD" {
		t.Errorf("created rate = %v, %q; want 1.5, NZD", rate, code)
	}

	if err := tbl.Update(ctx, id, Values{
		"updated_at":    localStamp("2024-06-02T01:00:00Z"),
		"rate":          "2.5",
		"currency_code": "NZD",
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	var updatedAt string
	if err := sqlDB.QueryRow(`SELECT updated_at, rate FROM xrates WHERE id = ?`, id).Scan(&updatedAt, &rate); err != nil {
		t.Fatalf("read updated rate: %v", err)
	}
	if updatedAt != localStamp("2024-06-02T01:00:00Z") || rate != 2.5 {
		t.Errorf("updated rate = %q, %v; want 2024-06-02T01:00:00Z, 2.5", updatedAt, rate)
	}

	if err := tbl.Delete(ctx, id); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := tbl.Delete(ctx, id); err != ErrNotFound {
		t.Errorf("second Delete = %v, want ErrNotFound", err)
	}
}

func TestXratesCreateValidation(t *testing.T) {
	sqlDB := newTestDB(t)
	tbl := NewXrates(sqlDB)
	insertRate(t, sqlDB, localStamp("2024-06-01T14:05:00Z"), 1, "USD")
	ctx := t.Context()

	tests := []struct {
		name      string
		values    Values
		wantField string
		wantText  string
	}{
		{
			name:      "updated at not a local time",
			values:    Values{"updated_at": "soon", "rate": "1", "currency_code": "NZD"},
			wantField: "updated_at",
			wantText:  "date and time",
		},
		{
			name:      "rate not a number",
			values:    Values{"updated_at": localStamp("2024-06-01T14:05:00Z"), "rate": "soon", "currency_code": "NZD"},
			wantField: "rate",
			wantText:  "number",
		},
		{
			name:      "rate not positive",
			values:    Values{"updated_at": localStamp("2024-06-01T14:05:00Z"), "rate": "0", "currency_code": "NZD"},
			wantField: "rate",
			wantText:  "positive",
		},
		{
			name:      "currency code too short",
			values:    Values{"updated_at": localStamp("2024-06-01T14:05:00Z"), "rate": "1", "currency_code": "US"},
			wantField: "currency_code",
			wantText:  "three letters",
		},
		{
			name:      "duplicate currency code",
			values:    Values{"updated_at": localStamp("2024-06-01T14:05:00Z"), "rate": "1", "currency_code": "USD"},
			wantField: "currency_code",
			wantText:  "already exists",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tbl.Create(ctx, tt.values)
			fieldErrs, ok := err.(FieldErrors)
			if !ok {
				t.Fatalf("Create error = %v, want FieldErrors", err)
			}
			if !strings.Contains(fieldErrs[tt.wantField], tt.wantText) {
				t.Errorf("field %s error = %q, want it to contain %q", tt.wantField, fieldErrs[tt.wantField], tt.wantText)
			}
		})
	}
}

func TestXratesDefaultsUseLocalTimeZone(t *testing.T) {
	sqlDB := newTestDB(t)
	if _, err := sqlDB.Exec(`UPDATE settings SET local_timezone = 'America/New_York'`); err != nil {
		t.Fatalf("set local_timezone: %v", err)
	}
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}

	before := time.Now()
	values, err := NewXrates(sqlDB).Defaults(t.Context())
	if err != nil {
		t.Fatalf("Defaults: %v", err)
	}
	got, err := localtime.ParseIn(values["updated_at"], ny)
	if err != nil {
		t.Fatalf("default updated_at %q: %v", values["updated_at"], err)
	}
	if d := got.Sub(before); d < -time.Minute || d > time.Minute {
		t.Errorf("default updated_at = %v, want the current time in the configured zone", got)
	}
}
