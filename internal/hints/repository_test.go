package hints

import (
	"database/sql"
	"path/filepath"
	"testing"

	"noticeboard/internal/db"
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

func TestCreateGetUpdateDelete(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()

	in := Values{Form: "custom", Field: "field", Hint: "Custom hint"}
	if err := Create(ctx, sqlDB, in); err != nil {
		t.Fatalf("Create: %v", err)
	}
	p, err := ListPage(ctx, sqlDB, 1, 20, "", "", false)
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	if p.Total != 53 || len(p.Hints) != 20 {
		t.Fatalf("page = %+v, want 52 seeded hints plus one on page 1", p)
	}
	found, err := ListPage(ctx, sqlDB, 1, 20, "Custom hint", "", false)
	if err != nil || found.Total != 1 {
		t.Fatalf("search = %+v, err %v; want one match", found, err)
	}
	h := found.Hints[0]
	if h.Form != in.Form || h.Field != in.Field || h.Hint != in.Hint {
		t.Errorf("stored hint = %+v, want %+v", h, in)
	}

	if err := Update(ctx, sqlDB, h.ID, Values{Form: "custom", Field: "other", Hint: "Other custom"}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	got, err := Get(ctx, sqlDB, h.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Field != "other" || got.Hint != "Other custom" {
		t.Errorf("updated hint = %+v", got)
	}

	if err := Delete(ctx, sqlDB, h.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := Get(ctx, sqlDB, h.ID); err != ErrNotFound {
		t.Errorf("Get after Delete = %v, want ErrNotFound", err)
	}
}

func TestValidationAndUniquePair(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()

	err := Create(ctx, sqlDB, Values{})
	fieldErrs, ok := err.(FieldErrors)
	if !ok {
		t.Fatalf("Create empty error = %v, want FieldErrors", err)
	}
	for _, field := range []string{"form", "field", "hint"} {
		if _, ok := fieldErrs[field]; !ok {
			t.Errorf("field errors = %v, want one for %s", fieldErrs, field)
		}
	}

	if err := Create(ctx, sqlDB, Values{Form: "custom", Field: "field", Hint: "First"}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	err = Create(ctx, sqlDB, Values{Form: "custom", Field: "field", Hint: "Second"})
	if _, ok := err.(FieldErrors); !ok {
		t.Fatalf("duplicate Create error = %v, want FieldErrors", err)
	}

	got, err := ForForm(ctx, sqlDB, "custom")
	if err != nil {
		t.Fatalf("ForForm: %v", err)
	}
	if got["field"] != "First" || len(got) != 1 {
		t.Errorf("ForForm = %v, want field First only", got)
	}

	clocks, err := ForForm(ctx, sqlDB, "clocks")
	if err != nil {
		t.Fatalf("ForForm clocks: %v", err)
	}
	if clocks["label"] != "label" || len(clocks) != 4 {
		t.Errorf("clocks ForForm = %v, want its four default hints", clocks)
	}
}
