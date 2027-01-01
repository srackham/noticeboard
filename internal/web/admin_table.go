package web

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"noticeboard/internal/admintable"
	"noticeboard/internal/paging"
	"noticeboard/internal/settings"
)

// errBadPage reports a page query value that is not a positive whole number.
var errBadPage = errors.New("page must be a positive whole number")

// errBadQuery reports a sort or dir query value that the grid does not accept.
var errBadQuery = errors.New("sort must be a column name and dir asc or desc")

// tablePageView is the data for the full table page.
type tablePageView struct {
	Slug        string
	Title       string
	Grid        tableView
	Sidebar     sidebarView
	IdleTimeout int // seconds without user activity; 0 when not logged in
}

// tableView is the data for the grid region and its out-of-band refresh.
type tableView struct {
	Slug     string
	Headers  []tableHeader
	Rows     []tableRow
	Search   string // the active search text; empty means no filter
	Number   int    // page shown
	Pages    int
	Total    int
	First    int // position of the first row on the page, from 1
	Last     int // position of the last row on the page
	PrevURL  string
	NextURL  string
	Previous bool // there is a previous page
	Next     bool // there is a next page

	ExportCSVURL  string
	ExportJSONURL string
	NewURL        string // the New-record page, carrying the grid state

	PollURL     string // the grid's own URL, carrying the content version
	PollSeconds int    // how often the grid polls
}

// tableHeader is one grid column heading. The table's own columns are sort
// links; the Actions heading is not.
type tableHeader struct {
	Label     string
	URL       string // empty for the Actions column
	AriaSort  string // "ascending" or "descending" for the sort column
	Indicator string // the arrow shown after the sort column's label
}

// tableRow is one record in the grid. The URLs are built here so the template
// needs no query-string assembly.
type tableRow struct {
	ID        int64
	Cells     []string // one raw value per column
	RecordURL string
	IDCardURL string // empty unless the table offers ID cards
	DeleteURL string
	Confirm   string // the hx-confirm text for Delete
}

// tableFormView is the data for the record form.
type tableFormView struct {
	Slug       string
	Action     string // the URL the form posts to
	CloseURL   string // the grid page the Close link returns to
	CloseLabel string // "Cancel" for a new record, "Close" for an existing record
	Fields     []tableFormField
	Error      string // a message for the whole form, such as the clock limit
}

// tableRecordPageView is the data for the New-record and record pages.
type tableRecordPageView struct {
	Slug        string
	Title       string
	Form        tableFormView
	Sidebar     sidebarView
	IdleTimeout int // seconds without user activity; 0 when not logged in
}

// tableFormField is one input in the record form.
type tableFormField struct {
	Name      string
	Label     string
	Hint      string
	Value     string
	MaxLength int
	Pattern   string
	Optional  bool               // the field may be blank
	Groups    []admintable.Group // set for select fields
	Error     string
}

// tableMissingView is the data for the 404 answer to a stale delete.
type tableMissingView struct {
	GridView tableView
}

// tableMissingFormView is the data for the 404 answer to a stale save.
type tableMissingFormView struct {
	CloseURL string
}

// tableFor finds the table named by the {table} path value. An unknown slug
// gives false, and the caller answers 404. The slug is only ever compared with
// a registered adapter's Slug, never used to build SQL.
func (s *Server) tableFor(r *http.Request) (admintable.Table, bool) {
	slug := r.PathValue("table")
	for _, t := range s.tables {
		if t.Slug() == slug {
			return t, true
		}
	}
	return nil, false
}

// tablePageSize returns the configured rows per page.
func (s *Server) tablePageSize(r *http.Request) (int, error) {
	st, err := settings.Get(r.Context(), s.db)
	if err != nil {
		return 0, err
	}
	return st.TablePageSize, nil
}

