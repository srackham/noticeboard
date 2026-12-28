package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

const scannersPath = "/tables/scanners"

func TestScannersTablePageAndSidebar(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	exec(t, sqlDB, `INSERT INTO scanners (scanner_name, scanner_ip, client_name, client_ip) VALUES ('Front desk', '192.0.2.10', 'Reception', '198.51.100.10')`)

	body := tableFullPage(t, h, c, scannersPath)
	for _, want := range []string{
		`data-testid="menu-scans-table"`,
		`data-testid="menu-scanners-table" aria-current="page"`,
		">scanner_name</a>",
		">scanner_ip</a>",
		">client_name</a>",
		">client_ip</a>",
		"Front desk",
		"192.0.2.10",
		"Reception",
		"198.51.100.10",
		"Showing 1–1 of 1 records.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("scanners table page missing %q", want)
		}
	}
	if strings.Index(body, `data-testid="menu-scans-table"`) > strings.Index(body, `data-testid="menu-scanners-table"`) {
		t.Error("scanners menu item should be after scans")
	}
}

func TestScannersTableCRUD(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	newForm := tableBody(t, h, c, scannersPath+"/new")
	for _, want := range []string{
		`id="field-scanner_name" name="scanner_name" type="text" value=""`,
		`id="field-scanner_ip" name="scanner_ip"`,
		`id="field-client_name" name="client_name" type="text" value=""`,
		`id="field-client_ip" name="client_ip"`,
		`pattern=`,
	} {
		if !strings.Contains(newForm, want) {
			t.Errorf("new scanner form missing %q:\n%s", want, newForm)
		}
	}
	for _, field := range []string{"scanner_name", "client_name"} {
		if strings.Contains(newForm, `id="field-`+field+`" name="`+field+`" type="text" value="" required`) {
			t.Errorf("new scanner form field %s must be optional", field)
		}
	}

	form := url.Values{
		"scanner_name": {"Front desk"},
		"scanner_ip":   {"192.0.2.10"},
		"client_name":  {"Reception"},
		"client_ip":    {"198.51.100.10"},
	}
	rec := serve(h, adminRequest(http.MethodPost, scannersPath, form, c))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("create status = %d, want 204:\n%s", rec.Code, rec.Body.String())
	}
	var id int64
	if err := sqlDB.QueryRow(`SELECT id FROM scanners WHERE scanner_ip = '192.0.2.10'`).Scan(&id); err != nil {
		t.Fatalf("read created scanner: %v", err)
	}

	form.Set("client_name", "Office")
	form.Set("client_ip", "198.51.100.11")
	rec = serve(h, adminRequest(http.MethodPost, scannersPath+"/"+strconv.FormatInt(id, 10)+"?page=1", form, c))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("update status = %d, want 204:\n%s", rec.Code, rec.Body.String())
	}
	var name, ip string
	if err := sqlDB.QueryRow(`SELECT client_name, client_ip FROM scanners WHERE id = ?`, id).Scan(&name, &ip); err != nil {
		t.Fatalf("read updated scanner: %v", err)
	}
	if name != "Office" || ip != "198.51.100.11" {
		t.Errorf("stored client = %q/%q, want Office/198.51.100.11", name, ip)
	}

	bad := url.Values{"scanner_ip": {"192.0.2.10"}, "client_ip": {"not-an-ip"}}
	rec = serve(h, adminRequest(http.MethodPost, scannersPath, bad, c))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Client IP must be an IPv4 address") {
		t.Errorf("bad create: status %d, body:\n%s", rec.Code, rec.Body.String())
	}

	rec = serve(h, adminRequest(http.MethodDelete, scannersPath+"/"+strconv.FormatInt(id, 10)+"?page=1", nil, c))
	if rec.Code != http.StatusOK {
		t.Fatalf("delete status = %d, want 200", rec.Code)
	}
	if n := countRows(t, sqlDB, "scanners"); n != 0 {
		t.Errorf("scanners rows = %d after delete, want 0", n)
	}
}
