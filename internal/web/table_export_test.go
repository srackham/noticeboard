package web

import (
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestTablePageShowsExportLinks(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	body := tableFullPage(t, h, c, timezonesPath+"?q=Asia")
	fragment := tableBody(t, h, c, timezonesPath+"?q=Asia")
	for _, body := range []string{body, fragment} {
		for _, want := range []string{
			`data-testid="export-csv"`,
			`href="/admin/tables/timezones/export?format=csv&amp;q=Asia"`,
			`data-testid="export-json"`,
			`href="/admin/tables/timezones/export?format=json&amp;q=Asia"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("table response missing %q:\n%s", want, body)
			}
		}
	}

	// Add Record is immediately to the left of the export buttons.
	addAt := strings.Index(body, `data-testid="add-record"`)
	csvAt := strings.Index(body, `data-testid="export-csv"`)
	jsonAt := strings.Index(body, `data-testid="export-json"`)
	if addAt < 0 || csvAt < 0 || jsonAt < 0 || !(addAt < csvAt && csvAt < jsonAt) {
		t.Errorf("Add Record and export buttons are out of order:\n%s", body)
	}
	if !strings.Contains(body, `>Add Record</button>`) {
		t.Error("the button text should be Add Record")
	}

	// The grid fragment refreshes the export links out of band.
	if !strings.Contains(fragment, `hx-swap-oob="true"`) {
		t.Errorf("grid fragment does not refresh the export links:\n%s", fragment)
	}
}

func TestTableExportCSV(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	rec := serve(h, withCookie(httptest.NewRequest(http.MethodGet,
		timezonesPath+"/export?format=csv", nil), c))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/csv") {
		t.Errorf("Content-Type = %q, want text/csv", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="timezones.csv"` {
		t.Errorf("Content-Disposition = %q", got)
	}

	rows, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("read CSV: %v", err)
	}
	header := []string{"id", "label", "zone", "enabled", "sort"}
	if len(rows) != 10 {
		t.Fatalf("CSV rows = %d, want 10 (header plus 9 clocks)", len(rows))
	}
	if !slices.Equal(rows[0], header) {
		t.Errorf("CSV header = %v, want %v", rows[0], header)
	}
	if !slices.Equal(rows[1], []string{"1", "UTC", "UTC", "1", "10"}) {
		t.Errorf("first CSV row = %v, want the UTC clock", rows[1])
	}

	// The export follows the active search filter.
	rec = serve(h, withCookie(httptest.NewRequest(http.MethodGet,
		timezonesPath+"/export?format=csv&q=Asia", nil), c))
	rows, err = csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("read filtered CSV: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("filtered CSV rows = %d, want 4 (header plus 3 clocks)", len(rows))
	}
	for _, row := range rows[1:] {
		if !strings.Contains(row[2], "Asia/") {
			t.Errorf("filtered CSV row has zone %q, want an Asia zone", row[2])
		}
	}
}

func TestTableExportJSON(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	rec := serve(h, withCookie(httptest.NewRequest(http.MethodGet,
		timezonesPath+"/export?format=json", nil), c))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="timezones.json"` {
		t.Errorf("Content-Disposition = %q", got)
	}

	var records []map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &records); err != nil {
		t.Fatalf("read JSON: %v", err)
	}
	if len(records) != 9 {
		t.Fatalf("JSON records = %d, want 9", len(records))
	}
	want := map[string]string{"id": "1", "label": "UTC", "zone": "UTC", "enabled": "1", "sort": "10"}
	for key, value := range want {
		if records[0][key] != value {
			t.Errorf("first JSON record[%s] = %q, want %q", key, records[0][key], value)
		}
	}

	rec = serve(h, withCookie(httptest.NewRequest(http.MethodGet,
		timezonesPath+"/export?format=json&q=Asia", nil), c))
	records = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &records); err != nil {
		t.Fatalf("read filtered JSON: %v", err)
	}
	if len(records) != 3 {
		t.Fatalf("filtered JSON records = %d, want 3", len(records))
	}
	for _, record := range records {
		if !strings.Contains(record["zone"], "Asia/") {
			t.Errorf("filtered JSON record has zone %q, want an Asia zone", record["zone"])
		}
	}
}

func TestTableExportEmpty(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	exec(t, sqlDB, `DELETE FROM timezones`)

	csvRec := serve(h, withCookie(httptest.NewRequest(http.MethodGet,
		timezonesPath+"/export?format=csv", nil), c))
	rows, err := csv.NewReader(strings.NewReader(csvRec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("read empty CSV: %v", err)
	}
	if len(rows) != 1 {
		t.Errorf("empty CSV rows = %d, want the header only", len(rows))
	}

	jsonRec := serve(h, withCookie(httptest.NewRequest(http.MethodGet,
		timezonesPath+"/export?format=json", nil), c))
	var records []map[string]string
	if err := json.Unmarshal(jsonRec.Body.Bytes(), &records); err != nil {
		t.Fatalf("read empty JSON: %v", err)
	}
	if len(records) != 0 {
		t.Errorf("empty JSON records = %d, want 0", len(records))
	}
}

func TestTableExportErrors(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	for _, tt := range []struct {
		path string
		want int
	}{
		{path: timezonesPath + "/export?format=xml", want: http.StatusBadRequest},
		{path: "/admin/tables/nope/export?format=csv", want: http.StatusNotFound},
	} {
		rec := serve(h, withCookie(httptest.NewRequest(http.MethodGet, tt.path, nil), c))
		if rec.Code != tt.want {
			t.Errorf("GET %s: status = %d, want %d", tt.path, rec.Code, tt.want)
		}
	}

	// The export route needs a session like the rest of the admin pages.
	rec := serve(h, httptest.NewRequest(http.MethodGet, timezonesPath+"/export?format=csv", nil))
	if rec.Code != http.StatusSeeOther {
		t.Errorf("without session: status = %d, want 303", rec.Code)
	}
}

func TestXratesExportLinks(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	seedRates(t, sqlDB)

	full := tableFullPage(t, h, c, xratesPath+"?q=USD")
	fragment := tableBody(t, h, c, xratesPath+"?q=USD")
	for _, body := range []string{full, fragment} {
		for _, want := range []string{
			`data-testid="export-csv"`,
			`href="/admin/tables/xrates/export?format=csv&amp;q=USD"`,
			`data-testid="export-json"`,
			`href="/admin/tables/xrates/export?format=json&amp;q=USD"`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("xrates table response missing %q:\n%s", want, body)
			}
		}
	}
}

func TestXratesExport(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	seedRates(t, sqlDB)

	rec := serve(h, withCookie(httptest.NewRequest(http.MethodGet,
		xratesPath+"/export?format=csv", nil), c))
	if rec.Code != http.StatusOK {
		t.Fatalf("CSV status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="xrates.csv"` {
		t.Errorf("CSV Content-Disposition = %q", got)
	}
	rows, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("read xrates CSV: %v", err)
	}
	if len(rows) != 7 {
		t.Fatalf("CSV rows = %d, want 7 (header plus 6 rates)", len(rows))
	}
	if !slices.Equal(rows[0], []string{"id", "updated_at", "rate", "currency_code"}) {
		t.Errorf("CSV header = %v", rows[0])
	}
	foundNZD := false
	for _, row := range rows[1:] {
		if row[3] == "NZD" {
			foundNZD = true
			if row[2] != "1.5" {
				t.Errorf("NZD CSV rate = %q, want 1.5", row[2])
			}
		}
	}
	if !foundNZD {
		t.Error("NZD row missing from CSV")
	}

	// The active search is applied to the export.
	rec = serve(h, withCookie(httptest.NewRequest(http.MethodGet,
		xratesPath+"/export?format=csv&q=USD", nil), c))
	rows, err = csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("read filtered xrates CSV: %v", err)
	}
	if len(rows) != 2 || rows[1][3] != "USD" {
		t.Errorf("filtered CSV = %v, want the USD row only", rows)
	}

	rec = serve(h, withCookie(httptest.NewRequest(http.MethodGet,
		xratesPath+"/export?format=json", nil), c))
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="xrates.json"` {
		t.Errorf("JSON Content-Disposition = %q", got)
	}
	var records []map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &records); err != nil {
		t.Fatalf("read xrates JSON: %v", err)
	}
	if len(records) != 6 {
		t.Fatalf("JSON records = %d, want 6", len(records))
	}
	foundNZD = false
	for _, record := range records {
		if record["currency_code"] == "NZD" {
			foundNZD = true
			if record["rate"] != "1.5" {
				t.Errorf("NZD JSON rate = %q, want 1.5", record["rate"])
			}
		}
	}
	if !foundNZD {
		t.Error("NZD record missing from JSON")
	}

	rec = serve(h, withCookie(httptest.NewRequest(http.MethodGet,
		xratesPath+"/export?format=json&q=USD", nil), c))
	records = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &records); err != nil {
		t.Fatalf("read filtered xrates JSON: %v", err)
	}
	if len(records) != 1 || records[0]["currency_code"] != "USD" {
		t.Errorf("filtered JSON = %v, want the USD record only", records)
	}
}
