package web

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// TestTableSortInBrowser checks that clicking a column heading sorts the grid,
// and clicking it again reverses the order.
func TestTableSortInBrowser(t *testing.T) {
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
	labelHeading := `a.sort[href*="sort=label"]`
	if err := waitFor(ctx, `document.querySelector('`+labelHeading+`') !== null`); err != nil {
		t.Fatalf("sort headings did not load: %v", err)
	}

	firstLabel := `document.querySelector('[data-testid="table-row"] td:nth-child(3)').textContent`
	if _, err := chromedp.Run(ctx, chromedp.Click(labelHeading)); err != nil {
		t.Fatalf("click the label heading: %v", err)
	}
	if err := waitFor(ctx, firstLabel+` === "Canada"`); err != nil {
		t.Fatalf("label ascending did not put Canada first: %v", err)
	}

	if _, err := chromedp.Run(ctx, chromedp.Click(labelHeading)); err != nil {
		t.Fatalf("click the label heading again: %v", err)
	}
	if err := waitFor(ctx, firstLabel+` === "Ukraine"`); err != nil {
		t.Fatalf("label descending did not put Ukraine first: %v", err)
	}

	location, err := chromedp.Run(ctx, chromedp.Evaluate[string](`window.location.search`))
	if err != nil {
		t.Fatalf("read the page URL: %v", err)
	}
	for _, want := range []string{"sort=label", "dir=desc"} {
		if !strings.Contains(location, want) {
			t.Errorf("URL = %q, want it to contain %q", location, want)
		}
	}
}
