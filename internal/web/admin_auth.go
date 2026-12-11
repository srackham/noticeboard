package web

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"noticeboard/internal/auth"
)

// sessionCookieName is the name of the admin session cookie (DESIGN.md section 4.2).
const sessionCookieName = "noticeboard_session"

// wrongCredentials is the message for a wrong username or password. The same text is used for both, so the response does not reveal which one was wrong.
const wrongCredentials = "Username or password is incorrect."

// loginView is the data for the login page and its form fragment.
type loginView struct {
	Username string // as typed, so the user can correct a typo
	Error    string
	NoAdmin  bool   // no administrator exists yet, so show the command-line hint
	Next     string // page to return to after a successful login
}

// sidebarView is the data for the admin menu. LoggedIn chooses between a Log
// out button and a Log in link.
type sidebarView struct {
	Active   string
	LoggedIn bool
}

// handleLoginPage serves the login form. A user who is already logged in is sent to the settings page.
func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request) {
	ok, err := s.hasSession(r)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	if ok {
		http.Redirect(w, r, "/settings", http.StatusSeeOther)
		return
	}
	view, err := s.newLoginView(r, previousPage(r), "", "")
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.execute(w, r, "admin-login", view, http.StatusOK)
}

// handleLogin checks the credentials. On success it starts a session and sets the cookie. On failure it returns the form with 422.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		formError(w, err)
		return
	}
	typed := r.PostForm.Get("username")
	username := auth.NormaliseUsername(typed)
	ctx := r.Context()

	ok, err := auth.Authenticate(ctx, s.db, username, r.PostForm.Get("password"))
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	next := returnPath(r, r.PostForm.Get("next"))
	if !ok {
		setAuditDetail(r, "login failed "+username)
		view, err := s.newLoginView(r, next, typed, wrongCredentials)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		s.execute(w, r, "login-form", view, http.StatusUnprocessableEntity)
		return
	}

	token, err := auth.CreateSession(ctx, s.db)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	setAuditDetail(r, "login ok "+username)
	// MaxAge 0 makes it a browser-session cookie: the browser drops it when its
	// session ends. The session itself ends on logout or when the server starts.
	http.SetCookie(w, newSessionCookie(r, token, 0))
	// The form carries the page the visitor came from, so the login returns
	// them there. Without one, the settings page is the destination.
	w.Header().Set("HX-Redirect", next)
	w.WriteHeader(http.StatusNoContent)
}

// handleLogout ends the session and clears the cookie. It answers with the Log
// in menu item, which replaces the Log out item in place: the page the user
// was on stays put instead of jumping to the login page.
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if err := auth.DeleteSession(r.Context(), s.db, sessionToken(r)); err != nil {
		s.serverError(w, r, err)
		return
	}
	setAuditDetail(r, "logout ok")
	// MaxAge -1 makes net/http write "Max-Age=0", which deletes the cookie.
	http.SetCookie(w, newSessionCookie(r, "", -1))
	s.execute(w, r, "admin-menu-login", nil, http.StatusOK)
}

// handleSettingsPage serves the settings page: the settings form.
func (s *Server) handleSettingsPage(w http.ResponseWriter, r *http.Request) {
	s.renderSettingsPage(w, r)
}

// requireSession lets the request through only with a valid session.
// Otherwise it redirects to the login page. An HTMX request gets 401 with
// HX-Redirect, so the browser navigates to the login page instead of swapping it into the page.
func (s *Server) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ok, err := s.hasSession(r)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		if !ok {
			redirectToLogin(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// hasSession reports whether the request carries a valid session cookie.
func (s *Server) hasSession(r *http.Request) (bool, error) {
	return auth.ValidSession(r.Context(), s.db, sessionToken(r))
}

// newLoginView builds the login view. It reports whether an administrator account exists.
func (s *Server) newLoginView(r *http.Request, next, username, msg string) (loginView, error) {
	exists, err := auth.AdminExists(r.Context(), s.db)
	if err != nil {
		return loginView{}, err
	}
	return loginView{Username: username, Error: msg, NoAdmin: !exists, Next: next}, nil
}

// settingsPath is where a login goes when no page to return to is known.
const settingsPath = "/settings"

// previousPage returns the page the browser came from, or the settings page
// when there is none. The login page records it in its form.
func previousPage(r *http.Request) string {
	return returnPath(r, r.Referer())
}

// returnPath sanitises a page to return to after a login, so the form cannot
// send the browser to another site. A path on this site is kept, with its
// query string; anything else falls back to the settings page.
func returnPath(r *http.Request, raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Path == "" || u.Path == "/login" {
		return settingsPath
	}
	if u.Host != "" {
		if u.Host != r.Host {
			return settingsPath
		}
	} else if !strings.HasPrefix(u.Path, "/") {
		return settingsPath
	}
	return u.RequestURI()
}

// sessionToken returns the session cookie value, or "" if there is none.
func sessionToken(r *http.Request) string {
	c, err := r.Cookie(sessionCookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

// newSessionCookie builds the session cookie. The path is the whole site, so
// the cookie reaches the settings and table pages. Secure is set only when the
// request arrived over TLS.
func newSessionCookie(r *http.Request, value string, maxAge int) *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   r.TLS != nil,
	}
}

// redirectToLogin sends the browser to the login page, using HX-Redirect for HTMX requests.
func redirectToLogin(w http.ResponseWriter, r *http.Request) {
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", "/login")
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// isHTMX reports whether the request came from HTMX.
func isHTMX(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "true"
}

// formError answers a form that could not be read. An oversized body gets 413, anything else 400.
func formError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
		return
	}
	http.Error(w, "bad request", http.StatusBadRequest)
}
