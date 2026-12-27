package admintable

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"noticeboard/internal/scanners"
)

// Scanners maps the scanners table to the Table contract.
type Scanners struct {
	db *sql.DB
}

// NewScanners returns the scanners adapter for db.
func NewScanners(db *sql.DB) *Scanners {
	return &Scanners{db: db}
}

// Slug is the URL segment and registry key.
func (t *Scanners) Slug() string { return "scanners" }

// Title is the page heading.
func (t *Scanners) Title() string { return "Scanners" }

// Columns are the table's columns, in schema order.
func (t *Scanners) Columns() []string {
	return []string{"id", "scanner_name", "scanner_ip", "client_name", "client_ip"}
}

// ipv4Pattern is the HTML input pattern for a dotted-quad IPv4 address.
const ipv4Pattern = `(25[0-5]|2[0-4][0-9]|1[0-9]{2}|[1-9]?[0-9])(\.(25[0-5]|2[0-4][0-9]|1[0-9]{2}|[1-9]?[0-9])){3}`

// Fields are the editable columns: every column except the ID.
func (t *Scanners) Fields() []Field {
	return []Field{
		{Name: "scanner_name", Label: "Scanner name", Hint: "scanner_name", Optional: true},
		{
			Name:      "scanner_ip",
			Label:     "Scanner IP",
			Hint:      "scanner_ip",
			MaxLength: 15,
			Pattern:   ipv4Pattern,
		},
		{Name: "client_name", Label: "Client name", Hint: "client_name", Optional: true},
		{
			Name:      "client_ip",
			Label:     "Client IP",
			Hint:      "client_ip",
			MaxLength: 15,
			Pattern:   ipv4Pattern,
		},
	}
}

// DefaultOrder returns the grid's default ordering.
func (t *Scanners) DefaultOrder() Order {
	return Order{Column: "id"}
}

// Defaults returns a new record's values.
func (t *Scanners) Defaults(ctx context.Context) (Values, error) {
	return Values{}, nil
}

// List returns one page of scanners with their raw column values, in the given
// order.
func (t *Scanners) List(ctx context.Context, pg Paging, search string, order Order) (Page, error) {
	p, err := scanners.ListPage(ctx, t.db, pg.Page, pg.Size, search, order.Column, order.Desc)
	if err != nil {
		return Page{}, err
	}
	rows := make([]Row, len(p.Scanners))
	for i, s := range p.Scanners {
		rows[i] = Row{
			ID: s.ID,
			Cells: []string{
				strconv.FormatInt(s.ID, 10),
				s.ScannerName,
				s.ScannerIP,
				s.ClientName,
				s.ClientIP,
			},
		}
	}
	return Page{Rows: rows, Number: p.Number, Pages: p.Pages, Total: p.Total, Offset: p.Offset}, nil
}

// Load returns the form values for a scanner.
func (t *Scanners) Load(ctx context.Context, id int64) (Values, error) {
	s, err := scanners.Get(ctx, t.db, id)
	if err != nil {
		return nil, mapScannersError(err)
	}
	return Values{
		"scanner_name": s.ScannerName,
		"scanner_ip":   s.ScannerIP,
		"client_name":  s.ClientName,
		"client_ip":    s.ClientIP,
	}, nil
}

// Create adds a scanner.
func (t *Scanners) Create(ctx context.Context, v Values) error {
	return mapScannersError(scanners.Create(ctx, t.db, parseScannersValues(v)))
}

// Update changes a scanner's editable values.
func (t *Scanners) Update(ctx context.Context, id int64, v Values) error {
	return mapScannersError(scanners.Update(ctx, t.db, id, parseScannersValues(v)))
}

// Delete removes a scanner.
func (t *Scanners) Delete(ctx context.Context, id int64) error {
	return mapScannersError(scanners.Delete(ctx, t.db, id))
}

// parseScannersValues converts the form's text values.
func parseScannersValues(v Values) scanners.Values {
	return scanners.Values{
		ScannerName: strings.TrimSpace(v["scanner_name"]),
		ScannerIP:   strings.TrimSpace(v["scanner_ip"]),
		ClientName:  strings.TrimSpace(v["client_name"]),
		ClientIP:    strings.TrimSpace(v["client_ip"]),
	}
}

// mapScannersError converts a repository error to the contract's error types.
func mapScannersError(err error) error {
	if err == nil {
		return nil
	}
	var fieldErrs scanners.FieldErrors
	switch {
	case errors.As(err, &fieldErrs):
		out := make(FieldErrors, len(fieldErrs))
		for field, msg := range fieldErrs {
			out[field] = msg
		}
		return out
	case errors.Is(err, scanners.ErrNotFound):
		return ErrNotFound
	}
	return fmt.Errorf("scanners table: %w", err)
}
