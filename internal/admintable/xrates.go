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
	"noticeboard/internal/xrates"
)

// Xrates maps the exchange rate cache to the Table contract.
type Xrates struct {
	db *sql.DB
}

// NewXrates returns the xrates adapter for db.
func NewXrates(db *sql.DB) *Xrates {
	return &Xrates{db: db}
}

// Slug is the URL segment and registry key.
func (t *Xrates) Slug() string { return "xrates" }

// Title is the page heading.
func (t *Xrates) Title() string { return "Exchange Rates" }

// Columns are the table's columns, in schema order.
func (t *Xrates) Columns() []string {
	return []string{"id", "updated_at", "rate", "currency_code"}
}

// Fields are the editable columns: every column except the ID.
func (t *Xrates) Fields() []Field {
	return []Field{
		{Name: "updated_at", Label: "Updated at (date and time, or now)", Hint: "updated_at"},
		{Name: "rate", Label: "Rate (per USD)", Hint: "rate"},
		{Name: "currency_code", Label: "Currency code", Hint: "currency_code", MaxLength: 3},
	}
}

// DefaultOrder returns the grid's default ordering.
func (t *Xrates) DefaultOrder() Order {
	return Order{Column: "currency_code"}
}

// Defaults returns a new record's values.
func (t *Xrates) Defaults(ctx context.Context) (Values, error) {
	loc, err := storedZone(ctx, t.db)
	if err != nil {
		return nil, err
	}
	return Values{
		"updated_at":    localtime.FormatIn(time.Now(), loc),
		"rate":          "1",
		"currency_code": "",
	}, nil
}

// List returns one page of rates with their raw column values, in the given
// order.
func (t *Xrates) List(ctx context.Context, pg Paging, search string, order Order) (Page, error) {
	p, err := xrates.ListPage(ctx, t.db, pg.Page, pg.Size, search, order.Column, order.Desc)
	if err != nil {
		return Page{}, err
	}
	rows := make([]Row, len(p.Rates))
	for i, r := range p.Rates {
		rows[i] = Row{
			ID: r.ID,
			Cells: []string{
				strconv.FormatInt(r.ID, 10),
				r.UpdatedAt,
				strconv.FormatFloat(r.Rate, 'f', -1, 64),
				r.CurrencyCode,
			},
		}
	}
	return Page{Rows: rows, Number: p.Number, Pages: p.Pages, Total: p.Total, Offset: p.Offset}, nil
}

// Load returns the form values for a rate.
func (t *Xrates) Load(ctx context.Context, id int64) (Values, error) {
	r, err := xrates.Get(ctx, t.db, id)
	if err != nil {
		return nil, mapXratesError(err)
	}
	return Values{
		"updated_at":    r.UpdatedAt,
		"rate":          strconv.FormatFloat(r.Rate, 'f', -1, 64),
		"currency_code": r.CurrencyCode,
	}, nil
}

// Create adds a rate.
func (t *Xrates) Create(ctx context.Context, v Values) error {
	values, err := parseXratesValues(v)
	if err != nil {
		return err
	}
	return mapXratesError(xrates.Create(ctx, t.db, values))
}

// Update changes a rate's editable values.
func (t *Xrates) Update(ctx context.Context, id int64, v Values) error {
	values, err := parseXratesValues(v)
	if err != nil {
		return err
	}
	return mapXratesError(xrates.Update(ctx, t.db, id, values))
}

// Delete removes a rate.
func (t *Xrates) Delete(ctx context.Context, id int64) error {
	return mapXratesError(xrates.Delete(ctx, t.db, id))
}

// parseXratesValues converts the form's rate text. The updated_at and
// currency_code rules are checked by the repository.
func parseXratesValues(v Values) (xrates.Values, error) {
	rateText := strings.TrimSpace(v["rate"])
	rate, err := strconv.ParseFloat(rateText, 64)
	if err != nil {
		return xrates.Values{}, FieldErrors{"rate": "Rate must be a number."}
	}
	return xrates.Values{
		UpdatedAt:    strings.TrimSpace(v["updated_at"]),
		Rate:         rate,
		CurrencyCode: strings.ToUpper(strings.TrimSpace(v["currency_code"])),
	}, nil
}

// mapXratesError converts a repository error to the contract's error types.
func mapXratesError(err error) error {
	if err == nil {
		return nil
	}
	var fieldErrs xrates.FieldErrors
	switch {
	case errors.As(err, &fieldErrs):
		out := make(FieldErrors, len(fieldErrs))
		for field, msg := range fieldErrs {
			out[field] = msg
		}
		return out
	case errors.Is(err, xrates.ErrNotFound):
		return ErrNotFound
	}
	return fmt.Errorf("xrates table: %w", err)
}
