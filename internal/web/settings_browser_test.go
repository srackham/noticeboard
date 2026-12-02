package web

import (
	"net/http/httptest"
	"testing"

	"github.com/chromedp/chromedp"
)

// TestSettingsUnsavedChangesWarningInBrowser checks that an edited settings
// form cancels beforeunload, and that a successful save clears the warning.
func TestSettingsUnsavedChangesWarningInBrowser(t *testing.T) {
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
