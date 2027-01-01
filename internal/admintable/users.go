package admintable

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"noticeboard/internal/users"
)

// Users maps the users table to the Table contract.
type Users struct {
	db *sql.DB
}

// NewUsers returns the users adapter for db.
func NewUsers(db *sql.DB) *Users {
	return &Users{db: db}
}

// Slug is the URL segment and registry key.
func (t *Users) Slug() string { return "users" }

// Title is the page heading.
func (t *Users) Title() string { return "Users" }

// Columns are the table's columns, in schema order.
func (t *Users) Columns() []string {
	return []string{"id", "first_name", "last_name", "pin", "phone", "email"}
}

// Fields are the editable columns: every column except the ID.
func (t *Users) Fields() []Field {
	return []Field{
		{Name: "first_name", Label: "First name", Hint: "first_name"},
		{Name: "last_name", Label: "Last name", Hint: "last_name"},
		{Name: "pin", Label: "PIN", Hint: "pin", MaxLength: 4, Pattern: `[0-9]{4}`},
		{Name: "phone", Label: "Phone", Hint: "phone", Optional: true},
		{Name: "email", Label: "Email", Hint: "email", Optional: true},
	}
}

// DefaultOrder returns the grid's default ordering.
func (t *Users) DefaultOrder() Order {
	return Order{Column: "first_name"}
}

// Defaults returns a new record's values.
func (t *Users) Defaults(ctx context.Context) (Values, error) {
	return Values{}, nil
}

// List returns one page of users with their raw column values, in the given
// order.
func (t *Users) List(ctx context.Context, pg Paging, search string, order Order) (Page, error) {
	p, err := users.ListPage(ctx, t.db, pg.Page, pg.Size, search, order.Column, order.Desc)
	if err != nil {
		return Page{}, err
	}
	rows := make([]Row, len(p.Users))
	for i, u := range p.Users {
		rows[i] = Row{
			ID: u.ID,
			Cells: []string{
				strconv.FormatInt(u.ID, 10),
				u.FirstName,
				u.LastName,
				u.PIN,
				u.Phone,
				u.Email,
			},
		}
	}
	return Page{Rows: rows, Number: p.Number, Pages: p.Pages, Total: p.Total, Offset: p.Offset}, nil
}

// Load returns the form values for a user.
func (t *Users) Load(ctx context.Context, id int64) (Values, error) {
	u, err := users.Get(ctx, t.db, id)
	if err != nil {
		return nil, mapUsersError(err)
	}
	return Values{
		"pin":        u.PIN,
		"first_name": u.FirstName,
		"last_name":  u.LastName,
		"phone":      u.Phone,
		"email":      u.Email,
	}, nil
}

// Create adds a user.
func (t *Users) Create(ctx context.Context, v Values) error {
	return mapUsersError(users.Create(ctx, t.db, parseUsersValues(v)))
}

// Update changes a user's editable values.
func (t *Users) Update(ctx context.Context, id int64, v Values) error {
	return mapUsersError(users.Update(ctx, t.db, id, parseUsersValues(v)))
}

// Delete removes a user. Their logins are deleted by the foreign key cascade.
func (t *Users) Delete(ctx context.Context, id int64) error {
	return mapUsersError(users.Delete(ctx, t.db, id))
}

// IDCard returns the user's name and the payload for their QR code.
func (t *Users) IDCard(ctx context.Context, id int64) (IDCard, error) {
	u, err := users.Get(ctx, t.db, id)
	if err != nil {
		return IDCard{}, mapUsersError(err)
	}
	name := u.FirstName + " " + u.LastName
	return IDCard{
		Name:   name,
		QRText: fmt.Sprintf("user:%d:%s", u.ID, name),
	}, nil
}

// parseUsersValues converts the form's text values.
func parseUsersValues(v Values) users.Values {
	return users.Values{
		PIN:       strings.TrimSpace(v["pin"]),
		FirstName: strings.TrimSpace(v["first_name"]),
		LastName:  strings.TrimSpace(v["last_name"]),
		Phone:     strings.TrimSpace(v["phone"]),
		Email:     strings.TrimSpace(v["email"]),
	}
}

// mapUsersError converts a repository error to the contract's error types.
func mapUsersError(err error) error {
	if err == nil {
		return nil
	}
	var fieldErrs users.FieldErrors
	switch {
	case errors.As(err, &fieldErrs):
		out := make(FieldErrors, len(fieldErrs))
		for field, msg := range fieldErrs {
			out[field] = msg
		}
		return out
	case errors.Is(err, users.ErrNotFound):
		return ErrNotFound
	}
	return fmt.Errorf("users table: %w", err)
}
