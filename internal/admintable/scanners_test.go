package admintable

import (
	"database/sql"
	"slices"
	"testing"
)

func insertScanner(t *testing.T, sqlDB *sql.DB, scannerID, ip string) {
	t.Helper()
	if _, err := sqlDB.Exec(`INSERT INTO scanners (scanner_id, client_ip) VALUES (?, ?)`, scannerID, ip); err != nil {
		t.Fatalf("insert scanner %s: %v", scannerID, err)
	}
}

func TestScannersShape(t *testing.T) {
	tbl := NewScanners(newTestDB(t))
	if tbl.Slug() != "scanners" || tbl.Title() != "Scanners" {
		t.Errorf("Slug/Title = %q/%q", tbl.Slug(), tbl.Title())
	}
	wantColumns := []string{"id", "scanner_id", "client_ip"}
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
	for _, f := range tbl.Fields() {
		if f.Optional {
			t.Errorf("field %s Optional = true, want false", f.Name)
		}
	}
	var ipField Field
	for _, f := range tbl.Fields() {
		if f.Name == "client_ip" {
			ipField = f
		}
	}
	if ipField.Pattern == "" {
		t.Error("client_ip field has no IPv4 pattern")
	}
}

func TestScannersListSearchAndCRUD(t *testing.T) {
	sqlDB := newTestDB(t)
	tbl := NewScanners(sqlDB)
	ctx := t.Context()
	insertScanner(t, sqlDB, "AllCodeRelay", "192.0.2.10")

	p, err := tbl.List(ctx, Paging{Page: 1, Size: 20}, "", Order{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if p.Total != 1 || !slices.Equal(p.Rows[0].Cells, []string{"1", "AllCodeRelay", "192.0.2.10"}) {
		t.Fatalf("list = %+v, want one raw scanner row", p)
	}
	found, err := tbl.List(ctx, Paging{Page: 1, Size: 20}, "192.0.2.10", Order{})
	if err != nil || found.Total != 1 {
		t.Errorf("search = %+v, err %v; want one match", found, err)
	}

	values := Values{"scanner_id": "Second", "client_ip": "192.0.2.11"}
	if err := tbl.Create(ctx, values); err != nil {
		t.Fatalf("Create: %v", err)
	}
	var id int64
	if err := sqlDB.QueryRow(`SELECT id FROM scanners WHERE scanner_id = 'Second'`).Scan(&id); err != nil {
		t.Fatalf("read created scanner: %v", err)
	}
	loaded, err := tbl.Load(ctx, id)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded["scanner_id"] != "Second" || loaded["client_ip"] != "192.0.2.11" {
		t.Errorf("Load = %v", loaded)
	}
	values["client_ip"] = "192.0.2.12"
	if err := tbl.Update(ctx, id, values); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if err := tbl.Delete(ctx, id); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := tbl.Delete(ctx, id); err != ErrNotFound {
		t.Errorf("second Delete = %v, want ErrNotFound", err)
	}

	err = tbl.Create(ctx, Values{"scanner_id": "Bad", "client_ip": "300.1.1.1"})
	fieldErrs, ok := err.(FieldErrors)
	if !ok {
		t.Fatalf("Create bad error = %v, want FieldErrors", err)
	}
	if _, ok := fieldErrs["client_ip"]; !ok {
		t.Errorf("field errors = %v, want a client_ip error", fieldErrs)
	}
}
