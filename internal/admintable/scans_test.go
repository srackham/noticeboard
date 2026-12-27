package admintable

import (
	"database/sql"
	"slices"
	"testing"

	"noticeboard/internal/localtime"
	"noticeboard/internal/scans"
)

func insertScan(t *testing.T, sqlDB *sql.DB, data string) {
	t.Helper()
	if _, err := sqlDB.Exec(`INSERT INTO scans
			(timestamp, consumed, scanner_ip, client_ip, type, data)
		VALUES ('2026-12-23 15:45', 0, '192.0.2.5', '192.0.2.10', 'visitor', ?)`, data); err != nil {
		t.Fatalf("insert scan %s: %v", data, err)
	}
}

func TestScansShape(t *testing.T) {
	tbl := NewScans(newTestDB(t))
	if tbl.Slug() != "scans" || tbl.Title() != "Scans" {
		t.Errorf("Slug/Title = %q/%q", tbl.Slug(), tbl.Title())
	}
	wantColumns := []string{"id", "timestamp", "consumed", "scanner_ip", "client_ip", "type", "data"}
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
		if f.Name == "data" && !f.Optional {
			t.Errorf("field data Optional = false, want true")
		}
	}
}

func TestScansDefaultsAndOptions(t *testing.T) {
	tbl := NewScans(newTestDB(t))
	values, err := tbl.Defaults(t.Context())
	if err != nil {
		t.Fatalf("Defaults: %v", err)
	}
	if values["consumed"] != "0" {
		t.Errorf("default consumed = %q, want 0", values["consumed"])
	}
	if _, err := localtime.ParseSeconds(values["timestamp"]); err != nil {
		t.Errorf("default timestamp = %q, want a local time: %v", values["timestamp"], err)
	}

	var typeField Field
	for _, f := range tbl.Fields() {
		if f.Name == "type" {
			typeField = f
		}
	}
	if typeField.Options == nil {
		t.Fatal("type field has no options")
	}
	opts := typeField.Options("vehicle")
	if len(opts) != len(scans.Types) {
		t.Errorf("type options = %d, want %d", len(opts), len(scans.Types))
	}
	for _, o := range opts {
		if (o.Value == "vehicle") != o.Selected {
			t.Errorf("option %q Selected = %v, want only vehicle selected", o.Value, o.Selected)
		}
	}
}

func TestScansListSearchAndCRUD(t *testing.T) {
	sqlDB := newTestDB(t)
	tbl := NewScans(sqlDB)
	ctx := t.Context()
	insertScan(t, sqlDB, "VISITOR-42")

	p, err := tbl.List(ctx, Paging{Page: 1, Size: 20}, "", Order{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if p.Total != 1 || p.Rows[0].Cells[2] != "0" || p.Rows[0].Cells[5] != "visitor" {
		t.Fatalf("list = %+v, want one raw scan row", p)
	}
	found, err := tbl.List(ctx, Paging{Page: 1, Size: 20}, "192.0.2.5", Order{})
	if err != nil || found.Total != 1 {
		t.Errorf("search = %+v, err %v; want one match", found, err)
	}

	values := Values{
		"timestamp":  "2026-12-23 16:00",
		"consumed":   "1",
		"scanner_ip": "192.0.2.5",
		"client_ip":  "192.0.2.11",
		"type":       "vehicle",
		"data":       "VEHICLE-7",
	}
	if err := tbl.Create(ctx, values); err != nil {
		t.Fatalf("Create: %v", err)
	}
	var id int64
	if err := sqlDB.QueryRow(`SELECT id FROM scans WHERE data = 'VEHICLE-7'`).Scan(&id); err != nil {
		t.Fatalf("read created scan: %v", err)
	}
	loaded, err := tbl.Load(ctx, id)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded["consumed"] != "1" || loaded["type"] != "vehicle" {
		t.Errorf("Load = %v", loaded)
	}
	values["data"] = ""
	if err := tbl.Update(ctx, id, values); err != nil {
		t.Fatalf("Update with blank data: %v", err)
	}
	var updatedData string
	if err := sqlDB.QueryRow(`SELECT data FROM scans WHERE id = ?`, id).Scan(&updatedData); err != nil {
		t.Fatalf("read updated data: %v", err)
	}
	if updatedData != "" {
		t.Errorf("updated data = %q, want blank", updatedData)
	}
	if err := tbl.Delete(ctx, id); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := tbl.Delete(ctx, id); err != ErrNotFound {
		t.Errorf("second Delete = %v, want ErrNotFound", err)
	}

	bad := Values{"timestamp": "soon", "consumed": "0", "type": "order", "data": ""}
	err = tbl.Create(ctx, bad)
	fieldErrs, ok := err.(FieldErrors)
	if !ok {
		t.Fatalf("Create bad error = %v, want FieldErrors", err)
	}
	for _, field := range []string{"timestamp", "type"} {
		if _, ok := fieldErrs[field]; !ok {
			t.Errorf("field errors = %v, want one for %s", fieldErrs, field)
		}
	}
	if _, ok := fieldErrs["data"]; ok {
		t.Errorf("field errors = %v, want no data error for blank data", fieldErrs)
	}
	bad["consumed"] = "yes"
	if err := tbl.Create(ctx, bad); err == nil || err.Error() != "Consumed must be 0 or 1." {
		t.Errorf("Create bad consumed = %v, want the consumed message", err)
	}
}
