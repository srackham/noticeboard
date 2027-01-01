// Package visitors is the repository for the visitors table.
package visitors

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

// Visitor is one row of the visitors table.
type Visitor struct {
	ID          int64
	Timestamp   string
	Name        string
	Nationality string
	Rank        string
	ShipName    string
	ShipIMO     string
}

// Values are a visitor's editable column values.
type Values struct {
	Name        string
	Nationality string
	Rank        string
	ShipName    string
	ShipIMO     string
}

// Page is one page of visitors.
type Page struct {
	Visitors []Visitor
	Number   int // page shown, after clamping
	Pages    int // at least 1
	Total    int
	Offset   int // index of the first row on this page, from 0
}

// storedZone returns the zone configured for stored timestamps.
func storedZone(ctx context.Context, db *sql.DB) (*time.Location, error) {
	st, err := settings.Get(ctx, db)
	if err != nil {
		return nil, err
	}
	return st.Location()
}

// validateValues normalises and checks a visitor's editable values.
func validateValues(v Values) (Values, FieldErrors) {
	errs := FieldErrors{}

	v.Name = strings.TrimSpace(v.Name)
	if v.Name == "" {
		errs["name"] = "Name is required."
	}
	v.Nationality = strings.TrimSpace(v.Nationality)
	v.Rank = strings.TrimSpace(v.Rank)
	v.ShipName = strings.TrimSpace(v.ShipName)
	v.ShipIMO = strings.TrimSpace(v.ShipIMO)

	if len(errs) == 0 {
		return v, nil
	}
	return v, errs
}

// ListPage returns one page of visitors. A non-empty search keeps only the rows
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
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM visitors`+where, args...).Scan(&total); err != nil {
		return Page{}, fmt.Errorf("count visitors: %w", err)
	}
	number, pages := paging.Clamp(page, total, size)
	if size < 1 {
		size = 1
	}
	offset := (number - 1) * size

	args = append(args, size, offset)
	rows, err := tx.QueryContext(ctx, `SELECT `+columns+` FROM visitors`+where+
		orderClause(order, desc)+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return Page{}, fmt.Errorf("list visitors: %w", err)
	}
	defer rows.Close()

	var list []Visitor
	for rows.Next() {
		v, err := scanVisitor(rows)
		if err != nil {
			return Page{}, err
		}
		list = append(list, v)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("list visitors: %w", err)
	}
	return Page{Visitors: list, Number: number, Pages: pages, Total: total, Offset: offset}, nil
}

// orderClause returns the ORDER BY clause for a column, or the default order
// when the column is not one of the table's.
func orderClause(column string, desc bool) string {
	direction := ""
	if desc {
		direction = " DESC"
	}
	switch column {
	case "id", "timestamp", "name", "nationality", "rank", "ship_name", "ship_imo":
		return " ORDER BY " + column + direction + ", id"
	}
	return " ORDER BY name, id"
}

// columns are the table's columns, in schema order.
const columns = `id, timestamp, name, nationality, rank, ship_name, ship_imo`

// scanVisitor reads one visitor from a row of columns.
func scanVisitor(rows *sql.Rows) (Visitor, error) {
	var v Visitor
	err := rows.Scan(&v.ID, &v.Timestamp, &v.Name, &v.Nationality, &v.Rank, &v.ShipName, &v.ShipIMO)
	if err != nil {
		return Visitor{}, fmt.Errorf("read visitor: %w", err)
	}
	return v, nil
}

// Get returns the visitor with the given ID, or ErrNotFound.
func Get(ctx context.Context, db *sql.DB, id int64) (Visitor, error) {
	row := db.QueryRowContext(ctx, `SELECT `+columns+` FROM visitors WHERE id = ?`, id)
	var v Visitor
	err := row.Scan(&v.ID, &v.Timestamp, &v.Name, &v.Nationality, &v.Rank, &v.ShipName, &v.ShipIMO)
	if errors.Is(err, sql.ErrNoRows) {
		return Visitor{}, ErrNotFound
	}
	if err != nil {
		return Visitor{}, fmt.Errorf("read visitor: %w", err)
	}
	return v, nil
}

// Create adds a visitor, with timestamp set to the current time in the
// configured local zone.
func Create(ctx context.Context, db *sql.DB, v Values) error {
	clean, errs := validateValues(v)
	if len(errs) > 0 {
		return errs
	}
	loc, err := storedZone(ctx, db)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO visitors (`+insertColumns+`) VALUES (?, ?, ?, ?, ?, ?)`,
		localtime.FormatIn(time.Now(), loc), clean.Name, clean.Nationality, clean.Rank, clean.ShipName, clean.ShipIMO)
	if err != nil {
		return fmt.Errorf("create visitor: %w", err)
	}
	return nil
}

// Update changes a visitor's editable values. The creation timestamp is kept.
func Update(ctx context.Context, db *sql.DB, id int64, v Values) error {
	clean, errs := validateValues(v)
	if len(errs) > 0 {
		return errs
	}
	res, err := db.ExecContext(ctx, `UPDATE visitors SET
		name = ?, nationality = ?, rank = ?, ship_name = ?, ship_imo = ?
	WHERE id = ?`,
		clean.Name, clean.Nationality, clean.Rank, clean.ShipName, clean.ShipIMO, id)
	if err != nil {
		return fmt.Errorf("update visitor: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update visitor: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete removes a visitor. The visits table cascades the delete.
func Delete(ctx context.Context, db *sql.DB, id int64) error {
	res, err := db.ExecContext(ctx, `DELETE FROM visitors WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete visitor: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete visitor: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// insertColumns are the columns inserted on create, in schema order.
const insertColumns = `timestamp, name, nationality, rank, ship_name, ship_imo`

// searchFilter returns the WHERE clause and its arguments for a search. The
// search text is matched literally: LIKE's wildcards in the text are escaped.
func searchFilter(search string) (string, []any) {
	search = strings.TrimSpace(search)
	if search == "" {
		return "", nil
	}
	pattern := "%" + escapeLike(search) + "%"
	where := ` WHERE (CAST(id AS TEXT) LIKE ? ESCAPE '\'
		OR timestamp LIKE ? ESCAPE '\'
		OR name LIKE ? ESCAPE '\'
		OR nationality LIKE ? ESCAPE '\'
		OR rank LIKE ? ESCAPE '\'
		OR ship_name LIKE ? ESCAPE '\'
		OR ship_imo LIKE ? ESCAPE '\')`
	args := []any{pattern, pattern, pattern, pattern, pattern, pattern, pattern}
	return where, args
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// escapeLike makes s a literal LIKE pattern.
func escapeLike(s string) string {
	return likeEscaper.Replace(s)
}
