package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"noticeboard/internal/ships"
)

// TestShipsUpdateNowInBrowser presses the settings page's Ships Update Now button,
// then opens the ships table page to check that the downloaded ships are shown.
func TestShipsUpdateNowInBrowser(t *testing.T) {
	srv, sqlDB := newServer(t, nil)
	seedAdmin(t, sqlDB)
	fake := fakeShipsServer(t, http.StatusOK, fakeShipsFeed)
	srv.ships = ships.NewWithOptions(sqlDB, ships.Options{URL: fake.URL})

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	ctx := browserContext(t)
	loginInBrowser(t, ctx, ts.URL)

	if err := chromedp.Do(ctx, chromedp.Click(`[data-testid="update-ships"]`)); err != nil {
		t.Fatalf("click Ships Update Now: %v", err)
	}
	updated := time.Date(2026, time.December, 5, 4, 56, 0, 0, time.UTC) // 17:56 NZDT
	want := fmt.Sprintf("Ships updated at %d:%02d", updated.Local().Hour(), updated.Local().Minute())
	if err := waitFor(ctx, settingsStatus("status-ok", want)); err != nil {
		t.Fatalf("Ships Update Now status not shown: %v", err)
	}
	if n := countRows(t, sqlDB, "ships"); n != 2 {
		t.Errorf("ships rows = %d, want 2", n)
	}

	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+shipsPath)); err != nil {
		t.Fatalf("navigate to the ships table: %v", err)
	}
	if err := waitFor(ctx, `document.querySelector('[data-testid="table-grid"]') !== null &&
		document.body.textContent.includes("TAIHUA STAR")`); err != nil {
		t.Fatalf("ships table did not show the downloaded ships: %v", err)
	}
}
