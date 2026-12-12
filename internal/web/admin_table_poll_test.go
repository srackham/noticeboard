package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// pollVersion reads the content version from the grid's poll URL in body.
func pollVersion(t *testing.T, body string) string {
	t.Helper()
	m := regexp.MustCompile(`hx-get="/tables/[^"]*v=([0-9a-f]+)"`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("grid poll URL with a version missing:\n%s", body)
	}
	return m[1]
}

// tablePoll fetches path as an HTMX poll.
func tablePoll(t *testing.T, h http.Handler, c *http.Cookie, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := withCookie(httptest.NewRequest(http.MethodGet, path, nil), c)
	req.Header.Set("HX-Request", "true")
	return serve(h, req)
}

func TestTablePollReturnsNotModified(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	v := pollVersion(t, tableBody(t, h, c, clocksPath))
	rec := tablePoll(t, h, c, clocksPath+"?page=1&v="+v)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204:\n%s", rec.Code, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Errorf("204 body = %q, want empty", rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "" {
		t.Errorf("204 Content-Type = %q, want none", ct)
	}
}

// TestTablePollReturnsGridAfterChange checks that a write outside the handlers,
// such as a scheduler refresh, changes the version.
func TestTablePollReturnsGridAfterChange(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	v := pollVersion(t, tableBody(t, h, c, clocksPath))
	if _, err := sqlDB.Exec(`UPDATE clocks SET label = 'Changed' WHERE id = 1`); err != nil {
		t.Fatalf("change a clock: %v", err)
	}

	rec := tablePoll(t, h, c, clocksPath+"?page=1&v="+v)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Changed") {
		t.Errorf("changed row missing from the polled grid:\n%s", rec.Body.String())
	}
	if newV := pollVersion(t, rec.Body.String()); newV == v {
		t.Errorf("version = %q, want a new one", newV)
	} else if rec := tablePoll(t, h, c, clocksPath+"?page=1&v="+newV); rec.Code != http.StatusNoContent {
		t.Errorf("poll with the new version: status = %d, want 204", rec.Code)
	}
}

// TestTablePollIntervalComesFromSettings checks that the grid uses the Tables
// setting, and that a change to it reaches an open grid on the next poll.
func TestTablePollIntervalComesFromSettings(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	body := tableBody(t, h, c, clocksPath)
	if !strings.Contains(body, `hx-trigger="every 5s"`) {
		t.Fatalf("grid polls at the default interval:\n%s", body)
	}
	v := pollVersion(t, body)

	form := validSettingsForm()
	form.Set("table_poll_seconds", "3")
	if rec := serve(h, adminRequest(http.MethodPost, "/settings", form, c)); rec.Code != http.StatusOK {
		t.Fatalf("save the interval: status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}

	rec := tablePoll(t, h, c, clocksPath+"?page=1&v="+v)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 after the interval changed:\n%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `hx-trigger="every 3s"`) {
		t.Errorf("grid did not pick up the new interval:\n%s", rec.Body.String())
	}
}

// TestTablePollVersionIsStateScoped checks that a version from one grid state
// does not silence another.
func TestTablePollVersionIsStateScoped(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	v := pollVersion(t, tableBody(t, h, c, clocksPath))
	rec := tablePoll(t, h, c, clocksPath+"?q=UTC&v="+v)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Showing 1–1 of 1 records.") {
		t.Errorf("searched grid missing:\n%s", rec.Body.String())
	}
}

// TestTableGridPollAttributes checks that the page, the poll fragment and the
// out-of-band refresh all carry the polling attributes.
func TestTableGridPollAttributes(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)

	want := []string{
		`hx-get="` + clocksPath + `?page=1&amp;v=`,
		`hx-trigger="every 5s"`,
		`hx-swap="outerHTML"`,
		`hx-sync="this:drop"`,
	}
	for name, body := range map[string]string{
		"page":     tableFullPage(t, h, c, clocksPath),
		"fragment": tableBody(t, h, c, clocksPath),
	} {
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s missing %q:\n%s", name, w, body)
			}
		}
	}

	form := url.Values{
		"label":    {"Honolulu"},
		"timezone": {"Pacific/Honolulu"},
		"enabled":  {"0"},
		"sort":     {"42"},
	}
	rec := serve(h, adminRequest(http.MethodPost, clocksPath, form, c))
	if rec.Code != http.StatusOK {
		t.Fatalf("create: status = %d, want 200:\n%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `hx-swap-oob="true"`) || !strings.Contains(body, `hx-trigger="every 5s"`) {
		t.Errorf("out-of-band grid lacks the polling attributes:\n%s", body)
	}
}

// TestTablePollUserActionsAbortPolls checks that the controls that change the
// grid state abort an in-flight poll, so a stale poll cannot undo them, and
// that the record form does not, so a poll cannot abort a save.
func TestTablePollUserActionsAbortPolls(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	setPageSize(t, h, c, "5")

	body := tableFullPage(t, h, c, clocksPath)
	for _, want := range []string{
		`<form id="table-search"`,
		`data-testid="add-record"`,
		`class="sort"`,
		`>Previous</button>`,
		`>Next</button>`,
	} {
		i := strings.Index(body, want)
		if i < 0 {
			t.Fatalf("missing %q:\n%s", want, body)
		}
		if !strings.Contains(htmlTagAt(body, i), `hx-sync="#table-grid:replace"`) {
			t.Errorf("%q should abort an in-flight poll:\n%s", want, htmlTagAt(body, i))
		}
	}
	form := tableBody(t, h, c, clocksPath+"/new")
	i := strings.Index(form, `hx-post="`)
	if i < 0 {
		t.Fatalf("record form missing hx-post:\n%s", form)
	}
	if tag := htmlTagAt(form, i); strings.Contains(tag, "hx-sync") {
		t.Errorf("the record form must not synchronize with the grid:\n%s", tag)
	}
}

// htmlTagAt returns the start tag containing position i.
func htmlTagAt(body string, i int) string {
	start := strings.LastIndex(body[:i+1], "<")
	if start < 0 {
		start = 0
	}
	end := strings.Index(body[start:], ">")
	if end < 0 {
		return body[start:]
	}
	return body[start : start+end+1]
}

// TestTablePollURLsStayClean checks that the version is only in the grid's own
// poll URL, not in the links the user can copy or follow.
func TestTablePollURLsStayClean(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	c := adminSession(t, h, sqlDB)
	setPageSize(t, h, c, "5")

	body := tableBody(t, h, c, clocksPath)
	if n := strings.Count(body, "v="); n != 1 {
		t.Errorf("v= appears %d times, want only the grid's poll URL:\n%s", n, body)
	}
	for _, want := range []string{
		`hx-get="` + clocksPath + `?page=2"`,
		`/export?format=csv"`,
		`/edit?page=1"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q:\n%s", want, body)
		}
	}
}
