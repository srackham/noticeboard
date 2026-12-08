package admintable

import (
	"database/sql"
	"slices"
	"testing"

	"noticeboard/internal/localtime"
)

// insertShip adds a row directly, so the adapter tests start from known data.
func insertShip(t *testing.T, sqlDB *sql.DB, name, lastPort, nextPort string) {
	t.Helper()
	if _, err := sqlDB.Exec(`INSERT INTO ships
			(updated_at, ship_name, imo, arrives_at, departs_at, berth, agent, cargo, last_port, next_port)
		VALUES (?, ?, '9557161', ?, ?, '05', 'Port of Tauranga Limited', '-', ?, ?)`,
		localStamp("2026-12-05T04:56:00Z"), name, localStamp("2026-10-07T00:55:00Z"),
		localStamp("2027-01-31T10:59:00Z"), lastPort, nextPort); err != nil {
		t.Fatalf("insert ship %s: %v", name, err)
	}
}

func TestShipsShape(t *testing.T) {
	tbl := NewShips(newTestDB(t))
	if tbl.Slug() != "ships" || tbl.Title() != "Ships" {
		t.Errorf("Slug/Title = %q/%q", tbl.Slug(), tbl.Title())
	}
	want := []string{
		"id", "updated_at", "ship_name", "imo", "arrives_at", "departs_at",
		"berth", "agent", "cargo", "last_port", "next_port",
	}
	if got := tbl.Columns(); !slices.Equal(got, want) {
		t.Errorf("columns = %v, want %v", got, want)
	}

	names := make([]string, len(tbl.Fields()))
	for i, f := range tbl.Fields() {
		names[i] = f.Name
	}
	if got, want := names, want[1:]; !slices.Equal(got, want) {
		t.Errorf("fields = %v, want %v", got, want)
	}

	// Only the feed time and the vessel name are mandatory; every other value
	// can be blank.
	for _, f := range tbl.Fields() {
		mandatory := f.Name == "updated_at" || f.Name == "ship_name"
		if f.Optional == mandatory {
			t.Errorf("field %s Optional = %v, want %v", f.Name, f.Optional, !mandatory)
		}
	}
}

func TestShipsDefaults(t *testing.T) {
	tbl := NewShips(newTestDB(t))
	values, err := tbl.Defaults(t.Context())
	if err != nil {
		t.Fatalf("Defaults: %v", err)
	}
	if _, err := localtime.Parse(values["updated_at"]); err != nil {
		t.Errorf("default updated_at = %q, want a local time: %v", values["updated_at"], err)
	}
}

func TestShipsListAndSearch(t *testing.T) {
	sqlDB := newTestDB(t)
	tbl := NewShips(sqlDB)
	insertShip(t, sqlDB, "KORIMAKO", "TAURANGA", "TAURANGA")
	insertShip(t, sqlDB, "KOTA LESTARI", "AUCKLAND", "HONG KONG")
	insertShip(t, sqlDB, "ELBE", "TAURANGA", "TAURANGA")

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
	if p.Rows[0].Cells[2] != "KORIMAKO" || p.Rows[1].Cells[2] != "KOTA LESTARI" {
		t.Errorf("page 1 = %v, want feed order", p.Rows)
	}
	if len(p.Rows[0].Cells) != len(tbl.Columns()) {
		t.Errorf("cells = %d, want one per column", len(p.Rows[0].Cells))
	}

	found, err := tbl.List(t.Context(), Paging{Page: 1, Size: 20}, "HONG KONG", Order{})
	if err != nil {
		t.Fatalf("List search: %v", err)
	}
	if found.Total != 1 || len(found.Rows) != 1 || found.Rows[0].Cells[2] != "KOTA LESTARI" {
		t.Errorf("search = %+v, want only KOTA LESTARI", found)
	}

	none, err := tbl.List(t.Context(), Paging{Page: 1, Size: 20}, "Nowhere", Order{})
	if err != nil {
		t.Fatalf("List no match: %v", err)
	}
	if none.Total != 0 || len(none.Rows) != 0 || none.Pages != 1 {
		t.Errorf("no match = %+v, want page 1 of 1 with no rows", none)
	}
}

