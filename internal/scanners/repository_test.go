package scanners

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

	in := Values{ScannerID: "AllCodeRelay", ClientIP: "192.0.2.10"}
	if err := Create(ctx, sqlDB, in); err != nil {
		t.Fatalf("Create: %v", err)
	}
	p, err := ListPage(ctx, sqlDB, 1, 20, "", "", false)
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	if p.Total != 1 || len(p.Scanners) != 1 {
		t.Fatalf("page = %+v, want one scanner", p)
	}
	s := p.Scanners[0]
	if s.ScannerID != in.ScannerID || s.ClientIP != in.ClientIP {
		t.Errorf("stored scanner = %+v, want %+v", s, in)
	}

	in.ClientIP = "192.0.2.11"
	if err := Update(ctx, sqlDB, s.ID, in); err != nil {
		t.Fatalf("Update: %v", err)
	}
	got, err := Get(ctx, sqlDB, s.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ClientIP != "192.0.2.11" {
		t.Errorf("updated scanner = %+v", got)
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

	for _, bad := range []Values{
		{ScannerID: "", ClientIP: "192.0.2.1"},
		{ScannerID: "AllCodeRelay", ClientIP: "not-an-ip"},
		{ScannerID: "AllCodeRelay", ClientIP: "256.0.0.1"},
		{ScannerID: "AllCodeRelay", ClientIP: "192.0.2"},
	} {
		err := Create(ctx, sqlDB, bad)
		fieldErrs, ok := err.(FieldErrors)
		if !ok {
			t.Fatalf("Create(%+v) error = %v, want FieldErrors", bad, err)
		}
		if bad.ScannerID == "" && fieldErrs["scanner_id"] == "" {
			t.Errorf("Create(%+v) = %v, want scanner_id error", bad, fieldErrs)
		}
		if bad.ClientIP != "192.0.2.1" && fieldErrs["client_ip"] == "" {
			t.Errorf("Create(%+v) = %v, want client_ip error", bad, fieldErrs)
		}
	}

	for _, ip := range []string{"192.0.2.10", "192.0.2.11"} {
		if err := Create(ctx, sqlDB, Values{ScannerID: "AllCodeRelay", ClientIP: ip}); err != nil {
			t.Errorf("Create %s: %v", ip, err)
		}
	}

	found, err := ListPage(ctx, sqlDB, 1, 20, "192.0.2.11", "", false)
	if err != nil {
		t.Fatalf("ListPage search: %v", err)
	}
	if found.Total != 1 || found.Scanners[0].ClientIP != "192.0.2.11" {
		t.Errorf("search = %+v, want only 192.0.2.11", found)
	}
}
