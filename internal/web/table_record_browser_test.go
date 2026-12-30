package web

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
)

// TestTableRecordPageNavigationInBrowser checks the grid's Open and Add Record
// links, the Close link's grid state, and saving a record back to the grid.
func TestTableRecordPageNavigationInBrowser(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx := browserContext(t)
	loginInBrowser(t, ctx, ts.URL)

	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/tables/clocks?q=Asia&sort=label")); err != nil {
		t.Fatalf("navigate to the clocks table: %v", err)
	}
	if err := waitFor(ctx, `document.querySelector('[data-testid="table-row"] .actions a.button') !== null`); err != nil {
		t.Fatalf("table grid did not load: %v", err)
	}

	// Open the first matching record.
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`(document.querySelector('[data-testid="table-row"] .actions a.button').click(), true)`)); err != nil {
		t.Fatalf("click Open: %v", err)
	}
	if err := waitFor(ctx, `location.pathname.startsWith("/tables/clocks/") &&
		location.pathname !== "/tables/clocks/new" && document.getElementById("table-form") !== null`); err != nil {
		t.Fatalf("record page did not load: %v", err)
	}
	title, err := chromedp.Run(ctx, chromedp.Title())
	if err != nil {
		t.Fatalf("read title: %v", err)
	}
	if !strings.HasPrefix(title, "clocks record ") || !strings.HasSuffix(title, " · Noticeboard") {
		t.Errorf("record page title = %q", title)
	}
	closeHref, err := chromedp.Run(ctx, chromedp.Evaluate[string](
		`document.querySelector('#table-form a.button').getAttribute("href")`))
	if err != nil {
		t.Fatalf("read Close link: %v", err)
	}
	for _, want := range []string{"page=1", "q=Asia", "sort=label"} {
		if !strings.Contains(closeHref, want) {
			t.Errorf("Close href = %q, want it to contain %q", closeHref, want)
		}
	}

	// Close returns to the same grid state.
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`(document.querySelector('#table-form a.button').click(), true)`)); err != nil {
		t.Fatalf("click Close: %v", err)
	}
	if err := waitFor(ctx, `location.pathname === "/tables/clocks" &&
		location.search.includes("q=Asia") && location.search.includes("sort=label") &&
		document.getElementById("table-grid") !== null`); err != nil {
		t.Fatalf("Close did not return to the grid state: %v", err)
	}

	// Add Record opens the New-record page; Close comes back to the grid.
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`(document.querySelector('[data-testid="add-record"]').click(), true)`)); err != nil {
		t.Fatalf("click Add Record: %v", err)
	}
	if err := waitFor(ctx, `location.pathname === "/tables/clocks/new" &&
		document.getElementById("table-form") !== null`); err != nil {
		t.Fatalf("New-record page did not load: %v", err)
	}
	title, err = chromedp.Run(ctx, chromedp.Title())
	if err != nil {
		t.Fatalf("read New-record title: %v", err)
	}
	if title != "New clocks record · Noticeboard" {
		t.Errorf("New-record title = %q, want %q", title, "New clocks record · Noticeboard")
	}
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`(document.querySelector('#table-form a.button').click(), true)`)); err != nil {
		t.Fatalf("click Close on New-record page: %v", err)
	}
	if err := waitFor(ctx, `location.pathname === "/tables/clocks" &&
		location.search.includes("q=Asia") && document.getElementById("table-grid") !== null`); err != nil {
		t.Fatalf("Close from New-record page did not return to the grid: %v", err)
	}

	// Save an existing record and return to the grid state.
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`(document.querySelector('[data-testid="table-row"] .actions a.button').click(), true)`)); err != nil {
		t.Fatalf("click Open again: %v", err)
	}
	if err := waitFor(ctx, `document.getElementById("field-label") !== null`); err != nil {
		t.Fatalf("record form did not load: %v", err)
	}
	if err := setField(ctx, "field-label", "China Updated"); err != nil {
		t.Fatalf("set label: %v", err)
	}
	if err := chromedp.Do(ctx, chromedp.Click(`#table-form button[type="submit"]`)); err != nil {
		t.Fatalf("click Save: %v", err)
	}
	if err := waitFor(ctx, `location.pathname === "/tables/clocks" &&
		location.search.includes("q=Asia") && location.search.includes("sort=label") &&
		document.getElementById("table-grid") !== null &&
		document.body.textContent.includes("China Updated")`); err != nil {
		t.Fatalf("Save did not return to the updated grid: %v", err)
	}
}

// TestTableRecordSavePreservesValuesAfterLoginInBrowser checks that an
// anonymous Save goes to the login page and the typed record values return
// after logging in.
func TestTableRecordSavePreservesValuesAfterLoginInBrowser(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx := browserContext(t)

	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/tables/clocks/1?page=1")); err != nil {
		t.Fatalf("navigate to the record page: %v", err)
	}
	if err := waitFor(ctx, `document.getElementById("field-label") !== null`); err != nil {
		t.Fatalf("record page did not load: %v", err)
	}
	if err := setField(ctx, "field-label", "Draft label"); err != nil {
		t.Fatalf("set label: %v", err)
	}
	if err := chromedp.Do(ctx, chromedp.Click(`#table-form button[type="submit"]`)); err != nil {
		t.Fatalf("click Save: %v", err)
	}
	if err := waitFor(ctx, `location.pathname === "/login" &&
		document.getElementById("login-form") !== null`); err != nil {
		t.Fatalf("anonymous Save did not go to the login page: %v", err)
	}
	if err := chromedp.Do(ctx,
		chromedp.SendKeys(`#username`, adminUsername),
		chromedp.SendKeys(`#password`, adminPassword),
		chromedp.Click(`#login-form button[type="submit"]`),
	); err != nil {
		t.Fatalf("log in: %v", err)
	}
	if err := waitFor(ctx, `location.pathname === "/tables/clocks/1" &&
		location.search === "?page=1" &&
		document.getElementById("field-label") !== null &&
		document.getElementById("field-label").value === "Draft label"`); err != nil {
		t.Fatalf("record page did not restore the typed values after login: %v", err)
	}
	if removed, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`sessionStorage.getItem("noticeboard.unsavedRecord") === null`)); err != nil || !removed {
		t.Errorf("saved record values should be removed after restore (%v)", err)
	}
}
