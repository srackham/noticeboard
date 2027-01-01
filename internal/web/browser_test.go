package web

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	osexec "os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"noticeboard/internal/settings"
)

var (
	sharedBrowserOnce   sync.Once
	sharedBrowserCtx    context.Context
	sharedBrowserCancel context.CancelFunc
	sharedAllocCancel   context.CancelFunc
	sharedBrowserErr    error
)

// TestMain starts nothing eagerly; the shared Chrome process is launched only if
// a browser test actually runs, then closed once all tests finish.
func TestMain(m *testing.M) {
	code := m.Run()
	if sharedBrowserCancel != nil {
		sharedBrowserCancel()
	}
	if sharedAllocCancel != nil {
		sharedAllocCancel()
	}
	os.Exit(code)
}

// browserContext returns a context for a headless Chrome browser. The test is
// skipped when Chrome or Chromium is not installed, or with -short, so the rest
// of the suite still runs on machines without a browser.
func browserContext(t *testing.T) context.Context {
	t.Helper()
	return browserContextTimeout(t, 60*time.Second)
}

// browserContextTimeout is browserContext with a custom lifetime for the
// browser, for tests that have to wait for a slow timer.
func browserContextTimeout(t *testing.T, timeout time.Duration) context.Context {
	t.Helper()
	found := false
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "chrome"} {
		if _, err := osexec.LookPath(name); err == nil {
			found = true
			break
		}
	}
	if !found {
		t.Skip("Chrome or Chromium not found")
	}

	sharedBrowserOnce.Do(func() {
		opts := append(chromedp.DefaultExecAllocatorOptions[:],
			// The sandbox needs user namespaces, which are not available everywhere.
			chromedp.Flag("no-sandbox", true),
		)
		allocCtx, cancelAlloc := chromedp.NewExecAllocator(context.Background(), opts...)
		rootCtx, cancelBrowser := chromedp.NewContext(allocCtx)
		// The first call starts the browser process and makes rootCtx usable as
		// a parent for isolated tabs.
		if err := chromedp.Do(rootCtx); err != nil {
			sharedBrowserErr = err
			cancelBrowser()
			cancelAlloc()
			return
		}
		sharedAllocCancel = cancelAlloc
		sharedBrowserCtx = rootCtx
		sharedBrowserCancel = cancelBrowser
	})
	if sharedBrowserErr != nil {
		t.Fatalf("start browser: %v", sharedBrowserErr)
	}

	// Each test gets its own browser context, so cookies and storage do not
	// leak between tests while sharing the one Chrome process.
	ctx, cancelBrowser := chromedp.NewContext(sharedBrowserCtx, chromedp.WithNewBrowserContext())
	t.Cleanup(cancelBrowser)
	ctx, cancelTimeout := context.WithTimeout(ctx, timeout)
	t.Cleanup(cancelTimeout)
	return ctx
}

// TestClocksPageRendersInBrowser loads /apps/clocks in Chrome and checks the rendered
// page: the document title, the nine tiles with their times, and the colours the
// stylesheet derives from the settings' CSS custom properties.
func TestClocksPageRendersInBrowser(t *testing.T) {
	t.Parallel()
	h, _ := newTestServer(t)
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx := browserContext(t)

	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/apps/clocks")); err != nil {
		t.Fatalf("navigate: %v", err)
	}
	if err := chromedp.Do(ctx, chromedp.WaitVisible(`[data-testid="clocks"]`)); err != nil {
		t.Fatalf("clocks grid not visible: %v", err)
	}

	docTitle, err := chromedp.Run(ctx, chromedp.Title())
	if err != nil {
		t.Fatalf("title: %v", err)
	}
	if docTitle != "World Clocks" {
		t.Errorf("document title = %q, want %q", docTitle, "World Clocks")
	}

	label, err := chromedp.Run(ctx, chromedp.Text(`[data-timezone="UTC"] .label`))
	if err != nil {
		t.Fatalf("UTC label: %v", err)
	}
	if label != "UTC" {
		t.Errorf("UTC label = %q, want %q", label, "UTC")
	}

	timeText, err := chromedp.Run(ctx, chromedp.Text(`[data-timezone="UTC"] time`))
	if err != nil {
		t.Fatalf("UTC time: %v", err)
	}
	if timeText != "14:05" {
		t.Errorf("UTC time = %q, want %q (the seeded time)", timeText, "14:05")
	}

	tiles, err := chromedp.Run(ctx, chromedp.Evaluate[int](
		`document.querySelectorAll('[data-testid="clock"]').length`))
	if err != nil {
		t.Fatalf("count tiles: %v", err)
	}
	if tiles != 9 {
		t.Errorf("tiles = %d, want 9", tiles)
	}

	// The colours come from the settings row through CSS custom properties, so
	// they only appear once the stylesheet has been applied.
	colours, err := chromedp.Run(ctx, chromedp.Evaluate[[]string](`
		[
			getComputedStyle(document.querySelector('[data-timezone="UTC"] .value')).color,
			getComputedStyle(document.querySelector('[data-timezone="Asia/Kolkata"] .value')).color
		]`))
	if err != nil {
		t.Fatalf("read colours: %v", err)
	}
	if want := "rgb(178, 34, 34)"; colours[0] != want {
		t.Errorf("UTC clock colour = %q, want %q", colours[0], want)
	}
	if want := "rgb(34, 139, 34)"; colours[1] != want {
		t.Errorf("non-UTC clock colour = %q, want %q", colours[1], want)
	}
}