// pagingFor parses the page query value. A missing value is page 1. A value
// that is not a positive whole number gives errBadPage.
func (s *Server) pagingFor(r *http.Request) (admintable.Paging, error) {
	page := 1
	if v := r.URL.Query().Get("page"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return admintable.Paging{}, errBadPage
		}
		page = n
	}
	size, err := s.tablePageSize(r)
	if err != nil {
		return admintable.Paging{}, err
	}
	return admintable.Paging{Page: page, Size: size}, nil
}

// searchFor returns the search text from the q query value, trimmed. An empty
// value means no filter.
func searchFor(r *http.Request) string {
	return strings.TrimSpace(r.URL.Query().Get("q"))
}

// orderFor parses the sort and dir query values. A missing sort keeps the
// table's default order; a sort that is not a column, or a dir other than asc
// or desc, gives errBadQuery.
func orderFor(r *http.Request, t admintable.Table) (admintable.Order, error) {
	column := r.URL.Query().Get("sort")
	if column == "" {
		return admintable.Order{}, nil
	}
	if !slices.Contains(t.Columns(), column) {
		return admintable.Order{}, errBadQuery
	}
	order := admintable.Order{Column: column}
	switch r.URL.Query().Get("dir") {
	case "", "asc":
	case "desc":
		order.Desc = true
	default:
		return admintable.Order{}, errBadQuery
	}
	return order, nil
}

// tableQueryFor parses the page, search and ordering query values.
func (s *Server) tableQueryFor(r *http.Request, t admintable.Table) (tableQuery, error) {
	pg, err := s.pagingFor(r)
	if err != nil {
		return tableQuery{}, err
	}
	order, err := orderFor(r, t)
	if err != nil {
		return tableQuery{}, err
	}
	return tableQuery{Paging: pg, Search: searchFor(r), Order: order}, nil
}

// tableQuery is the grid state carried in the URL: the page window, the search
// text and the column ordering.
type tableQuery struct {
	Paging admintable.Paging
	Search string
	Order  admintable.Order
}

// withPage returns q showing page.
func (q tableQuery) withPage(page int) tableQuery {
	q.Paging.Page = page
	return q
}

// stateValues returns the query values that carry the search and ordering,
// without the page: the create action and the export links use them.
func (q tableQuery) stateValues() url.Values {
	v := url.Values{}
	if q.Search != "" {
		v.Set("q", q.Search)
	}
	if q.Order.Column != "" {
		v.Set("sort", q.Order.Column)
		if q.Order.Desc {
			v.Set("dir", "desc")
		}
	}
	return v
}

// gridURL is the grid's URL for the state.
func (q tableQuery) gridURL(slug string) string {
	return "/tables/" + slug + "?" + q.gridQuery()
}

// recordURL is the URL of a record's update or delete route, with the grid
// state that the response should re-render.
func recordURL(slug string, id int64, q tableQuery) string {
	return "/tables/" + slug + "/" + strconv.FormatInt(id, 10) + "?" + q.gridQuery()
}

// recordPageURL is the URL of a record's page, with the grid state.
func recordPageURL(slug string, id int64, q tableQuery) string {
	return "/tables/" + slug + "/" + strconv.FormatInt(id, 10) + "?" + q.gridQuery()
}

// recordNewURL is the URL of the New-record page, with the grid state.
func recordNewURL(slug string, q tableQuery) string {
	return "/tables/" + slug + "/new?" + q.gridQuery()
}

// gridQuery is the encoded query string for the grid state.
func (q tableQuery) gridQuery() string {
	v := q.stateValues()
	v.Set("page", strconv.Itoa(q.Paging.Page))
	return v.Encode()
}

// idCardURL is the record's ID card page, or empty when the table has none.
func idCardURL(slug string, id int64, hasIDCard bool) string {
	if !hasIDCard {
		return ""
	}
	return "/tables/" + slug + "/id-card/" + strconv.FormatInt(id, 10)
}

// tableAction is the create route's URL, carrying the grid state so Close and
// a rejected save return to the same grid page.
func tableAction(slug string, q tableQuery) string {
	return q.gridURL(slug)
}

