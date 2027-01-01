package web

import (
	"encoding/csv"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	usersPath  = "/tables/users"
	loginsPath = "/tables/logins"
)

func TestUsersTablePageAndCRUD(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	body := tableFullPage(t, h, c, usersPath)
	if !strings.Contains(body, `data-testid="menu-users-table" aria-current="page"`) {
		t.Errorf("users table page missing current menu item")
	}

	newForm := tableBody(t, h, c, usersPath+"/new")
	for _, want := range []string{
		`id="field-pin" name="pin"`,
		`id="field-first_name" name="first_name"`,
		`id="field-last_name" name="last_name"`,
		`id="field-phone" name="phone"`,
		`id="field-email" name="email"`,
	} {
		if !strings.Contains(newForm, want) {
			t.Errorf("new user form missing %q:\n%s", want, newForm)
		}
	}

	form := url.Values{
		"pin":        {"0123"},
		"first_name": {"Ada"},
		"last_name":  {"Lovelace"},
		"phone":      {"555-0100"},
		"email":      {"ada@example.com"},
	}
	rec := serve(h, adminRequest(http.MethodPost, usersPath, form, c))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("create status = %d, want 204:\n%s", rec.Code, rec.Body.String())
	}
	var id int64
	if err := sqlDB.QueryRow(`SELECT id FROM users WHERE pin = '0123'`).Scan(&id); err != nil {
		t.Fatalf("read created user: %v", err)
	}
	if n := countRows(t, sqlDB, "users"); n != 1 {
		t.Errorf("users rows = %d, want 1", n)
	}

	body = tableFullPage(t, h, c, usersPath)
	for _, want := range []string{">pin</a>", "0123", "Ada", "Lovelace", "555-0100", "ada@example.com"} {
		if !strings.Contains(body, want) {
			t.Errorf("users grid missing %q:\n%s", want, body)
		}
	}

	form.Set("last_name", "Byron")
	form.Set("email", "")
	if rec := serve(h, adminRequest(http.MethodPost, usersPath+"/"+strconv.FormatInt(id, 10)+"?page=1", form, c)); rec.Code != http.StatusNoContent {
		t.Fatalf("update status = %d, want 204:\n%s", rec.Code, rec.Body.String())
	}
	var lastName, email string
	if err := sqlDB.QueryRow(`SELECT last_name, email FROM users WHERE id = ?`, id).Scan(&lastName, &email); err != nil {
		t.Fatalf("read updated user: %v", err)
	}
	if lastName != "Byron" || email != "" {
		t.Errorf("stored = %q, %q; want Byron, blank", lastName, email)
	}

	bad := url.Values{"pin": {"12"}, "first_name": {"Ada"}, "last_name": {"Lovelace"}}
	rec = serve(h, adminRequest(http.MethodPost, usersPath, bad, c))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "PIN must be 4 digits.") {
		t.Errorf("bad pin create: status %d, body:\n%s", rec.Code, rec.Body.String())
	}

	// Deleting the user also deletes their logins.
	if _, err := sqlDB.Exec(`INSERT INTO logins (timestamp, user_id) VALUES ('2026-12-09 01:05', ?)`, id); err != nil {
		t.Fatalf("insert login: %v", err)
	}
	rec = serve(h, adminRequest(http.MethodDelete, usersPath+"/"+strconv.FormatInt(id, 10)+"?page=1", nil, c))
	if rec.Code != http.StatusOK {
		t.Fatalf("delete status = %d, want 200", rec.Code)
	}
	if n := countRows(t, sqlDB, "users"); n != 0 {
		t.Errorf("users rows = %d after delete, want 0", n)
	}
	if n := countRows(t, sqlDB, "logins"); n != 0 {
		t.Errorf("logins rows = %d after deleting their user, want 0", n)
	}
}