// TestClocksPagePollsInBrowser checks that the HTMX poll keeps the page current:
// a settings change made while the page is open appears without a reload.
func TestClocksPagePollsInBrowser(t *testing.T) {
	t.Parallel()
	srv, sqlDB := newServer(t, nil)
	exec(t, sqlDB, `UPDATE settings SET refresh_seconds = 1`)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	ctx := browserContext(t)

	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/apps/clocks")); err != nil {
		t.Fatalf("navigate: %v", err)
	}
	if err := chromedp.Do(ctx, chromedp.WaitVisible(`[data-testid="title"]`)); err != nil {
		t.Fatalf("title not visible: %v", err)
	}

	// Change the title behind the page's back; the next poll must pick it up.
	exec(t, sqlDB, `UPDATE settings SET title = 'Harbour'`)
	_, err := chromedp.Run(ctx, chromedp.Poll[bool](
		`document.querySelector('[data-testid="title"]').textContent === 'Harbour'`,
		chromedp.WithPollingInterval(100*time.Millisecond),
		chromedp.WithPollingTimeout(10*time.Second),
	))
	if err != nil {
		t.Fatalf("title did not update from the poll: %v", err)
	}

	title, err := chromedp.Run(ctx, chromedp.Text(`[data-testid="title"]`))
	if err != nil {
		t.Fatalf("read title: %v", err)
	}
	if title != "Harbour" {
		t.Errorf("title = %q, want %q", title, "Harbour")
	}
}

// waitFor polls the JavaScript expression in the page until it is true. Errors
// are ignored and retried, because a navigation in flight destroys the
// JavaScript execution context that the next evaluation needs.
func waitFor(context context.Context, expression string) error {
	return waitForTimeout(context, expression, 10*time.Second)
}

// waitForTimeout is waitFor with a custom timeout.
func waitForTimeout(context context.Context, expression string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		ok, err := chromedp.Run(context, chromedp.Evaluate[bool](expression))
		if err == nil && ok {
			return nil
		}
		lastErr = err
		time.Sleep(100 * time.Millisecond)
	}
	if lastErr != nil {
		return lastErr
	}
	return errors.New("timed out waiting for " + expression)
}

// loginInBrowser opens the login page, fills in the form and presses the Log in
// button, then waits for the settings page. It leaves the browser logged in.
func loginInBrowser(t *testing.T, ctx context.Context, baseURL string) {
	t.Helper()
	if _, err := chromedp.Run(ctx, chromedp.Navigate(baseURL+"/login")); err != nil {
		t.Fatalf("navigate to the login page: %v", err)
	}
	if err := chromedp.Do(ctx,
		chromedp.WaitVisible(`#login-form`),
		chromedp.SendKeys(`#username`, adminUsername),
		chromedp.SendKeys(`#password`, adminPassword),
		chromedp.Click(`#login-form button[type="submit"]`),
	); err != nil {
		t.Fatalf("log in: %v", err)
	}
	// The login response carries HX-Redirect: /settings, so HTMX navigates there.
	if err := waitFor(ctx, `location.pathname === "/settings" &&
		document.querySelector('[data-testid="logout"]') !== null`); err != nil {
		t.Fatalf("settings page did not load after logging in: %v", err)
	}
}

