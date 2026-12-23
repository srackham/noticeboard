package scans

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

	in := Values{
		Timestamp:   "2026-12-23 15:45",
		Consumed:    false,
		ScannerName: "AllCodeRelay",
		ClientIP:    "192.0.2.10",
		Type:        TypeVisitor,
		Data:        "VISITOR-42",
	}
	if err := Create(ctx, sqlDB, in); err != nil {
		t.Fatalf("Create: %v", err)
	}
	p, err := ListPage(ctx, sqlDB, 1, 20, "", "", false)
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	if p.Total != 1 || len(p.Scans) != 1 {
		t.Fatalf("page = %+v, want one scan", p)
	}
	s := p.Scans[0]
	if s.Timestamp != in.Timestamp || s.Consumed || s.ScannerName != in.ScannerName ||
		s.ClientIP != in.ClientIP || s.Type != in.Type || s.Data != in.Data {
		t.Errorf("stored scan = %+v, want %+v", s, in)
	}

	in.Consumed = true
	in.Type = TypeVehicle
	in.Data = "VEHICLE-7"
	if err := Update(ctx, sqlDB, s.ID, in); err != nil {
		t.Fatalf("Update: %v", err)
	}
	got, err := Get(ctx, sqlDB, s.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !got.Consumed || got.Type != TypeVehicle || got.Data != "VEHICLE-7" {
		t.Errorf("updated scan = %+v", got)
	}

	if err := Delete(ctx, sqlDB, s.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := Get(ctx, sqlDB, s.ID); err != ErrNotFound {
		t.Errorf("Get after Delete = %v, want ErrNotFound", err)
	}
}

func TestValidationAndSearch(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()

	err := Create(ctx, sqlDB, Values{
		Timestamp: "soon", Type: "order", Data: "",
	})
	fieldErrs, ok := err.(FieldErrors)
	if !ok {
		t.Fatalf("Create error = %v, want FieldErrors", err)
	}
	for _, field := range []string{"timestamp", "type", "data"} {
		if _, ok := fieldErrs[field]; !ok {
			t.Errorf("field errors = %v, want one for %s", fieldErrs, field)
		}
	}

	for _, typ := range Types {
		if err := Create(ctx, sqlDB, Values{
			Timestamp: "2026-12-23 15:45", Type: typ, Data: "QR-" + typ,
		}); err != nil {
			t.Errorf("Create type %q: %v", typ, err)
		}
	}

	found, err := ListPage(ctx, sqlDB, 1, 20, "QR-sentinel", "", false)
	if err != nil {
		t.Fatalf("ListPage search: %v", err)
	}
	if found.Total != 1 || found.Scans[0].Type != TypeSentinel {
		t.Errorf("search = %+v, want only sentinel", found)
	}

	none, err := ListPage(ctx, sqlDB, 1, 20, "no-such-scan", "", false)
	if err != nil {
		t.Fatalf("ListPage no match: %v", err)
	}
	if none.Total != 0 || none.Pages != 1 {
		t.Errorf("no match = %+v, want empty page", none)
	}
}
