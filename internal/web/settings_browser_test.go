package web

import (
	"net/http/httptest"
	"testing"

	"github.com/chromedp/chromedp"
)

// TestSettingsUnsavedChangesWarningInBrowser checks that an edited settings
// form cancels beforeunload, and that a successful save clears the warning.
func TestSettingsUnsavedChangesWarningInBrowser(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx := browserContext(t)
	loginInBrowser(t, ctx, ts.URL)

	// Edit a field and check that beforeunload is cancelled.
	ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => {
		document.getElementById("title").value = "Changed";
		const evt = new Event("beforeunload", { cancelable: true });
		window.dispatchEvent(evt);
		return evt.defaultPrevented;
	})()`))
	if err != nil {
		t.Fatalf("dispatch beforeunload after an edit: %v", err)
	}
	if !ok {
		t.Fatal("beforeunload was not cancelled with unsaved changes")
	}

	// Save the form; the response replaces it and resets the saved baseline.
	saveSettings(t, ctx)
	if err := waitFor(ctx, settingsStatus("status-ok", "Settings saved")); err != nil {
		t.Fatalf("settings were not saved: %v", err)
	}

	ok, err = chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => {
		const evt = new Event("beforeunload", { cancelable: true });
		window.dispatchEvent(evt);
		return evt.defaultPrevented;
	})()`))
	if err != nil {
		t.Fatalf("dispatch beforeunload after saving: %v", err)
	}
	if ok {
		t.Error("beforeunload is still cancelled after a successful save")
	}
}

// TestSettingsSaveWhileLoggedOutInBrowser checks the sign-in detour of a save
// attempted without a session: the visitor goes to the login page without the
// unsaved-changes dialog blocking it, the typed values come back afterwards,
// and they can then be saved.
func TestSettingsSaveWhileLoggedOutInBrowser(t *testing.T) {
	t.Parallel()
	h, sqlDB := newTestServer(t)
	seedAdmin(t, sqlDB)
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx := browserContext(t)

	// The settings page is public, so a visitor can edit it without logging in.
	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/settings")); err != nil {
		t.Fatalf("navigate to the settings page: %v", err)
	}
	if err := waitFor(ctx, `document.getElementById("settings-form") !== null`); err != nil {
		t.Fatalf("the settings page did not load: %v", err)
	}
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`(document.getElementById("title").value = "Draft title", true)`)); err != nil {
		t.Fatalf("edit the title: %v", err)
	}

	// The 401 that sends the visitor to the login page must not raise the
	// unsaved-changes dialog. The event is simulated here, because a real
	// dialog would block the test browser if it were raised.
	ok, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => {
		document.body.dispatchEvent(new CustomEvent("htmx:beforeOnLoad", {
			detail: { xhr: { status: 401, getResponseHeader: () => "/login" } },
		}));
		const evt = new Event("beforeunload", { cancelable: true });
		window.dispatchEvent(evt);
		return !evt.defaultPrevented &&
			sessionStorage.getItem("noticeboard.unsavedSettings") !== null;
	})()`))
	if err != nil {
		t.Fatalf("check the sign-in detour: %v", err)
	}
	if !ok {
		t.Fatal("a save without a session should skip the dialog and keep the values")
	}

	// A fresh visit restores the kept values and forgets them.
	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/settings")); err != nil {
		t.Fatalf("reload the settings page: %v", err)
	}
	if err := waitFor(ctx, `document.getElementById("title") !== null &&
		document.getElementById("title").value === "Draft title"`); err != nil {
		t.Fatalf("the typed title was not restored: %v", err)
	}
	if kept, err := chromedp.Run(ctx, chromedp.Evaluate[bool](
		`sessionStorage.getItem("noticeboard.unsavedSettings") === null`)); err != nil || !kept {
		t.Errorf("the kept values should be forgotten after restoring them (%v)", err)
	}
	if got, err := chromedp.Run(ctx, chromedp.Text(`#status-text`)); err != nil {
		t.Fatalf("read the status line: %v", err)
	} else if got != "Unsaved settings restored" {
		t.Errorf("status = %q, want the restored message", got)
	}

	// Saving now goes to the login page, and logging in returns to the
	// settings page with the values, where a save works.
	saveSettings(t, ctx)
	if err := waitFor(ctx, `location.pathname === "/login" &&
		document.querySelector('[data-testid="login-form"]') !== null`); err != nil {
		t.Fatalf("saving without a session did not go to the login page: %v", err)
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
		document.getElementById("title") !== null &&
		document.getElementById("title").value === "Draft title"`); err != nil {
		t.Fatalf("the typed title did not come back after logging in: %v", err)
	}

	saveSettings(t, ctx)
	if err := waitFor(ctx, settingsStatus("status-ok", "Settings saved")); err != nil {
		t.Fatalf("the restored settings were not saved: %v", err)
	}
	var title string
	if err := sqlDB.QueryRow(`SELECT title FROM settings WHERE id = 1`).Scan(&title); err != nil {
		t.Fatalf("read the title: %v", err)
	}
	if title != "Draft title" {
		t.Errorf("stored title = %q, want %q", title, "Draft title")
	}
}

// TestSettingsRestoreMessageOnlyForChangesInBrowser checks that keeping the
// values of a save attempted without a session is only announced when they
// differ from the stored settings.
func TestSettingsRestoreMessageOnlyForChangesInBrowser(t *testing.T) {
	t.Parallel()
	h, _ := newTestServer(t)
	ts := httptest.NewServer(h)
	defer ts.Close()
	ctx := browserContext(t)

	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/settings")); err != nil {
		t.Fatalf("navigate to the settings page: %v", err)
	}
	if err := waitFor(ctx, `document.getElementById("settings-form") !== null`); err != nil {
		t.Fatalf("the settings page did not load: %v", err)
	}
	// Keep the values of a save attempt without editing anything first.
	if _, err := chromedp.Run(ctx, chromedp.Evaluate[bool](`(() => {
		document.body.dispatchEvent(new CustomEvent("htmx:beforeOnLoad", {
			detail: { xhr: { status: 401, getResponseHeader: () => "/login" } },
		}));
		return sessionStorage.getItem("noticeboard.unsavedSettings") !== null;
	})()`)); err != nil {
		t.Fatalf("keep the unchanged values: %v", err)
	}

	if _, err := chromedp.Run(ctx, chromedp.Navigate(ts.URL+"/settings")); err != nil {
		t.Fatalf("reload the settings page: %v", err)
	}
	if err := waitFor(ctx, `document.getElementById("settings-form") !== null &&
		sessionStorage.getItem("noticeboard.unsavedSettings") === null`); err != nil {
		t.Fatalf("the kept values were not consumed: %v", err)
	}
	if got, err := chromedp.Run(ctx, chromedp.Text(`#status-text`)); err != nil {
		t.Fatalf("read the status line: %v", err)
	} else if got != "" {
		t.Errorf("status = %q, want no message for unchanged settings", got)
	}
}
