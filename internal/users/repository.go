// Package users is the repository for the users table.
package users

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"noticeboard/internal/paging"
)

// User is one row of the users table.
type User struct {
	ID        int64
	PIN       string
	FirstName string
	LastName  string
	Phone     string
	Email     string
}

// Values are a user's editable column values.
type Values struct {
	PIN       string
	FirstName string
	LastName  string
	Phone     string
	Email     string
}

// Page is one page of users.
type Page struct {
	Users  []User
	Number int // page shown, after clamping
	Pages  int // at least 1
	Total  int
	Offset int // index of the first row on this page, from 0
}

// validPIN reports whether s is exactly four ASCII digits.
func validPIN(s string) bool {
	if len(s) != 4 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// validateValues normalises and checks a user's editable values.
func validateValues(v Values) (Values, FieldErrors) {
	errs := FieldErrors{}

	v.PIN = strings.TrimSpace(v.PIN)
	if v.PIN == "" {
		errs["pin"] = "PIN is required."
	} else if !validPIN(v.PIN) {
		errs["pin"] = "PIN must be 4 digits."
	}

	v.FirstName = strings.TrimSpace(v.FirstName)
	if v.FirstName == "" {
		errs["first_name"] = "First name is required."
	}
	v.LastName = strings.TrimSpace(v.LastName)
	if v.LastName == "" {
		errs["last_name"] = "Last name is required."
	}

	v.Phone = strings.TrimSpace(v.Phone)
	v.Email = strings.TrimSpace(v.Email)

	if len(errs) == 0 {
		return v, nil
	}
	return v, errs
}

// ListPage returns one page of users. A non-empty search keeps only the rows
// with a value containing it, in any column. The count and the rows are read in
// one transaction, so they agree.
func ListPage(ctx context.Context, db *sql.DB, page, size int, search, order string, desc bool) (Page, error) {
	where, args := searchFilter(search)

	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Page{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	var total int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`+where, args...).Scan(&total); err != nil {
		return Page{}, fmt.Errorf("count users: %w", err)
	}
	number, pages := paging.Clamp(page, total, size)
	if size < 1 {
		size = 1
	}
	offset := (number - 1) * size

	args = append(args, size, offset)
	rows, err := tx.QueryContext(ctx, `SELECT `+columns+` FROM users`+where+
		orderClause(order, desc)+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return Page{}, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	var list []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return Page{}, err
		}
		list = append(list, u)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("list users: %w", err)
	}
	return Page{Users: list, Number: number, Pages: pages, Total: total, Offset: offset}, nil
}

// orderClause returns the ORDER BY clause for a column, or the default order
// when the column is not one of the table's.
func orderClause(column string, desc bool) string {
	direction := ""
	if desc {
		direction = " DESC"
	}
	switch column {
	case "id", "pin", "first_name", "last_name", "phone", "email":
		return " ORDER BY " + column + direction + ", id"
	}
	return " ORDER BY id"
}

// columns are the table's columns, in schema order.
const columns = `id, first_name, last_name, pin, phone, email`

// scanUser reads one user from a row of columns.
func scanUser(rows *sql.Rows) (User, error) {
	var u User
	err := rows.Scan(&u.ID, &u.FirstName, &u.LastName, &u.PIN, &u.Phone, &u.Email)
	if err != nil {
		return User{}, fmt.Errorf("read user: %w", err)
	}
	return u, nil
}

// Get returns the user with the given ID, or ErrNotFound.
func Get(ctx context.Context, db *sql.DB, id int64) (User, error) {
	row := db.QueryRowContext(ctx, `SELECT `+columns+` FROM users WHERE id = ?`, id)
	var u User
	err := row.Scan(&u.ID, &u.FirstName, &u.LastName, &u.PIN, &u.Phone, &u.Email)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("read user: %w", err)
	}
	return u, nil
}

// Create adds a user.
func Create(ctx context.Context, db *sql.DB, v Values) error {
	clean, errs := validateValues(v)
	if len(errs) > 0 {
		return errs
	}
	_, err := db.ExecContext(ctx, `INSERT INTO users (`+insertColumns+`) VALUES (?, ?, ?, ?, ?)`,
		clean.FirstName, clean.LastName, clean.PIN, clean.Phone, clean.Email)
	if err != nil {
		return fmt.Errorf("create user: %w", err)
	}
	return nil
}

// Update changes a user's editable values.
func Update(ctx context.Context, db *sql.DB, id int64, v Values) error {
	clean, errs := validateValues(v)
	if len(errs) > 0 {
		return errs
	}
	res, err := db.ExecContext(ctx, `UPDATE users SET
		first_name = ?, last_name = ?, pin = ?, phone = ?, email = ?
	WHERE id = ?`,
		clean.FirstName, clean.LastName, clean.PIN, clean.Phone, clean.Email, id)
	if err != nil {
		return fmt.Errorf("update user: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update user: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete removes a user. The logins table cascades the delete.
func Delete(ctx context.Context, db *sql.DB, id int64) error {
	res, err := db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// insertColumns are the editable columns, in schema order.
const insertColumns = `first_name, last_name, pin, phone, email`

// searchFilter returns the WHERE clause and its arguments for a search. The
// search text is matched literally: LIKE's wildcards in the text are escaped.
func searchFilter(search string) (string, []any) {
	search = strings.TrimSpace(search)
	if search == "" {
		return "", nil
	}
	pattern := "%" + escapeLike(search) + "%"
	where := ` WHERE (CAST(id AS TEXT) LIKE ? ESCAPE '\'
		OR pin LIKE ? ESCAPE '\'
		OR first_name LIKE ? ESCAPE '\'
		OR last_name LIKE ? ESCAPE '\'
		OR phone LIKE ? ESCAPE '\'
		OR email LIKE ? ESCAPE '\')`
	args := []any{pattern, pattern, pattern, pattern, pattern, pattern}
	return where, args
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// escapeLike makes s a literal LIKE pattern.
func escapeLike(s string) string {
	return likeEscaper.Replace(s)
}
