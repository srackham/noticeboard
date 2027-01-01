// Package web holds the HTTP handlers and their HTML rendering.
package web

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net"
	"net/http"
	"time"

	"noticeboard/internal/admintable"
	"noticeboard/internal/auditlog"
	"noticeboard/internal/ships"
	"noticeboard/internal/xrates"
)

// Server serves the public clocks and exchange rates pages and the administration pages.
type Server struct {
	db         *sql.DB
	templates  *template.Template
	static     fs.FS
	audit      *auditlog.Logger                                // nil disables audit logging
	tables     []admintable.Table                              // the registered table pages; tests may replace them
	rates      *xrates.Updater                                 // fetches and stores exchange rates
	ships      *ships.Updater                                  // fetches and stores the ship schedule
	now        func() time.Time                                // injected by tests
	lookupAddr func(context.Context, string) ([]string, error) // reverse DNS; injected by tests
}

// New parses the templates in assets/templates and prepares the static files
// in assets/static. assets is the embedded asset tree in production. audit may
// be nil.
func New(db *sql.DB, assets fs.FS, audit *auditlog.Logger) (*Server, error) {
	templates, err := template.ParseFS(assets, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("parse templates: %w", err)
	}
	static, err := fs.Sub(assets, "static")
	if err != nil {
		return nil, fmt.Errorf("static files: %w", err)
	}
	return &Server{
		db:         db,
		templates:  templates,
		static:     static,
		audit:      audit,
		tables:     admintable.All(db),
		rates:      xrates.New(db),
		ships:      ships.New(db),
		now:        time.Now,
		lookupAddr: net.DefaultResolver.LookupAddr,
	}, nil
}

// handleFavicon answers the browser's automatic favicon request. The app has no
// icon, so the response is an empty 204 rather than a 404 error.
func (s *Server) handleFavicon(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusNoContent)
}

// Handler returns the routes, wrapped in the middleware that applies to all of them.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	// Public site. The clocks page's canonical URL is /apps/clocks; the root
	// redirects there. An HTMX poll of /apps/clocks gets the clock grid fragment
	// instead of the full page.
	mux.HandleFunc("GET /{$}", s.handleRootRedirect)
	mux.HandleFunc("GET /apps/clocks", s.handleClocks)
	mux.HandleFunc("GET /apps/xrates", s.handleXrates)
	mux.HandleFunc("GET /favicon.ico", s.handleFavicon)
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(s.static)))

	// AllCodeRelay scanner webhook. The scanner posts each scanned code and
	// displays the JSON reply. It is public: the scanner has no admin session.
	mux.Handle("POST /api/scan", http.HandlerFunc(s.handleScan))

	// Administration. The login page and its POST are public. The settings page
	// and the table pages are public to view; the forms that change data need a
	// session.
	// QR code images for ID cards, and the ID card page for a record.
	mux.HandleFunc("GET /qr", s.handleQR)

	mux.Handle("GET /login", http.HandlerFunc(s.handleLoginPage))
	mux.Handle("POST /login", requireHTMX(http.HandlerFunc(s.handleLogin)))
	mux.Handle("POST /logout", s.requireSession(requireHTMX(http.HandlerFunc(s.handleLogout))))
	mux.Handle("GET /settings", http.HandlerFunc(s.handleSettingsPage))

	// Clock display settings. Saving them, including Update Now, needs a session.
	mux.Handle("POST /settings", s.requireSession(requireHTMX(http.HandlerFunc(s.handleSettings))))

	// Table pages. They are generic: {table} is a registered slug, and an
	// unknown one gives 404. The grid, export and record pages are public; every
	// change needs a session. The grid shows the table's columns; the record form
	// edits all but the ID, which is shown read-only.
	mux.Handle("GET /tables/{table}", http.HandlerFunc(s.handleTablePage))
	mux.Handle("GET /tables/{table}/export", http.HandlerFunc(s.handleTableExport))
	mux.Handle("GET /tables/{table}/new", http.HandlerFunc(s.handleTableNew))
	mux.Handle("POST /tables/{table}", s.requireSession(requireHTMX(http.HandlerFunc(s.handleTableCreate))))
	mux.Handle("GET /tables/{table}/{id}/{action}", http.HandlerFunc(s.handleTableSubroute))
	mux.Handle("GET /tables/{table}/{id}", http.HandlerFunc(s.handleTableRecord))
	mux.Handle("POST /tables/{table}/{id}", s.requireSession(requireHTMX(http.HandlerFunc(s.handleTableUpdate))))
	mux.Handle("DELETE /tables/{table}/{id}", s.requireSession(requireHTMX(http.HandlerFunc(s.handleTableDelete))))

	return securityHeaders(limitBody(s.auditLog(mux)))
}

// RunRatesScheduler updates the exchange rates at the configured times until
// ctx is cancelled.
func (s *Server) RunRatesScheduler(ctx context.Context) {
	s.rates.RunScheduler(ctx)
}

// RunShipsScheduler updates the ship schedule at the configured times until
// ctx is cancelled.
func (s *Server) RunShipsScheduler(ctx context.Context) {
	s.ships.RunScheduler(ctx)
}

// execute renders the named template into a buffer and writes it with the given
// status. Buffering means a template error gives a clean 500, not a partial page.
func (s *Server) execute(w http.ResponseWriter, r *http.Request, name string, data any, status int) {
	var buf bytes.Buffer
	if err := s.templates.ExecuteTemplate(&buf, name, data); err != nil {
		s.serverError(w, r, fmt.Errorf("render %s: %w", name, err))
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

// serverError logs err and sends a generic 500 response.
func (s *Server) serverError(w http.ResponseWriter, r *http.Request, err error) {
	log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
	http.Error(w, "internal server error", http.StatusInternalServerError)
}
