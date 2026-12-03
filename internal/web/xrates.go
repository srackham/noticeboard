package web

import (
	"net/http"

	"noticeboard/internal/settings"
	"noticeboard/internal/xrates"
)

const xratesTitle = "Currency Exchange Rates"

// xratesPageView is the data for the public exchange rates page.
type xratesPageView struct {
	Title            string
	BaseCurrency     string
	UpdatedAt        string
	ColourBackground string
	ColourLabel      string
	ColourClock      string
	ColourUTC        string
	Rows             []xrates.Row
}

// handleXrates serves the public exchange rates page.
func (s *Server) handleXrates(w http.ResponseWriter, r *http.Request) {
	st, err := settings.Get(r.Context(), s.db)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	page, err := xrates.DisplayPage(r.Context(), s.db, st)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	view := xratesPageView{
		Title:            xratesTitle,
		BaseCurrency:     page.BaseCurrency,
		UpdatedAt:        page.UpdatedAt,
		ColourBackground: st.ColourBackground,
		ColourLabel:      st.ColourLabel,
		ColourClock:      st.ColourClock,
		ColourUTC:        st.ColourUTC,
		Rows:             page.Rows,
	}
	w.Header().Set("Vary", "HX-Request")
	if isHTMX(r) {
		s.execute(w, r, "xrates-fragment", view, http.StatusOK)
		return
	}
	s.execute(w, r, "xrates-page", view, http.StatusOK)
}
