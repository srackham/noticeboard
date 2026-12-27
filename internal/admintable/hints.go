package admintable

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"noticeboard/internal/hints"
)

// Hints maps the hints table to the Table contract.
type Hints struct {
	db *sql.DB
}

// NewHints returns the hints adapter for db.
func NewHints(db *sql.DB) *Hints {
	return &Hints{db: db}
}

// Slug is the URL segment and registry key.
func (t *Hints) Slug() string { return "hints" }

// Title is the page heading.
func (t *Hints) Title() string { return "Hints" }

// Columns are the table's columns, in schema order.
func (t *Hints) Columns() []string {
	return []string{"id", "form", "field", "hint"}
}

// Fields are the editable columns: every column except the ID.
func (t *Hints) Fields() []Field {
	return []Field{
		{Name: "form", Label: "Form", Hint: "form"},
		{Name: "field", Label: "Field", Hint: "field"},
		{Name: "hint", Label: "Hint", Hint: "hint"},
	}
}

// DefaultOrder returns the grid's default ordering.
func (t *Hints) DefaultOrder() Order {
	return Order{Column: "id"}
}

// Defaults returns a new record's values.
func (t *Hints) Defaults(ctx context.Context) (Values, error) {
	return Values{}, nil
}

// List returns one page of hints with their raw column values, in the given
// order.
func (t *Hints) List(ctx context.Context, pg Paging, search string, order Order) (Page, error) {
	p, err := hints.ListPage(ctx, t.db, pg.Page, pg.Size, search, order.Column, order.Desc)
	if err != nil {
		return Page{}, err
	}
	rows := make([]Row, len(p.Hints))
	for i, h := range p.Hints {
		rows[i] = Row{
			ID: h.ID,
			Cells: []string{
				strconv.FormatInt(h.ID, 10),
				h.Form,
				h.Field,
				h.Hint,
			},
		}
	}
	return Page{Rows: rows, Number: p.Number, Pages: p.Pages, Total: p.Total, Offset: p.Offset}, nil
}

// Load returns the form values for a hint.
func (t *Hints) Load(ctx context.Context, id int64) (Values, error) {
	h, err := hints.Get(ctx, t.db, id)
	if err != nil {
		return nil, mapHintsError(err)
	}
	return Values{
		"form":  h.Form,
		"field": h.Field,
		"hint":  h.Hint,
	}, nil
}

// Create adds a hint.
func (t *Hints) Create(ctx context.Context, v Values) error {
	return mapHintsError(hints.Create(ctx, t.db, parseHintsValues(v)))
}

// Update changes a hint's editable values.
func (t *Hints) Update(ctx context.Context, id int64, v Values) error {
	return mapHintsError(hints.Update(ctx, t.db, id, parseHintsValues(v)))
}

// Delete removes a hint.
func (t *Hints) Delete(ctx context.Context, id int64) error {
	return mapHintsError(hints.Delete(ctx, t.db, id))
}

// parseHintsValues converts the form's text values.
func parseHintsValues(v Values) hints.Values {
	return hints.Values{
		Form:  strings.TrimSpace(v["form"]),
		Field: strings.TrimSpace(v["field"]),
		Hint:  strings.TrimSpace(v["hint"]),
	}
}

// mapHintsError converts a repository error to the contract's error types.
func mapHintsError(err error) error {
	if err == nil {
		return nil
	}
	var fieldErrs hints.FieldErrors
	switch {
	case errors.As(err, &fieldErrs):
		out := make(FieldErrors, len(fieldErrs))
		for field, msg := range fieldErrs {
			out[field] = msg
		}
		return out
	case errors.Is(err, hints.ErrNotFound):
		return ErrNotFound
	}
	return fmt.Errorf("hints table: %w", err)
}