// sortURL is the URL that orders the grid by column, toggling the direction
// when the grid is already ordered by that column. The page returns to 1.
func sortURL(slug, column string, q tableQuery, order admintable.Order) string {
	v := q.stateValues()
	v.Del("sort")
	v.Del("dir")
	v.Set("sort", column)
	if order.Column == column && !order.Desc {
		v.Set("dir", "desc")
	}
	return "/tables/" + slug + "?" + v.Encode()
}

// newTableView builds the grid data from a page of records, the grid state, the
// table's columns whose headings sort the grid, and the table's default order.
func newTableView(slug string, p admintable.Page, q tableQuery, columns []string, defaultOrder admintable.Order, hasIDCard bool) tableView {
	q = q.withPage(p.Number)
	order := q.Order
	if order.Column == "" {
		order = defaultOrder
	}
	view := tableView{
		Slug:     slug,
		Search:   q.Search,
		Rows:     make([]tableRow, len(p.Rows)),
		Number:   p.Number,
		Pages:    p.Pages,
		Total:    p.Total,
		First:    p.Offset + 1,
		Last:     p.Offset + len(p.Rows),
		PrevURL:  q.withPage(p.Number - 1).gridURL(slug),
		NextURL:  q.withPage(p.Number + 1).gridURL(slug),
		Previous: p.Number > 1,
		Next:     p.Number < p.Pages,

		ExportCSVURL:  tableExportURL(slug, "csv", q),
		ExportJSONURL: tableExportURL(slug, "json", q),
		NewURL:        recordNewURL(slug, q),
	}
	view.Headers = append(view.Headers, tableHeader{Label: "Actions"})
	for _, column := range columns {
		header := tableHeader{Label: column, URL: sortURL(slug, column, q, order)}
		if order.Column == column {
			header.AriaSort = "ascending"
			header.Indicator = "▼"
			if order.Desc {
				header.AriaSort = "descending"
				header.Indicator = "▲"
			}
		}
		view.Headers = append(view.Headers, header)
	}
	for i, row := range p.Rows {
		view.Rows[i] = tableRow{
			ID:        row.ID,
			Cells:     row.Cells,
			RecordURL: recordPageURL(slug, row.ID, q),
			IDCardURL: idCardURL(slug, row.ID, hasIDCard),
			DeleteURL: recordURL(slug, row.ID, q),
			Confirm:   "Delete record " + strconv.FormatInt(row.ID, 10) + "?",
		}
	}
	return view
}

// loadGrid lists one page of a table and builds the grid data.
func (s *Server) loadGrid(r *http.Request, t admintable.Table, q tableQuery) (tableView, error) {
	p, err := t.List(r.Context(), q.Paging, q.Search, q.Order)
	if err != nil {
		return tableView{}, err
	}
	_, hasIDCard := t.(admintable.IDCardTable)
	return newTableView(t.Slug(), p, q, t.Columns(), t.DefaultOrder(), hasIDCard), nil
}

// loadLiveGrid lists one page and adds the polling attributes. It also returns
// the content version, which the caller compares with the client's.
func (s *Server) loadLiveGrid(r *http.Request, t admintable.Table, q tableQuery) (tableView, string, error) {
	st, err := settings.Get(r.Context(), s.db)
	if err != nil {
		return tableView{}, "", err
	}
	grid, err := s.loadGrid(r, t, q)
	if err != nil {
		return tableView{}, "", err
	}
	grid.PollSeconds = st.TablePollSeconds
	version := gridVersion(grid)
	grid.PollURL = pollURL(t.Slug(), q.withPage(grid.Number), version)
	return grid, version, nil
}

// gridVersion fingerprints the grid's visible content and its poll interval.
// PollURL is cleared first so the version does not depend on itself. The
// fingerprint is a content hash, so it also notices writes made outside the
// handlers, such as a scheduler refresh, and it survives a server restart.
// Including the interval means a change to it is picked up by the next poll.
func gridVersion(v tableView) string {
	v.PollURL = ""
	b, err := json.Marshal(v) // deterministic: no maps and a fixed field order
	if err != nil {
		return "" // unreachable for this type
	}
	h := fnv.New64a()
	h.Write(b)
	return fmt.Sprintf("%016x", h.Sum64())
}

