// Package logins is the repository for the logins table.
package logins

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"noticeboard/internal/localtime"
	"noticeboard/internal/paging"
	"noticeboard/internal/settings"
)

// Login is one row of the logins table.
type Login struct {
	ID        int64
	Timestamp string
	UserID    int64
	UserName  string // derived from the users table; read-only
}

// Values are a login's editable column values.
type Values struct {
	Timestamp string
	UserID    int64
}

// Page is one page of logins.
type Page struct {
	Logins []Login
	Number int // page shown, after clamping
	Pages  int // at least 1
	Total  int
	Offset int // index of the first row on this page, from 0
}

// storedZone returns the zone configured for stored timestamps.
func storedZone(ctx context.Context, db *sql.DB) (*time.Location, error) {
	st, err := settings.Get(ctx, db)
	if err != nil {
		return nil, err
	}
	return st.Location()
}

// validateValues normalises and checks a login's editable values.
func validateValues(v Values, loc *time.Location) (Values, FieldErrors) {
	errs := FieldErrors{}

	v.Timestamp = strings.TrimSpace(v.Timestamp)
	if v.Timestamp == "" {
		errs["timestamp"] = "Timestamp is required."
	} else if t, err := localtime.ParseInputIn(v.Timestamp, time.Now(), loc); err != nil {
		errs["timestamp"] = "Timestamp must be a date and time, such as 2026-12-09 01:05, 09/12/2026 01:05, or now."
	} else {
		v.Timestamp = localtime.FormatIn(t, loc)
	}

	if v.UserID < 1 {
		errs["user_id"] = "User ID must be a positive whole number."
	}

	if len(errs) == 0 {
		return v, nil
	}
	return v, errs
}

// checkUser returns a field error when userID is not an existing user.
func checkUser(ctx context.Context, db *sql.DB, userID int64) error {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE id = ?`, userID).Scan(&n); err != nil {
		return fmt.Errorf("check user: %w", err)
	}
	if n == 0 {
		return FieldErrors{"user_id": "User ID must be an existing user."}
	}
	return nil
}

// ListPage returns one page of logins. A non-empty search keeps only the rows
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
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*)`+fromLogins+where, args...).Scan(&total); err != nil {
		return Page{}, fmt.Errorf("count logins: %w", err)
	}
	number, pages := paging.Clamp(page, total, size)
	if size < 1 {
		size = 1
	}
	offset := (number - 1) * size

	args = append(args, size, offset)
	rows, err := tx.QueryContext(ctx, `SELECT `+columns+fromLogins+where+
		orderClause(order, desc)+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return Page{}, fmt.Errorf("list logins: %w", err)
	}
	defer rows.Close()

	var list []Login
	for rows.Next() {
		l, err := scanLogin(rows)
		if err != nil {
			return Page{}, err
		}
		list = append(list, l)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("list logins: %w", err)
	}
	return Page{Logins: list, Number: number, Pages: pages, Total: total, Offset: offset}, nil
}

// orderClause returns the ORDER BY clause for a column, or the default order
// when the column is not one of the table's.
func orderClause(column string, desc bool) string {
	direction := ""
	if desc {
		direction = " DESC"
	}
	switch column {
	case "id", "timestamp", "user_id":
		return " ORDER BY logins." + column + direction + ", logins.id"
	case "user_name":
		return " ORDER BY user_name" + direction + ", logins.id"
	}
	return " ORDER BY logins.timestamp DESC, logins.id"
}

// fromLogins joins each login to its user so user_name can be read and searched.
const fromLogins = ` FROM logins LEFT JOIN users ON users.id = logins.user_id`

// columns are the table's columns, including the derived user_name.
const columns = `logins.id, logins.timestamp, logins.user_id, COALESCE(users.first_name || ' ' || users.last_name, '') AS user_name`

// scanLogin reads one login from a row of columns.
func scanLogin(rows *sql.Rows) (Login, error) {
	var l Login
	err := rows.Scan(&l.ID, &l.Timestamp, &l.UserID, &l.UserName)
	if err != nil {
		return Login{}, fmt.Errorf("read login: %w", err)
	}
	return l, nil
}

// Get returns the login with the given ID, or ErrNotFound.
func Get(ctx context.Context, db *sql.DB, id int64) (Login, error) {
	row := db.QueryRowContext(ctx, `SELECT `+columns+fromLogins+` WHERE logins.id = ?`, id)
	var l Login
	err := row.Scan(&l.ID, &l.Timestamp, &l.UserID, &l.UserName)
	if errors.Is(err, sql.ErrNoRows) {
		return Login{}, ErrNotFound
	}
	if err != nil {
		return Login{}, fmt.Errorf("read login: %w", err)
	}
	return l, nil
}

// Create adds a login.
func Create(ctx context.Context, db *sql.DB, v Values) error {
	loc, err := storedZone(ctx, db)
	if err != nil {
		return err
	}
	clean, errs := validateValues(v, loc)
	if len(errs) > 0 {
		return errs
	}
	if err := checkUser(ctx, db, clean.UserID); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO logins (`+insertColumns+`) VALUES (?, ?)`,
		clean.Timestamp, clean.UserID)
	if err != nil {
		return fmt.Errorf("create login: %w", err)
	}
	return nil
}

// Update changes a login's editable values.
func Update(ctx context.Context, db *sql.DB, id int64, v Values) error {
	loc, err := storedZone(ctx, db)
	if err != nil {
		return err
	}
	clean, errs := validateValues(v, loc)
	if len(errs) > 0 {
		return errs
	}
	if err := checkUser(ctx, db, clean.UserID); err != nil {
		return err
	}
	res, err := db.ExecContext(ctx, `UPDATE logins SET timestamp = ?, user_id = ? WHERE id = ?`,
		clean.Timestamp, clean.UserID, id)
	if err != nil {
		return fmt.Errorf("update login: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update login: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete removes a login.
func Delete(ctx context.Context, db *sql.DB, id int64) error {
	res, err := db.ExecContext(ctx, `DELETE FROM logins WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete login: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete login: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// insertColumns are the editable columns, in schema order.
const insertColumns = `timestamp, user_id`

// searchFilter returns the WHERE clause and its arguments for a search. The
// search text is matched literally: LIKE's wildcards in the text are escaped.
func searchFilter(search string) (string, []any) {
	search = strings.TrimSpace(search)
	if search == "" {
		return "", nil
	}
	pattern := "%" + escapeLike(search) + "%"
	where := ` WHERE (CAST(logins.id AS TEXT) LIKE ? ESCAPE '\'
		OR logins.timestamp LIKE ? ESCAPE '\'
		OR CAST(logins.user_id AS TEXT) LIKE ? ESCAPE '\'
		OR (users.first_name || ' ' || users.last_name) LIKE ? ESCAPE '\')`
	args := []any{pattern, pattern, pattern, pattern}
	return where, args
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// escapeLike makes s a literal LIKE pattern.
func escapeLike(s string) string {
	return likeEscaper.Replace(s)
}
