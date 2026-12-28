package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"noticeboard/internal/admintable"
	"noticeboard/internal/auditlog"
)

// The URL prefix of the table page used by the tests.
const clocksPath = "/tables/clocks"

// tableBody fetches a table page as the admin browser would.
func tableBody(t *testing.T, h http.Handler, c *http.Cookie, path string) string {
	t.Helper()
	req := withCookie(httptest.NewRequest(http.MethodGet, path, nil), c)
	req.Header.Set("HX-Request", "true")
	rec := serve(h, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: status = %d, want 200:\n%s", path, rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

// tableFullPage fetches a table page as a normal browser request.
func tableFullPage(t *testing.T, h http.Handler, c *http.Cookie, path string) string {
	t.Helper()
	rec := serve(h, withCookie(httptest.NewRequest(http.MethodGet, path, nil), c))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: status = %d, want 200:\n%s", path, rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

// setPageSize stores the rows per page through the settings form.
func setPageSize(t *testing.T, h http.Handler, c *http.Cookie, size string) {
	t.Helper()
	form := validSettingsForm()
	form.Set("table_page_size", size)
	if rec := serve(h, adminRequest(http.MethodPost, "/settings", form, c)); rec.Code != http.StatusOK {
		t.Fatalf("set page size: status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
}

func TestTablePageShowsRawColumns(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	body := tableFullPage(t, h, c, clocksPath)
	for _, want := range []string{
		"<!DOCTYPE html>",
		`>id</a>`,
		`>label</a>`,
		`>timezone</a>`,
		`>enabled</a>`,
		`>sort <span class="sort-arrow" aria-hidden="true">▼</span></a>`,
		"<th>Actions</th>",
		"Showing 1–9 of 9 records.",
		"Page 1 of 1",
		`href="` + clocksPath + `/new?page=1"`,
		`>Open</a>`,
		`href="/settings"`,
		`data-idle-timeout="900"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("table page missing %q", want)
		}
	}
	if n := strings.Count(body, `data-testid="table-row"`); n != 9 {
		t.Errorf("rows = %d, want 9", n)
	}
	// Actions is the leading column.
	actionsAt := strings.Index(body, "<th>Actions</th>")
	idAt := strings.Index(body, `>id</a>`)
	if actionsAt < 0 || idAt < 0 || actionsAt > idAt {
		t.Errorf("Actions header should come before the data columns")
	}
	// The seed's first row is shown with its raw values.
	row := `<td>1</td><td>UTC</td><td>UTC</td><td>1</td><td>10</td>`
	if !strings.Contains(body, row) {
		t.Errorf("raw UTC row %q missing:\n%s", row, body)
	}
	// Only Open and Delete are offered per row.
	if strings.Contains(body, ">Edit</button>") || strings.Contains(body, ">Up<") ||
		strings.Contains(body, ">Disable<") || strings.Contains(body, ">Enable<") {
		t.Error("row actions should be Open and Delete only")
	}
	if !strings.Contains(body, `hx-confirm="Delete record 1?"`) {
		t.Error("Delete should confirm by record ID")
	}
}

func TestTablePageFragmentAndVary(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	req := withCookie(httptest.NewRequest(http.MethodGet, clocksPath, nil), c)
	req.Header.Set("HX-Request", "true")
	rec := serve(h, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Vary"); got != "HX-Request" {
		t.Errorf("Vary = %q, want HX-Request", got)
	}
	body := rec.Body.String()
	if strings.Contains(body, "<!DOCTYPE html>") {
		t.Error("fragment should not be a full page")
	}
	if !strings.Contains(body, `id="table-grid"`) {
		t.Error("fragment should contain the grid")
	}
}

func TestTablePageSizeComesFromSettings(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	setPageSize(t, h, c, "5")
	body := tableBody(t, h, c, clocksPath)
	if n := strings.Count(body, `data-testid="table-row"`); n != 5 {
		t.Errorf("rows = %d, want 5 (the page size setting)", n)
	}
	if !strings.Contains(body, "Showing 1–5 of 9 records.") || !strings.Contains(body, "Page 1 of 2") {
		t.Errorf("count or pager wrong:\n%s", body)
	}

	second := tableBody(t, h, c, clocksPath+"?page=2")
	if n := strings.Count(second, `data-testid="table-row"`); n != 4 {
		t.Errorf("page 2 rows = %d, want 4", n)
	}
	if !strings.Contains(second, "Showing 6–9 of 9 records.") || !strings.Contains(second, "Page 2 of 2") {
		t.Errorf("page 2 count or pager wrong:\n%s", second)
	}

	// A new size applies on the next request.
	setPageSize(t, h, c, "10")
	if n := strings.Count(tableBody(t, h, c, clocksPath), `data-testid="table-row"`); n != 9 {
		t.Errorf("rows after size 10 = %d, want 9", n)
	}
}

func TestTablePageParsing(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	setPageSize(t, h, c, "5")

	for _, bad := range []string{"0", "-1", "abc", "1.5"} {
		rec := serve(h, withCookie(httptest.NewRequest(http.MethodGet, clocksPath+"?page="+bad, nil), c))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("page=%s: status = %d, want 400", bad, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "page must be a positive whole number") {
			t.Errorf("page=%s: message missing:\n%s", bad, rec.Body.String())
		}
	}

	// A page past the end shows the last page.
	body := tableBody(t, h, c, clocksPath+"?page=99")
	if !strings.Contains(body, "Page 2 of 2") || !strings.Contains(body, "Showing 6–9 of 9 records.") {
		t.Errorf("clamped page wrong:\n%s", body)
	}
}

func TestTablePageEmpty(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	exec(t, sqlDB, `DELETE FROM clocks`)

	body := tableBody(t, h, c, clocksPath)
	if !strings.Contains(body, "No records yet.") {
		t.Errorf("empty message missing:\n%s", body)
	}
	if strings.Contains(body, `data-testid="pager"`) {
		t.Error("empty table should show no pager")
	}
	if !strings.Contains(tableFullPage(t, h, c, clocksPath), `href="`+clocksPath+`/new?page=1"`) {
		t.Error("Add record should still be offered")
	}
}

func TestTableNewFormDefaults(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	body := tableFullPage(t, h, c, clocksPath+"/new")
	for _, want := range []string{
		`hx-post="` + clocksPath + `?page=1"`,
		`name="label"`,
		`name="timezone"`,
		`name="enabled" type="text" value="1"`,
		`name="sort" type="text" value="91"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("new form missing %q:\n%s", want, body)
		}
	}
}

func TestTableRecordPageDetails(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	id := clockID(t, sqlDB, "UTC")

	newBody := tableFullPage(t, h, c, clocksPath+"/new?page=2&q=Asia&sort=label")
	for _, want := range []string{
		`<title>New clocks record · Noticeboard</title>`,
		`<h1>New clocks record</h1>`,
		`id="field-id" type="text" value="" placeholder="Assigned on save" readonly>`,
		`<p class="hint">Assigned when the record is saved</p>`,
		`hx-post="` + clocksPath + `?page=2&amp;q=Asia&amp;sort=label"`,
		`<button type="submit">Save</button>`,
		`<a class="button" href="` + clocksPath + `?page=2&amp;q=Asia&amp;sort=label">Cancel</a>`,
	} {
		if !strings.Contains(newBody, want) {
			t.Errorf("new record page missing %q:\n%s", want, newBody)
		}
	}
	if strings.Contains(newBody, "<h3>") {
		t.Error("the record form must not have an h3 heading")
	}
	if strings.Index(newBody, `for="field-id"`) > strings.Index(newBody, `for="field-label"`) {
		t.Error("Record ID should be the first form field")
	}
	if strings.Contains(newBody, `name="id"`) {
		t.Error("Record ID must not be submitted with the form")
	}

	recordBody := tableFullPage(t, h, c, clocksPath+"/"+id+"?page=2&q=Asia&sort=label")
	for _, want := range []string{
		`<title>clocks record ` + id + ` · Noticeboard</title>`,
		`<h1>clocks record ` + id + `</h1>`,
		`id="field-id" type="text" value="` + id + `" readonly>`,
		`<p class="hint">Unique record identifier</p>`,
		`hx-post="` + clocksPath + `/` + id + `?page=2&amp;q=Asia&amp;sort=label"`,
		`<button type="submit">Save</button>`,
		`<a class="button" href="` + clocksPath + `?page=2&amp;q=Asia&amp;sort=label">Close</a>`,
	} {
		if !strings.Contains(recordBody, want) {
			t.Errorf("record page missing %q:\n%s", want, recordBody)
		}
	}
	if strings.Contains(recordBody, "<h3>") {
		t.Error("the record form must not have an h3 heading")
	}
	if strings.Index(recordBody, `for="field-id"`) > strings.Index(recordBody, `for="field-label"`) {
		t.Error("Record ID should be the first form field")
	}
}

func TestTableCreate(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	form := url.Values{
		"label":    {"Honolulu"},
		"timezone": {"Pacific/Honolulu"},
		"enabled":  {"0"},
		"sort":     {"42"},
	}
	rec := serve(h, adminRequest(http.MethodPost, clocksPath, form, c))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204:\n%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("HX-Redirect"); got != clocksPath+"?page=1" {
		t.Fatalf("HX-Redirect = %q, want %q", got, clocksPath+"?page=1")
	}
	body := tableBody(t, h, c, rec.Header().Get("HX-Redirect"))
	if !strings.Contains(body, "<td>42</td>") || !strings.Contains(body, "Honolulu") {
		t.Errorf("new raw record missing from the refreshed grid:\n%s", body)
	}

	var enabled, sort int
	if err := sqlDB.QueryRow(`SELECT enabled, sort FROM clocks WHERE label = 'Honolulu'`).Scan(&enabled, &sort); err != nil {
		t.Fatalf("read created clock: %v", err)
	}
	if enabled != 0 || sort != 42 {
		t.Errorf("stored = enabled %d, sort %d; want 0, 42", enabled, sort)
	}
}

func TestTableCreateShowsLastPage(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	setPageSize(t, h, c, "5")

	form := url.Values{"label": {"Honolulu"}, "timezone": {"Pacific/Honolulu"}, "enabled": {"0"}, "sort": {"99"}}
	rec := serve(h, adminRequest(http.MethodPost, clocksPath, form, c))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if got := rec.Header().Get("HX-Redirect"); got != clocksPath+"?page=2" {
		t.Fatalf("HX-Redirect = %q, want %q", got, clocksPath+"?page=2")
	}
	body := tableBody(t, h, c, rec.Header().Get("HX-Redirect"))
	if !strings.Contains(body, "Page 2 of 2") || !strings.Contains(body, "Honolulu") {
		t.Errorf("create should redirect to the last page with the new record:\n%s", body)
	}
}

func TestTableCreateValidation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		form     url.Values
		wantText string
	}{
		{
			name:     "duplicate label",
			form:     url.Values{"label": {"UTC"}, "timezone": {"Europe/London"}, "enabled": {"0"}, "sort": {"42"}},
			wantText: "That label is already used by another clock.",
		},
		{
			name:     "unknown zone",
			form:     url.Values{"label": {"Mars"}, "timezone": {"Mars/Olympus"}, "enabled": {"0"}, "sort": {"42"}},
			wantText: "Unknown time zone.",
		},
		{
			name:     "clashing sort",
			form:     url.Values{"label": {"Honolulu"}, "timezone": {"Pacific/Honolulu"}, "enabled": {"0"}, "sort": {"10"}},
			wantText: "That sort value is already used by another clock.",
		},
		{
			name:     "enabled not 0 or 1",
			form:     url.Values{"label": {"Honolulu"}, "timezone": {"Pacific/Honolulu"}, "enabled": {"yes"}, "sort": {"42"}},
			wantText: "Enabled must be 0 or 1.",
		},
		{
			name:     "sort not a number",
			form:     url.Values{"label": {"Honolulu"}, "timezone": {"Pacific/Honolulu"}, "enabled": {"0"}, "sort": {"soon"}},
			wantText: "Sort must be a whole number.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, sqlDB := newTestServer(t)
			c := adminSession(t, h, sqlDB)

			rec := serve(h, adminRequest(http.MethodPost, clocksPath, tt.form, c))
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422", rec.Code)
			}
			body := rec.Body.String()
			if !strings.Contains(body, tt.wantText) {
				t.Errorf("message %q missing:\n%s", tt.wantText, body)
			}
			// The typed values come back unchanged.
			if !strings.Contains(body, `value="`+tt.form.Get("sort")+`"`) {
				t.Errorf("typed sort not kept:\n%s", body)
			}
		})
	}
}