// TestAdminLoginInBrowser logs in through the login page's Log in button.
func TestAdminLoginInBrowser(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx := browserContext(t)

	loginInBrowser(t, ctx, ts.URL)

	menu, err := chromedp.Run(ctx, chromedp.Text(`[data-testid="menu-administration"]`))
	if err != nil {
		t.Fatalf("read the admin menu: %v", err)
	}
	if menu != "Settings" {
		t.Errorf("menu item = %q, want %q", menu, "Settings")
	}
	if n := countRows(t, sqlDB, "sessions"); n != 1 {
		t.Errorf("sessions rows = %d, want 1", n)
	}
}

// TestAdminLoginReturnsToPreviousPage opens the login page from a table page
// and checks that the login returns to that page, not to the settings page.
func TestAdminLoginReturnsToPreviousPage(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx := browserContext(t)

	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/tables/clocks")); err != nil {
		t.Fatalf("navigate to the clocks table page: %v", err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`window.location.assign("/login"), true`)); err != nil {
		t.Fatalf("open the login page: %v", err)
	}
	if err := chromedp.Do(ctx,
		chromedp.WaitVisible(`#login-form`),
		chromedp.SendKeys(`#username`, adminUsername),
		chromedp.SendKeys(`#password`, adminPassword),
		chromedp.Click(`#login-form button[type="submit"]`),
	); err != nil {
		t.Fatalf("log in: %v", err)
	}
	if err := waitFor(ctx, `location.pathname === "/tables/clocks" &&
		document.querySelector('#table-grid') !== null`); err != nil {
		t.Fatalf("did not return to the table page after logging in: %v", err)
	}
	if n := countRows(t, sqlDB, "sessions"); n != 1 {
		t.Errorf("sessions rows = %d, want 1", n)
	}
}

// TestAdminLogoutInBrowser logs in, then logs out through the settings page's
// Disable Administration button, and checks that the session is gone.
func TestAdminLogoutInBrowser(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx := browserContext(t)

	loginInBrowser(t, ctx, ts.URL)

	if err := chromedp.Do(ctx, chromedp.Click(`[data-testid="logout"]`)); err != nil {
		t.Fatalf("click Disable Administration: %v", err)
	}
	// Disable Administration is replaced by Enable Administration, and the page stays put.
	if err := waitFor(ctx, `location.pathname === "/settings" &&
		document.querySelector('[data-testid="login"]') !== null &&
		document.querySelector('[data-testid="logout"]') === null`); err != nil {
		t.Fatalf("menu after logging out: %v", err)
	}

	// The session is gone: a fresh request for the settings page is the public
	// page, which offers Enable Administration instead of Disable Administration.
	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/settings")); err != nil {
		t.Fatalf("navigate to the settings page: %v", err)
	}
	if err := waitFor(ctx, `location.pathname === "/settings" &&
		document.querySelector('[data-testid="login"]') !== null &&
		document.querySelector('[data-testid="logout"]') === null`); err != nil {
		t.Fatalf("settings page should be public after logging out: %v", err)
	}
	if n := countRows(t, sqlDB, "sessions"); n != 0 {
		t.Errorf("sessions rows = %d, want 0", n)
	}
}

