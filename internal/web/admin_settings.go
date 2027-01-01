package web

import (
	"net/http"
	"strconv"

	"noticeboard/internal/admintable"
	"noticeboard/internal/clocks"
	"noticeboard/internal/localtime"
	"noticeboard/internal/settings"
)

// settingsPageView is the data for the settings page: the settings form.
type settingsPageView struct {
	Settings    settingsFormView
	Sidebar     sidebarView
	IdleTimeout int // seconds without user activity; 0 when not logged in
}

// settingsFormView is the data for the settings form. The values are kept as
// typed, so a rejected submission is shown again unchanged.
type settingsFormView struct {
	Title            string
	RefreshSeconds   string
	ColourBackground string
	ColourLabel      string
	ColourClock      string
	ColourUTC        string
	TablePageSize    string
	TablePollSeconds string
	LoginTimeout     string
	BaseCurrency     string
	CurrencyCodes    string
	XratesSchedule   string
	ShipsSchedule    string
	LocalTimeZone    string
	TimeZoneGroups   []admintable.Group // the drop-down options for LocalTimeZone
	HasRatesKey      bool               // an Open Exchange Rates app ID is stored
	Hints            map[string]string  // field hints, keyed by field name
	Errors           settings.Errors    // field messages, keyed by form field name
	MaxTitleLength   int                // the HTML maxlength of the title field
	Status           string             // the outcome of a save, shown in the status line
	StatusClass      string             // the status line's colour class: "status-ok" or "status-error"
	LoggedIn         bool               // the visitor has a session
}

// newSettingsView builds the form data from the typed values.
func newSettingsView(in settings.Input, errs settings.Errors, hasRatesKey bool, hintMap map[string]string, loggedIn bool) settingsFormView {
	return settingsFormView{
		Title:            in.Title,
		RefreshSeconds:   in.RefreshSeconds,
		ColourBackground: in.ColourBackground,
		ColourLabel:      in.ColourLabel,
		ColourClock:      in.ColourClock,
		ColourUTC:        in.ColourUTC,
		TablePageSize:    in.TablePageSize,
		TablePollSeconds: in.TablePollSeconds,
		LoginTimeout:     in.LoginTimeout,
		BaseCurrency:     in.BaseCurrency,
		CurrencyCodes:    in.CurrencyCodes,
		XratesSchedule:   in.XratesSchedule,
		ShipsSchedule:    in.ShipsSchedule,
		LocalTimeZone:    in.LocalTimeZone,
		TimeZoneGroups:   admintable.GroupOptions(admintable.GroupByRegion(clocks.Names(), in.LocalTimeZone)),
		HasRatesKey:      hasRatesKey,
		Hints:            hintMap,
		MaxTitleLength:   settings.MaxTitleLength,
		Errors:           errs,
		LoggedIn:         loggedIn,
	}
}

// inputFrom converts stored settings to the form's string values.
func inputFrom(st settings.Settings) settings.Input {
	return settings.Input{
		Title:            st.Title,
		RefreshSeconds:   strconv.Itoa(st.RefreshSeconds),
		ColourBackground: st.ColourBackground,
		ColourLabel:      st.ColourLabel,
		ColourClock:      st.ColourClock,
		ColourUTC:        st.ColourUTC,
		TablePageSize:    strconv.Itoa(st.TablePageSize),
		TablePollSeconds: strconv.Itoa(st.TablePollSeconds),
		LoginTimeout:     strconv.FormatFloat(st.LoginTimeout, 'g', -1, 64),
		BaseCurrency:     st.BaseCurrency,
		CurrencyCodes:    st.CurrencyCodes,
		XratesSchedule:   st.XratesSchedule,
		ShipsSchedule:    st.ShipsSchedule,
		LocalTimeZone:    st.LocalTimeZone,
	}
}

// renderSettingsPage serves the settings page with the settings form. The page
// is public; changing the settings needs a session.
func (s *Server) renderSettingsPage(w http.ResponseWriter, r *http.Request) {
	st, err := settings.Get(r.Context(), s.db)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	loggedIn, err := s.hasSession(r)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	hintMap, err := s.settingsHints(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	view := settingsPageView{
		Settings: newSettingsView(inputFrom(st), nil, st.RatesKey != "", hintMap, loggedIn),
		Sidebar:  sidebarView{Active: "administration"},
	}
	if loggedIn {
		view.IdleTimeout = st.LoginTimeoutSeconds()
	}
	s.execute(w, r, "settings-page", view, http.StatusOK)
}

// handleSettings saves the clock display settings. Invalid input gives 422 with the form
// re-rendered, showing the messages and the values as typed. Valid input is saved,
// and the form comes back with the stored values.
func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		formError(w, err)
		return
	}
	hintMap, err := s.settingsHints(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	in := settings.Input{
		Title:            r.PostForm.Get("title"),
		RefreshSeconds:   r.PostForm.Get("refresh_seconds"),
		ColourBackground: r.PostForm.Get("colour_background"),
		ColourLabel:      r.PostForm.Get("colour_label"),
		ColourClock:      r.PostForm.Get("colour_clock"),
		ColourUTC:        r.PostForm.Get("colour_utc"),
		TablePageSize:    r.PostForm.Get("table_page_size"),
		TablePollSeconds: r.PostForm.Get("table_poll_seconds"),
		LoginTimeout:     r.PostForm.Get("login_timeout"),
		BaseCurrency:     r.PostForm.Get("base_currency"),
		CurrencyCodes:    r.PostForm.Get("currency_codes"),
		XratesSchedule:   r.PostForm.Get("xrates_schedule"),
		ShipsSchedule:    r.PostForm.Get("ships_schedule"),
		LocalTimeZone:    r.PostForm.Get("local_timezone"),
	}

	clean, errs := settings.ParseInput(in)
	if len(errs) > 0 {
		current, err := settings.Get(r.Context(), s.db)
		if err != nil {
			s.serverError(w, r, err)
			return
		}
		view := newSettingsView(in, errs, current.RatesKey != "", hintMap, true)
		view.Status, view.StatusClass = "Failed to save settings", "status-error"
		s.execute(w, r, "settings-form", view, http.StatusUnprocessableEntity)
		return
	}
	if _, err := settings.Update(r.Context(), s.db, clean); err != nil {
		s.serverError(w, r, err)
		return
	}
	setAuditDetail(r, "settings saved")
	stored, err := settings.Get(r.Context(), s.db)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	loc, err := stored.Location()
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	view := newSettingsView(inputFrom(stored), nil, stored.RatesKey != "", hintMap, true)
	switch {
	case r.PostForm.Get("update_rates") == "1":
		updatedAt, err := s.rates.Update(r.Context())
		if err != nil {
			view.Status = "Rates update failed: " + err.Error()
			view.StatusClass = "status-error"
		} else {
			view.Status = "Rates updated at " + localtime.FormatIn(updatedAt, loc)
			view.StatusClass = "status-ok"
			setAuditDetail(r, "settings saved; rates updated")
		}
	case r.PostForm.Get("update_ships") == "1":
		updatedAt, err := s.ships.Update(r.Context())
		if err != nil {
			view.Status = "Ships update failed: " + err.Error()
			view.StatusClass = "status-error"
		} else {
			view.Status = "Ships updated at " + localtime.FormatIn(updatedAt, loc)
			view.StatusClass = "status-ok"
			setAuditDetail(r, "settings saved; ships updated")
		}
	default:
		view.Status, view.StatusClass = "Settings saved", "status-ok"
	}
	s.execute(w, r, "settings-form", view, http.StatusOK)
}