// pollURL is the grid's own URL for the state and content version.
func pollURL(slug string, q tableQuery, version string) string {
	v := q.stateValues()
	v.Set("page", strconv.Itoa(q.Paging.Page))
	v.Set("v", version)
	return "/tables/" + slug + "?" + v.Encode()
}

// newTableFormView builds the form data, with the values as typed and any field
// errors. values may be nil for an empty form. Stored hints override the
// field's hint, and a field with no stored hint falls back to its name.
func newTableFormView(t admintable.Table, id int64, action, closeURL string, values admintable.Values, errs admintable.FieldErrors, message string, storedHints map[string]string) tableFormView {
	fields := t.Fields()
	closeLabel := "Cancel"
	if id != 0 {
		closeLabel = "Close"
	}
	view := tableFormView{
		Slug:       t.Slug(),
		Action:     action,
		CloseURL:   closeURL,
		CloseLabel: closeLabel,
		Error:      message,
	}
	for _, f := range fields {
		value := values[f.Name]
		hint := f.Name
		if f.Hint != "" {
			hint = f.Hint
		}
		if h, ok := storedHints[f.Name]; ok {
			hint = h
		}
		field := tableFormField{
			Name:      f.Name,
			Label:     f.Label,
			Hint:      hint,
			Value:     value,
			MaxLength: f.MaxLength,
			Pattern:   f.Pattern,
			Optional:  f.Optional,
			Error:     errs[f.Name],
		}
		if f.Options != nil {
			field.Groups = admintable.GroupOptions(f.Options(value))
		}
		view.Fields = append(view.Fields, field)
	}
	return view
}

