package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

const hintsPath = "/tables/hints"

func TestHintsTablePageAndSidebar(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	exec(t, sqlDB, `INSERT INTO hints (form, field, hint) VALUES ('custom', 'field', 'Custom hint')`)

	body := tableFullPage(t, h, c, hintsPath+"?q=Custom+hint")
	for _, want := range []string{
		`data-testid="menu-scanners-table"`,
		`data-testid="menu-hints-table" aria-current="page"`,
		">form</a>",
		">field</a>",
		">hint</a>",
		"Custom hint",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("hints table page missing %q", want)
		}
	}
}

func TestHintsTableCRUD(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	newForm := tableBody(t, h, c, hintsPath+"/new")
	for _, want := range []string{
		`id="field-form" name="form"`,
		`id="field-field" name="field"`,
		`id="field-hint" name="hint"`,
		`<p class="hint">form</p>`,
	} {
		if !strings.Contains(newForm, want) {
			t.Errorf("new hint form missing %q:\n%s", want, newForm)
		}
	}

	form := url.Values{
		"form":  {"custom"},
		"field": {"field"},
		"hint":  {"Custom hint"},
	}
	rec := serve(h, adminRequest(http.MethodPost, hintsPath, form, c))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("create status = %d, want 204:\n%s", rec.Code, rec.Body.String())
	}
	var id int64
	if err := sqlDB.QueryRow(`SELECT id FROM hints WHERE form = 'custom' AND field = 'field'`).Scan(&id); err != nil {
		t.Fatalf("read created hint: %v", err)
	}

	form.Set("hint", "Displayed custom hint")
	rec = serve(h, adminRequest(http.MethodPost, hintsPath+"/"+strconv.FormatInt(id, 10)+"?page=1", form, c))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("update status = %d, want 204:\n%s", rec.Code, rec.Body.String())
	}
	var hint string
	if err := sqlDB.QueryRow(`SELECT hint FROM hints WHERE id = ?`, id).Scan(&hint); err != nil {
		t.Fatalf("read updated hint: %v", err)
	}
	if hint != "Displayed custom hint" {
		t.Errorf("stored hint = %q", hint)
	}

	bad := url.Values{"form": {"custom"}, "field": {"field"}, "hint": {"Duplicate"}}
	rec = serve(h, adminRequest(http.MethodPost, hintsPath, bad, c))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "already have a hint") {
		t.Errorf("duplicate create: status %d, body:\n%s", rec.Code, rec.Body.String())
	}

	rec = serve(h, adminRequest(http.MethodDelete, hintsPath+"/"+strconv.FormatInt(id, 10)+"?page=1", nil, c))
	if rec.Code != http.StatusOK {
		t.Fatalf("delete status = %d, want 200", rec.Code)
	}
}

func TestTableFormHintsComeFromHintsTable(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	// A field with no hints row falls back to the field name.
	exec(t, sqlDB, `DELETE FROM hints WHERE form = 'scanners' AND field = 'client_ip'`)
	body := tableBody(t, h, c, "/tables/scanners/new")
	if !strings.Contains(body, `<p class="hint">client_ip</p>`) {
		t.Errorf("scanners form hint missing its field-name fallback:\n%s", body)
	}

	// A stored hint overrides the field name on both the new and edit forms.
	exec(t, sqlDB, `INSERT INTO hints (form, field, hint) VALUES ('scanners', 'client_ip', 'IPv4 address of the scanner')`)
	for _, path := range []string{"/tables/scanners/new", "/tables/scanners/1"} {
		if path == "/tables/scanners/1" {
			rec := serve(h, adminRequest(http.MethodPost, "/tables/scanners",
				url.Values{"scanner_ip": {"192.0.2.10"}, "client_ip": {"198.51.100.10"}}, c))
			if rec.Code != http.StatusNoContent {
				t.Fatalf("create scanner status = %d, want 204", rec.Code)
			}
		}
		form := tableBody(t, h, c, path)
		if !strings.Contains(form, `<p class="hint">IPv4 address of the scanner</p>`) {
			t.Errorf("%s: stored hint missing:\n%s", path, form)
		}
	}
}

func TestSettingsHintsComeFromHintsTable(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	if _, err := sqlDB.Exec(`UPDATE hints SET hint = 'Custom title hint' WHERE form = 'settings' AND field = 'title'`); err != nil {
		t.Fatalf("update title hint: %v", err)
	}
	if _, err := sqlDB.Exec(`DELETE FROM hints WHERE form = 'settings' AND field = 'refresh_seconds'`); err != nil {
		t.Fatalf("delete refresh hint: %v", err)
	}

	body := tableFullPage(t, h, c, "/settings")
	if !strings.Contains(body, `<p class="hint">Custom title hint</p>`) {
		t.Errorf("stored settings hint missing:\n%s", body)
	}
	if !strings.Contains(body, `<p class="hint">refresh_seconds</p>`) {
		t.Errorf("settings hint fallback missing:\n%s", body)
	}
}