func TestLoginsTablePageAndCRUD(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	exec(t, sqlDB, `INSERT INTO users (pin, first_name, last_name) VALUES ('0123', 'Ada', 'Lovelace')`)
	var userID int64
	if err := sqlDB.QueryRow(`SELECT id FROM users`).Scan(&userID); err != nil {
		t.Fatalf("read user id: %v", err)
	}

	body := tableFullPage(t, h, c, loginsPath)
	if !strings.Contains(body, `data-testid="menu-logins-table" aria-current="page"`) {
		t.Errorf("logins table page missing current menu item")
	}

	newForm := tableBody(t, h, c, loginsPath+"/new")
	for _, want := range []string{
		`id="field-timestamp" name="timestamp"`,
		`id="field-user_id" name="user_id"`,
	} {
		if !strings.Contains(newForm, want) {
			t.Errorf("new login form missing %q:\n%s", want, newForm)
		}
	}

	form := url.Values{
		"timestamp": {"2026-12-09 01:05"},
		"user_id":   {strconv.FormatInt(userID, 10)},
	}
	rec := serve(h, adminRequest(http.MethodPost, loginsPath, form, c))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("create status = %d, want 204:\n%s", rec.Code, rec.Body.String())
	}
	var id int64
	if err := sqlDB.QueryRow(`SELECT id FROM logins`).Scan(&id); err != nil {
		t.Fatalf("read created login: %v", err)
	}

	body = tableFullPage(t, h, c, loginsPath)
	for _, want := range []string{">timestamp <span", ">user_id</a>", ">user_name</a>", "2026-12-09 01:05", strconv.FormatInt(userID, 10), "Ada Lovelace"} {
		if !strings.Contains(body, want) {
			t.Errorf("logins grid missing %q:\n%s", want, body)
		}
	}

	form.Set("timestamp", "now")
	if rec := serve(h, adminRequest(http.MethodPost, loginsPath+"/"+strconv.FormatInt(id, 10)+"?page=1", form, c)); rec.Code != http.StatusNoContent {
		t.Fatalf("update status = %d, want 204:\n%s", rec.Code, rec.Body.String())
	}

	bad := url.Values{"timestamp": {"2026-12-09 01:05"}, "user_id": {"999999"}}
	rec = serve(h, adminRequest(http.MethodPost, loginsPath, bad, c))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "User ID must be an existing user.") {
		t.Errorf("missing user create: status %d, body:\n%s", rec.Code, rec.Body.String())
	}

	rec = serve(h, adminRequest(http.MethodDelete, loginsPath+"/"+strconv.FormatInt(id, 10)+"?page=1", nil, c))
	if rec.Code != http.StatusOK {
		t.Fatalf("delete status = %d, want 200", rec.Code)
	}
	if n := countRows(t, sqlDB, "logins"); n != 0 {
		t.Errorf("logins rows = %d after delete, want 0", n)
	}
}