func TestTableCreateRefusedWhenNineEnabled(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	form := url.Values{"label": {"Honolulu"}, "timezone": {"Pacific/Honolulu"}, "enabled": {"1"}, "sort": {"42"}}
	rec := serve(h, adminRequest(http.MethodPost, clocksPath, form, c))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Nine clocks are already enabled.") {
		t.Errorf("refusal message missing:\n%s", body)
	}
	if !strings.Contains(body, `data-testid="table-form-error"`) {
		t.Error("refusal should be a form-level message")
	}
}

func TestTableEditFormShowsAllEditableFields(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	id := clockID(t, sqlDB, "Australia/Sydney")

	body := tableFullPage(t, h, c, clocksPath+"/"+id+"?page=1")
	for _, want := range []string{
		`hx-post="` + clocksPath + `/` + id + `?page=1"`,
		`id="field-id" type="text" value="` + id + `" readonly`,
		`value="Melbourne/Sydney"`,
		`<option value="Australia/Sydney" selected>Australia/Sydney</option>`,
		`name="enabled" type="text" value="1"`,
		`name="sort" type="text" value="40"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("edit form missing %q:\n%s", want, body)
		}
	}
}

func TestTableUpdate(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	id := clockID(t, sqlDB, "Asia/Kolkata")

	// Free a place so the record can stay enabled while sort changes.
	exec(t, sqlDB, `UPDATE clocks SET enabled = 0 WHERE timezone = 'Europe/Moscow'`)
	form := url.Values{"label": {"Delhi"}, "timezone": {"Asia/Kolkata"}, "enabled": {"1"}, "sort": {"77"}}
	rec := serve(h, adminRequest(http.MethodPost, clocksPath+"/"+id+"?page=1", form, c))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204:\n%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("HX-Redirect"); got != clocksPath+"?page=1" {
		t.Fatalf("HX-Redirect = %q, want %q", got, clocksPath+"?page=1")
	}
	if body := tableBody(t, h, c, rec.Header().Get("HX-Redirect")); !strings.Contains(body, "Delhi") {
		t.Errorf("updated label missing from the grid:\n%s", body)
	}

	var label string
	var sort int
	if err := sqlDB.QueryRow(`SELECT label, sort FROM clocks WHERE id = ?`, id).Scan(&label, &sort); err != nil {
		t.Fatalf("read clock: %v", err)
	}
	if label != "Delhi" || sort != 77 {
		t.Errorf("stored = %q, sort %d; want Delhi, 77", label, sort)
	}
}

func TestTableUpdateCanDisableARecord(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	id := clockID(t, sqlDB, "Europe/Moscow")

	form := url.Values{"label": {"Russia"}, "timezone": {"Europe/Moscow"}, "enabled": {"0"}, "sort": {"8"}}
	if rec := serve(h, adminRequest(http.MethodPost, clocksPath+"/"+id+"?page=1", form, c)); rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	var enabled int
	sqlDB.QueryRow(`SELECT enabled FROM clocks WHERE id = ?`, id).Scan(&enabled)
	if enabled != 0 {
		t.Errorf("enabled = %d after disabling, want 0", enabled)
	}
}

func TestTableUpdateValidation(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	id := clockID(t, sqlDB, "Asia/Kolkata")

	form := url.Values{"label": {"Delhi"}, "timezone": {"Asia/Kolkata"}, "enabled": {"1"}, "sort": {"20"}}
	rec := serve(h, adminRequest(http.MethodPost, clocksPath+"/"+id+"?page=1", form, c))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "That sort value is already used by another clock.") {
		t.Errorf("sort message missing:\n%s", body)
	}
	if !strings.Contains(body, `hx-post="`+clocksPath+`/`+id+`?page=1"`) {
		t.Errorf("form should keep its action and page:\n%s", body)
	}
	if !strings.Contains(body, `id="field-id" type="text" value="`+id+`" readonly`) {
		t.Errorf("failed update should keep the Record ID:\n%s", body)
	}
}

func TestTableUpdateRefusedWhenNineEnabled(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	// Disable one clock, then add an enabled one: nine are enabled and the
	// disabled clock cannot be turned on.
	utc := clockID(t, sqlDB, "UTC")
	form := url.Values{"label": {"UTC"}, "timezone": {"UTC"}, "enabled": {"0"}, "sort": {"1"}}
	if rec := serve(h, adminRequest(http.MethodPost, clocksPath+"/"+utc+"?page=1", form, c)); rec.Code != http.StatusNoContent {
		t.Fatalf("disable UTC: status = %d", rec.Code)
	}
	create := url.Values{"label": {"Honolulu"}, "timezone": {"Pacific/Honolulu"}, "enabled": {"1"}, "sort": {"42"}}
	if rec := serve(h, adminRequest(http.MethodPost, clocksPath, create, c)); rec.Code != http.StatusNoContent {
		t.Fatalf("create enabled clock: status = %d", rec.Code)
	}

	enable := url.Values{"label": {"UTC"}, "timezone": {"UTC"}, "enabled": {"1"}, "sort": {"1"}}
	rec := serve(h, adminRequest(http.MethodPost, clocksPath+"/"+utc+"?page=1", enable, c))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Nine clocks are already enabled.") {
		t.Errorf("refusal message missing:\n%s", rec.Body.String())
	}
}

func TestTableDelete(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	id := clockID(t, sqlDB, "Europe/Moscow")

	rec := serve(h, adminRequest(http.MethodDelete, clocksPath+"/"+id+"?page=1", nil, c))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	var n int
	sqlDB.QueryRow(`SELECT COUNT(*) FROM clocks WHERE id = ?`, id).Scan(&n)
	if n != 0 {
		t.Errorf("record still present after delete")
	}
}

func TestTableDeleteClampsThePage(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	setPageSize(t, h, c, "5")
	for _, zone := range []string{"America/Vancouver", "Asia/Manila", "Europe/Moscow", "Europe/Kyiv"} {
		id := clockID(t, sqlDB, zone)
		rec := serve(h, adminRequest(http.MethodDelete, clocksPath+"/"+id+"?page=2", nil, c))
		if rec.Code != http.StatusOK {
			t.Fatalf("delete %s: status = %d, want 200", zone, rec.Code)
		}
	}
	body := tableBody(t, h, c, clocksPath+"?page=2")
	if !strings.Contains(body, "Page 1 of 1") || !strings.Contains(body, "Showing 1–5 of 5 records.") {
		t.Errorf("page not clamped after deleting the last page:\n%s", body)
	}
}

func TestTableUnknownRecord(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	missing := clocksPath + "/999999"

	// A stale save returns the message in the record form region, with Close.
	form := url.Values{"label": {"X"}, "timezone": {"UTC"}, "enabled": {"1"}, "sort": {"99"}}
	rec := serve(h, adminRequest(http.MethodPost, missing+"?page=1", form, c))
	if rec.Code != http.StatusNotFound {
		t.Errorf("POST: status = %d, want 404", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "That record no longer exists.") {
		t.Errorf("POST: message missing:\n%s", body)
	}
	if !strings.Contains(body, `id="table-form"`) || strings.Contains(body, `id="table-grid"`) {
		t.Errorf("POST: message should be the record form region only:\n%s", body)
	}
	if !strings.Contains(body, `href="`+clocksPath+`?page=1"`) {
		t.Errorf("POST: Close link missing:\n%s", body)
	}

	// A stale delete refreshes the grid and shows the message in the grid page.
	rec = serve(h, adminRequest(http.MethodDelete, missing+"?page=1", nil, c))
	if rec.Code != http.StatusNotFound {
		t.Errorf("DELETE: status = %d, want 404", rec.Code)
	}
	body = rec.Body.String()
	if !strings.Contains(body, "That record no longer exists.") {
		t.Errorf("DELETE: message missing:\n%s", body)
	}
	if !strings.Contains(body, `id="table-grid"`) {
		t.Errorf("DELETE: the grid should be refreshed:\n%s", body)
	}

	// The missing record page itself is a plain 404.
	rec = serve(h, withCookie(httptest.NewRequest(http.MethodGet, missing, nil), c))
	if rec.Code != http.StatusNotFound {
		t.Errorf("record page status = %d, want 404", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "That record no longer exists.") {
		t.Error("the record page 404 should be plain text, not a fragment")
	}
}

func TestTableExportsAreAudited(t *testing.T) {
	t.Parallel()
	logPath := filepath.Join(t.TempDir(), "audit.log")
	audit, err := auditlog.Open(logPath)
	if err != nil {
		t.Fatalf("auditlog.Open: %v", err)
	}
	srv, sqlDB := newServer(t, audit)
	h := srv.Handler()
	adminSession(t, h, sqlDB)

	for _, format := range []string{"csv", "json"} {
		rec := serve(h, httptest.NewRequest(http.MethodGet, clocksPath+"/export?format="+format, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("export %s: status = %d, want 200", format, rec.Code)
		}
	}

	var lines []string
	for _, line := range auditLines(t, logPath) {
		if strings.Contains(line, "/export") {
			lines = append(lines, line)
		}
	}
	wants := []string{
		"GET " + clocksPath + "/export 200 exported clocks.csv (9 rows)",
		"GET " + clocksPath + "/export 200 exported clocks.json (9 rows)",
	}
	if len(lines) != len(wants) {
		t.Fatalf("audit lines = %d, want %d:\n%s", len(lines), len(wants), strings.Join(lines, "\n"))
	}
	for i, want := range wants {
		if !strings.Contains(lines[i], want) {
			t.Errorf("line %d = %q, want it to contain %q", i, lines[i], want)
		}
	}
}

func TestTableUnknownSlug(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	for _, path := range []string{"/tables/nosuchtable", "/tables/nosuchtable/new"} {
		rec := serve(h, withCookie(httptest.NewRequest(http.MethodGet, path, nil), c))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: status = %d, want 404", path, rec.Code)
		}
	}
}

func TestTablePageIsPublic(t *testing.T) {
	t.Parallel()
	h, _ := newTestServer(t)

	for _, path := range []string{clocksPath, clocksPath + "/export?format=csv"} {
		rec := serve(h, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s without session: status = %d, want 200", path, rec.Code)
		}
	}
	body := serve(h, httptest.NewRequest(http.MethodGet, clocksPath, nil)).Body.String()
	if !strings.Contains(body, `data-testid="login"`) {
		t.Error("table page should offer a Log in link when not logged in")
	}
	if strings.Contains(body, `data-testid="logout"`) {
		t.Error("table page should not offer Log out when not logged in")
	}
	if strings.Contains(body, "data-idle-timeout") {
		t.Error("table page should not set an idle timeout when not logged in")
	}
}

func TestTableRecordPagesArePublic(t *testing.T) {
	t.Parallel()
	h, _ := newTestServer(t)

	for _, path := range []string{clocksPath + "/new", clocksPath + "/1"} {
		rec := serve(h, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s without session: status = %d, want 200", path, rec.Code)
		}
		body := rec.Body.String()
		if !strings.Contains(body, "<!DOCTYPE html>") || !strings.Contains(body, `data-testid="table-form"`) {
			t.Errorf("GET %s should be a full record page", path)
		}
		if !strings.Contains(body, `data-testid="login"`) {
			t.Errorf("GET %s should offer Log in when logged out", path)
		}
		if strings.Contains(body, "data-idle-timeout") {
			t.Errorf("GET %s should not set an idle timeout when logged out", path)
		}
	}

	// Old edit URLs redirect to the record page, keeping the query string.
	rec := serve(h, httptest.NewRequest(http.MethodGet, clocksPath+"/1/edit?page=2&q=Asia&sort=label", nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("old edit URL status = %d, want 302", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != clocksPath+"/1?page=2&q=Asia&sort=label" {
		t.Errorf("old edit redirect = %q, want the record URL with its query", got)
	}
}

func TestTableChangesNeedSessionAndHTMX(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)

	form := url.Values{"label": {"X"}, "timezone": {"UTC"}, "enabled": {"1"}, "sort": {"99"}}
	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodPost, clocksPath, strings.NewReader(form.Encode())),
		httptest.NewRequest(http.MethodDelete, clocksPath+"/1", nil),
		httptest.NewRequest(http.MethodPost, clocksPath+"/1", strings.NewReader(form.Encode())),
	} {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("HX-Request", "true")
		if rec := serve(h, req); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without session: status = %d, want 401", req.Method, req.URL.Path, rec.Code)
		}
	}

	c := sessionCookie(login(h, adminUsername, adminPassword))
	if c == nil {
		t.Fatal("login did not set a cookie")
	}
	for _, req := range []*http.Request{
		withCookie(httptest.NewRequest(http.MethodPost, clocksPath, strings.NewReader(form.Encode())), c),
		withCookie(httptest.NewRequest(http.MethodDelete, clocksPath+"/1", nil), c),
		withCookie(httptest.NewRequest(http.MethodPost, clocksPath+"/1", strings.NewReader(form.Encode())), c),
	} {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if rec := serve(h, req); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s without HX-Request: status = %d, want 403", req.Method, req.URL.Path, rec.Code)
		}
	}
}

func TestTableChangesAreAudited(t *testing.T) {
	t.Parallel()
	logPath := filepath.Join(t.TempDir(), "audit.log")
	audit, err := auditlog.Open(logPath)
	if err != nil {
		t.Fatalf("auditlog.Open: %v", err)
	}
	srv, sqlDB := newServer(t, audit)
	h := srv.Handler()
	c := adminSession(t, h, sqlDB)

	form := url.Values{"label": {"Honolulu"}, "timezone": {"Pacific/Honolulu"}, "enabled": {"0"}, "sort": {"42"}}
	serve(h, adminRequest(http.MethodPost, clocksPath, form, c))
	id := clockID(t, sqlDB, "Asia/Kolkata")
	update := url.Values{"label": {"Delhi"}, "timezone": {"Asia/Kolkata"}, "enabled": {"1"}, "sort": {"3"}}
	serve(h, adminRequest(http.MethodPost, clocksPath+"/"+id+"?page=1", update, c))
	serve(h, adminRequest(http.MethodDelete, clocksPath+"/"+id+"?page=1", nil, c))

	var lines []string
	for _, line := range auditLines(t, logPath) {
		if strings.Contains(line, "/tables/") {
			lines = append(lines, line)
		}
	}
	if len(lines) != 3 {
		t.Fatalf("audit lines = %d, want 3:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	for i, want := range []string{
		"POST " + clocksPath + " 204 created clocks",
		"POST " + clocksPath + "/" + id + " 204 updated clocks id=" + id,
		"DELETE " + clocksPath + "/" + id + " 200 deleted clocks id=" + id,
	} {
		if !strings.Contains(lines[i], want) {
			t.Errorf("line %d = %q, want it to contain %q", i, lines[i], want)
		}
	}
}

// notebookTable is a test-only second table, proving the handlers and templates
// are generic. It is not registered in admintable.All.
type notebookTable struct{ entries []string }

func (n *notebookTable) Slug() string  { return "notebook" }
func (n *notebookTable) Title() string { return "Notebook" }
func (n *notebookTable) Columns() []string {
	return []string{"id", "text"}
}
func (n *notebookTable) Fields() []admintable.Field {
	return []admintable.Field{{Name: "text", Label: "Text", MaxLength: 50}}
}
func (n *notebookTable) DefaultOrder() admintable.Order {
	return admintable.Order{Column: "id"}
}
func (n *notebookTable) Defaults(ctx context.Context) (admintable.Values, error) {
	return admintable.Values{"text": "note"}, nil
}
func (n *notebookTable) List(ctx context.Context, pg admintable.Paging, search string, order admintable.Order) (admintable.Page, error) {
	rows := make([]admintable.Row, len(n.entries))
	for i, e := range n.entries {
		rows[i] = admintable.Row{ID: int64(i + 1), Cells: []string{strconv.Itoa(i + 1), e}}
	}
	return admintable.Page{Rows: rows, Number: 1, Pages: 1, Total: len(rows)}, nil
}
func (n *notebookTable) Load(ctx context.Context, id int64) (admintable.Values, error) {
	if id < 1 || id > int64(len(n.entries)) {
		return nil, admintable.ErrNotFound
	}
	return admintable.Values{"text": n.entries[id-1]}, nil
}
func (n *notebookTable) Create(ctx context.Context, v admintable.Values) error {
	if v["text"] == "" {
		return admintable.FieldErrors{"text": "Text is required."}
	}
	n.entries = append(n.entries, v["text"])
	return nil
}
func (n *notebookTable) Update(ctx context.Context, id int64, v admintable.Values) error {
	if id < 1 || id > int64(len(n.entries)) {
		return admintable.ErrNotFound
	}
	n.entries[id-1] = v["text"]
	return nil
}
func (n *notebookTable) Delete(ctx context.Context, id int64) error { return nil }

func TestTableLayerIsGeneric(t *testing.T) {
	t.Parallel()
	srv, sqlDB := newServer(t, nil)
	notebook := &notebookTable{entries: []string{"first"}}
	srv.tables = append(srv.tables, notebook)
	h := srv.Handler()
	c := adminSession(t, h, sqlDB)

	full := tableFullPage(t, h, c, "/tables/notebook")
	if !strings.Contains(full, "<h1>notebook</h1>") {
		t.Errorf("generic page title missing:\n%s", full)
	}
	body := tableBody(t, h, c, "/tables/notebook")
	for _, want := range []string{"first", ">id <span", ">text</a>", "Showing 1–1 of 1 records."} {
		if !strings.Contains(body, want) {
			t.Errorf("generic grid missing %q:\n%s", want, body)
		}
	}

	// The new-record form comes from the adapter's defaults.
	newForm := tableBody(t, h, c, "/tables/notebook/new")
	if !strings.Contains(newForm, `value="note"`) {
		t.Errorf("adapter defaults missing from the new form:\n%s", newForm)
	}

	rec := serve(h, adminRequest(http.MethodPost, "/tables/notebook", url.Values{"text": {""}}, c))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Text is required.") {
		t.Errorf("field error missing:\n%s", rec.Body.String())
	}

	if rec := serve(h, adminRequest(http.MethodPost, "/tables/notebook", url.Values{"text": {"second"}}, c)); rec.Code != http.StatusNoContent {
		t.Fatalf("create: status = %d, want 204", rec.Code)
	}
	if len(notebook.entries) != 2 || notebook.entries[1] != "second" {
		t.Errorf("entries = %v, want the new one appended", notebook.entries)
	}
}

func TestTablePagerURLs(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	setPageSize(t, h, c, "5")

	body := tableBody(t, h, c, clocksPath)
	if !strings.Contains(body, `hx-get="`+clocksPath+`?page=2"`) {
		t.Errorf("next-page URL missing:\n%s", body)
	}
	second := tableBody(t, h, c, clocksPath+"?page=2")
	if !strings.Contains(second, `hx-get="`+clocksPath+`?page=1"`) {
		t.Errorf("previous-page URL missing:\n%s", second)
	}
}

func TestTableSearchFormIsBeforeAddRecord(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	body := tableFullPage(t, h, c, clocksPath)
	searchAt := strings.Index(body, `data-testid="table-search"`)
	addAt := strings.Index(body, `data-testid="add-record"`)
	if searchAt < 0 || addAt < 0 {
		t.Fatalf("search form or Add record missing")
	}
	if searchAt > addAt {
		t.Error("the search form should come before the Add Record button")
	}
	for _, want := range []string{
		`id="table-search-input" name="q" type="search"`,
		`hx-get="` + clocksPath + `"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("search form missing %q", want)
		}
	}
}

