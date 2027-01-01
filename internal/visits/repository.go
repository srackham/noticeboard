// Package visits is the repository for the visits table.
package visits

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

// Visit is one row of the visits table.
type Visit struct {
	ID          int64
	Timestamp   string
	VisitorID   int64
	VisitorName string // derived from the visitors table; read-only
}

// Values are a visit's editable column values.
type Values struct {
	Timestamp string
	VisitorID int64
}

// Page is one page of visits.
type Page struct {
	Visits []Visit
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

// validateValues normalises and checks a visit's editable values.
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

	if v.VisitorID < 1 {
		errs["visitor_id"] = "Visitor ID must be a positive whole number."
	}

	if len(errs) == 0 {
		return v, nil
	}
	return v, errs
}

// checkVisitor returns a field error when visitorID is not an existing visitor.
func checkVisitor(ctx context.Context, db *sql.DB, visitorID int64) error {
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM visitors WHERE id = ?`, visitorID).Scan(&n); err != nil {
		return fmt.Errorf("check visitor: %w", err)
	}
	if n == 0 {
		return FieldErrors{"visitor_id": "Visitor ID must be an existing visitor."}
	}
	return nil
}

// ListPage returns one page of visits. A non-empty search keeps only the rows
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
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*)`+fromVisits+where, args...).Scan(&total); err != nil {
		return Page{}, fmt.Errorf("count visits: %w", err)
	}
	number, pages := paging.Clamp(page, total, size)
	if size < 1 {
		size = 1
	}
	offset := (number - 1) * size

	args = append(args, size, offset)
	rows, err := tx.QueryContext(ctx, `SELECT `+columns+fromVisits+where+
		orderClause(order, desc)+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return Page{}, fmt.Errorf("list visits: %w", err)
	}
	defer rows.Close()

	var list []Visit
	for rows.Next() {
		v, err := scanVisit(rows)
		if err != nil {
			return Page{}, err
		}
		list = append(list, v)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("list visits: %w", err)
	}
	return Page{Visits: list, Number: number, Pages: pages, Total: total, Offset: offset}, nil
}

// orderClause returns the ORDER BY clause for a column, or the default order
// when the column is not one of the table's.
func orderClause(column string, desc bool) string {
	direction := ""
	if desc {
		direction = " DESC"
	}
	switch column {
	case "id", "timestamp", "visitor_id":
		return " ORDER BY visits." + column + direction + ", visits.id"
	case "visitor_name":
		return " ORDER BY visitor_name" + direction + ", visits.id"
	}
	return " ORDER BY visits.timestamp DESC, visits.id"
}

// fromVisits joins each visit to its visitor so visitor_name can be read and searched.
const fromVisits = ` FROM visits LEFT JOIN visitors ON visitors.id = visits.visitor_id`

// columns are the table's columns, including the derived visitor_name.
const columns = `visits.id, visits.timestamp, visits.visitor_id, COALESCE(visitors.name, '') AS visitor_name`

// scanVisit reads one visit from a row of columns.
func scanVisit(rows *sql.Rows) (Visit, error) {
	var v Visit
	err := rows.Scan(&v.ID, &v.Timestamp, &v.VisitorID, &v.VisitorName)
	if err != nil {
		return Visit{}, fmt.Errorf("read visit: %w", err)
	}
	return v, nil
}

// Get returns the visit with the given ID, or ErrNotFound.
func Get(ctx context.Context, db *sql.DB, id int64) (Visit, error) {
	row := db.QueryRowContext(ctx, `SELECT `+columns+fromVisits+` WHERE visits.id = ?`, id)
	var v Visit
	err := row.Scan(&v.ID, &v.Timestamp, &v.VisitorID, &v.VisitorName)
	if errors.Is(err, sql.ErrNoRows) {
		return Visit{}, ErrNotFound
	}
	if err != nil {
		return Visit{}, fmt.Errorf("read visit: %w", err)
	}
	return v, nil
}

// Create adds a visit.
func Create(ctx context.Context, db *sql.DB, v Values) error {
	loc, err := storedZone(ctx, db)
	if err != nil {
		return err
	}
	clean, errs := validateValues(v, loc)
	if len(errs) > 0 {
		return errs
	}
	if err := checkVisitor(ctx, db, clean.VisitorID); err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO visits (`+insertColumns+`) VALUES (?, ?)`,
		clean.Timestamp, clean.VisitorID)
	if err != nil {
		return fmt.Errorf("create visit: %w", err)
	}
	return nil
}

// Update changes a visit's editable values.
func Update(ctx context.Context, db *sql.DB, id int64, v Values) error {
	loc, err := storedZone(ctx, db)
	if err != nil {
		return err
	}
	clean, errs := validateValues(v, loc)
	if len(errs) > 0 {
		return errs
	}
	if err := checkVisitor(ctx, db, clean.VisitorID); err != nil {
		return err
	}
	res, err := db.ExecContext(ctx, `UPDATE visits SET timestamp = ?, visitor_id = ? WHERE id = ?`,
		clean.Timestamp, clean.VisitorID, id)
	if err != nil {
		return fmt.Errorf("update visit: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update visit: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete removes a visit.
func Delete(ctx context.Context, db *sql.DB, id int64) error {
	res, err := db.ExecContext(ctx, `DELETE FROM visits WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete visit: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete visit: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// insertColumns are the editable columns, in schema order.
const insertColumns = `timestamp, visitor_id`

// searchFilter returns the WHERE clause and its arguments for a search. The
// search text is matched literally: LIKE's wildcards in the text are escaped.
func searchFilter(search string) (string, []any) {
	search = strings.TrimSpace(search)
	if search == "" {
		return "", nil
	}
	pattern := "%" + escapeLike(search) + "%"
	where := ` WHERE (CAST(visits.id AS TEXT) LIKE ? ESCAPE '\'
		OR visits.timestamp LIKE ? ESCAPE '\'
		OR CAST(visits.visitor_id AS TEXT) LIKE ? ESCAPE '\'
		OR visitors.name LIKE ? ESCAPE '\')`
	args := []any{pattern, pattern, pattern, pattern}
	return where, args
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// escapeLike makes s a literal LIKE pattern.
func escapeLike(s string) string {
	return likeEscaper.Replace(s)
}