func TestLoginsUserNameSearchOrderAndExport(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	exec(t, sqlDB, `INSERT INTO users (pin, first_name, last_name) VALUES ('0123', 'Ada', 'Lovelace')`)
	exec(t, sqlDB, `INSERT INTO users (pin, first_name, last_name) VALUES ('0456', 'Grace', 'Hopper')`)
	exec(t, sqlDB, `INSERT INTO logins (timestamp, user_id) VALUES ('2026-12-09 01:05', 1)`)
	exec(t, sqlDB, `INSERT INTO logins (timestamp, user_id) VALUES ('2026-12-09 02:05', 2)`)

	// Search matches the derived full name.
	body := tableBody(t, h, c, loginsPath+"?q=Lovelace")
	if n := strings.Count(body, `data-testid="table-row"`); n != 1 {
		t.Fatalf("rows matching Lovelace = %d, want 1:\n%s", n, body)
	}
	if !strings.Contains(body, "Ada Lovelace") || strings.Contains(body, "Grace Hopper") {
		t.Errorf("search by user_name returned the wrong rows:\n%s", body)
	}

	// The user_name heading sorts the grid.
	body = tableBody(t, h, c, loginsPath+"?sort=user_name&dir=desc")
	graceAt := strings.Index(body, "Grace Hopper")
	adaAt := strings.Index(body, "Ada Lovelace")
	if graceAt < 0 || adaAt < 0 || graceAt > adaAt {
		t.Errorf("sort=user_name&dir=desc did not put Grace before Ada:\n%s", body)
	}

	// A user rename appears without changing the login row.
	exec(t, sqlDB, `UPDATE users SET first_name = 'Augusta' WHERE id = 1`)
	body = tableBody(t, h, c, loginsPath)
	if !strings.Contains(body, "Augusta Lovelace") || strings.Contains(body, "Ada Lovelace") {
		t.Errorf("renamed user not shown in logins grid:\n%s", body)
	}

	// The export has the derived column and its value.
	rec := serve(h, withCookie(httptest.NewRequest(http.MethodGet,
		loginsPath+"/export?format=csv&q=Augusta", nil), c))
	if rec.Code != http.StatusOK {
		t.Fatalf("export status = %d, want 200", rec.Code)
	}
	rows, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("read CSV: %v", err)
	}
	if got, want := rows[0], []string{"id", "timestamp", "user_id", "user_name"}; !slices.Equal(got, want) {
		t.Errorf("CSV header = %v, want %v", got, want)
	}
	if len(rows) != 2 || rows[1][3] != "Augusta Lovelace" {
		t.Errorf("filtered CSV rows = %v, want one row with Augusta Lovelace", rows)
	}
}

func TestUserIDCardPageAndQRCode(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	exec(t, sqlDB, `INSERT INTO users (pin, first_name, last_name) VALUES ('0123', 'Ada', 'Lovelace')`)
	var id int64
	if err := sqlDB.QueryRow(`SELECT id FROM users`).Scan(&id); err != nil {
		t.Fatalf("read user id: %v", err)
	}
	idText := strconv.FormatInt(id, 10)

	grid := tableFullPage(t, h, c, usersPath)
	for _, want := range []string{
		`href="` + usersPath + `/id-card/` + idText + `"`,
		`>ID Card</a>`,
	} {
		if !strings.Contains(grid, want) {
			t.Errorf("users grid missing %q:\n%s", want, grid)
		}
	}

	body := tableFullPage(t, h, c, usersPath+"/id-card/"+idText)
	for _, want := range []string{
		"Ada Lovelace",
		`src="/qr?t=user%3A` + idText + `%3AAda&#43;Lovelace"`,
		`class="no-print" data-print>Print</button>`,
		`href="` + usersPath + `">Close</a>`,
		`data-testid="id-card"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("ID card page missing %q:\n%s", want, body)
		}
	}

	qrReq := httptest.NewRequest(http.MethodGet, "/qr?t="+url.QueryEscape("user:"+idText+":Ada Lovelace"), nil)
	qr := serve(h, qrReq)
	if qr.Code != http.StatusOK || qr.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("QR status = %d, Content-Type = %q", qr.Code, qr.Header().Get("Content-Type"))
	}
	if got := qr.Body.Bytes(); len(got) < 8 || string(got[:8]) != "\x89PNG\r\n\x1a\n" {
		t.Errorf("QR response is not a PNG")
	}

	if rec := serve(h, httptest.NewRequest(http.MethodGet, "/qr", nil)); rec.Code != http.StatusNotFound {
		t.Errorf("empty QR text status = %d, want 404", rec.Code)
	}
	if rec := serve(h, httptest.NewRequest(http.MethodGet, usersPath+"/id-card/999", nil)); rec.Code != http.StatusNotFound {
		t.Errorf("missing user ID card status = %d, want 404", rec.Code)
	}
	if rec := serve(h, httptest.NewRequest(http.MethodGet, "/tables/clocks/id-card/1", nil)); rec.Code != http.StatusNotFound {
		t.Errorf("table without ID cards status = %d, want 404", rec.Code)
	}
}
