package web

import (
	"context"
	"log"
	"net/http"
	"time"

	"noticeboard/internal/clock"
	"noticeboard/internal/clocks"
	"noticeboard/internal/settings"
)

// unknownTime is shown for a clock whose time zone cannot be loaded.
const unknownTime = "--:--"

// clocksView is the data for the clocks page templates.
type clocksView struct {
	Title            string
	RefreshSeconds   int
	ColourBackground string
	ColourLabel      string
	ColourClock      string
	ColourUTC        string
	Clocks           []clockView
}

// clockView is one tile.
type clockView struct {
	Label    string
	Timezone string
	Class    string // clock.ClassUTC or clock.ClassClock
	UTC      bool
	Time     string // HH:MM
}

// handleRootRedirect sends the root path to the clocks page's canonical URL.
func (s *Server) handleRootRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/apps/clocks", http.StatusFound)
}

// handleClocks serves the clocks page. A normal request gets the full page with
// the clock grid embedded; an HTMX poll gets just the clock grid fragment, which it swaps
// in place.
func (s *Server) handleClocks(w http.ResponseWriter, r *http.Request) {
	if isHTMX(r) {
		s.render(w, r, "clocks")
		return
	}
	s.render(w, r, "index.html")
}

// render builds the clocks page data and executes the named template. The output
// is buffered, so a failure gives a clean 500 rather than a partial page.
func (s *Server) render(w http.ResponseWriter, r *http.Request, name string) {
	view, err := s.loadClocksPage(r.Context())
	if err != nil {
		log.Printf("%s: %v", r.URL.Path, err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	s.execute(w, r, name, view, http.StatusOK)
}

// loadClocksPage reads the settings and enabled clocks and formats each time for now.
func (s *Server) loadClocksPage(ctx context.Context) (clocksView, error) {
	st, err := settings.Get(ctx, s.db)
	if err != nil {
		return clocksView{}, err
	}
	cs, err := clocks.ListEnabled(ctx, s.db)
	if err != nil {
		return clocksView{}, err
	}

	now := s.now()
	view := clocksView{
		Title:            st.Title,
		RefreshSeconds:   st.RefreshSeconds,
		ColourBackground: st.ColourBackground,
		ColourLabel:      st.ColourLabel,
		ColourClock:      st.ColourClock,
		ColourUTC:        st.ColourUTC,
		Clocks:           make([]clockView, 0, len(cs)),
	}
	for _, clk := range cs {
		c := clockView{
			Label:    clk.Label,
			Timezone: clk.Timezone,
			Class:    clock.ColourClass(clk.Timezone),
			Time:     unknownTime,
		}
		c.UTC = c.Class == clock.ClassUTC
		if loc, err := time.LoadLocation(clk.Timezone); err != nil {
			log.Printf("clock %q: timezone %q: %v", clk.Label, clk.Timezone, err)
		} else {
			c.Time = clock.Format(now, loc)
		}
		view.Clocks = append(view.Clocks, c)
	}
	return view, nil
}
