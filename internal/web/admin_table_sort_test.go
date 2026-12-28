package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// TestTableSortHeadings checks that a column heading sorts the grid and that the
// sorted heading links back to the opposite direction.
func TestTableSortHeadings(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	asc := tableBody(t, h, c, clocksPath+"?sort=label")
	for _, want := range []string{
		`href="` + clocksPath + `?dir=desc&amp;sort=label"`,
		`aria-sort="ascending"`,
		`▼`,
	} {
		if !strings.Contains(asc, want) {
			t.Errorf("ascending grid missing %q:\n%s", want, asc)
		}
	}

	desc := tableBody(t, h, c, clocksPath+"?sort=label&dir=desc")
	for _, want := range []string{
		`href="` + clocksPath + `?sort=label"`,
		`aria-sort="descending"`,
		`▲`,
	} {
		if !strings.Contains(desc, want) {
			t.Errorf("descending grid missing %q:\n%s", want, desc)
		}
	}

	// Another column starts ascending and keeps the active search.
	searched := tableBody(t, h, c, clocksPath+"?q=Asia&sort=label&dir=desc")
	if want := `href="` + clocksPath + `?q=Asia&amp;sort=timezone"`; !strings.Contains(searched, want) {
		t.Errorf("searched grid missing %q:\n%s", want, searched)
	}
}

// TestTableDefaultSortIndicators checks that opening a table page marks its
// default sort column with the sort indicator.
func TestTableDefaultSortIndicators(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	exec(t, sqlDB, `INSERT INTO xrates (updated_at, rate, currency_code) VALUES ('2026-12-23 15:45', 1, 'USD')`)
	exec(t, sqlDB, `INSERT INTO ships (updated_at, ship_name) VALUES ('2026-12-23 15:45', 'SHIP')`)
	exec(t, sqlDB, `INSERT INTO scans (timestamp, consumed, scanner_ip, client_ip, type, data) VALUES ('2026-12-23 15:45:00', 0, '192.0.2.5', '192.0.2.10', 'visitor', 'QR')`)
	exec(t, sqlDB, `INSERT INTO scanners (scanner_ip, client_ip) VALUES ('192.0.2.5', '192.0.2.10')`)

	for _, tc := range []struct {
		path   string
		column string
		aria   string
		arrow  string
	}{
		{clocksPath, "sort", "ascending", "▼"},
		{xratesPath, "currency_code", "ascending", "▼"},
		{shipsPath, "arrives_at", "ascending", "▼"},
		{scansPath, "timestamp", "descending", "▲"},
		{scannersPath, "id", "ascending", "▼"},
		{hintsPath, "id", "ascending", "▼"},
	} {
		body := tableBody(t, h, c, tc.path)
		pat := regexp.MustCompile(`<th aria-sort="` + tc.aria + `"><a[^>]*>` +
			regexp.QuoteMeta(tc.column) + ` <span class="sort-arrow" aria-hidden="true">` +
			regexp.QuoteMeta(tc.arrow) + `</span></a></th>`)
		if !pat.MatchString(body) {
			t.Errorf("%s missing default sort indicator for %s", tc.path, tc.column)
		}
		if n := strings.Count(body, `class="sort-arrow"`); n != 1 {
			t.Errorf("%s sort-arrow count = %d, want 1", tc.path, n)
		}
	}
}

// TestTableSortSurvivesPaging checks that the pager, the record URLs and the
// export links carry the ordering.
func TestTableSortSurvivesPaging(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	setPageSize(t, h, c, "5")

	body := tableBody(t, h, c, clocksPath+"?sort=label&page=1")
	for _, want := range []string{
		`hx-get="` + clocksPath + `?page=2&amp;sort=label"`,
		`hx-delete="` + clocksPath + `/2?page=1&amp;sort=label"`,
		`href="` + clocksPath + `/6?page=1&amp;sort=label"`,
		`/export?format=csv&amp;sort=label"`,
		`/export?format=json&amp;sort=label"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("paged grid missing %q:\n%s", want, body)
		}
	}
}

// TestTableSortSurvivesUpdate checks that a change re-renders the grid in the
// ordering the record URL carried.
func TestTableSortSurvivesUpdate(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	id := clockID(t, sqlDB, "Asia/Kolkata")

	form := url.Values{"label": {"India"}, "timezone": {"Asia/Kolkata"}, "enabled": {"1"}, "sort": {"30"}}
	rec := serve(h, adminRequest(http.MethodPost, clocksPath+"/"+id+"?page=1&sort=label&dir=desc", form, c))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204:\n%s", rec.Code, rec.Body.String())
	}
	location := rec.Header().Get("HX-Redirect")
	for _, want := range []string{"sort=label", "dir=desc"} {
		if !strings.Contains(location, want) {
			t.Errorf("HX-Redirect = %q, want it to contain %q", location, want)
		}
	}
	if body := tableBody(t, h, c, location); !strings.Contains(body, `aria-sort="descending"`) {
		t.Errorf("refreshed grid lost the ordering:\n%s", body)
	}
}

// TestTableExportFollowsSort checks that the downloads use the grid's ordering.
func TestTableExportFollowsSort(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	rec := serve(h, withCookie(httptest.NewRequest(http.MethodGet,
		clocksPath+"/export?format=json&sort=label&dir=desc", nil), c))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	var records []map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &records); err != nil {
		t.Fatalf("read JSON: %v", err)
	}
	if len(records) != 9 {
		t.Fatalf("JSON records = %d, want 9", len(records))
	}
	if records[0]["label"] != "Ukraine" || records[8]["label"] != "Canada" {
		t.Errorf("sorted labels = %q ... %q, want Ukraine first and Canada last", records[0]["label"], records[8]["label"])
	}
}

// TestTableSortValidation checks that an unknown column or direction is refused.
func TestTableSortValidation(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	for _, query := range []string{"sort=nope", "sort=label&dir=sideways"} {
		rec := serve(h, withCookie(httptest.NewRequest(http.MethodGet, clocksPath+"?"+query, nil), c))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("GET %s = %d, want 400", query, rec.Code)
		}
	}
}
