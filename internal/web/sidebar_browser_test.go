package web

import (
	"net/http/httptest"
	"testing"

	"github.com/chromedp/chromedp"
)

// TestAdminSidebarToggleInBrowser hides the menu with the link, checks that the
// choice survives navigation, shows it again, and checks the hint-like style.
func TestAdminSidebarToggleInBrowser(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx := browserContext(t)
	loginInBrowser(t, ctx, ts.URL)

	if err := chromedp.Do(ctx, chromedp.WaitVisible(`[data-testid="sidebar-toggle"]`)); err != nil {
		t.Fatalf("toggle not visible: %v", err)
	}

	// The caption link looks like the settings hints: #666 and no underline.
	style, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](`
		[
			getComputedStyle(document.querySelector('.sidebar-toggle')).color,
			getComputedStyle(document.querySelector('.sidebar-toggle')).textDecorationLine
		]`))
	if err != nil {
		t.Fatalf("read the toggle style: %v", err)
	}
	if style[0] != "rgb(102, 102, 102)" {
		t.Errorf("toggle colour = %q, want rgb(102, 102, 102)", style[0])
	}
	if style[1] != "none" {
		t.Errorf("toggle underline = %q, want none", style[1])
	}

	// Hide the menu.
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`document.querySelector('[data-testid="sidebar-toggle"]').click(), true`)); err != nil {
		t.Fatalf("click the toggle: %v", err)
	}
	if err := waitFor(ctx, `document.body.classList.contains("sidebar-hidden") &&
		getComputedStyle(document.querySelector(".admin-sidebar")).display === "none"`); err != nil {
		t.Fatalf("menu did not hide: %v", err)
	}
	if ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`document.querySelector('[data-testid="sidebar-toggle"]').getAttribute("aria-expanded") === "false"`)); err != nil || !ok {
		t.Errorf("toggle is not marked collapsed (%v)", err)
	}

	// The choice survives navigation to another admin page.
	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/tables/clocks")); err != nil {
		t.Fatalf("navigate to the table page: %v", err)
	}
	if err := waitFor(ctx, `document.querySelector('#table-grid') !== null &&
		document.body.classList.contains("sidebar-hidden")`); err != nil {
		t.Fatalf("hidden menu was not restored: %v", err)
	}

	// Show it again, and the next page keeps it shown.
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`document.querySelector('[data-testid="sidebar-toggle"]').click(), true`)); err != nil {
		t.Fatalf("click the toggle again: %v", err)
	}
	if err := waitFor(ctx, `!document.body.classList.contains("sidebar-hidden") &&
		getComputedStyle(document.querySelector(".admin-sidebar")).display !== "none"`); err != nil {
		t.Fatalf("menu did not show: %v", err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/settings")); err != nil {
		t.Fatalf("navigate back to settings: %v", err)
	}
	if err := waitFor(ctx, `document.querySelector('#settings-form') !== null &&
		!document.body.classList.contains("sidebar-hidden")`); err != nil {
		t.Fatalf("shown menu was not restored: %v", err)
	}
}
