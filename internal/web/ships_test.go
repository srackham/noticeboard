package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"noticeboard/internal/localtime"
	"noticeboard/internal/ships"
)

const shipsPath = "/admin/tables/ships"

// fakeShipsFeed is a short copy of the shipping CSV feed, with its section
// title, header row, trailing commas and unquoted port commas.
const fakeShipsFeed = `In Port
Date,Vessel Name,IMO,Arrives,Departs,Berth,Agent,Cargo,Last Port,Next Port,
05/12/2026 17:56,KORIMAKO,9557161,07/10/2026 13:55,31/01/2027 23:59,05,Port of Tauranga Limited,-,TAURANGA,TAURANGA,
05/12/2026 17:56,TAIHUA STAR,9384851,08/12/2026 14:05,13/12/2026 17:00,08,Wilhelmsen Port Services,General Cargo,BINTULU, SARAWAK,NAPIER,
`

// fakeShipsServer serves a shipping CSV response.
func fakeShipsServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(ts.Close)
	return ts
}

func TestUpdateShipsNowDownloads(t *testing.T) {
	t.Parallel()
	srv, sqlDB := newServer(t, nil)
	h := srv.Handler()
	c := adminSession(t, h, sqlDB)

	fake := fakeShipsServer(t, http.StatusOK, fakeShipsFeed)
	srv.ships = ships.NewWithOptions(sqlDB, ships.Options{URL: fake.URL})

	form := validSettingsForm()
	form.Set("update_ships", "1")
	rec := serve(h, adminRequest(http.MethodPost, "/admin/settings", form, c))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	updated := time.Date(2026, time.December, 5, 4, 56, 0, 0, time.UTC) // 17:56 NZDT
	wantUpdated := "Ships updated at " + localtime.Format(updated)
	for _, want := range []string{
		`class="hint status-ok"`,
		wantUpdated,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("response missing %q:\n%s", want, body)
		}
	}

	if n := countRows(t, sqlDB, "ships"); n != 2 {
		t.Errorf("ships rows = %d, want 2", n)
	}
	body = tableFullPage(t, h, c, shipsPath)
	for _, want := range []string{
		"KORIMAKO",
		"BINTULU, SARAWAK",
		`data-testid="menu-ships-table" aria-current="page"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("ships table page missing %q", want)
		}
	}
}

func TestShipsNewFormAllowsBlankFields(t *testing.T) {
	t.Parallel()
	srv, sqlDB := newServer(t, nil)
	h := srv.Handler()
	c := adminSession(t, h, sqlDB)

	rec := serve(h, withCookie(httptest.NewRequest(http.MethodGet, shipsPath+"/new", nil), c))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `id="field-arrives_at" name="arrives_at" type="text" value=""`) {
		t.Error("the new ship form has no arrives_at input")
	}
	if strings.Contains(body, `id="field-arrives_at" name="arrives_at" type="text" value="" required`) {
		t.Error("arrives_at must not be required: the feed may leave it blank")
	}
	if !strings.Contains(body, `id="field-ship_name" name="ship_name" type="text" value="" required`) {
		t.Error("ship_name must be required")
	}
}

func TestUpdateShipsFailureReportsStatus(t *testing.T) {
	t.Parallel()
	srv, sqlDB := newServer(t, nil)
	h := srv.Handler()
	c := adminSession(t, h, sqlDB)

	fake := fakeShipsServer(t, http.StatusInternalServerError, "boom")
	srv.ships = ships.NewWithOptions(sqlDB, ships.Options{URL: fake.URL})

	form := validSettingsForm()
	form.Set("update_ships", "1")
	rec := serve(h, adminRequest(http.MethodPost, "/admin/settings", form, c))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, want := range []string{`class="hint status-error"`, "Ships update failed:"} {
		if !strings.Contains(body, want) {
			t.Errorf("response missing %q:\n%s", want, body)
		}
	}
	if n := countRows(t, sqlDB, "ships"); n != 0 {
		t.Errorf("ships rows = %d, want none after a failed download", n)
	}
}

// TestUpdateShipsNowUsesLocalTimeZone checks that a saved local time zone is used
// for the converted feed times and the status line.
func TestUpdateShipsNowUsesLocalTimeZone(t *testing.T) {
	t.Parallel()
	srv, sqlDB := newServer(t, nil)
	h := srv.Handler()
	c := adminSession(t, h, sqlDB)

	fake := fakeShipsServer(t, http.StatusOK, fakeShipsFeed)
	srv.ships = ships.NewWithOptions(sqlDB, ships.Options{URL: fake.URL})

	form := validSettingsForm()
	form.Set("local_timezone", "America/New_York")
	form.Set("update_ships", "1")
	rec := serve(h, adminRequest(http.MethodPost, "/admin/settings", form, c))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}

	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	updated := time.Date(2026, time.December, 5, 4, 56, 0, 0, time.UTC) // 17:56 NZDT
	want := "Ships updated at " + localtime.FormatIn(updated, ny)
	if !strings.Contains(rec.Body.String(), want) {
		t.Errorf("response missing %q:\n%s", want, rec.Body.String())
	}
	var stored string
	if err := sqlDB.QueryRow(`SELECT updated_at FROM ships LIMIT 1`).Scan(&stored); err != nil {
		t.Fatalf("read stored updated_at: %v", err)
	}
	if wantStored := localtime.FormatIn(updated, ny); stored != wantStored {
		t.Errorf("stored updated_at = %q, want %q", stored, wantStored)
	}
}
