package web

import (
	"context"
	"crypto/tls"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"noticeboard/internal/auditlog"
	"noticeboard/internal/auth"
	"noticeboard/internal/localtime"
	"noticeboard/internal/ships"
)

const (
	adminUsername = "Admin@Example.com"
	adminPassword = "correct horse"
	wrongMessage  = "Username or password is incorrect."
)

// localStamp converts an RFC3339 UTC test instant to the stored local wall time.
func localStamp(rfc3339 string) string {
	t, err := time.Parse(time.RFC3339, rfc3339)
	if err != nil {
		panic(err)
	}
	return localtime.Format(t)
}

// seedAdmin creates the administrator account used by the tests.
func seedAdmin(t *testing.T, sqlDB *sql.DB) {
	t.Helper()
	if err := auth.UpsertAdmin(context.Background(), sqlDB, adminUsername, adminPassword); err != nil {
		t.Fatalf("UpsertAdmin: %v", err)
	}
}

func serve(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// formRequest builds a POST with a form body. With hx set it carries the HX-Request header.
func formRequest(path string, form url.Values, hx bool) *http.Request {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if hx {
		req.Header.Set("HX-Request", "true")
	}
	return req
}

// adminSession seeds the administrator and returns a session cookie for it.
func adminSession(t *testing.T, h http.Handler, sqlDB *sql.DB) *http.Cookie {
	t.Helper()
	seedAdmin(t, sqlDB)
	c := sessionCookie(login(h, adminUsername, adminPassword))
	if c == nil {
		t.Fatal("login did not set a session cookie")
	}
	return c
}

// adminRequest builds an HTMX request as the admin pages send it. A nil form sends no body.
func adminRequest(method, path string, form url.Values, c *http.Cookie) *http.Request {
	if form == nil {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("HX-Request", "true")
		return withCookie(req, c)
	}
	req := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	return withCookie(req, c)
}

// clockID returns the ID of the seeded clock with the given zone.
func clockID(t *testing.T, sqlDB *sql.DB, zone string) string {
	t.Helper()
	var id int64
	if err := sqlDB.QueryRow(`SELECT id FROM clocks WHERE timezone = ?`, zone).Scan(&id); err != nil {
		t.Fatalf("id of %s: %v", zone, err)
	}
	return strconv.FormatInt(id, 10)
}

// login posts the login form as HTMX would.
func login(h http.Handler, username, password string) *httptest.ResponseRecorder {
	return serve(h, formRequest("/login", url.Values{"username": {username}, "password": {password}}, true))
}

// sessionCookie returns the session cookie set by rec, or nil.
func sessionCookie(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName {
			return c
		}
	}
	return nil
}

// withCookie adds c to req when c is not nil.
func withCookie(req *http.Request, c *http.Cookie) *http.Request {
	if c != nil {
		req.AddCookie(c)
	}
	return req
}

