package ships

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"noticeboard/internal/db"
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

func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	sqlDB, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	return sqlDB
}

func sampleValues() Values {
	return Values{
		UpdatedAt: localStamp("2026-12-05T04:56:00Z"),
		ShipName:  "KORIMAKO",
		IMO:       "9557161",
		ArrivesAt: localStamp("2026-10-07T00:55:00Z"),
		DepartsAt: localStamp("2027-01-31T10:59:00Z"),
		Berth:     "05",
		Agent:     "Port of Tauranga Limited",
		Cargo:     "-",
		LastPort:  "TAURANGA",
		NextPort:  "TAURANGA",
	}
}

func shipFromValues(v Values) Ship {
	return Ship{
		UpdatedAt: v.UpdatedAt, ShipName: v.ShipName, IMO: v.IMO,
		ArrivesAt: v.ArrivesAt, DepartsAt: v.DepartsAt, Berth: v.Berth,
		Agent: v.Agent, Cargo: v.Cargo, LastPort: v.LastPort, NextPort: v.NextPort,
	}
}

func TestReplaceAndListPage(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()

	if err := Create(ctx, sqlDB, sampleValues()); err != nil {
		t.Fatalf("seed Create: %v", err)
	}

	rows := []Ship{
		shipFromValues(sampleValues()),
		func() Ship { s := shipFromValues(sampleValues()); s.ShipName = "KOTA LESTARI"; return s }(),
		func() Ship { s := shipFromValues(sampleValues()); s.ShipName = "ELBE"; return s }(),
	}
	if err := Replace(ctx, sqlDB, rows); err != nil {
		t.Fatalf("Replace: %v", err)
	}

	page, err := ListPage(ctx, sqlDB, 1, 2, "", "", false)
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	if page.Total != 3 || page.Pages != 2 || page.Number != 1 || page.Offset != 0 {
		t.Errorf("page = %+v, want total 3, pages 2, number 1", page)
	}
	if len(page.Ships) != 2 || page.Ships[0].ShipName != "KORIMAKO" || page.Ships[1].ShipName != "KOTA LESTARI" {
		t.Errorf("page 1 = %+v, want the first two ships in feed order", page.Ships)
	}
	if page.Ships[0].ID >= page.Ships[1].ID {
		t.Errorf("IDs = %d, %d; want feed order", page.Ships[0].ID, page.Ships[1].ID)
	}

	page, err = ListPage(ctx, sqlDB, 2, 2, "ELBE", "", false)
	if err != nil {
		t.Fatalf("ListPage search: %v", err)
	}
	if page.Total != 1 || len(page.Ships) != 1 || page.Ships[0].ShipName != "ELBE" {
		t.Errorf("search page = %+v, want only ELBE", page)
	}

	got, err := Get(ctx, sqlDB, page.Ships[0].ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got != page.Ships[0] {
		t.Errorf("Get = %+v, want %+v", got, page.Ships[0])
	}
}

func TestListPageDefaultOrderByArrivesAt(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()

	for _, tc := range []struct {
		name    string
		arrives string
	}{
		{"MIDDLE", localStamp("2026-10-07T00:55:00Z")},
		{"LATER", localStamp("2026-10-10T00:55:00Z")},
		{"EARLIER", localStamp("2026-10-02T00:55:00Z")},
	} {
		v := sampleValues()
		v.ShipName = tc.name
		v.ArrivesAt = tc.arrives
		if err := Create(ctx, sqlDB, v); err != nil {
			t.Fatalf("Create %s: %v", tc.name, err)
		}
	}

	page, err := ListPage(ctx, sqlDB, 1, 10, "", "", false)
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	if len(page.Ships) != 3 {
		t.Fatalf("ships = %d, want 3", len(page.Ships))
	}
	want := []string{"EARLIER", "MIDDLE", "LATER"}
	for i, name := range want {
		if page.Ships[i].ShipName != name {
			t.Errorf("ship %d = %q, want %q", i, page.Ships[i].ShipName, name)
		}
	}
}

func TestReplaceKeepsPreviousRowsOnFailure(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()

	if err := Create(ctx, sqlDB, sampleValues()); err != nil {
		t.Fatalf("Create: %v", err)
	}
	bad := shipFromValues(sampleValues())
	bad.UpdatedAt = "" // violates the CHECK constraint
	if err := Replace(ctx, sqlDB, []Ship{bad}); err == nil {
		t.Fatal("Replace accepted an empty updated_at")
	}

	page, err := ListPage(ctx, sqlDB, 1, 10, "", "", false)
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	if page.Total != 1 {
		t.Errorf("rows after a failed Replace = %d, want the previous 1", page.Total)
	}
}

func TestCreateUpdateDelete(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()

	v := sampleValues()
	if err := Create(ctx, sqlDB, v); err != nil {
		t.Fatalf("Create: %v", err)
	}
	page, err := ListPage(ctx, sqlDB, 1, 10, "KORIMAKO", "", false)
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	id := page.Ships[0].ID

	v.ShipName = "KORIMAKO II"
	v.NextPort = ""
	if err := Update(ctx, sqlDB, id, v); err != nil {
		t.Fatalf("Update: %v", err)
	}
	got, err := Get(ctx, sqlDB, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ShipName != "KORIMAKO II" || got.NextPort != "" {
		t.Errorf("updated ship = %+v, want the new name and a blank next port", got)
	}

	if err := Delete(ctx, sqlDB, id); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := Get(ctx, sqlDB, id); err != ErrNotFound {
		t.Errorf("Get after Delete error = %v, want ErrNotFound", err)
	}
	if err := Delete(ctx, sqlDB, id); err != ErrNotFound {
		t.Errorf("second Delete error = %v, want ErrNotFound", err)
	}
	if err := Update(ctx, sqlDB, id, v); err != ErrNotFound {
		t.Errorf("Update after Delete error = %v, want ErrNotFound", err)
	}
}

func TestValidateValues(t *testing.T) {
	tests := []struct {
		name      string
		mutate    func(*Values)
		wantField string
	}{
		{name: "updated at empty", mutate: func(v *Values) { v.UpdatedAt = " " }, wantField: "updated_at"},
		{name: "updated at not a date and time", mutate: func(v *Values) { v.UpdatedAt = "yesterday" }, wantField: "updated_at"},
		{name: "ship name empty", mutate: func(v *Values) { v.ShipName = "" }, wantField: "ship_name"},
		{name: "arrives not a local time", mutate: func(v *Values) { v.ArrivesAt = "yesterday" }, wantField: "arrives_at"},
		{name: "departs not a local time", mutate: func(v *Values) { v.DepartsAt = "later" }, wantField: "departs_at"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := sampleValues()
			tt.mutate(&v)
			_, errs := validateValues(v, time.Local)
			if _, ok := errs[tt.wantField]; !ok {
				t.Errorf("errors = %v, want an error for %s", errs, tt.wantField)
			}
		})
	}

	v := sampleValues()
	v.ArrivesAt = ""
	v.DepartsAt = ""
	if _, errs := validateValues(v, time.Local); len(errs) > 0 {
		t.Errorf("blank times were rejected: %v", errs)
	}
}

func TestListPageSearchEscapesWildcards(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()
	rows := []Ship{
		func() Ship { s := shipFromValues(sampleValues()); s.Agent = "100% Marine"; return s }(),
		func() Ship { s := shipFromValues(sampleValues()); s.Agent = "1000 Marine"; return s }(),
	}
	if err := Replace(ctx, sqlDB, rows); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	page, err := ListPage(ctx, sqlDB, 1, 10, "100%", "", false)
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	if page.Total != 1 || page.Ships[0].Agent != "100% Marine" {
		t.Errorf("search 100%% = %+v, want only the literal match", page)
	}
}

func TestListPageOrdersByColumn(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()

	rows := []Ship{
		shipFromValues(sampleValues()),
		func() Ship { s := shipFromValues(sampleValues()); s.ShipName = "KOTA LESTARI"; return s }(),
		func() Ship { s := shipFromValues(sampleValues()); s.ShipName = "ELBE"; return s }(),
	}
	if err := Replace(ctx, sqlDB, rows); err != nil {
		t.Fatalf("Replace: %v", err)
	}

	page, err := ListPage(ctx, sqlDB, 1, 10, "", "ship_name", true)
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	want := []string{"KOTA LESTARI", "KORIMAKO", "ELBE"}
	for i, name := range want {
		if page.Ships[i].ShipName != name {
			t.Fatalf("ship_name descending = %+v, want %v", page.Ships, want)
		}
	}
}

func TestCreateAcceptsTypedDateAndTimes(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()

	v := sampleValues()
	v.UpdatedAt = "2026-12-5 1:5"
	v.ArrivesAt = "2026-10-7 0:55"
	v.DepartsAt = "31/1/2027 10:59"
	if err := Create(ctx, sqlDB, v); err != nil {
		t.Fatalf("Create: %v", err)
	}

	page, err := ListPage(ctx, sqlDB, 1, 10, "", "", false)
	if err != nil {
		t.Fatalf("ListPage: %v", err)
	}
	got := page.Ships[0]
	if got.UpdatedAt != "2026-12-05 01:05" || got.ArrivesAt != "2026-10-07 00:55" || got.DepartsAt != "2027-01-31 10:59" {
		t.Errorf("stored times = %q, %q, %q; want the canonical forms",
			got.UpdatedAt, got.ArrivesAt, got.DepartsAt)
	}
}
