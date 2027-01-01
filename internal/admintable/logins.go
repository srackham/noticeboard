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
	"noticeboard/internal/logins"
)

// Logins maps the logins table to the Table contract.
type Logins struct {
	db *sql.DB
}

// NewLogins returns the logins adapter for db.
func NewLogins(db *sql.DB) *Logins {
	return &Logins{db: db}
}

// Slug is the URL segment and registry key.
func (t *Logins) Slug() string { return "logins" }

// Title is the page heading.
func (t *Logins) Title() string { return "Logins" }

// Columns are the table's columns, including the derived user_name.
func (t *Logins) Columns() []string {
	return []string{"id", "timestamp", "user_id", "user_name"}
}

// Fields are the editable columns: every column except the ID.
func (t *Logins) Fields() []Field {
	return []Field{
		{Name: "timestamp", Label: "Timestamp (date and time, or now)", Hint: "timestamp"},
		{Name: "user_id", Label: "User ID", Hint: "user_id"},
	}
}

// DefaultOrder returns the grid's default ordering.
func (t *Logins) DefaultOrder() Order {
	return Order{Column: "timestamp", Desc: true}
}

// Defaults returns a new record's values.
func (t *Logins) Defaults(ctx context.Context) (Values, error) {
	loc, err := storedZone(ctx, t.db)
	if err != nil {
		return nil, err
	}
	return Values{
		"timestamp": localtime.FormatIn(time.Now(), loc),
	}, nil
}

// List returns one page of logins with their raw column values, in the given
// order.
func (t *Logins) List(ctx context.Context, pg Paging, search string, order Order) (Page, error) {
	p, err := logins.ListPage(ctx, t.db, pg.Page, pg.Size, search, order.Column, order.Desc)
	if err != nil {
		return Page{}, err
	}
	rows := make([]Row, len(p.Logins))
	for i, l := range p.Logins {
		rows[i] = Row{
			ID: l.ID,
			Cells: []string{
				strconv.FormatInt(l.ID, 10),
				l.Timestamp,
				strconv.FormatInt(l.UserID, 10),
				l.UserName,
			},
		}
	}
	return Page{Rows: rows, Number: p.Number, Pages: p.Pages, Total: p.Total, Offset: p.Offset}, nil
}

// Load returns the form values for a login.
func (t *Logins) Load(ctx context.Context, id int64) (Values, error) {
	l, err := logins.Get(ctx, t.db, id)
	if err != nil {
		return nil, mapLoginsError(err)
	}
	return Values{
		"timestamp": l.Timestamp,
		"user_id":   strconv.FormatInt(l.UserID, 10),
	}, nil
}

// Create adds a login.
func (t *Logins) Create(ctx context.Context, v Values) error {
	values, err := parseLoginsValues(v)
	if err != nil {
		return err
	}
	return mapLoginsError(logins.Create(ctx, t.db, values))
}

// Update changes a login's editable values.
func (t *Logins) Update(ctx context.Context, id int64, v Values) error {
	values, err := parseLoginsValues(v)
	if err != nil {
		return err
	}
	return mapLoginsError(logins.Update(ctx, t.db, id, values))
}

// Delete removes a login.
func (t *Logins) Delete(ctx context.Context, id int64) error {
	return mapLoginsError(logins.Delete(ctx, t.db, id))
}

// parseLoginsValues converts the form's user ID text.
func parseLoginsValues(v Values) (logins.Values, error) {
	userID, err := strconv.ParseInt(strings.TrimSpace(v["user_id"]), 10, 64)
	if err != nil || userID < 1 {
		return logins.Values{}, FieldErrors{"user_id": "User ID must be a positive whole number."}
	}
	return logins.Values{
		Timestamp: strings.TrimSpace(v["timestamp"]),
		UserID:    userID,
	}, nil
}

// mapLoginsError converts a repository error to the contract's error types.
func mapLoginsError(err error) error {
	if err == nil {
		return nil
	}
	var fieldErrs logins.FieldErrors
	switch {
	case errors.As(err, &fieldErrs):
		out := make(FieldErrors, len(fieldErrs))
		for field, msg := range fieldErrs {
			out[field] = msg
		}
		return out
	case errors.Is(err, logins.ErrNotFound):
		return ErrNotFound
	}
	return fmt.Errorf("logins table: %w", err)
}