func countRows(t *testing.T, sqlDB *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := sqlDB.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func TestLoginPageShowsForm(t *testing.T) {
	t.Parallel()
	h, _ := newTestServer(t)
	rec := serve(h, httptest.NewRequest(http.MethodGet, "/login", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`id="login-form"`,
		`hx-post="/login"`,
		`id="username" name="username" type="text" autocomplete="username" autocapitalize="off" spellcheck="false" value="" autofocus required`,
		`name="password"`,
		`type="password"`,
		`<a class="button" href="/apps/clocks" data-testid="login-cancel" data-history-back>Cancel</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("login page missing %q", want)
		}
	}
}

func TestLoginPageHintOnlyWithoutAdmin(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)

	body := serve(h, httptest.NewRequest(http.MethodGet, "/login", nil)).Body.String()
	if !strings.Contains(body, "noticeboard set admin USERNAME") {
		t.Errorf("hint missing with no admin:\n%s", body)
	}

	seedAdmin(t, sqlDB)
	body = serve(h, httptest.NewRequest(http.MethodGet, "/login", nil)).Body.String()
	if strings.Contains(body, `data-testid="admin-hint"`) {
		t.Error("hint shown after an admin exists")
	}
}

func TestLoginSucceeds(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)

	rec := login(h, "  ADMIN@example.com ", adminPassword)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if got := rec.Header().Get("HX-Redirect"); got != "/settings" {
		t.Errorf("HX-Redirect = %q, want /settings", got)
	}

	c := sessionCookie(rec)
	if c == nil {
		t.Fatal("no session cookie set")
	}
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" {
		t.Errorf("cookie = %+v, want HttpOnly, SameSite=Strict, Path=/", c)
	}
	if c.Secure {
		t.Error("cookie is Secure over plain HTTP")
	}
	if c.MaxAge != 0 {
		t.Errorf("MaxAge = %d, want 0 (browser-session cookie)", c.MaxAge)
	}
	if countRows(t, sqlDB, "sessions") != 1 {
		t.Errorf("sessions rows = %d, want 1", countRows(t, sqlDB, "sessions"))
	}

	settings := serve(h, withCookie(httptest.NewRequest(http.MethodGet, "/settings", nil), c))
	if settings.Code != http.StatusOK || !strings.Contains(settings.Body.String(), "<h1>Settings</h1>") {
		t.Errorf("settings page with session: status %d", settings.Code)
	}
}

// TestLoginReturnsToPreviousPage checks that the login page records the page
// the browser came from and that a successful login returns there.
func TestLoginReturnsToPreviousPage(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)

	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	req.Header.Set("Referer", "http://example.com/tables/clocks?v=7")
	body := serve(h, req).Body.String()
	if !strings.Contains(body, `value="/tables/clocks?v=7"`) {
		t.Errorf("login form does not carry the previous page:\n%s", body)
	}

	// A failed login keeps the page, so the next attempt returns there too.
	form := url.Values{"username": {adminUsername}, "password": {"wrong"}, "next": {"/tables/clocks?v=7"}}
	rec := serve(h, formRequest("/login", form, true))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `value="/tables/clocks?v=7"`) {
		t.Errorf("failed login: status %d, previous page lost:\n%s", rec.Code, rec.Body.String())
	}

	form.Set("password", adminPassword)
	rec = serve(h, formRequest("/login", form, true))
	if got := rec.Header().Get("HX-Redirect"); got != "/tables/clocks?v=7" {
		t.Errorf("HX-Redirect = %q, want /tables/clocks?v=7", got)
	}
}

// TestLoginPageWithoutPreviousPageGoesToSettings checks the fallback, and that
// a next page cannot point to another site.
func TestLoginPageWithoutPreviousPageGoesToSettings(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)

	// A direct visit has no referrer, so the form carries the settings page.
	body := serve(h, httptest.NewRequest(http.MethodGet, "/login", nil)).Body.String()
	if !strings.Contains(body, `value="/settings"`) {
		t.Errorf("login form does not fall back to the settings page:\n%s", body)
	}

	for _, next := range []string{"", "/login", "https://evil.example/x", "//evil.example/x", "tables/clocks"} {
		form := url.Values{"username": {adminUsername}, "password": {adminPassword}, "next": {next}}
		if got := serve(h, formRequest("/login", form, true)).Header().Get("HX-Redirect"); got != "/settings" {
			t.Errorf("next %q: HX-Redirect = %q, want /settings", next, got)
		}
	}
}

func TestLoginCookieIsSecureOverTLS(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)

	req := formRequest("/login", url.Values{"username": {adminUsername}, "password": {adminPassword}}, true)
	req.TLS = &tls.ConnectionState{}
	c := sessionCookie(serve(h, req))
	if c == nil || !c.Secure {
		t.Errorf("cookie over TLS = %+v, want Secure", c)
	}
}

func TestLoginFailureIsGeneric(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)

	tests := []struct {
		name, username, password string
	}{
		{name: "wrong password", username: adminUsername, password: "wrong"},
		{name: "unknown username", username: "someone@example.com", password: adminPassword},
		{name: "empty fields", username: "", password: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := login(h, tt.username, tt.password)
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want 422", rec.Code)
			}
			if !strings.Contains(rec.Body.String(), wrongMessage) {
				t.Errorf("message missing:\n%s", rec.Body.String())
			}
			if sessionCookie(rec) != nil {
				t.Error("failed login set a cookie")
			}
			if rec.Header().Get("HX-Redirect") != "" {
				t.Error("failed login redirected")
			}
		})
	}
	if n := countRows(t, sqlDB, "sessions"); n != 0 {
		t.Errorf("failed logins created %d sessions", n)
	}
}

func TestLoginFailureEchoesUsernameNotPassword(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)

	body := login(h, "Typo@Example.com", "secret-password").Body.String()
	if !strings.Contains(body, `value="Typo@Example.com"`) {
		t.Errorf("username not kept in the form:\n%s", body)
	}
	if strings.Contains(body, "secret-password") {
		t.Error("password echoed back into the form")
	}
}

func TestLoginRequiresHTMXHeader(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)

	req := formRequest("/login", url.Values{"username": {adminUsername}, "password": {adminPassword}}, false)
	rec := serve(h, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403", rec.Code)
	}
	if n := countRows(t, sqlDB, "sessions"); n != 0 {
		t.Errorf("request without HX-Request created %d sessions", n)
	}
}

func TestLoginRejectsOversizedBody(t *testing.T) {
	t.Parallel()
	h, _ := newTestServer(t)
	big := url.Values{"username": {strings.Repeat("a", 70<<10)}}
	rec := serve(h, formRequest("/login", big, true))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %d, want 413", rec.Code)
	}
}

func TestSettingsPageIsPublic(t *testing.T) {
	t.Parallel()
	h, _ := newTestServer(t)

	rec := serve(h, httptest.NewRequest(http.MethodGet, "/settings", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("no session: status %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `data-testid="login"`) || !strings.Contains(body, "Enable Administration") {
		t.Error("settings page should offer Enable Administration when not logged in")
	}
	if strings.Contains(body, `data-testid="logout"`) {
		t.Error("settings page should not offer Disable Administration when not logged in")
	}
	if strings.Contains(body, "data-idle-timeout") {
		t.Error("settings page should not set an idle timeout when not logged in")
	}
}

func TestLoginPageRedirectsWhenLoggedIn(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)
	c := sessionCookie(login(h, adminUsername, adminPassword))

	rec := serve(h, withCookie(httptest.NewRequest(http.MethodGet, "/login", nil), c))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/settings" {
		t.Errorf("status %d, Location %q; want 303 to /settings", rec.Code, rec.Header().Get("Location"))
	}
}

func TestLogoutEndsSession(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)
	c := sessionCookie(login(h, adminUsername, adminPassword))

	req := withCookie(httptest.NewRequest(http.MethodPost, "/logout", nil), c)
	req.Header.Set("HX-Request", "true")
	rec := serve(h, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	// The response replaces the Disable Administration button; it does not redirect.
	if got := rec.Header().Get("HX-Redirect"); got != "" {
		t.Errorf("HX-Redirect = %q, want none", got)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "Enable Administration") || strings.Contains(body, "Disable Administration") {
		t.Errorf("logout body = %q, want the Enable Administration link", body)
	}
	cleared := sessionCookie(rec)
	if cleared == nil || cleared.MaxAge >= 0 || cleared.Path != "/" {
		t.Errorf("logout cookie = %+v, want expired (Max-Age=0) with Path=/", cleared)
	}
	if n := countRows(t, sqlDB, "sessions"); n != 0 {
		t.Errorf("sessions after logout = %d, want 0", n)
	}
	// The settings page is public, but the old cookie no longer signs in:
	// it shows Enable Administration and its changes are refused.
	rec = serve(h, withCookie(httptest.NewRequest(http.MethodGet, "/settings", nil), c))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Enable Administration") {
		t.Errorf("old cookie after logout: status %d, want the public page with Enable Administration", rec.Code)
	}
	req = withCookie(httptest.NewRequest(http.MethodPost, "/settings", strings.NewReader(validSettingsForm().Encode())), c)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	if rec := serve(h, req); rec.Code != http.StatusUnauthorized {
		t.Errorf("old cookie after logout: save status %d, want 401", rec.Code)
	}
}

func TestLogoutRequiresSessionAndHTMX(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)
	c := sessionCookie(login(h, adminUsername, adminPassword))

	// Without HX-Request the logout is refused and the session survives.
	if rec := serve(h, withCookie(httptest.NewRequest(http.MethodPost, "/logout", nil), c)); rec.Code != http.StatusForbidden {
		t.Errorf("logout without HX-Request: status %d, want 403", rec.Code)
	}
	if rec := serve(h, withCookie(httptest.NewRequest(http.MethodGet, "/settings", nil), c)); rec.Code != http.StatusOK {
		t.Errorf("session after refused logout: status %d, want 200", rec.Code)
	}

	// Without a session, logout redirects to the login page.
	req := httptest.NewRequest(http.MethodPost, "/logout", nil)
	req.Header.Set("HX-Request", "true")
	if rec := serve(h, req); rec.Code != http.StatusUnauthorized || rec.Header().Get("HX-Redirect") != "/login" {
		t.Errorf("logout without session: status %d, HX-Redirect %q", rec.Code, rec.Header().Get("HX-Redirect"))
	}
}

func TestSettingsSubpathIsNotFound(t *testing.T) {
	t.Parallel()
	h, _ := newTestServer(t)

	if rec := serve(h, httptest.NewRequest(http.MethodGet, "/settings/nothing", nil)); rec.Code != http.StatusNotFound {
		t.Errorf("unknown path: status %d, want 404", rec.Code)
	}
}

func TestSecurityHeaders(t *testing.T) {
	t.Parallel()
	h, _ := newTestServer(t)
	for _, path := range []string{"/", "/apps/clocks", "/login"} {
		rec := serve(h, httptest.NewRequest(http.MethodGet, path, nil))
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options = %q", path, got)
		}
		if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
			t.Errorf("%s: X-Frame-Options = %q", path, got)
		}
		if got := rec.Header().Get("Content-Security-Policy"); got != "default-src 'self'; style-src 'self' 'unsafe-inline'" {
			t.Errorf("%s: Content-Security-Policy = %q", path, got)
		}
	}
}

// auditLines returns the lines written to the audit log at path.
func auditLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatalf("read audit log: %v", err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func TestAuditLogRecordsLoginsAndAdminChanges(t *testing.T) {
	t.Parallel()
	logPath := filepath.Join(t.TempDir(), "audit.log")
	audit, err := auditlog.Open(logPath)
	if err != nil {
		t.Fatalf("auditlog.Open: %v", err)
	}
	srv, sqlDB := newServer(t, audit)
	h := srv.Handler()
	seedAdmin(t, sqlDB)

	// GET requests are not logged.
	serve(h, httptest.NewRequest(http.MethodGet, "/", nil))
	serve(h, httptest.NewRequest(http.MethodGet, "/login", nil))

	login(h, adminUsername, "wrong")
	rec := login(h, adminUsername, adminPassword)
	c := sessionCookie(rec)
	serve(h, withCookie(formRequest("/logout", nil, true), c))

	lines := auditLines(t, logPath)
	if len(lines) != 3 {
		t.Fatalf("audit lines = %d, want 3:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	wants := []string{
		"192.0.2.1 POST /login 422 login failed admin@example.com",
		"192.0.2.1 POST /login 204 login ok admin@example.com",
		"192.0.2.1 POST /logout 200 logout ok",
	}
	for i, want := range wants {
		if !strings.Contains(lines[i], want) {
			t.Errorf("line %d = %q, want it to contain %q", i, lines[i], want)
		}
	}
}

func TestAuditLogRecordsSettingsChanges(t *testing.T) {
	t.Parallel()
	logPath := filepath.Join(t.TempDir(), "audit.log")
	audit, err := auditlog.Open(logPath)
	if err != nil {
		t.Fatalf("auditlog.Open: %v", err)
	}
	srv, sqlDB := newServer(t, audit)
	h := srv.Handler()
	c := adminSession(t, h, sqlDB)

	if rec := serve(h, adminRequest(http.MethodPost, "/settings", validSettingsForm(), c)); rec.Code != http.StatusOK {
		t.Fatalf("save settings: status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}

	fake := fakeShipsServer(t, http.StatusOK, fakeShipsFeed)
	srv.ships = ships.NewWithOptions(sqlDB, ships.Options{URL: fake.URL})
	form := validSettingsForm()
	form.Set("update_ships", "1")
	if rec := serve(h, adminRequest(http.MethodPost, "/settings", form, c)); rec.Code != http.StatusOK {
		t.Fatalf("update ships: status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}

	var lines []string
	for _, line := range auditLines(t, logPath) {
		if strings.Contains(line, "POST /settings") {
			lines = append(lines, line)
		}
	}
	wants := []string{
		"POST /settings 200 settings saved",
		"POST /settings 200 settings saved; ships updated",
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

func TestAuditLogRecordsRefusedMutation(t *testing.T) {
	t.Parallel()
	logPath := filepath.Join(t.TempDir(), "audit.log")
	audit, err := auditlog.Open(logPath)
	if err != nil {
		t.Fatalf("auditlog.Open: %v", err)
	}
	srv, sqlDB := newServer(t, audit)
	h := srv.Handler()
	seedAdmin(t, sqlDB)

	serve(h, formRequest("/login", url.Values{"username": {adminUsername}}, false))

	lines := auditLines(t, logPath)
	if len(lines) != 1 || !strings.Contains(lines[0], "POST /login 403") {
		t.Errorf("audit lines = %q, want one line for the refused POST", lines)
	}
}
