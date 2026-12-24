package admintable

import (
	"database/sql"
	"slices"
	"testing"
)

func insertHint(t *testing.T, sqlDB *sql.DB, form, field, hint string) {
	t.Helper()
	if _, err := sqlDB.Exec(`INSERT INTO hints (form, field, hint) VALUES (?, ?, ?)`, form, field, hint); err != nil {
		t.Fatalf("insert hint %s.%s: %v", form, field, err)
	}
}

func TestHintsShape(t *testing.T) {
	tbl := NewHints(newTestDB(t))
	if tbl.Slug() != "hints" || tbl.Title() != "Hints" {
		t.Errorf("Slug/Title = %q/%q", tbl.Slug(), tbl.Title())
	}
	wantColumns := []string{"id", "form", "field", "hint"}
	if got := tbl.Columns(); !slices.Equal(got, wantColumns) {
		t.Errorf("columns = %v, want %v", got, wantColumns)
	}
	names := make([]string, len(tbl.Fields()))
	for i, f := range tbl.Fields() {
		names[i] = f.Name
	}
	if got, want := names, wantColumns[1:]; !slices.Equal(got, want) {
		t.Errorf("fields = %v, want %v", got, want)
	}
}

func TestHintsListSearchAndCRUD(t *testing.T) {
	sqlDB := newTestDB(t)
	tbl := NewHints(sqlDB)
	ctx := t.Context()
	insertHint(t, sqlDB, "custom", "field", "Custom hint")

	p, err := tbl.List(ctx, Paging{Page: 1, Size: 20}, "", Order{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if p.Total != 39 || len(p.Rows) != 20 {
		t.Fatalf("list = %+v, want 38 seeded hints plus one on page 1", p)
	}
	found, err := tbl.List(ctx, Paging{Page: 1, Size: 20}, "Custom hint", Order{})
	if err != nil || found.Total != 1 {
		t.Errorf("search = %+v, err %v; want one match", found, err)
	}

	values := Values{"form": "custom", "field": "second", "hint": "Second hint"}
	if err := tbl.Create(ctx, values); err != nil {
		t.Fatalf("Create: %v", err)
	}
	var id int64
	if err := sqlDB.QueryRow(`SELECT id FROM hints WHERE form = 'custom' AND field = 'second'`).Scan(&id); err != nil {
		t.Fatalf("read created hint: %v", err)
	}
	loaded, err := tbl.Load(ctx, id)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded["form"] != "custom" || loaded["field"] != "second" || loaded["hint"] != "Second hint" {
		t.Errorf("Load = %v", loaded)
	}
	values["hint"] = "Other second hint"
	if err := tbl.Update(ctx, id, values); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if err := tbl.Delete(ctx, id); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := tbl.Delete(ctx, id); err != ErrNotFound {
		t.Errorf("second Delete = %v, want ErrNotFound", err)
	}

	err = tbl.Create(ctx, Values{"form": "scans", "field": "", "hint": ""})
	fieldErrs, ok := err.(FieldErrors)
	if !ok {
		t.Fatalf("Create bad error = %v, want FieldErrors", err)
	}
	for _, field := range []string{"field", "hint"} {
		if _, ok := fieldErrs[field]; !ok {
			t.Errorf("field errors = %v, want one for %s", fieldErrs, field)
		}
	}
}
