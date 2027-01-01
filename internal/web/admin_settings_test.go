package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"noticeboard/internal/settings"
)

// validSettingsForm is a submission that passes validation.
func validSettingsForm() url.Values {
	return url.Values{
		"title":              {"Harbour"},
		"refresh_seconds":    {"10"},
		"colour_background":  {"#FFFFFF"},
		"colour_label":       {"#4169e1"},
		"colour_clock":       {"#228b22"},
		"colour_utc":         {"#b22222"},
		"table_page_size":    {"20"},
		"table_poll_seconds": {"5"},
		"login_timeout":      {"15"},
		"base_currency":      {"NZD"},
		"currency_codes":     {"USD,AUD,CNY,EUR,JPY"},
		"xrates_schedule":    {"01:00"},
		"ships_schedule":     {"01:00"},
		"local_timezone":     {""},
	}
}

func TestSettingsPageShowsForm(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	rec := serve(h, withCookie(httptest.NewRequest(http.MethodGet, "/settings", nil), c))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`id="settings"`,
		`id="settings-form"`,
		`hx-post="/settings"`,
		fmt.Sprintf(`name="title" type="text" maxlength="%d" value="World Clocks"`, settings.MaxTitleLength),
		`name="refresh_seconds" type="number" min="1" max="60" step="1" value="5"`,
		`name="colour_background" type="color" value="#d9d9d9"`,
		`name="colour_label" type="color" value="#4169e1"`,
		`name="colour_clock" type="color" value="#228b22"`,
		`name="colour_utc" type="color" value="#b22222"`,
		`name="table_page_size" type="number" min="5" max="100" step="1" value="20"`,
		`name="table_poll_seconds" type="number" min="1" max="59" step="1" value="5"`,
		`Live updates polling interval`,
		`Polling interval in seconds (1..59)`,
		`<legend>General</legend>`,
		`<legend>Administration</legend>`,
		`<label for="login_timeout">Administration time-out</label>`,
		`name="login_timeout" type="text" inputmode="decimal" value="15"`,
		`Administration idle time-out in minutes`,
		`>Disable Administration</button>`,
		`data-testid="local-timezone"`,
		`name="local_timezone"`,
		`>Server local time</option>`,
		`The time zone of stored date/time timestamps`,
		`value="Australia/Sydney"`,
		`data-idle-timeout="900"`,
		`<legend>Clocks</legend>`,
		`<legend>Exchange Rates</legend>`,
		`name="base_currency" type="text" maxlength="3" value="NZD"`,
		`name="currency_codes" type="text" value="USD,AUD,CNY,EUR,JPY"`,
		`name="xrates_schedule" type="text" value="01:00"`,
		`data-testid="update-rates"`,
		`<legend>Ships</legend>`,
		`name="ships_schedule" type="text" value="01:00"`,
		`data-testid="update-ships"`,
		`data-testid="rates-key-hint"`,
		`<legend>Tables</legend>`,
		`data-testid="menu-clocks-table"`,
		`data-testid="menu-xrates"`,
		`data-testid="menu-xrates-table"`,
		`data-testid="menu-ships-table"`,
		`data-testid="menu-applications"`,
		`data-testid="menu-administration"`,
		`aria-current="page">Settings</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("settings page missing %q", want)
		}
	}
}

func TestSaveSettingsStoresValues(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	rec := serve(h, adminRequest(http.MethodPost, "/settings", validSettingsForm(), c))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); !strings.Contains(body, `id="settings-form"`) {
		t.Error("response should return the settings form")
	} else if !strings.Contains(body, `class="hint status-ok"`) ||
		!strings.Contains(body, `Status: <span id="status-text">Settings saved</span>`) {
		t.Error("response should report the save in the status line")
	}

	var title, bg string
	var refresh int
	if err := sqlDB.QueryRow(`SELECT title, refresh_seconds, colour_background FROM settings WHERE id = 1`).
		Scan(&title, &refresh, &bg); err != nil {
		t.Fatalf("read settings: %v", err)
	}
	if title != "Harbour" || refresh != 10 || bg != "#ffffff" {
		t.Errorf("stored = %q, %d, %q; want Harbour, 10, #ffffff (lowercase)", title, refresh, bg)
	}

	// The clocks page reads the same row, so the new title appears on the next poll.
	if body := serve(h, httptest.NewRequest(http.MethodGet, "/apps/clocks", nil)).Body.String(); !strings.Contains(body, "Harbour") {
		t.Error("clocks page does not show the saved title")
	}
}

func TestSaveSettingsRejectsInvalidInput(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		field     string
		value     string
		wantError string
	}{
		{name: "refresh too large", field: "refresh_seconds", value: "61", wantError: "Refresh must be"},
		{name: "refresh not a number", field: "refresh_seconds", value: "soon", wantError: "Refresh must be"},
		{name: "background short form", field: "colour_background", value: "#abc", wantError: "Background colour must be"},
		{name: "utc not a colour", field: "colour_utc", value: "red", wantError: "UTC colour must be"},
		{name: "title too long", field: "title", value: strings.Repeat("x", settings.MaxTitleLength+1), wantError: fmt.Sprintf("Title must be %d characters or fewer.", settings.MaxTitleLength)},
		{name: "page size too small", field: "table_page_size", value: "4", wantError: "Rows per page must be"},
		{name: "page size too large", field: "table_page_size", value: "101", wantError: "Rows per page must be"},
		{name: "page size not a number", field: "table_page_size", value: "many", wantError: "Rows per page must be"},
		{name: "poll interval too small", field: "table_poll_seconds", value: "0", wantError: "Polling interval must be"},
		{name: "poll interval too large", field: "table_poll_seconds", value: "60", wantError: "Polling interval must be"},
		{name: "poll interval not a number", field: "table_poll_seconds", value: "often", wantError: "Polling interval must be"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h, sqlDB := newTestServer(t)
			c := adminSession(t, h, sqlDB)
			form := validSettingsForm()
			form.Set(tt.field, tt.value)

			rec := serve(h, adminRequest(http.MethodPost, "/settings", form, c))
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422", rec.Code)
			}
			body := rec.Body.String()
			if !strings.Contains(body, tt.wantError) {
				t.Errorf("message %q missing:\n%s", tt.wantError, body)
			}
			if !strings.Contains(body, `id="settings-form"`) {
				t.Error("422 should re-render the settings form")
			}
			if !strings.Contains(body, `class="hint status-error"`) ||
				!strings.Contains(body, `Status: <span id="status-text">Failed to save settings</span>`) {
				t.Error("422 should report the failure in the status line")
			}

			var title string
			sqlDB.QueryRow(`SELECT title FROM settings WHERE id = 1`).Scan(&title)
			if title != "World Clocks" {
				t.Errorf("stored title = %q after rejected save, want unchanged", title)
			}
		})
	}
}

func TestRejectedSettingsKeepTypedValues(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	form := validSettingsForm()
	form.Set("refresh_seconds", "soon")
	form.Set("title", "My typed title")

	body := serve(h, adminRequest(http.MethodPost, "/settings", form, c)).Body.String()
	if !strings.Contains(body, `value="soon"`) || !strings.Contains(body, `value="My typed title"`) {
		t.Errorf("typed values not kept:\n%s", body)
	}
}

func TestBlankTitleHidesClockTitle(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	form := validSettingsForm()
	form.Set("title", "   ")

	if rec := serve(h, adminRequest(http.MethodPost, "/settings", form, c)); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if body := serve(h, httptest.NewRequest(http.MethodGet, "/apps/clocks", nil)).Body.String(); strings.Contains(body, `data-testid="title"`) {
		t.Error("blank title should hide the header")
	}
}

func TestSettingsNeedSessionAndHTMX(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)

	req := httptest.NewRequest(http.MethodPost, "/settings", strings.NewReader(validSettingsForm().Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	if rec := serve(h, req); rec.Code != http.StatusUnauthorized {
		t.Errorf("without session: status = %d, want 401", rec.Code)
	}

	c := sessionCookie(login(h, adminPassword))
	req = withCookie(httptest.NewRequest(http.MethodPost, "/settings", strings.NewReader(validSettingsForm().Encode())), c)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if rec := serve(h, req); rec.Code != http.StatusForbidden {
		t.Errorf("without HX-Request: status = %d, want 403", rec.Code)
	}
}

// menuItem matches a menu link, group label, or logout button and captures its text.
var menuItem = regexp.MustCompile(`(?s)<(?:a|button|span)\b[^>]*>(.*?)</(?:a|button|span)>`)

// menuLinks returns the menu item texts in order, from the nav element.
func menuLinks(t *testing.T, body string) []string {
	t.Helper()
	start := strings.Index(body, `<nav class="admin-sidebar"`)
	if start < 0 {
		t.Fatal("admin menu missing")
	}
	end := strings.Index(body[start:], "</nav>")
	if end < 0 {
		t.Fatal("admin menu not closed")
	}
	nav := body[start : start+end]
	var links []string
	for _, m := range menuItem.FindAllStringSubmatch(nav, -1) {
		links = append(links, strings.TrimSpace(m[1]))
	}
	return links
}

func TestAdminMenuOrder(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	want := []string{"Applications", "Clocks", "Exchange Rates", "Tables", "clocks", "hints", "logins", "scans", "scanners", "ships", "users", "visitors", "visits", "xrates", "Settings"}
	for _, page := range []string{"/settings", clocksPath} {
		body := tableFullPage(t, h, c, page)
		got := menuLinks(t, body)
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%s menu = %v, want %v", page, got, want)
		}
		// The current page's item is marked; the other pages are not.
		if !strings.Contains(body, `aria-current="page"`) {
			t.Errorf("%s: current page not marked", page)
		}
	}
}

func TestSettingsAdministrationToggle(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)

	// Logged out: the lock is an Enable Administration link to the login page.
	body := serve(h, httptest.NewRequest(http.MethodGet, "/settings", nil)).Body.String()
	if !strings.Contains(body, `<legend>Administration</legend>`) {
		t.Error("Administration fieldset missing")
	}
	if !strings.Contains(body, `href="/login" data-testid="login">Enable Administration</a>`) {
		t.Errorf("settings page should offer Enable Administration when logged out:\n%s", body)
	}
	if strings.Contains(body, `data-testid="logout"`) {
		t.Error("settings page should not offer Disable Administration when logged out")
	}

	// Logged in: the link becomes a Disable Administration button that posts logout.
	c := adminSession(t, h, sqlDB)
	body = serve(h, withCookie(httptest.NewRequest(http.MethodGet, "/settings", nil), c)).Body.String()
	if !strings.Contains(body, `hx-post="/logout"`) ||
		!strings.Contains(body, `data-testid="logout"`) ||
		!strings.Contains(body, `>Disable Administration</button>`) {
		t.Errorf("settings page should offer Disable Administration when logged in:\n%s", body)
	}
	if strings.Contains(body, `data-testid="login"`) {
		t.Error("settings page should not offer Enable Administration when logged in")
	}
}

func TestSaveLocalTimeZone(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	form := validSettingsForm()
	form.Set("local_timezone", "Australia/Sydney")
	rec := serve(h, adminRequest(http.MethodPost, "/settings", form, c))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `value="Australia/Sydney" selected`) {
		t.Errorf("selected zone not shown:\n%s", rec.Body.String())
	}

	var stored string
	if err := sqlDB.QueryRow(`SELECT local_timezone FROM settings WHERE id = 1`).Scan(&stored); err != nil {
		t.Fatalf("read local_timezone: %v", err)
	}
	if stored != "Australia/Sydney" {
		t.Errorf("stored local_timezone = %q, want Australia/Sydney", stored)
	}
}

func TestSaveLocalTimeZoneRejectsUnknownZone(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	form := validSettingsForm()
	form.Set("local_timezone", "Bad/Zone")
	rec := serve(h, adminRequest(http.MethodPost, "/settings", form, c))
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422:\n%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `data-testid="error-local_timezone"`) {
		t.Errorf("zone error missing:\n%s", rec.Body.String())
	}

	var stored string
	if err := sqlDB.QueryRow(`SELECT local_timezone FROM settings WHERE id = 1`).Scan(&stored); err != nil {
		t.Fatalf("read local_timezone: %v", err)
	}
	if stored != "" {
		t.Errorf("stored local_timezone = %q after a rejected save, want empty", stored)
	}
}
