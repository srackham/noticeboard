package admintable

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"noticeboard/internal/localtime"
	"noticeboard/internal/scans"
)

// Scans maps the scans table to the Table contract.
type Scans struct {
	db *sql.DB
}

// NewScans returns the scans adapter for db.
func NewScans(db *sql.DB) *Scans {
	return &Scans{db: db}
}

// Slug is the URL segment and registry key.
func (t *Scans) Slug() string { return "scans" }

// Title is the page heading.
func (t *Scans) Title() string { return "Scans" }

// Columns are the table's columns, in schema order.
func (t *Scans) Columns() []string {
	return []string{"id", "timestamp", "consumed", "scanner_ip", "client_ip", "type", "data"}
}

// Fields are the editable columns: every column except the ID.
func (t *Scans) Fields() []Field {
	return []Field{
		{Name: "timestamp", Label: "Timestamp (date and time, or now)", Hint: "timestamp"},
		{Name: "consumed", Label: "Consumed (0 or 1)", Hint: "consumed"},
		{Name: "scanner_ip", Label: "Scanner IP", Hint: "scanner_ip", MaxLength: 15, Pattern: ipv4Pattern, Optional: true},
		{Name: "client_ip", Label: "Client IP", Hint: "client_ip", MaxLength: 15, Pattern: ipv4Pattern, Optional: true},
		{
			Name:  "type",
			Label: "Type",
			Hint:  "type",
			Options: func(current string) []Option {
				opts := make([]Option, len(scans.Types))
				for i, typ := range scans.Types {
					opts[i] = Option{Value: typ, Selected: typ == current}
				}
				return opts
			},
		},
		{Name: "data", Label: "Data", Hint: "data", Optional: true},
	}
}

// DefaultOrder returns the grid's default ordering.
func (t *Scans) DefaultOrder() Order {
	return Order{Column: "timestamp", Desc: true}
}

// Defaults returns a new record's values.
func (t *Scans) Defaults(ctx context.Context) (Values, error) {
	loc, err := storedZone(ctx, t.db)
	if err != nil {
		return nil, err
	}
	return Values{
		"timestamp": localtime.FormatSecondsIn(time.Now(), loc),
		"consumed":  "0",
	}, nil
}

// List returns one page of scans with their raw column values, in the given
// order.
func (t *Scans) List(ctx context.Context, pg Paging, search string, order Order) (Page, error) {
	p, err := scans.ListPage(ctx, t.db, pg.Page, pg.Size, search, order.Column, order.Desc)
	if err != nil {
		return Page{}, err
	}
	rows := make([]Row, len(p.Scans))
	for i, s := range p.Scans {
		rows[i] = Row{
			ID: s.ID,
			Cells: []string{
				strconv.FormatInt(s.ID, 10),
				s.Timestamp,
				boolValue(s.Consumed),
				s.ScannerIP,
				s.ClientIP,
				s.Type,
				s.Data,
			},
		}
	}
	return Page{Rows: rows, Number: p.Number, Pages: p.Pages, Total: p.Total, Offset: p.Offset}, nil
}

// Load returns the form values for a scan.
func (t *Scans) Load(ctx context.Context, id int64) (Values, error) {
	s, err := scans.Get(ctx, t.db, id)
	if err != nil {
		return nil, mapScansError(err)
	}
	return Values{
		"timestamp":  s.Timestamp,
		"consumed":   boolValue(s.Consumed),
		"scanner_ip": s.ScannerIP,
		"client_ip":  s.ClientIP,
		"type":       s.Type,
		"data":       s.Data,
	}, nil
}

// Create adds a scan.
func (t *Scans) Create(ctx context.Context, v Values) error {
	values, err := parseScansValues(v)
	if err != nil {
		return err
	}
	return mapScansError(scans.Create(ctx, t.db, values))
}

// Update changes a scan's editable values.
func (t *Scans) Update(ctx context.Context, id int64, v Values) error {
	values, err := parseScansValues(v)
	if err != nil {
		return err
	}
	return mapScansError(scans.Update(ctx, t.db, id, values))
}

// Delete removes a scan.
func (t *Scans) Delete(ctx context.Context, id int64) error {
	return mapScansError(scans.Delete(ctx, t.db, id))
}

// parseScansValues checks the consumed flag and builds the repository input.
func parseScansValues(v Values) (scans.Values, error) {
	var out scans.Values
	var errs FieldErrors
	switch strings.TrimSpace(v["consumed"]) {
	case "1":
		out.Consumed = true
	case "0":
		out.Consumed = false
	default:
		errs = FieldErrors{"consumed": "Consumed must be 0 or 1."}
	}
	if len(errs) > 0 {
		return scans.Values{}, errs
	}
	return scans.Values{
		Timestamp: strings.TrimSpace(v["timestamp"]),
		Consumed:  out.Consumed,
		ScannerIP: strings.TrimSpace(v["scanner_ip"]),
		ClientIP:  strings.TrimSpace(v["client_ip"]),
		Type:      strings.TrimSpace(v["type"]),
		Data:      strings.TrimSpace(v["data"]),
	}, nil
}

// boolValue is the stored 0 or 1 for a flag.
func boolValue(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// mapScansError converts a repository error to the contract's error types.
func mapScansError(err error) error {
	if err == nil {
		return nil
	}
	var fieldErrs scans.FieldErrors
	switch {
	case errors.As(err, &fieldErrs):
		out := make(FieldErrors, len(fieldErrs))
		for field, msg := range fieldErrs {
			out[field] = msg
		}
		return out
	case errors.Is(err, scans.ErrNotFound):
		return ErrNotFound
	}
	return fmt.Errorf("scans table: %w", err)
}