func TestShipsLoad(t *testing.T) {
	sqlDB := newTestDB(t)
	tbl := NewShips(sqlDB)
	insertShip(t, sqlDB, "KORIMAKO", "TAURANGA", "TAURANGA")

	p, err := tbl.List(t.Context(), Paging{Page: 1, Size: 20}, "", Order{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	values, err := tbl.Load(t.Context(), p.Rows[0].ID)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Values{
		"updated_at": localStamp("2026-12-05T04:56:00Z"),
		"ship_name":  "KORIMAKO",
		"imo":        "9557161",
		"arrives_at": localStamp("2026-10-07T00:55:00Z"),
		"departs_at": localStamp("2027-01-31T10:59:00Z"),
		"berth":      "05",
		"agent":      "Port of Tauranga Limited",
		"cargo":      "-",
		"last_port":  "TAURANGA",
		"next_port":  "TAURANGA",
	}
	for name, v := range want {
		if values[name] != v {
			t.Errorf("Load[%s] = %q, want %q", name, values[name], v)
		}
	}

	if _, err := tbl.Load(t.Context(), 999999); err != ErrNotFound {
		t.Errorf("Load unknown = %v, want ErrNotFound", err)
	}
}

func TestShipsCreateUpdateDelete(t *testing.T) {
	sqlDB := newTestDB(t)
	tbl := NewShips(sqlDB)
	ctx := t.Context()

	values := Values{
		"updated_at": localStamp("2026-12-05T04:56:00Z"),
		"ship_name":  " KORIMAKO ",
		"imo":        "9557161",
		"arrives_at": localStamp("2026-10-07T00:55:00Z"),
		"departs_at": localStamp("2027-01-31T10:59:00Z"),
		"berth":      "05",
		"agent":      "Port of Tauranga Limited",
		"cargo":      "-",
		"last_port":  "TAURANGA",
		"next_port":  "TAURANGA",
	}
	if err := tbl.Create(ctx, values); err != nil {
		t.Fatalf("Create: %v", err)
	}
	var id int64
	var name string
	if err := sqlDB.QueryRow(`SELECT id, ship_name FROM ships`).Scan(&id, &name); err != nil {
		t.Fatalf("read created ship: %v", err)
	}
	if name != "KORIMAKO" {
		t.Errorf("created ship name = %q, want the trimmed KORIMAKO", name)
	}

	values["ship_name"] = "KORIMAKO II"
	values["next_port"] = ""
	if err := tbl.Update(ctx, id, values); err != nil {
		t.Fatalf("Update: %v", err)
	}
	var next string
	if err := sqlDB.QueryRow(`SELECT ship_name, next_port FROM ships WHERE id = ?`, id).Scan(&name, &next); err != nil {
		t.Fatalf("read updated ship: %v", err)
	}
	if name != "KORIMAKO II" || next != "" {
		t.Errorf("updated ship = %q, %q; want the new name and a blank next port", name, next)
	}

	if err := tbl.Delete(ctx, id); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := tbl.Delete(ctx, id); err != ErrNotFound {
		t.Errorf("second Delete = %v, want ErrNotFound", err)
	}
}

func TestShipsCreateValidation(t *testing.T) {
	tbl := NewShips(newTestDB(t))
	ctx := t.Context()

	tests := []struct {
		name      string
		values    Values
		wantField string
	}{
		{
			name: "updated at not a local time",
			values: Values{
				"updated_at": "soon", "ship_name": "KORIMAKO",
			},
			wantField: "updated_at",
		},
		{
			name: "ship name missing",
			values: Values{
				"updated_at": localStamp("2026-12-05T04:56:00Z"), "ship_name": " ",
			},
			wantField: "ship_name",
		},
		{
			name: "arrives at not a local time",
			values: Values{
				"updated_at": localStamp("2026-12-05T04:56:00Z"), "ship_name": "KORIMAKO", "arrives_at": "later",
			},
			wantField: "arrives_at",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tbl.Create(ctx, tt.values)
			fieldErrs, ok := err.(FieldErrors)
			if !ok {
				t.Fatalf("Create error = %v, want FieldErrors", err)
			}
			if _, ok := fieldErrs[tt.wantField]; !ok {
				t.Errorf("field errors = %v, want one for %s", fieldErrs, tt.wantField)
			}
		})
	}
}
