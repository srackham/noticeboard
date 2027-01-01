// Client behaviour for the noticeboard (DESIGN.md sections 5.2 and 6.5).
// It runs with no inline scripts, as the Content-Security-Policy requires.
(function () {
  "use strict";

  // isClocksRequest reports whether an HTMX event belongs to the clocks poll.
  function isClocksRequest(detail) {
    if (!detail) {
      return false;
    }
    if (detail.requestConfig && detail.requestConfig.path === "/apps/clocks") {
      return true;
    }
    return Boolean(detail.elt && detail.elt.id === "clocks");
  }

  function setStale(on) {
    var indicator = document.getElementById("stale");
    if (indicator) {
      indicator.hidden = !on;
    }
  }

  // Validation failures (422) and stale records (404) come back as HTML
  // fragments. HTMX does not swap 4xx responses by default, so enable the swap
  // for them. Plain-text 404s, such as http.NotFound, are still not swapped.
  document.body.addEventListener("htmx:beforeSwap", function (evt) {
    var xhr = evt.detail.xhr;
    if (!xhr) {
      return;
    }
    var status = xhr.status;
    var type = xhr.getResponseHeader("Content-Type") || "";
    if ((status === 422 || status === 404) && type.indexOf("text/html") === 0) {
      evt.detail.shouldSwap = true;
      evt.detail.isError = false;
    }
  });

  // A failed poll keeps the last good clocks display on screen and shows STALE.
  document.body.addEventListener("htmx:responseError", function (evt) {
    if (isClocksRequest(evt.detail)) {
      setStale(true);
    }
  });
  document.body.addEventListener("htmx:sendError", function (evt) {
    if (isClocksRequest(evt.detail)) {
      setStale(true);
    }
  });

  // A successful poll swap clears the indicator.
  document.body.addEventListener("htmx:afterSwap", function (evt) {
    if (isClocksRequest(evt.detail)) {
      setStale(false);
    }
  });

  // The admin pages sign out after a pause in user activity, so a window left
  // open does not stay logged in. The pause is in seconds, in the body's
  // data-idle-timeout attribute; the login and clocks pages have no such
  // attribute, so they never time out here.
  var idleEvents = ["mousemove", "mousedown", "keydown", "wheel", "touchstart", "scroll"];

  function startIdleLogout(seconds) {
    var timer = null;

    function signOut() {
      // End the server session too: /login sends a signed-in visitor back
      // to /settings, so a plain redirect would not log anyone out.
      fetch("/logout", {
        method: "POST",
        credentials: "same-origin",
        headers: { "HX-Request": "true" }, // the server refuses admin POSTs without it
      })
        .catch(function () {})
        .then(function () {
          window.location.assign("/login");
        });
    }

    function reset() {
      window.clearTimeout(timer);
      timer = window.setTimeout(signOut, seconds * 1000);
    }

    // A manual logout from the settings page keeps the page, so the idle
    // sign-out must stop too; otherwise it would redirect to login later on.
    document.body.addEventListener("htmx:afterRequest", function (evt) {
      if (evt.detail.successful && evt.detail.pathInfo && evt.detail.pathInfo.requestPath === "/logout") {
        window.clearTimeout(timer);
      }
    });

    idleEvents.forEach(function (name) {
      document.addEventListener(name, reset, { passive: true });
    });
    reset();
  }

  var idleSeconds = Number(document.body.getAttribute("data-idle-timeout"));
  if (idleSeconds > 0) {
    startIdleLogout(idleSeconds);
  }

  // The ID card page's Print button opens the browser print dialog. It is a
  // listener, not an inline onclick, because the CSP forbids inline scripts.
  document.body.addEventListener("click", function (evt) {
    var target = evt.target;
    var print = target && target.closest && target.closest("[data-print]");
    if (print) {
      window.print();
    }
  });

  // The login form's Cancel link goes back to the page it came from.
  document.body.addEventListener("click", function (evt) {
    var target = evt.target;
    var back = target && target.closest && target.closest("[data-history-back]");
    if (back) {
      if (window.history.length > 1) {
        evt.preventDefault();
        window.history.back();
      }
    }
  });

  // The table search box's own clear (x) fires "search". Submit the form then
  // so the grid reloads without the filter instead of only emptying the input.
  var tableSearch = document.getElementById("table-search-input");
  if (tableSearch) {
    tableSearch.addEventListener("search", function () {
      if (tableSearch.value === "" && tableSearch.form && tableSearch.form.requestSubmit) {
        tableSearch.form.requestSubmit();
      }
    });
  }
  // A save attempted without a session is answered with 401 and HX-Redirect,
  // so HTMX navigates to the login page. Keep the typed settings or record
  // values for the return, and for settings skip the unsaved-changes warning:
  // leaving is deliberate, not a mistake. The values are kept in sessionStorage,
  // which is per tab and gone when the tab closes.
  var settingsStorageKey = "noticeboard.unsavedSettings";
  var recordStorageKey = "noticeboard.unsavedRecord";
  var leavingForLogin = false;

  function stashSettings() {
    var form = document.getElementById("settings-form");
    if (!form) {
      return;
    }
    try {
      sessionStorage.setItem(settingsStorageKey, new URLSearchParams(new FormData(form)).toString());
    } catch (err) {
      // Storage may be unavailable; the login still works, without the values.
    }
  }

  function restoreSettings() {
    var stored = null;
    try {
      stored = sessionStorage.getItem(settingsStorageKey);
      sessionStorage.removeItem(settingsStorageKey);
    } catch (err) {
      return;
    }
    var form = document.getElementById("settings-form");
    if (!stored || !form) {
      return;
    }
    new URLSearchParams(stored).forEach(function (value, name) {
      var field = form.elements.namedItem(name);
      if (field) {
        field.value = value;
      }
    });
    // Say so only when the kept values differ from the stored settings.
    if (new URLSearchParams(new FormData(form)).toString() === savedSettings) {
      return;
    }
    var status = document.getElementById("status-text");
    if (status) {
      status.textContent = "Unsaved settings restored";
    }
  }

  function stashRecordForm() {
    var form = document.getElementById("table-form");
    if (!form) {
      return;
    }
    try {
      sessionStorage.setItem(recordStorageKey, JSON.stringify({
        path: window.location.pathname + window.location.search,
        values: new URLSearchParams(new FormData(form)).toString()
      }));
    } catch (err) {
      // Storage may be unavailable; the login still works, without the values.
    }
  }

  function restoreRecordForm() {
    var form = document.getElementById("table-form");
    if (!form) {
      return;
    }
    var stored = null;
    try {
      stored = sessionStorage.getItem(recordStorageKey);
      sessionStorage.removeItem(recordStorageKey);
    } catch (err) {
      return;
    }
    if (!stored) {
      return;
    }
    var record = null;
    try {
      record = JSON.parse(stored);
    } catch (err) {
      return;
    }
    if (!record || record.path !== window.location.pathname + window.location.search) {
      return;
    }
    new URLSearchParams(record.values).forEach(function (value, name) {
      var field = form.elements.namedItem(name);
      if (field) {
        field.value = value;
      }
    });
  }

  // HTMX fires this for every response, before it follows a redirect header.
  document.body.addEventListener("htmx:beforeOnLoad", function (evt) {
    var xhr = evt.detail && evt.detail.xhr;
    if (xhr && xhr.status === 401 && xhr.getResponseHeader("HX-Redirect")) {
      leavingForLogin = true;
      stashSettings();
      stashRecordForm();
    }
  });

  restoreRecordForm();

  // Warn before leaving the settings page when the settings form has been edited
  // since the last successful save. A 200 response means the settings were
  // saved, even when Update Now's rate fetch failed; a 422 means they were not.
  var settingsForm = document.getElementById("settings-form");
  var savedSettings = settingsForm ? new URLSearchParams(new FormData(settingsForm)).toString() : null;

  if (settingsForm) {
    restoreSettings();

    window.addEventListener("beforeunload", function (evt) {
      var form = document.getElementById("settings-form");
      if (leavingForLogin || !form || savedSettings === null ||
          new URLSearchParams(new FormData(form)).toString() === savedSettings) {
        return;
      }
      evt.preventDefault();
      evt.returnValue = "Discard unsaved changes?";
      return "Discard unsaved changes?";
    });

    document.body.addEventListener("htmx:afterSettle", function (evt) {
      if (!evt.detail || !evt.detail.target || evt.detail.target.id !== "settings-form") {
        return;
      }
      var xhr = evt.detail.xhr;
      if (xhr && xhr.status === 200) {
        var form = document.getElementById("settings-form");
        if (form) {
          savedSettings = new URLSearchParams(new FormData(form)).toString();
        }
      }
    });
  }

  // The admin sidebar toggle shows and hides the menu, and remembers the choice
  // for the next admin page. The hidden state is a body class so the CSS gives
  // the menu's width back to the page; it applies only to pages with the menu.
  var sidebarStorageKey = "noticeboard.sidebarHidden";
  var sidebarToggle = document.querySelector("[data-sidebar-toggle]");

  function setSidebar(hidden, remember) {
    document.body.classList.toggle("sidebar-hidden", hidden);
    if (sidebarToggle) {
      sidebarToggle.setAttribute("aria-expanded", String(!hidden));
    }
    if (remember) {
      try {
        localStorage.setItem(sidebarStorageKey, hidden ? "true" : "false");
      } catch (err) {
        // Storage may be unavailable; the choice still applies to this page.
      }
    }
  }

  if (sidebarToggle) {
    var sidebarHidden = false;
    try {
      sidebarHidden = localStorage.getItem(sidebarStorageKey) === "true";
    } catch (err) {
      sidebarHidden = false;
    }
    setSidebar(sidebarHidden, false);
    sidebarToggle.addEventListener("click", function (evt) {
      evt.preventDefault();
      setSidebar(!document.body.classList.contains("sidebar-hidden"), true);
    });
  }

})();