// handleTablePage serves the full table page, or the grid fragment when HTMX
// asks for it. The page and fragment share this route, so the response says
// which one it is with Vary.
func (s *Server) handleTablePage(w http.ResponseWriter, r *http.Request) {
	t, ok := s.tableFor(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	q, err := s.tableQueryFor(r, t)
	if err != nil {
		s.tableQueryError(w, r, err)
		return
	}
	grid, version, err := s.loadLiveGrid(r, t, q)
	if err != nil {
		s.serverError(w, r, err)
		return
	}

	w.Header().Set("Vary", "HX-Request")
	if isHTMX(r) {
		// A poll that finds nothing changed leaves the DOM alone: HTMX does
		// not swap a 204.
		if r.URL.Query().Get("v") == version {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		s.execute(w, r, "table-grid-response", grid, http.StatusOK)
		return
	}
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
	view := tablePageView{
		Slug:    t.Slug(),
		Title:   t.Title(),
		Grid:    grid,
		Sidebar: sidebarView{Active: t.Slug()},
	}
	if loggedIn {
		view.IdleTimeout = st.LoginTimeoutSeconds()
	}
	s.execute(w, r, "table-page", view, http.StatusOK)
}

// tableExportURL is the download URL for a table and format, keeping the active
// search and ordering.
func tableExportURL(slug, format string, q tableQuery) string {
	v := q.stateValues()
	v.Set("format", format)
	return "/tables/" + slug + "/export?" + v.Encode()
}

// handleTableExport downloads every matching row as CSV or JSON. The search
// filter is applied, so the download matches the grid's filtered set.
func (s *Server) handleTableExport(w http.ResponseWriter, r *http.Request) {
	t, ok := s.tableFor(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	format := r.URL.Query().Get("format")
	if format != "csv" && format != "json" {
		http.Error(w, "format must be csv or json", http.StatusBadRequest)
		return
	}

	q, err := s.tableQueryFor(r, t)
	if err != nil {
		s.tableQueryError(w, r, err)
		return
	}
	first, err := t.List(r.Context(), admintable.Paging{Page: 1, Size: 1}, q.Search, q.Order)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	size := first.Total
	if size < 1 {
		size = 1
	}
	page, err := t.List(r.Context(), admintable.Paging{Page: 1, Size: size}, q.Search, q.Order)
	if err != nil {
		s.serverError(w, r, err)
		return
	}

	switch format {
	case "csv":
		s.exportCSV(w, r, t, page.Rows)
	case "json":
		s.exportJSON(w, r, t, page.Rows)
	}
	setAuditDetail(r, fmt.Sprintf("exported %s.%s (%d rows)", t.Slug(), format, len(page.Rows)))
}

// exportCSV writes a table's columns and rows as a CSV download.
func (s *Server) exportCSV(w http.ResponseWriter, r *http.Request, t admintable.Table, rows []admintable.Row) {
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	if err := cw.Write(t.Columns()); err != nil {
		s.serverError(w, r, err)
		return
	}
	for _, row := range rows {
		if err := cw.Write(row.Cells); err != nil {
			s.serverError(w, r, err)
			return
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		s.serverError(w, r, err)
		return
	}
	writeDownload(w, t.Slug()+".csv", "text/csv; charset=utf-8", buf.Bytes())
}

// exportJSON writes a table's rows as an array of objects keyed by column name.
func (s *Server) exportJSON(w http.ResponseWriter, r *http.Request, t admintable.Table, rows []admintable.Row) {
	columns := t.Columns()
	records := make([]map[string]string, len(rows))
	for i, row := range rows {
		record := make(map[string]string, len(columns))
		for j, column := range columns {
			if j < len(row.Cells) {
				record[column] = row.Cells[j]
			}
		}
		records[i] = record
	}
	body, err := json.MarshalIndent(records, "", "  ")
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	body = append(body, '\n')
	writeDownload(w, t.Slug()+".json", "application/json; charset=utf-8", body)
}

// writeDownload sends an attachment with the given filename and content type.
func writeDownload(w http.ResponseWriter, filename, contentType string, body []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.WriteHeader(http.StatusOK)
	w.Write(body)
}

// renderTableRecordPage serves the full New-record or existing-record page.
func (s *Server) renderTableRecordPage(w http.ResponseWriter, r *http.Request, t admintable.Table, id int64, form tableFormView) {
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
	title := "New " + t.Slug() + " record"
	if id != 0 {
		title = t.Slug() + " record " + strconv.FormatInt(id, 10)
	}
	view := tableRecordPageView{
		Slug:    t.Slug(),
		Title:   title,
		Form:    form,
		Sidebar: sidebarView{Active: t.Slug()},
	}
	if loggedIn {
		view.IdleTimeout = st.LoginTimeoutSeconds()
	}
	s.execute(w, r, "table-record-page", view, http.StatusOK)
}

// handleTableNew serves the New-record page, filled with the adapter's defaults.
func (s *Server) handleTableNew(w http.ResponseWriter, r *http.Request) {
	t, ok := s.tableFor(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	q, err := s.tableQueryFor(r, t)
	if err != nil {
		s.tableQueryError(w, r, err)
		return
	}
	defaults, err := t.Defaults(r.Context())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	storedHints, err := s.hintsFor(r.Context(), t.Slug())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	closeURL := q.gridURL(t.Slug())
	form := newTableFormView(t, 0, tableAction(t.Slug(), q), closeURL, defaults, nil, "", storedHints)
	s.renderTableRecordPage(w, r, t, 0, form)
}

// handleTableRecord serves the full page for an existing record.
func (s *Server) handleTableRecord(w http.ResponseWriter, r *http.Request) {
	t, ok := s.tableFor(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	id, ok := pathRecordID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	q, err := s.tableQueryFor(r, t)
	if err != nil {
		s.tableQueryError(w, r, err)
		return
	}
	values, err := t.Load(r.Context(), id)
	if errors.Is(err, admintable.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	storedHints, err := s.hintsFor(r.Context(), t.Slug())
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	closeURL := q.gridURL(t.Slug())
	form := newTableFormView(t, id, recordURL(t.Slug(), id, q), closeURL, values, nil, "", storedHints)
	s.renderTableRecordPage(w, r, t, id, form)
}

// tableIDCardView is the data for a record's printable ID card page.
type tableIDCardView struct {
	Title       string
	Name        string
	QRURL       string
	CloseURL    string
	Sidebar     sidebarView
	IdleTimeout int // seconds without user activity; 0 when not logged in
}

// handleTableSubroute serves the routes below /tables/{table}/{id}: the ID
// card page and the old record edit redirect. One pattern avoids a ServeMux
// conflict between the id-card literal and the edit literal.
func (s *Server) handleTableSubroute(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("id") == "id-card" {
		s.handleTableIDCard(w, r, r.PathValue("action"))
		return
	}
	if r.PathValue("action") == "edit" {
		s.handleTableEditRedirect(w, r)
		return
	}
	http.NotFound(w, r)
}

// handleTableIDCard serves the printable ID card for a record.
func (s *Server) handleTableIDCard(w http.ResponseWriter, r *http.Request, idValue string) {
	t, ok := s.tableFor(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	cardTable, ok := t.(admintable.IDCardTable)
	if !ok {
		http.NotFound(w, r)
		return
	}
	id, err := strconv.ParseInt(idValue, 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	card, err := cardTable.IDCard(r.Context(), id)
	if errors.Is(err, admintable.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, r, err)
		return
	}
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
	view := tableIDCardView{
		Title:    "ID Card",
		Name:     card.Name,
		QRURL:    "/qr?t=" + url.QueryEscape(card.QRText),
		CloseURL: "/tables/" + t.Slug(),
		Sidebar:  sidebarView{Active: t.Slug()},
	}
	if loggedIn {
		view.IdleTimeout = st.LoginTimeoutSeconds()
	}
	s.execute(w, r, "table-id-card-page", view, http.StatusOK)
}

// handleTableEditRedirect sends old record edit URLs to the record page.
func (s *Server) handleTableEditRedirect(w http.ResponseWriter, r *http.Request) {
	t, ok := s.tableFor(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	id, ok := pathRecordID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	target := "/tables/" + t.Slug() + "/" + strconv.FormatInt(id, 10)
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	http.Redirect(w, r, target, http.StatusFound)
}

// handleTableCreate adds a record and sends the browser to the last page of the
// grid, where the new record appears.
func (s *Server) handleTableCreate(w http.ResponseWriter, r *http.Request) {
	t, ok := s.tableFor(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	q, err := s.tableQueryFor(r, t)
	if err != nil {
		s.tableQueryError(w, r, err)
		return
	}
	if err := r.ParseForm(); err != nil {
		formError(w, err)
		return
	}
	values := formValues(r, t)
	closeURL := q.gridURL(t.Slug())
	action := tableAction(t.Slug(), q)
	if err := t.Create(r.Context(), values); err != nil {
		s.tableFormFailure(w, r, t, err, 0, action, closeURL, values)
		return
	}
	setAuditDetail(r, "created "+t.Slug())
	s.redirectTableGrid(w, r, t, q.withPage(paging.LastPage))
}

// handleTableUpdate changes a record's fields and sends the browser back to the
// grid page the user came from.
func (s *Server) handleTableUpdate(w http.ResponseWriter, r *http.Request) {
	t, ok := s.tableFor(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	id, ok := pathRecordID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	q, err := s.tableQueryFor(r, t)
	if err != nil {
		s.tableQueryError(w, r, err)
		return
	}
	if err := r.ParseForm(); err != nil {
		formError(w, err)
		return
	}
	values := formValues(r, t)
	action := recordURL(t.Slug(), id, q)
	closeURL := q.gridURL(t.Slug())
	if err := t.Update(r.Context(), id, values); err != nil {
		s.tableFormFailure(w, r, t, err, id, action, closeURL, values)
		return
	}
	setAuditDetail(r, fmt.Sprintf("updated %s id=%d", t.Slug(), id))
	s.redirectTableGrid(w, r, t, q)
}

// handleTableDelete removes a record.
func (s *Server) handleTableDelete(w http.ResponseWriter, r *http.Request) {
	t, ok := s.tableFor(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	id, ok := pathRecordID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	q, err := s.tableQueryFor(r, t)
	if err != nil {
		s.tableQueryError(w, r, err)
		return
	}
	switch err := t.Delete(r.Context(), id); {
	case err == nil:
		setAuditDetail(r, fmt.Sprintf("deleted %s id=%d", t.Slug(), id))
		s.renderTableChange(w, r, t, q)
	case errors.Is(err, admintable.ErrNotFound):
		s.tableMissing(w, r, t, q)
	default:
		s.serverError(w, r, err)
	}
}

// redirectTableGrid sends an HTMX save to the grid, with the page clamped to
// the actual last page when necessary.
func (s *Server) redirectTableGrid(w http.ResponseWriter, r *http.Request, t admintable.Table, q tableQuery) {
	grid, err := s.loadGrid(r, t, q)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	w.Header().Set("HX-Redirect", q.withPage(grid.Number).gridURL(t.Slug()))
	w.WriteHeader(http.StatusNoContent)
}

// renderTableChange answers a successful delete with the refreshed grid and an
// empty message region.
func (s *Server) renderTableChange(w http.ResponseWriter, r *http.Request, t admintable.Table, q tableQuery) {
	grid, _, err := s.loadLiveGrid(r, t, q)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.execute(w, r, "table-grid-oob", grid, http.StatusOK)
}

// tableMissing answers a stale delete with 404, the refreshed grid and a message.
func (s *Server) tableMissing(w http.ResponseWriter, r *http.Request, t admintable.Table, q tableQuery) {
	grid, _, err := s.loadLiveGrid(r, t, q)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	s.execute(w, r, "table-missing-oob", tableMissingView{GridView: grid}, http.StatusNotFound)
}

// tableFormFailure re-renders the form with the reason a save failed. Field
// errors and a refusal both give 422 and keep the form in its own region. A
// record that vanished gives a 404 message with a Close link.
func (s *Server) tableFormFailure(w http.ResponseWriter, r *http.Request, t admintable.Table, err error, id int64, action, closeURL string, values admintable.Values) {
	var fieldErrs admintable.FieldErrors
	var refused admintable.Refused
	storedHints, herr := s.hintsFor(r.Context(), t.Slug())
	if herr != nil {
		s.serverError(w, r, herr)
		return
	}
	switch {
	case errors.As(err, &fieldErrs):
		s.execute(w, r, "table-form", newTableFormView(t, id, action, closeURL, values, fieldErrs, "", storedHints), http.StatusUnprocessableEntity)
	case errors.As(err, &refused):
		s.execute(w, r, "table-form", newTableFormView(t, id, action, closeURL, values, nil, refused.Message, storedHints), http.StatusUnprocessableEntity)
	case errors.Is(err, admintable.ErrNotFound):
		s.execute(w, r, "table-form-missing", tableMissingFormView{CloseURL: closeURL}, http.StatusNotFound)
	default:
		s.serverError(w, r, err)
	}
}

// tableQueryError answers a bad page, sort or dir value with 400 and anything
// else with 500.
func (s *Server) tableQueryError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errBadPage) || errors.Is(err, errBadQuery) {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.serverError(w, r, err)
}

// pathRecordID parses the {id} path value. A malformed ID is treated as unknown.
func pathRecordID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

// formValues reads the form values named by the table's fields.
func formValues(r *http.Request, t admintable.Table) admintable.Values {
	values := admintable.Values{}
	for _, f := range t.Fields() {
		values[f.Name] = r.PostForm.Get(f.Name)
	}
	return values
}
