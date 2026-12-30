package web

import (
	"net/http/httptest"
	"testing"

	"github.com/chromedp/chromedp"
)

// TestTableSearchClearReloadsInBrowser checks that clearing the search box with
// its own clear button reloads the unfiltered grid.
func TestTableSearchClearReloadsInBrowser(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx := browserContext(t)
	loginInBrowser(t, ctx, ts.URL)

	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/tables/clocks?q=Asia")); err != nil {
		t.Fatalf("navigate to the filtered table: %v", err)
	}
	if err := waitFor(ctx, `document.querySelectorAll('[data-testid="table-row"]').length === 3`); err != nil {
		t.Fatalf("filtered table did not load: %v", err)
	}

	// Simulate the browser's clear (x) button: empty the input and fire search.
	if ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => {
		const input = document.getElementById("table-search-input");
		input.value = "";
		input.dispatchEvent(new Event("search"));
		return true;
	})()`)); err != nil || !ok {
		t.Fatalf("clear the search box: %v", err)
	}

	// The grid reloads with every row, and the q filter is gone from the URL.
	if err := waitFor(ctx, `document.querySelectorAll('[data-testid="table-row"]').length === 9 &&
		(new URLSearchParams(location.search).get("q") || "") === ""`); err != nil {
		t.Fatalf("the unfiltered grid did not reload: %v", err)
	}
}
