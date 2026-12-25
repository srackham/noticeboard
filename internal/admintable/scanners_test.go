package admintable

import (
	"database/sql"
	"slices"
	"testing"
)

func insertScanner(t *testing.T, sqlDB *sql.DB, scannerIP, clientIP string) {
	t.Helper()
	if _, err := sqlDB.Exec(`INSERT INTO scanners (scanner_ip, client_ip) VALUES (?, ?)`, scannerIP, clientIP); err != nil {
		t.Fatalf("insert scanner %s/%s: %v", scannerIP, clientIP, err)
	}
}

func TestScannersShape(t *testing.T) {
	tbl := NewScanners(newTestDB(t))
	if tbl.Slug() != "scanners" || tbl.Title() != "Scanners" {
		t.Errorf("Slug/Title = %q/%q", tbl.Slug(), tbl.Title())
	}
	wantColumns := []string{"id", "scanner_name", "scanner_ip", "client_name", "client_ip"}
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
		isIP := f.Name == "scanner_ip" || f.Name == "client_ip"
		if f.Optional == isIP {
			t.Errorf("field %s Optional = %v, want %v", f.Name, f.Optional, !isIP)
		}
		if isIP && f.Pattern == "" {
			t.Errorf("field %s has no IPv4 pattern", f.Name)
		}
		if !isIP && f.Pattern != "" {
			t.Errorf("field %s has an IPv4 pattern", f.Name)
		}
	}
}

func TestScannersListSearchAndCRUD(t *testing.T) {
	sqlDB := newTestDB(t)
	tbl := NewScanners(sqlDB)
	ctx := t.Context()
	insertScanner(t, sqlDB, "192.0.2.10", "198.51.100.10")

	p, err := tbl.List(ctx, Paging{Page: 1, Size: 20}, "", Order{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if p.Total != 1 || !slices.Equal(p.Rows[0].Cells, []string{"1", "", "192.0.2.10", "", "198.51.100.10"}) {
		t.Fatalf("list = %+v, want one raw scanner row", p)
	}
	found, err := tbl.List(ctx, Paging{Page: 1, Size: 20}, "192.0.2.10", Order{})
	if err != nil || found.Total != 1 {
		t.Errorf("search = %+v, err %v; want one match", found, err)
	}

	values := Values{
		"scanner_name": "Front desk",
		"scanner_ip":   "192.0.2.11",
		"client_name":  "Reception",
		"client_ip":    "198.51.100.11",
	}
	if err := tbl.Create(ctx, values); err != nil {
		t.Fatalf("Create: %v", err)
	}
	var id int64
	if err := sqlDB.QueryRow(`SELECT id FROM scanners WHERE scanner_ip = '192.0.2.11'`).Scan(&id); err != nil {
		t.Fatalf("read created scanner: %v", err)
	}
	loaded, err := tbl.Load(ctx, id)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded["scanner_name"] != "Front desk" || loaded["scanner_ip"] != "192.0.2.11" ||
		loaded["client_name"] != "Reception" || loaded["client_ip"] != "198.51.100.11" {
		t.Errorf("Load = %v", loaded)
	}
	values["client_name"] = "Office"
	values["client_ip"] = "198.51.100.12"
	if err := tbl.Update(ctx, id, values); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if err := tbl.Delete(ctx, id); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := tbl.Delete(ctx, id); err != ErrNotFound {
		t.Errorf("second Delete = %v, want ErrNotFound", err)
	}

	err = tbl.Create(ctx, Values{"scanner_ip": "300.1.1.1", "client_ip": "192.0.2.12"})
	fieldErrs, ok := err.(FieldErrors)
	if !ok {
		t.Fatalf("Create bad error = %v, want FieldErrors", err)
	}
	if _, ok := fieldErrs["scanner_ip"]; !ok {
		t.Errorf("field errors = %v, want a scanner_ip error", fieldErrs)
	}
}
