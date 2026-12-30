package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// TestTablePagePollsInBrowser opens a table page and checks both halves of the
// live update: a poll that finds no change leaves the grid element in place, and
// a change made behind the page's back appears without a reload.
func TestTablePagePollsInBrowser(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	exec(t, sqlDB, `UPDATE settings SET table_poll_seconds = 1`)
	polled := make(chan struct{}, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isHTMX(r) && r.URL.Query().Get("v") != "" {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			if rec.Code == http.StatusNoContent {
				select {
				case polled <- struct{}{}:
				default:
				}
			}
			for k, vals := range rec.Header() {
				for _, v := range vals {
					w.Header().Add(k, v)
				}
			}
			w.WriteHeader(rec.Code)
			_, _ = w.Write(rec.Body.Bytes())
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer ts.Close()
	ctx := browserContext(t)

	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+clocksPath)); err != nil {
		t.Fatalf("navigate to the clocks table: %v", err)
	}
	if err := waitFor(ctx, `document.querySelector('#table-grid') !== null &&
		document.body.textContent.includes("UTC")`); err != nil {
		t.Fatalf("the clocks table did not load: %v", err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`(window.__grid = document.querySelector('#table-grid'), true)`)); err != nil {
		t.Fatalf("remember the grid element: %v", err)
	}

	// An unchanged poll must answer 204, so htmx leaves the element alone.
	select {
	case <-polled:
	case <-time.After(5 * time.Second):
		t.Fatal("no unchanged poll answered 204")
	}
	same, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`document.querySelector('#table-grid') === window.__grid`))
	if err != nil {
		t.Fatalf("compare the grid element: %v", err)
	}
	if !same {
		t.Error("an unchanged poll swapped the grid; it should have answered 204")
	}

	// A change made outside the page is picked up by the next poll.
	exec(t, sqlDB, `UPDATE clocks SET label = 'Harbour' WHERE id = 1`)
	if err := waitFor(ctx, `document.body.textContent.includes("Harbour")`); err != nil {
		t.Fatalf("the changed row did not appear from the poll: %v", err)
	}
}
