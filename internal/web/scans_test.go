package web

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

const scansPath = "/tables/scans"

func TestScansTablePageAndSidebar(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	exec(t, sqlDB, `INSERT INTO scans
		(timestamp, consumed, scanner_ip, client_ip, type, data)
		VALUES ('2026-12-23 15:45', 0, '192.0.2.5', '192.0.2.10', 'visitor', 'VISITOR-42')`)

	body := tableFullPage(t, h, c, scansPath)
	for _, want := range []string{
		`data-testid="menu-ships-table"`,
		`data-testid="menu-scans-table" aria-current="page"`,
		">timestamp <span",
		">consumed</a>",
		">scanner_ip</a>",
		">client_ip</a>",
		">type</a>",
		">data</a>",
		"192.0.2.5",
		"VISITOR-42",
		"Showing 1–1 of 1 records.",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("scans table page missing %q", want)
		}
	}
	if strings.Index(body, `data-testid="menu-scans-table"`) > strings.Index(body, `data-testid="menu-ships-table"`) {
		t.Error("scans menu item should be before ships")
	}
}

func TestScansTableCRUD(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	newForm := tableBody(t, h, c, scansPath+"/new")
	for _, want := range []string{
		`id="field-type" name="type"`,
		`<option value="odometer_digit">odometer_digit</option>`,
		`name="consumed" type="text" value="0"`,
		`id="field-data" name="data" type="text" value=""`,
	} {
		if !strings.Contains(newForm, want) {
			t.Errorf("new scan form missing %q:\n%s", want, newForm)
		}
	}
	if strings.Contains(newForm, `id="field-data" name="data" type="text" value="" required`) {
		t.Error("data field must be optional")
	}

	form := url.Values{
		"timestamp":  {"2026-12-23 15:45"},
		"consumed":   {"0"},
		"scanner_ip": {"192.0.2.5"},
		"client_ip":  {"192.0.2.10"},
		"type":       {"pickup_count"},
		"data":       {"PICKUP-3"},
	}
	rec := serve(h, adminRequest(http.MethodPost, scansPath, form, c))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("create status = %d, want 204:\n%s", rec.Code, rec.Body.String())
	}
	var id int64
	if err := sqlDB.QueryRow(`SELECT id FROM scans WHERE data = 'PICKUP-3'`).Scan(&id); err != nil {
		t.Fatalf("read created scan: %v", err)
	}

	editForm := tableBody(t, h, c, scansPath+"/"+strconv.FormatInt(id, 10))
	if !strings.Contains(editForm, `<option value="pickup_count" selected>pickup_count</option>`) {
		t.Errorf("edit form does not select the stored type:\n%s", editForm)
	}

	form.Set("consumed", "1")
	form.Set("type", "vehicle")
	form.Set("data", "VEHICLE-7")
	rec = serve(h, adminRequest(http.MethodPost, scansPath+"/"+strconv.FormatInt(id, 10)+"?page=1", form, c))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("update status = %d, want 204:\n%s", rec.Code, rec.Body.String())
	}
	var consumed int
	var typ, data string
	if err := sqlDB.QueryRow(`SELECT consumed, type, data FROM scans WHERE id = ?`, id).Scan(&consumed, &typ, &data); err != nil {
		t.Fatalf("read updated scan: %v", err)
	}
	if consumed != 1 || typ != "vehicle" || data != "VEHICLE-7" {
		t.Errorf("stored = consumed %d, %q, %q", consumed, typ, data)
	}

	form.Set("data", "")
	rec = serve(h, adminRequest(http.MethodPost, scansPath+"/"+strconv.FormatInt(id, 10)+"?page=1", form, c))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("blank data update status = %d, want 204:\n%s", rec.Code, rec.Body.String())
	}
	if err := sqlDB.QueryRow(`SELECT data FROM scans WHERE id = ?`, id).Scan(&data); err != nil {
		t.Fatalf("read blank updated scan: %v", err)
	}
	if data != "" {
		t.Errorf("stored data = %q, want blank", data)
	}

	bad := url.Values{
		"timestamp": {"2026-12-23 15:45"},
		"consumed":  {"0"},
		"type":      {"order"},
		"data":      {"X"},
	}
	rec = serve(h, adminRequest(http.MethodPost, scansPath, bad, c))
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "Type must be one of the listed scan types.") {
		t.Errorf("bad create: status %d, body:\n%s", rec.Code, rec.Body.String())
	}

	rec = serve(h, adminRequest(http.MethodDelete, scansPath+"/"+strconv.FormatInt(id, 10)+"?page=1", nil, c))
	if rec.Code != http.StatusOK {
		t.Fatalf("delete status = %d, want 200", rec.Code)
	}
	if n := countRows(t, sqlDB, "scans"); n != 0 {
		t.Errorf("scans rows = %d after delete, want 0", n)
	}
}
