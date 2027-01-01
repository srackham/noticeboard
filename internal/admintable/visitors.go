package admintable

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"noticeboard/internal/visitors"
)

// Visitors maps the visitors table to the Table contract.
type Visitors struct {
	db *sql.DB
}

// NewVisitors returns the visitors adapter for db.
func NewVisitors(db *sql.DB) *Visitors {
	return &Visitors{db: db}
}

// Slug is the URL segment and registry key.
func (t *Visitors) Slug() string { return "visitors" }

// Title is the page heading.
func (t *Visitors) Title() string { return "Visitors" }

// Columns are the table's columns, in schema order.
func (t *Visitors) Columns() []string {
	return []string{"id", "timestamp", "name", "nationality", "rank", "ship_name", "ship_imo"}
}

// Fields are the editable columns: every column except the ID and the
// automatically inserted creation timestamp.
func (t *Visitors) Fields() []Field {
	return []Field{
		{Name: "name", Label: "Name", Hint: "name"},
		{Name: "nationality", Label: "Nationality", Hint: "nationality", Optional: true},
		{Name: "rank", Label: "Rank", Hint: "rank", Optional: true},
		{Name: "ship_name", Label: "Ship name", Hint: "ship_name", Optional: true},
		{Name: "ship_imo", Label: "Ship IMO", Hint: "ship_imo", Optional: true},
	}
}

// DefaultOrder returns the grid's default ordering.
func (t *Visitors) DefaultOrder() Order {
	return Order{Column: "name"}
}

// Defaults returns a new record's values.
func (t *Visitors) Defaults(ctx context.Context) (Values, error) {
	return Values{}, nil
}

// List returns one page of visitors with their raw column values, in the given
// order.
func (t *Visitors) List(ctx context.Context, pg Paging, search string, order Order) (Page, error) {
	p, err := visitors.ListPage(ctx, t.db, pg.Page, pg.Size, search, order.Column, order.Desc)
	if err != nil {
		return Page{}, err
	}
	rows := make([]Row, len(p.Visitors))
	for i, v := range p.Visitors {
		rows[i] = Row{
			ID: v.ID,
			Cells: []string{
				strconv.FormatInt(v.ID, 10),
				v.Timestamp,
				v.Name,
				v.Nationality,
				v.Rank,
				v.ShipName,
				v.ShipIMO,
			},
		}
	}
	return Page{Rows: rows, Number: p.Number, Pages: p.Pages, Total: p.Total, Offset: p.Offset}, nil
}

// Load returns the form values for a visitor.
func (t *Visitors) Load(ctx context.Context, id int64) (Values, error) {
	v, err := visitors.Get(ctx, t.db, id)
	if err != nil {
		return nil, mapVisitorsError(err)
	}
	return Values{
		"name":        v.Name,
		"nationality": v.Nationality,
		"rank":        v.Rank,
		"ship_name":   v.ShipName,
		"ship_imo":    v.ShipIMO,
	}, nil
}

// Create adds a visitor.
func (t *Visitors) Create(ctx context.Context, v Values) error {
	return mapVisitorsError(visitors.Create(ctx, t.db, parseVisitorsValues(v)))
}

// Update changes a visitor's editable values.
func (t *Visitors) Update(ctx context.Context, id int64, v Values) error {
	return mapVisitorsError(visitors.Update(ctx, t.db, id, parseVisitorsValues(v)))
}

// Delete removes a visitor. Their visits are deleted by the foreign key cascade.
func (t *Visitors) Delete(ctx context.Context, id int64) error {
	return mapVisitorsError(visitors.Delete(ctx, t.db, id))
}

// IDCard returns the visitor's name and the payload for their QR code.
func (t *Visitors) IDCard(ctx context.Context, id int64) (IDCard, error) {
	v, err := visitors.Get(ctx, t.db, id)
	if err != nil {
		return IDCard{}, mapVisitorsError(err)
	}
	return IDCard{
		Name:   v.Name,
		QRText: fmt.Sprintf("visitor:%d:%s", v.ID, v.Name),
	}, nil
}

// parseVisitorsValues converts the form's text values.
func parseVisitorsValues(v Values) visitors.Values {
	trim := func(name string) string { return strings.TrimSpace(v[name]) }
	return visitors.Values{
		Name:        trim("name"),
		Nationality: trim("nationality"),
		Rank:        trim("rank"),
		ShipName:    trim("ship_name"),
		ShipIMO:     trim("ship_imo"),
	}
}

// mapVisitorsError converts a repository error to the contract's error types.
func mapVisitorsError(err error) error {
	if err == nil {
		return nil
	}
	var fieldErrs visitors.FieldErrors
	switch {
	case errors.As(err, &fieldErrs):
		out := make(FieldErrors, len(fieldErrs))
		for field, msg := range fieldErrs {
			out[field] = msg
		}
		return out
	case errors.Is(err, visitors.ErrNotFound):
		return ErrNotFound
	}
	return fmt.Errorf("visitors table: %w", err)
}
