package web

import (
	"context"
	"database/sql"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"noticeboard/internal/localtime"
	"noticeboard/internal/settings"
	"noticeboard/internal/xrates"
)

const xratesPath = "/tables/xrates"

const fakeRatesBody = `{"base":"USD","rates":{"USD":1,"AUD":0.9,"CNY":0.2,"EUR":0.5,"JPY":0.01,"NZD":1.5}}`

// fakeRatesServer serves an Open Exchange Rates response and checks the request
// shape the updater uses.
func fakeRatesServer(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/latest.json" {
			t.Errorf("path = %q, want /latest.json", r.URL.Path)
		}
		if got := r.URL.Query().Get("app_id"); got != "test-app" {
			t.Errorf("app_id = %q, want test-app", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(ts.Close)
	return ts
}

// seedRates inserts the six rates the default settings need.
func seedRates(t *testing.T, sqlDB *sql.DB) {
	t.Helper()
	exec(t, sqlDB, `INSERT INTO xrates (updated_at, rate, currency_code) VALUES
		(strftime('%Y-%m-%d %H:%M','2024-06-01T14:05:00Z','localtime'), 1.0,  'USD'),
		(strftime('%Y-%m-%d %H:%M','2024-06-01T14:05:00Z','localtime'), 0.9,  'AUD'),
		(strftime('%Y-%m-%d %H:%M','2024-06-01T14:05:00Z','localtime'), 0.2,  'CNY'),
		(strftime('%Y-%m-%d %H:%M','2024-06-01T14:05:00Z','localtime'), 0.5,  'EUR'),
		(strftime('%Y-%m-%d %H:%M','2024-06-01T14:05:00Z','localtime'), 0.01, 'JPY'),
		(strftime('%Y-%m-%d %H:%M','2024-06-01T14:05:00Z','localtime'), 1.5,  'NZD')`)
}

func TestXratesPageShowsConfiguredRows(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedRates(t, sqlDB)

	rec := serve(h, httptest.NewRequest(http.MethodGet, "/apps/xrates", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`<title>Currency Exchange Rates</title>`,
		`data-testid="xrates"`,
		`<th>Currency</th><th>Rate</th><th>NZD</th>`,
		`data-currency="USD"`,
		`data-currency="AUD"`,
		`data-currency="CNY"`,
		`data-currency="EUR"`,
		`data-currency="JPY"`,
		`0.6667`, // 1 USD = 1.5 NZD
		`1.5000`, // and the reciprocal
	} {
		if !strings.Contains(body, want) {
			t.Errorf("xrates page missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, "No exchange rates available.") {
		t.Error("xrates page shows the empty message with rates present")
	}

	// Rows are sorted by currency code.
	last := -1
	for _, code := range []string{"AUD", "CNY", "EUR", "JPY", "USD"} {
		at := strings.Index(body, `data-currency="`+code+`"`)
		if at < 0 {
			t.Fatalf("row %s missing", code)
		}
		if at < last {
			t.Errorf("row %s is out of order", code)
		}
		last = at
	}
}

func TestXratesPagePollsAndUpdatesStatus(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedRates(t, sqlDB)

	full := serve(h, httptest.NewRequest(http.MethodGet, "/apps/xrates", nil))
	if full.Code != http.StatusOK {
		t.Fatalf("full page status = %d, want 200", full.Code)
	}
	fullBody := full.Body.String()
	for _, want := range []string{
		`<script src="/static/js/htmx.min.js" defer></script>`,
		`hx-get="/apps/xrates" hx-trigger="every 60s" hx-swap="outerHTML"`,
		`id="xrates-updated"`,
		`Rates updated at:`,
	} {
		if !strings.Contains(fullBody, want) {
			t.Errorf("full xrates page missing %q:\n%s", want, fullBody)
		}
	}
	if strings.Contains(fullBody, `hx-swap-oob="true"`) {
		t.Error("full page should not contain the out-of-band status element")
	}

	req := httptest.NewRequest(http.MethodGet, "/apps/xrates", nil)
	req.Header.Set("HX-Request", "true")
	rec := serve(h, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("fragment status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Vary"); got != "HX-Request" {
		t.Errorf("Vary = %q, want HX-Request", got)
	}
	fragment := rec.Body.String()
	for _, want := range []string{
		`id="xrates"`,
		`hx-get="/apps/xrates" hx-trigger="every 60s" hx-swap="outerHTML"`,
		`id="xrates-updated"`,
		`hx-swap-oob="true"`,
		`Rates updated at:`,
	} {
		if !strings.Contains(fragment, want) {
			t.Errorf("xrates fragment missing %q:\n%s", want, fragment)
		}
	}
	if strings.Contains(fragment, "<!DOCTYPE html>") {
		t.Error("fragment should not be a full page")
	}
}

func TestXratesPageEmpty(t *testing.T) {
	t.Parallel()
	h, _ := newTestServer(t)

	body := serve(h, httptest.NewRequest(http.MethodGet, "/apps/xrates", nil)).Body.String()
	if !strings.Contains(body, "No exchange rates available.") {
		t.Errorf("empty message missing:\n%s", body)
	}
}

func TestXratesPageShowsDashForMissingRate(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	exec(t, sqlDB, `INSERT INTO xrates (updated_at, rate, currency_code) VALUES
		(strftime('%Y-%m-%d %H:%M','2024-06-01T14:05:00Z','localtime'), 1.0, 'USD'),
		(strftime('%Y-%m-%d %H:%M','2024-06-01T14:05:00Z','localtime'), 1.5, 'NZD')`)

	body := serve(h, httptest.NewRequest(http.MethodGet, "/apps/xrates", nil)).Body.String()
	if !strings.Contains(body, `data-currency="AUD"`) || !strings.Contains(body, "—") {
		t.Errorf("missing AUD row or dash:\n%s", body)
	}
}

func TestUpdateNowUpdatesRates(t *testing.T) {
	t.Parallel()
	srv, sqlDB := newServer(t, nil)
	h := srv.Handler()
	c := adminSession(t, h, sqlDB)

	if err := settings.SetRatesKey(context.Background(), sqlDB, "test-app"); err != nil {
		t.Fatalf("SetRatesKey: %v", err)
	}
	fake := fakeRatesServer(t, http.StatusOK, fakeRatesBody)
	srv.rates = xrates.NewWithOptions(sqlDB, xrates.Options{
		BaseURL: fake.URL + "/",
		Now:     func() time.Time { return fixedNow },
	})

	form := validSettingsForm()
	form.Set("update_rates", "1")
	rec := serve(h, adminRequest(http.MethodPost, "/settings", form, c))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	wantUpdated := "Rates updated at " + localtime.Format(fixedNow)
	for _, want := range []string{
		`class="hint status-ok"`,
		wantUpdated,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("response missing %q:\n%s", want, body)
		}
	}
	if strings.Contains(body, `data-testid="rates-key-hint"`) {
		t.Error("the app ID hint should be hidden after setting a key")
	}

	if n := countRows(t, sqlDB, "xrates"); n != 6 {
		t.Errorf("xrates rows = %d, want 6", n)
	}
	var rate float64
	if err := sqlDB.QueryRow(`SELECT rate FROM xrates WHERE currency_code = 'NZD'`).Scan(&rate); err != nil {
		t.Fatalf("read NZD rate: %v", err)
	}
	if rate != 1.5 {
		t.Errorf("NZD rate = %v, want 1.5", rate)
	}

	page := serve(h, httptest.NewRequest(http.MethodGet, "/apps/xrates", nil)).Body.String()
	if !strings.Contains(page, `data-currency="USD"`) || !strings.Contains(page, "1.5000") {
		t.Errorf("xrates page does not show the fetched rates:\n%s", page)
	}
}

func TestUpdateNowWithoutKey(t *testing.T) {
	t.Parallel()
	srv, sqlDB := newServer(t, nil)
	h := srv.Handler()
	c := adminSession(t, h, sqlDB)

	form := validSettingsForm()
	form.Set("update_rates", "1")
	rec := serve(h, adminRequest(http.MethodPost, "/settings", form, c))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `class="hint status-error"`) ||
		!strings.Contains(body, "Rates update failed: no Open Exchange Rates app ID is set") {
		t.Errorf("failure status missing:\n%s", body)
	}
	if !strings.Contains(body, `data-testid="rates-key-hint"`) {
		t.Error("the app ID hint should be shown when no key is set")
	}
	if n := countRows(t, sqlDB, "xrates"); n != 0 {
		t.Errorf("xrates rows = %d, want 0", n)
	}
}

func TestUpdateNowReportsAPIFailure(t *testing.T) {
	t.Parallel()
	srv, sqlDB := newServer(t, nil)
	h := srv.Handler()
	c := adminSession(t, h, sqlDB)

	if err := settings.SetRatesKey(context.Background(), sqlDB, "test-app"); err != nil {
		t.Fatalf("SetRatesKey: %v", err)
	}
	fake := fakeRatesServer(t, http.StatusUnauthorized,
		`{"error":true,"status":401,"message":"invalid_app_id"}`)
	srv.rates = xrates.NewWithOptions(sqlDB, xrates.Options{BaseURL: fake.URL + "/"})

	form := validSettingsForm()
	form.Set("update_rates", "1")
	body := serve(h, adminRequest(http.MethodPost, "/settings", form, c)).Body.String()
	if !strings.Contains(body, "Rates update failed: Open Exchange Rates rejected the app ID") {
		t.Errorf("API failure status missing:\n%s", body)
	}
	if n := countRows(t, sqlDB, "xrates"); n != 0 {
		t.Errorf("xrates rows = %d, want 0", n)
	}
}

func TestXratesAdminTablePage(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	body := tableFullPage(t, h, c, xratesPath)
	for _, want := range []string{
		"<h1>xrates</h1>",
		"No records yet.",
		`data-testid="menu-xrates-table"`,
		`aria-current="page">xrates</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("xrates table page missing %q:\n%s", want, body)
		}
	}

	form := url.Values{
		"updated_at":    {localStamp("2024-06-01T14:05:00Z")},
		"rate":          {"1.5"},
		"currency_code": {"NZD"},
	}
	rec := serve(h, adminRequest(http.MethodPost, xratesPath, form, c))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("create status = %d, want 204:\n%s", rec.Code, rec.Body.String())
	}
	body = tableBody(t, h, c, rec.Header().Get("HX-Redirect"))
	if !strings.Contains(body, "<td>NZD</td>") || !strings.Contains(body, "<td>1.5</td>") {
		t.Errorf("created record missing from grid:\n%s", body)
	}
	for _, want := range []string{">id</a>", ">updated_at</a>", ">rate</a>", ">currency_code <span"} {
		if !strings.Contains(body, want) {
			t.Errorf("created grid missing %q:\n%s", want, body)
		}
	}

	var id int64
	if err := sqlDB.QueryRow(`SELECT id FROM xrates WHERE currency_code = 'NZD'`).Scan(&id); err != nil {
		t.Fatalf("read created id: %v", err)
	}

	editPath := xratesPath + "/" + strconv.FormatInt(id, 10) + "?page=1"
	edit := tableBody(t, h, c, editPath)
	if !strings.Contains(edit, `value="1.5"`) || !strings.Contains(edit, `value="NZD"`) {
		t.Errorf("edit form does not show the stored values:\n%s", edit)
	}

	form.Set("rate", "2.5")
	if rec := serve(h, adminRequest(http.MethodPost, xratesPath+"/"+strconv.FormatInt(id, 10)+"?page=1", form, c)); rec.Code != http.StatusNoContent {
		t.Fatalf("update status = %d, want 204:\n%s", rec.Code, rec.Body.String())
	}
	var rate float64
	if err := sqlDB.QueryRow(`SELECT rate FROM xrates WHERE id = ?`, id).Scan(&rate); err != nil {
		t.Fatalf("read updated rate: %v", err)
	}
	if rate != 2.5 {
		t.Errorf("stored rate = %v, want 2.5", rate)
	}

	if rec := serve(h, adminRequest(http.MethodDelete, xratesPath+"/"+strconv.FormatInt(id, 10)+"?page=1", nil, c)); rec.Code != http.StatusOK {
		t.Fatalf("delete status = %d, want 200", rec.Code)
	}
	if n := countRows(t, sqlDB, "xrates"); n != 0 {
		t.Errorf("xrates rows = %d after delete, want 0", n)
	}
}

// TestXratesTableAcceptsTypedDateAndTime checks that a form accepts a date and
// time in one of the typed forms and stores the canonical form.
func TestXratesTableAcceptsTypedDateAndTime(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	form := url.Values{
		"updated_at":    {"09/12/2026 1:5"},
		"rate":          {"1.5"},
		"currency_code": {"NZD"},
	}
	rec := serve(h, adminRequest(http.MethodPost, xratesPath, form, c))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("create status = %d, want 204:\n%s", rec.Code, rec.Body.String())
	}
	if body := tableBody(t, h, c, rec.Header().Get("HX-Redirect")); !strings.Contains(body, "<td>2026-12-09 01:05</td>") {
		t.Errorf("canonical updated_at missing from the grid:\n%s", body)
	}

	var stored string
	if err := sqlDB.QueryRow(`SELECT updated_at FROM xrates WHERE currency_code = 'NZD'`).Scan(&stored); err != nil {
		t.Fatalf("read stored updated_at: %v", err)
	}
	if stored != "2026-12-09 01:05" {
		t.Errorf("stored updated_at = %q, want the canonical form", stored)
	}
}

// TestUpdateNowUsesLocalTimeZone checks that a saved local time zone is used for
// the fetched timestamps and the status line.
func TestUpdateNowUsesLocalTimeZone(t *testing.T) {
	t.Parallel()
	srv, sqlDB := newServer(t, nil)
	h := srv.Handler()
	c := adminSession(t, h, sqlDB)

	if err := settings.SetRatesKey(context.Background(), sqlDB, "test-app"); err != nil {
		t.Fatalf("SetRatesKey: %v", err)
	}
	fake := fakeRatesServer(t, http.StatusOK, fakeRatesBody)
	srv.rates = xrates.NewWithOptions(sqlDB, xrates.Options{
		BaseURL: fake.URL + "/",
		Now:     func() time.Time { return fixedNow },
	})

	form := validSettingsForm()
	form.Set("local_timezone", "America/New_York")
	form.Set("update_rates", "1")
	rec := serve(h, adminRequest(http.MethodPost, "/settings", form, c))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}

	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	want := "Rates updated at " + localtime.FormatIn(fixedNow, ny)
	if !strings.Contains(rec.Body.String(), want) {
		t.Errorf("response missing %q:\n%s", want, rec.Body.String())
	}
	var stored string
	if err := sqlDB.QueryRow(`SELECT updated_at FROM xrates LIMIT 1`).Scan(&stored); err != nil {
		t.Fatalf("read stored updated_at: %v", err)
	}
	if wantStored := localtime.FormatIn(fixedNow, ny); stored != wantStored {
		t.Errorf("stored updated_at = %q, want %q", stored, wantStored)
	}
}
