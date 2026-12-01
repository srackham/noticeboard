package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"noticeboard/internal/settings"
	"noticeboard/internal/xrates"
)

// TestUpdateNowInBrowser presses the dashboard's Update Now button, then opens
// the exchange rates page to check that the fetched rates are shown.
func TestUpdateNowInBrowser(t *testing.T) {
	srv, sqlDB := newServer(t, nil)
	seedAdmin(t, sqlDB)
	if err := settings.SetRatesKey(t.Context(), sqlDB, "test-app"); err != nil {
		t.Fatalf("SetRatesKey: %v", err)
	}
	fake := fakeRatesServer(t, http.StatusOK, fakeRatesBody)
	srv.rates = xrates.NewWithOptions(sqlDB, xrates.Options{
		BaseURL: fake.URL + "/",
		Now:     func() time.Time { return fixedNow },
	})

	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	ctx := browserContext(t)
	loginInBrowser(t, ctx, ts.URL)

	if err := chromedp.Do(ctx, chromedp.Click(`[data-testid="update-rates"]`)); err != nil {
		t.Fatalf("click Update Now: %v", err)
	}
	want := fmt.Sprintf("Settings saved: rates updated at %d:%02d", fixedNow.Local().Hour(), fixedNow.Local().Minute())
	if err := waitFor(ctx, settingsStatus("status-ok", want)); err != nil {
		t.Fatalf("Update Now status not shown: %v", err)
	}
	if n := countRows(t, sqlDB, "xrates"); n != 6 {
		t.Errorf("xrates rows = %d, want 6", n)
	}

	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/xrates")); err != nil {
		t.Fatalf("navigate to /xrates: %v", err)
	}
	if err := waitFor(ctx, `document.querySelector('[data-currency="USD"]') !== null`); err != nil {
		t.Fatalf("exchange rates page did not load: %v", err)
	}
	value, err := chromedp.Run(ctx, chromedp.Text(`[data-currency="USD"] td.value`))
	if err != nil {
		t.Fatalf("read the USD value: %v", err)
	}
	if value != "1.5000" {
		t.Errorf("USD value = %q, want %q", value, "1.5000")
	}
}
