package web

import (
	"math"
	"net/http/httptest"
	"testing"

	"github.com/chromedp/chromedp"
)

// TestTableToolbarAlignmentInBrowser checks that the search input spans the
// Add Record/Export button row.
func TestTableToolbarAlignmentInBrowser(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx := browserContext(t)
	loginInBrowser(t, ctx, ts.URL)

	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/tables/clocks")); err != nil {
		t.Fatalf("navigate to the clocks table: %v", err)
	}
	if err := waitFor(ctx, `document.querySelector('[data-testid="add-record"]') !== null`); err != nil {
		t.Fatalf("table toolbar did not load: %v", err)
	}

	rects, err := chromedp.Run(ctx, chromedp.Evaluate[map[string]float64](`(() => {
		const search = document.getElementById("table-search-input").getBoundingClientRect();
		const add = document.querySelector('[data-testid="add-record"]').getBoundingClientRect();
		const csv = document.querySelector('[data-testid="export-csv"]').getBoundingClientRect();
		const json = document.querySelector('[data-testid="export-json"]').getBoundingClientRect();
		return {
			searchLeft: search.left, searchRight: search.right,
			addLeft: add.left, csvLeft: csv.left,
			jsonLeft: json.left, jsonRight: json.right,
		};
	})()`))
	if err != nil {
		t.Fatalf("read toolbar geometry: %v", err)
	}

	if math.Abs(rects["searchLeft"]-rects["addLeft"]) > 1 {
		t.Errorf("search left = %v, Add Record left = %v; want alignment", rects["searchLeft"], rects["addLeft"])
	}
	if math.Abs(rects["searchRight"]-rects["jsonRight"]) > 1 {
		t.Errorf("search right = %v, Export JSON right = %v; want alignment", rects["searchRight"], rects["jsonRight"])
	}
	if !(rects["addLeft"] < rects["csvLeft"] && rects["csvLeft"] < rects["jsonLeft"]) {
		t.Errorf("button order = Add Record %v, Export CSV %v, Export JSON %v", rects["addLeft"], rects["csvLeft"], rects["jsonLeft"])
	}
}