// TestAdminEnableInBrowser logs in through the settings page's Enable
// Administration link and checks that the page returns with Disable Administration.
func TestAdminEnableInBrowser(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx := browserContext(t)

	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/settings")); err != nil {
		t.Fatalf("navigate to the settings page: %v", err)
	}
	if err := waitFor(ctx, `document.querySelector('[data-testid="login"]') !== null`); err != nil {
		t.Fatalf("settings page did not offer Enable Administration: %v", err)
	}
	if err := chromedp.Do(ctx, chromedp.Click(`[data-testid="login"]`)); err != nil {
		t.Fatalf("click Enable Administration: %v", err)
	}
	if err := chromedp.Do(ctx,
		chromedp.WaitVisible(`#login-form`),
		chromedp.SendKeys(`#username`, adminUsername),
		chromedp.SendKeys(`#password`, adminPassword),
		chromedp.Click(`#login-form button[type="submit"]`),
	); err != nil {
		t.Fatalf("log in: %v", err)
	}
	if err := waitFor(ctx, `location.pathname === "/settings" &&
		document.querySelector('[data-testid="logout"]') !== null &&
		document.querySelector('[data-testid="login"]') === null`); err != nil {
		t.Fatalf("settings page did not show Disable Administration after logging in: %v", err)
	}
	if n := countRows(t, sqlDB, "sessions"); n != 1 {
		t.Errorf("sessions rows = %d, want 1", n)
	}
}

// setField sets the value of the form field with the given id.
func setField(ctx context.Context, id, value string) error {
	expression := fmt.Sprintf(`(() => {
		const field = document.getElementById(%q);
		if (!field) { return "no field " + %q; }
		field.value = %q;
		return "";
	})()`, id, id, value)
	msg, err := chromedp.Run(ctx, chromedp.Evaluate[string](expression))
	if err != nil {
		return err
	}
	if msg != "" {
		return errors.New(msg)
	}
	return nil
}

// statusColour returns the computed colour of the settings form's status line.
func statusColour(ctx context.Context) (string, error) {
	return chromedp.Run(ctx, chromedp.Evaluate[string](`getComputedStyle(document.getElementById("status-line")).color`))
}

// settingsStatus is the condition for a save outcome shown in the status line:
// the class and the text must both match.
func settingsStatus(class, text string) string {
	return fmt.Sprintf(`(() => {
		const line = document.getElementById("status-line");
		return !!line && line.classList.contains(%q) &&
			document.getElementById("status-text").textContent === %q;
	})()`, class, text)
}

// saveSettings presses the settings form's Save Settings button.
func saveSettings(t *testing.T, ctx context.Context) {
	t.Helper()
	if err := chromedp.Do(ctx, chromedp.Click(`#settings-form button[type="submit"]`)); err != nil {
		t.Fatalf("save the settings: %v", err)
	}
}

// TestAdminSettingsStatusInBrowser checks the save outcome in the status line: a
// green "Settings saved" after a valid save, and a red "Failed to save settings"
// with the field error after a rejected one.
func TestAdminSettingsStatusInBrowser(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx := browserContext(t)
	loginInBrowser(t, ctx, ts.URL)

	if err := setField(ctx, "title", "Harbour"); err != nil {
		t.Fatalf("set the title: %v", err)
	}
	saveSettings(t, ctx)
	if err := waitFor(ctx, settingsStatus("status-ok", "Settings saved")); err != nil {
		t.Fatalf("green success status not shown: %v", err)
	}
	if colour, err := statusColour(ctx); err != nil {
		t.Fatalf("read the status colour: %v", err)
	} else if colour != "rgb(46, 125, 50)" {
		t.Errorf("success colour = %q, want %q", colour, "rgb(46, 125, 50)")
	}

	// A title over the length limit is rejected with 422, so the form comes back red.
	if err := setField(ctx, "title", strings.Repeat("x", settings.MaxTitleLength+1)); err != nil {
		t.Fatalf("set an invalid title: %v", err)
	}
	saveSettings(t, ctx)
	if err := waitFor(ctx, settingsStatus("status-error", "Failed to save settings")); err != nil {
		t.Fatalf("red failure status not shown: %v", err)
	}
	if colour, err := statusColour(ctx); err != nil {
		t.Fatalf("read the failure colour: %v", err)
	} else if colour != "rgb(178, 34, 34)" {
		t.Errorf("failure colour = %q, want %q", colour, "rgb(178, 34, 34)")
	}
	ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`document.querySelector('[data-testid="error-title"]') !== null`))
	if err != nil {
		t.Fatalf("look for the field error: %v", err)
	}
	if !ok {
		t.Error("field error for the title is missing")
	}
}

