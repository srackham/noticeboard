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
		Timestamp: "2026-12-23 15:45:30",
		Consumed:  false,
		ScannerIP: "192.0.2.5",
		ClientIP:  "192.0.2.10",
		Type:      TypeVisitor,
		Data:      "VISITOR-42",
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
	if s.Timestamp != in.Timestamp || s.Consumed || s.ScannerIP != in.ScannerIP ||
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

func TestListPageDefaultOrderByTimestampDescending(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()

	for _, tc := range []struct {
		timestamp string
		data      string
	}{
		{"2026-12-23 15:45:10", "A"},
		{"2026-12-23 15:45:30", "B"},
		{"2026-12-23 15:45:20", "C"},
		{"2026-12-23 15:45:30", "D"},
	} {
		if err := Create(ctx, sqlDB, Values{
			Timestamp: tc.timestamp, Type: TypeVisitor, Data: tc.data,
		}); err != nil {
			t.Fatalf("Create %s: %v", tc.data, err)
		}
	}

	page, err := ListPage(ctx, sqlDB, 1, 10, "", "", false)
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	if len(page.Scans) != 4 {
		t.Fatalf("scans = %d, want 4", len(page.Scans))
	}
	want := []string{"B", "D", "C", "A"}
	for i, data := range want {
		if page.Scans[i].Data != data {
			t.Errorf("scan %d = %q, want %q", i, page.Scans[i].Data, data)
		}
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
	for _, field := range []string{"timestamp", "type"} {
		if _, ok := fieldErrs[field]; !ok {
			t.Errorf("field errors = %v, want one for %s", fieldErrs, field)
		}
	}
	if _, ok := fieldErrs["data"]; ok {
		t.Errorf("field errors = %v, want no data error for blank data", fieldErrs)
	}

	if err := Create(ctx, sqlDB, Values{
		Timestamp: "2026-12-23 15:45", Type: TypeJourneyOut, Data: "",
	}); err != nil {
		t.Errorf("Create with blank data: %v", err)
	}

	for _, typ := range Types {
		if err := Create(ctx, sqlDB, Values{
			Timestamp: "2026-12-23 15:45", Type: typ, Data: "QR-" + typ,
		}); err != nil {
			t.Errorf("Create type %q: %v", typ, err)
		}
	}

	found, err := ListPage(ctx, sqlDB, 1, 20, "QR-visitor", "", false)
	if err != nil {
		t.Fatalf("ListPage search: %v", err)
	}
	if found.Total != 1 || found.Scans[0].Type != TypeVisitor {
		t.Errorf("search = %+v, want only visitor", found)
	}

	none, err := ListPage(ctx, sqlDB, 1, 20, "no-such-scan", "", false)
	if err != nil {
		t.Fatalf("ListPage no match: %v", err)
	}
	if none.Total != 0 || none.Pages != 1 {
		t.Errorf("no match = %+v, want empty page", none)
	}
}
