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
	"noticeboard/internal/visits"
)

// Visits maps the visits table to the Table contract.
type Visits struct {
	db *sql.DB
}

// NewVisits returns the visits adapter for db.
func NewVisits(db *sql.DB) *Visits {
	return &Visits{db: db}
}

// Slug is the URL segment and registry key.
func (t *Visits) Slug() string { return "visits" }

// Title is the page heading.
func (t *Visits) Title() string { return "Visits" }

// Columns are the table's columns, including the derived visitor_name.
func (t *Visits) Columns() []string {
	return []string{"id", "timestamp", "visitor_id", "visitor_name"}
}

// Fields are the editable columns: every column except the ID.
func (t *Visits) Fields() []Field {
	return []Field{
		{Name: "timestamp", Label: "Timestamp (date and time, or now)", Hint: "timestamp"},
		{Name: "visitor_id", Label: "Visitor ID", Hint: "visitor_id"},
	}
}

// DefaultOrder returns the grid's default ordering.
func (t *Visits) DefaultOrder() Order {
	return Order{Column: "timestamp", Desc: true}
}

// Defaults returns a new record's values.
func (t *Visits) Defaults(ctx context.Context) (Values, error) {
	loc, err := storedZone(ctx, t.db)
	if err != nil {
		return nil, err
	}
	return Values{
		"timestamp": localtime.FormatIn(time.Now(), loc),
	}, nil
}

// List returns one page of visits with their raw column values, in the given
// order.
func (t *Visits) List(ctx context.Context, pg Paging, search string, order Order) (Page, error) {
	p, err := visits.ListPage(ctx, t.db, pg.Page, pg.Size, search, order.Column, order.Desc)
	if err != nil {
		return Page{}, err
	}
	rows := make([]Row, len(p.Visits))
	for i, v := range p.Visits {
		rows[i] = Row{
			ID: v.ID,
			Cells: []string{
				strconv.FormatInt(v.ID, 10),
				v.Timestamp,
				strconv.FormatInt(v.VisitorID, 10),
				v.VisitorName,
			},
		}
	}
	return Page{Rows: rows, Number: p.Number, Pages: p.Pages, Total: p.Total, Offset: p.Offset}, nil
}

// Load returns the form values for a visit.
func (t *Visits) Load(ctx context.Context, id int64) (Values, error) {
	v, err := visits.Get(ctx, t.db, id)
	if err != nil {
		return nil, mapVisitsError(err)
	}
	return Values{
		"timestamp":  v.Timestamp,
		"visitor_id": strconv.FormatInt(v.VisitorID, 10),
	}, nil
}

// Create adds a visit.
func (t *Visits) Create(ctx context.Context, v Values) error {
	values, err := parseVisitsValues(v)
	if err != nil {
		return err
	}
	return mapVisitsError(visits.Create(ctx, t.db, values))
}

// Update changes a visit's editable values.
func (t *Visits) Update(ctx context.Context, id int64, v Values) error {
	values, err := parseVisitsValues(v)
	if err != nil {
		return err
	}
	return mapVisitsError(visits.Update(ctx, t.db, id, values))
}

// Delete removes a visit.
func (t *Visits) Delete(ctx context.Context, id int64) error {
	return mapVisitsError(visits.Delete(ctx, t.db, id))
}

// parseVisitsValues converts the form's visitor ID text.
func parseVisitsValues(v Values) (visits.Values, error) {
	visitorID, err := strconv.ParseInt(strings.TrimSpace(v["visitor_id"]), 10, 64)
	if err != nil || visitorID < 1 {
		return visits.Values{}, FieldErrors{"visitor_id": "Visitor ID must be a positive whole number."}
	}
	return visits.Values{
		Timestamp: strings.TrimSpace(v["timestamp"]),
		VisitorID: visitorID,
	}, nil
}

// mapVisitsError converts a repository error to the contract's error types.
func mapVisitsError(err error) error {
	if err == nil {
		return nil
	}
	var fieldErrs visits.FieldErrors
	switch {
	case errors.As(err, &fieldErrs):
		out := make(FieldErrors, len(fieldErrs))
		for field, msg := range fieldErrs {
			out[field] = msg
		}
		return out
	case errors.Is(err, visits.ErrNotFound):
		return ErrNotFound
	}
	return fmt.Errorf("visits table: %w", err)
}
