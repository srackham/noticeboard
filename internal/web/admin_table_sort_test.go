package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// TestTableSortHeadings checks that a column heading sorts the grid and that the
// sorted heading links back to the opposite direction.
func TestTableSortHeadings(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	asc := tableBody(t, h, c, timezonesPath+"?sort=label")
	for _, want := range []string{
		`href="` + timezonesPath + `?dir=desc&amp;sort=label"`,
		`aria-sort="ascending"`,
		`▲`,
	} {
		if !strings.Contains(asc, want) {
			t.Errorf("ascending grid missing %q:\n%s", want, asc)
		}
	}

	desc := tableBody(t, h, c, timezonesPath+"?sort=label&dir=desc")
	for _, want := range []string{
		`href="` + timezonesPath + `?sort=label"`,
		`aria-sort="descending"`,
		`▼`,
	} {
		if !strings.Contains(desc, want) {
			t.Errorf("descending grid missing %q:\n%s", want, desc)
		}
	}

	// Another column starts ascending and keeps the active search.
	searched := tableBody(t, h, c, timezonesPath+"?q=Asia&sort=label&dir=desc")
	if want := `href="` + timezonesPath + `?q=Asia&amp;sort=zone"`; !strings.Contains(searched, want) {
		t.Errorf("searched grid missing %q:\n%s", want, searched)
	}
}

// TestTableSortSurvivesPaging checks that the pager, the record URLs and the
// export links carry the ordering.
func TestTableSortSurvivesPaging(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	setPageSize(t, h, c, "5")

	body := tableBody(t, h, c, timezonesPath+"?sort=label&page=1")
	for _, want := range []string{
		`hx-get="` + timezonesPath + `?page=2&amp;sort=label"`,
		`hx-delete="` + timezonesPath + `/2?page=1&amp;sort=label"`,
		`/edit?page=1&amp;sort=label"`,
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

	form := url.Values{"label": {"India"}, "zone": {"Asia/Kolkata"}, "enabled": {"1"}, "sort": {"30"}}
	rec := serve(h, adminRequest(http.MethodPost, timezonesPath+"/"+id+"?page=1&sort=label&dir=desc", form, c))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `aria-sort="descending"`) {
		t.Errorf("refreshed grid lost the ordering:\n%s", rec.Body.String())
	}
}

// TestTableExportFollowsSort checks that the downloads use the grid's ordering.
func TestTableExportFollowsSort(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	rec := serve(h, withCookie(httptest.NewRequest(http.MethodGet,
		timezonesPath+"/export?format=json&sort=label&dir=desc", nil), c))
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
		rec := serve(h, withCookie(httptest.NewRequest(http.MethodGet, timezonesPath+"?"+query, nil), c))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("GET %s = %d, want 400", query, rec.Code)
		}
	}
}