func TestTableSearchFiltersRows(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	body := tableBody(t, h, c, clocksPath+"?q=Asia")
	if n := strings.Count(body, `data-testid="table-row"`); n != 3 {
		t.Errorf("rows = %d, want 3 matching Asia:\n%s", n, body)
	}
	if !strings.Contains(body, "Showing 1–3 of 3 records.") {
		t.Errorf("filtered count missing:\n%s", body)
	}
	for _, want := range []string{"India", "China", "Philippines"} {
		if !strings.Contains(body, want) {
			t.Errorf("match %q missing:\n%s", want, body)
		}
	}
	if strings.Contains(body, "New Zealand") || strings.Contains(body, "UTC") {
		t.Error("non-matching records should be hidden")
	}

	// A normal page load shows the search text in the box.
	full := tableFullPage(t, h, c, clocksPath+"?q=Asia")
	if !strings.Contains(full, `value="Asia"`) {
		t.Error("the search box should keep the active search text")
	}

	// The filter is case-insensitive for ASCII.
	lower := tableBody(t, h, c, clocksPath+"?q=asia")
	if n := strings.Count(lower, `data-testid="table-row"`); n != 3 {
		t.Errorf("case-insensitive rows = %d, want 3", n)
	}
}

func TestTableSearchPreservedInLinks(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	setPageSize(t, h, c, "5")

	body := tableBody(t, h, c, clocksPath+"?q=a")
	if !strings.Contains(body, "?page=2&amp;q=a") && !strings.Contains(body, "?page=2&q=a") {
		t.Errorf("next-page URL should keep the search:\n%s", body)
	}
	if !strings.Contains(body, clocksPath+"/2?page=1&amp;q=a") && !strings.Contains(body, clocksPath+"/2?page=1&q=a") {
		t.Errorf("record URL should keep the search:\n%s", body)
	}

	second := tableBody(t, h, c, clocksPath+"?q=a&page=2")
	if n := strings.Count(second, `data-testid="table-row"`); n == 0 {
		t.Errorf("page 2 of the search has no rows:\n%s", second)
	}
	if !strings.Contains(second, "q=a") {
		t.Errorf("pager URLs on page 2 should keep the search:\n%s", second)
	}
}

func TestTableSearchNoMatches(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	body := tableBody(t, h, c, clocksPath+"?q=Nowhere")
	if !strings.Contains(body, "No records found.") {
		t.Errorf("no-match message missing:\n%s", body)
	}
	if strings.Contains(body, `data-testid="pager"`) {
		t.Error("no matches should show no pager")
	}

	// An empty table without a search keeps the old message.
	exec(t, sqlDB, `DELETE FROM clocks`)
	if empty := tableBody(t, h, c, clocksPath); !strings.Contains(empty, "No records yet.") {
		t.Errorf("empty table message missing:\n%s", empty)
	}
}
