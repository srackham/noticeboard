package admintable

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"noticeboard/internal/clocks"
)

// Clocks maps the clocks table to the Table contract. The grid shows the
// table's columns as stored, and the form edits every column except the ID. The
// rules (validation, uniqueness, the nine-enabled limit and ordering) live in
// internal/clocks.
type Clocks struct {
	db *sql.DB
}

// NewClocks returns the clocks adapter for db.
func NewClocks(db *sql.DB) *Clocks {
	return &Clocks{db: db}
}

// Slug is the URL segment and registry key.
func (t *Clocks) Slug() string { return "clocks" }

// Title is the page heading.
func (t *Clocks) Title() string { return "Clocks" }

// Columns are the table's columns, in schema order.
func (t *Clocks) Columns() []string {
	return []string{"id", "label", "timezone", "enabled", "sort"}
}

// Fields are the editable columns: every column except the ID.
func (t *Clocks) Fields() []Field {
	return []Field{
		{Name: "label", Label: "Label", Hint: "label", MaxLength: clocks.MaxLabelLength},
		{
			Name:  "timezone",
			Label: "Time zone",
			Hint:  "timezone",
			Options: func(current string) []Option {
				return GroupByRegion(clocks.Names(), current)
			},
		},
		{Name: "enabled", Label: "Enabled (0 or 1)", Hint: "enabled"},
		{Name: "sort", Label: "Sort", Hint: "sort"},
	}
}

// DefaultOrder returns the grid's default ordering.
func (t *Clocks) DefaultOrder() Order {
	return Order{Column: "sort"}
}

// Defaults returns a new record's values: enabled, and sorted after the last
// clock.
func (t *Clocks) Defaults(ctx context.Context) (Values, error) {
	next, err := clocks.NextSort(ctx, t.db)
	if err != nil {
		return nil, err
	}
	return Values{"enabled": "1", "sort": strconv.Itoa(next)}, nil
}

// List returns one page of clocks with their raw column values. A search keeps
// only the clocks with a value containing it; order is the grid's ordering.
func (t *Clocks) List(ctx context.Context, pg Paging, search string, order Order) (Page, error) {
	p, err := clocks.ListPage(ctx, t.db, pg.Page, pg.Size, search, order.Column, order.Desc)
	if err != nil {
		return Page{}, err
	}
	size := pg.Size
	if size < 1 {
		size = 1
	}
	offset := (p.Number - 1) * size

	rows := make([]Row, len(p.Clocks))
	for i, c := range p.Clocks {
		rows[i] = Row{
			ID:    c.ID,
			Cells: []string{strconv.FormatInt(c.ID, 10), c.Label, c.Timezone, enabledValue(c.Enabled), strconv.Itoa(c.Sort)},
		}
	}
	return Page{Rows: rows, Number: p.Number, Pages: p.Pages, Total: p.Total, Offset: offset}, nil
}

// Load returns the form values for a clock.
func (t *Clocks) Load(ctx context.Context, id int64) (Values, error) {
	c, err := clocks.Get(ctx, t.db, id)
	if err != nil {
		return nil, mapClocksError(err)
	}
	return Values{
		"label":    c.Label,
		"timezone": c.Timezone,
		"enabled":  enabledValue(c.Enabled),
		"sort":     strconv.Itoa(c.Sort),
	}, nil
}

// Create adds a clock with the values from the form.
func (t *Clocks) Create(ctx context.Context, v Values) error {
	values, err := parseClocksValues(v)
	if err != nil {
		return err
	}
	_, err = clocks.CreateWith(ctx, t.db, values)
	return mapClocksError(err)
}

// Update changes every editable value of a clock.
func (t *Clocks) Update(ctx context.Context, id int64, v Values) error {
	values, err := parseClocksValues(v)
	if err != nil {
		return err
	}
	_, err = clocks.UpdateWith(ctx, t.db, id, values)
	return mapClocksError(err)
}

// Delete removes a clock.
func (t *Clocks) Delete(ctx context.Context, id int64) error {
	return mapClocksError(clocks.Delete(ctx, t.db, id))
}

// parseClocksValues checks the enabled and sort form values and builds the
// repository input. The label and time zone are checked by the repository.
func parseClocksValues(v Values) (clocks.Values, error) {
	var out clocks.Values
	out.Label = v["label"]
	out.Timezone = v["timezone"]

	errs := FieldErrors{}
	switch strings.TrimSpace(v["enabled"]) {
	case "1":
		out.Enabled = true
	case "0":
		out.Enabled = false
	default:
		errs["enabled"] = "Enabled must be 0 or 1."
	}

	sortText := strings.TrimSpace(v["sort"])
	sort, err := strconv.Atoi(sortText)
	if err != nil {
		errs["sort"] = "Sort must be a whole number."
	} else {
		out.Sort = sort
	}

	if len(errs) > 0 {
		return clocks.Values{}, errs
	}
	return out, nil
}

// enabledValue is the stored 0 or 1 for a flag.
func enabledValue(enabled bool) string {
	if enabled {
		return "1"
	}
	return "0"
}

// mapClocksError converts a repository error to the contract's error types, so
// the generic handlers never see a clocks error.
func mapClocksError(err error) error {
	if err == nil {
		return nil
	}
	var fieldErrs clocks.Errors
	switch {
	case errors.As(err, &fieldErrs):
		out := make(FieldErrors, len(fieldErrs))
		for field, msg := range fieldErrs {
			out[field] = msg
		}
		return out
	case errors.Is(err, clocks.ErrTooManyClocks):
		return Refused{Message: err.Error()}
	case errors.Is(err, clocks.ErrNotFound):
		return ErrNotFound
	}
	return fmt.Errorf("clocks table: %w", err)
}
