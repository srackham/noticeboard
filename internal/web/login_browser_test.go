package web

import (
	"net/http/httptest"
	"testing"

	"github.com/chromedp/chromedp"
)

// TestLoginCancelReturnsToPreviousPageInBrowser checks that Cancel goes back to
// the page the login form was opened from, not always to /apps/clocks.
func TestLoginCancelReturnsToPreviousPageInBrowser(t *testing.T) {
	t.Parallel()
	h, _ := newTestServer(t)
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx := browserContext(t)

	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/apps/xrates")); err != nil {
		t.Fatalf("navigate to /apps/xrates: %v", err)
	}
	if err := waitFor(ctx, `document.getElementById("xrates") !== null`); err != nil {
		t.Fatalf("/apps/xrates did not load: %v", err)
	}

	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/login")); err != nil {
		t.Fatalf("navigate to the login page: %v", err)
	}
	if err := waitFor(ctx, `document.readyState === "complete" &&
		document.querySelector('[data-testid="login-cancel"]') !== null`); err != nil {
		t.Fatalf("login page did not load: %v", err)
	}

	if err := chromedp.Do(ctx, chromedp.Click(`[data-testid="login-cancel"]`)); err != nil {
		t.Fatalf("click Cancel: %v", err)
	}
	if err := waitFor(ctx, `location.pathname === "/apps/xrates" &&
		document.getElementById("xrates") !== null`); err != nil {
		t.Fatalf("Cancel did not return to the previous page: %v", err)
	}
}