// TestAdminMenuNavigationInBrowser follows the sidebar links to the clocks
// table page and back, checking the current-page marker on the way.
func TestAdminMenuNavigationInBrowser(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx := browserContext(t)
	loginInBrowser(t, ctx, ts.URL)

	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`document.querySelector('[data-testid="menu-clocks-table"]').click(), true`)); err != nil {
		t.Fatalf("click the clocks menu item: %v", err)
	}
	if err := waitFor(ctx, `location.pathname === "/tables/clocks" &&
		document.querySelector('#table-grid') !== null`); err != nil {
		t.Fatalf("the clocks table page did not load: %v", err)
	}
	if ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`document.querySelector('[data-testid="menu-clocks-table"]').getAttribute("aria-current") === "page"`)); err != nil || !ok {
		t.Errorf("the clocks item is not marked current (%v)", err)
	}

	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`document.querySelector('[data-testid="menu-administration"]').click(), true`)); err != nil {
		t.Fatalf("click the Settings menu item: %v", err)
	}
	if err := waitFor(ctx, `location.pathname === "/settings" &&
		document.querySelector('#settings-form') !== null`); err != nil {
		t.Fatalf("the settings page did not load: %v", err)
	}
	if ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`document.querySelector('[data-testid="menu-administration"]').getAttribute("aria-current") === "page"`)); err != nil || !ok {
		t.Errorf("the Settings item is not marked current (%v)", err)
	}
}

// TestAdminSettingsReachClocksInBrowser saves a new title on the settings page, then
// loads the clocks page and checks that the same settings row is used there.
func TestAdminSettingsReachClocksInBrowser(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx := browserContext(t)
	loginInBrowser(t, ctx, ts.URL)

	if err := setField(ctx, "title", "Harbour"); err != nil {
		t.Fatalf("set the title: %v", err)
	}
	saveSettings(t, ctx)
	if err := waitFor(ctx, settingsStatus("status-ok", "Settings saved")); err != nil {
		t.Fatalf("the save was not confirmed: %v", err)
	}

	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/apps/clocks")); err != nil {
		t.Fatalf("navigate to the clocks page: %v", err)
	}
	if err := waitFor(ctx, `document.querySelector('[data-testid="title"]').textContent === "Harbour"`); err != nil {
		t.Fatalf("the clocks page does not show the new title: %v", err)
	}
}

// TestAdminIdleLogoutInBrowser uses the shortest supported login timeout, 0.1
// minutes (6 seconds), but rewrites the page's timer value to 3 seconds so the
// test runs quickly while still checking the rendered timeout and logout flow.
func TestAdminIdleLogoutInBrowser(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)
	exec(t, sqlDB, `UPDATE settings SET login_timeout = 0.1`)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		body := rec.Body.Bytes()
		if r.Method == http.MethodGet && r.URL.Path == settingsPath {
			const want = `data-idle-timeout="6"`
			if !bytes.Contains(body, []byte(want)) {
				t.Errorf("settings page missing %s", want)
			}
			body = bytes.ReplaceAll(body, []byte(want), []byte(`data-idle-timeout="3"`))
		}
		for k, vals := range rec.Header() {
			for _, v := range vals {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(rec.Code)
		_, _ = w.Write(body)
	}))
	defer ts.Close()
	ctx := browserContext(t)

	loginInBrowser(t, ctx, ts.URL)

	// Activity before the timeout is due must keep the session alive.
	time.Sleep(1 * time.Second)
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`document.dispatchEvent(new MouseEvent("mousemove")), true`)); err != nil {
		t.Fatalf("dispatch activity: %v", err)
	}
	time.Sleep(2 * time.Second) // 3 s after loading, the original deadline
	ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`location.pathname === "/settings"`))
	if err != nil {
		t.Fatalf("read the location: %v", err)
	}
	if !ok {
		t.Fatal("the session ended even though there was activity")
	}

	// With no further activity the idle log-out fires about 3 s after the activity.
	if err := waitForTimeout(ctx,
		`location.pathname === "/login" && document.querySelector("#login-form") !== null`,
		10*time.Second); err != nil {
		t.Fatalf("the idle log-out did not happen: %v", err)
	}
	if n := countRows(t, sqlDB, "sessions"); n != 0 {
		t.Errorf("sessions after the idle log-out = %d, want 0", n)
	}
}
