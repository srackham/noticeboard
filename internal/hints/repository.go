// Package hints is the repository for the hints table.
package hints

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"noticeboard/internal/paging"
)

// Hint is one row of the hints table.
type Hint struct {
	ID    int64
	Form  string
	Field string
	Hint  string
}

// Values are a hint's editable column values.
type Values struct {
	Form  string
	Field string
	Hint  string
}

// Page is one page of hints.
type Page struct {
	Hints  []Hint
	Number int // page shown, after clamping
	Pages  int // at least 1
	Total  int
	Offset int // index of the first row on this page, from 0
}

// withTx runs fn in a transaction, which is committed if fn returns nil.
func withTx(ctx context.Context, db *sql.DB, fn func(tx *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback() // no-op after a successful Commit

	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

// validateValues normalises and checks a hint's editable values.
func validateValues(v Values) (Values, FieldErrors) {
	errs := FieldErrors{}

	v.Form = strings.TrimSpace(v.Form)
	if v.Form == "" {
		errs["form"] = "Form is required."
	}
	v.Field = strings.TrimSpace(v.Field)
	if v.Field == "" {
		errs["field"] = "Field is required."
	}
	v.Hint = strings.TrimSpace(v.Hint)
	if v.Hint == "" {
		errs["hint"] = "Hint is required."
	}

	if len(errs) == 0 {
		return v, nil
	}
	return v, errs
}

// checkPairUnique reports a duplicate form and field held by a hint other than
// id. Pass 0 for id when creating.
func checkPairUnique(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id int64, form, field string) (FieldErrors, error) {
	var n int
	if err := q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM hints WHERE form = ? AND field = ? AND id <> ?`, form, field, id).Scan(&n); err != nil {
		return nil, fmt.Errorf("check hint pair: %w", err)
	}
	if n > 0 {
		return FieldErrors{"field": "That form and field already have a hint."}, nil
	}
	return nil, nil
}

// ListPage returns one page of hints. A non-empty search keeps only the rows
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
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM hints`+where, args...).Scan(&total); err != nil {
		return Page{}, fmt.Errorf("count hints: %w", err)
	}
	number, pages := paging.Clamp(page, total, size)
	if size < 1 {
		size = 1
	}
	offset := (number - 1) * size

	args = append(args, size, offset)
	rows, err := tx.QueryContext(ctx, `SELECT `+columns+` FROM hints`+where+
		orderClause(order, desc)+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return Page{}, fmt.Errorf("list hints: %w", err)
	}
	defer rows.Close()

	var list []Hint
	for rows.Next() {
		h, err := scanHint(rows)
		if err != nil {
			return Page{}, err
		}
		list = append(list, h)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("list hints: %w", err)
	}
	return Page{Hints: list, Number: number, Pages: pages, Total: total, Offset: offset}, nil
}

// orderClause returns the ORDER BY clause for a column, or the default order
// when the column is not one of the table's.
func orderClause(column string, desc bool) string {
	direction := ""
	if desc {
		direction = " DESC"
	}
	switch column {
	case "id", "form", "field", "hint":
		return " ORDER BY " + column + direction + ", id"
	}
	return " ORDER BY id"
}

// columns are the table's columns, in schema order.
const columns = `id, form, field, hint`

// scanHint reads one hint from a row of columns.
func scanHint(rows *sql.Rows) (Hint, error) {
	var h Hint
	err := rows.Scan(&h.ID, &h.Form, &h.Field, &h.Hint)
	if err != nil {
		return Hint{}, fmt.Errorf("read hint: %w", err)
	}
	return h, nil
}

// Get returns the hint with the given ID, or ErrNotFound.
func Get(ctx context.Context, db *sql.DB, id int64) (Hint, error) {
	row := db.QueryRowContext(ctx, `SELECT `+columns+` FROM hints WHERE id = ?`, id)
	var h Hint
	err := row.Scan(&h.ID, &h.Form, &h.Field, &h.Hint)
	if errors.Is(err, sql.ErrNoRows) {
		return Hint{}, ErrNotFound
	}
	if err != nil {
		return Hint{}, fmt.Errorf("read hint: %w", err)
	}
	return h, nil
}

// ForForm returns the hints for form keyed by field, or an empty map when the
// form has no hints.
func ForForm(ctx context.Context, db *sql.DB, form string) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT field, hint FROM hints WHERE form = ?`, form)
	if err != nil {
		return nil, fmt.Errorf("read hints for %s: %w", form, err)
	}
	defer rows.Close()

	out := make(map[string]string)
	for rows.Next() {
		var field, hint string
		if err := rows.Scan(&field, &hint); err != nil {
			return nil, fmt.Errorf("read hint: %w", err)
		}
		out[field] = hint
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read hints for %s: %w", form, err)
	}
	return out, nil
}

// Create adds a hint.
func Create(ctx context.Context, db *sql.DB, v Values) error {
	clean, errs := validateValues(v)
	if len(errs) > 0 {
		return errs
	}
	return withTx(ctx, db, func(tx *sql.Tx) error {
		dup, err := checkPairUnique(ctx, tx, 0, clean.Form, clean.Field)
		if err != nil {
			return err
		}
		if len(dup) > 0 {
			return dup
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO hints (`+insertColumns+`) VALUES (?, ?, ?)`,
			clean.Form, clean.Field, clean.Hint)
		if err != nil {
			return fmt.Errorf("create hint: %w", err)
		}
		return nil
	})
}

// Update changes a hint's editable values.
func Update(ctx context.Context, db *sql.DB, id int64, v Values) error {
	clean, errs := validateValues(v)
	if len(errs) > 0 {
		return errs
	}
	return withTx(ctx, db, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM hints WHERE id = ?`, id).Scan(&n); err != nil {
			return fmt.Errorf("check hint: %w", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		dup, err := checkPairUnique(ctx, tx, id, clean.Form, clean.Field)
		if err != nil {
			return err
		}
		if len(dup) > 0 {
			return dup
		}
		_, err = tx.ExecContext(ctx, `UPDATE hints SET form = ?, field = ?, hint = ? WHERE id = ?`,
			clean.Form, clean.Field, clean.Hint, id)
		if err != nil {
			return fmt.Errorf("update hint: %w", err)
		}
		return nil
	})
}

// Delete removes a hint.
func Delete(ctx context.Context, db *sql.DB, id int64) error {
	res, err := db.ExecContext(ctx, `DELETE FROM hints WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete hint: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete hint: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// insertColumns are the editable columns, in schema order.
const insertColumns = `form, field, hint`

// searchFilter returns the WHERE clause and its arguments for a search. The
// search text is matched literally: LIKE's wildcards in the text are escaped.
func searchFilter(search string) (string, []any) {
	search = strings.TrimSpace(search)
	if search == "" {
		return "", nil
	}
	pattern := "%" + escapeLike(search) + "%"
	where := ` WHERE (CAST(id AS TEXT) LIKE ? ESCAPE '\'
		OR form LIKE ? ESCAPE '\'
		OR field LIKE ? ESCAPE '\'
		OR hint LIKE ? ESCAPE '\')`
	args := []any{pattern, pattern, pattern, pattern}
	return where, args
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, `_`, `\_`)

// escapeLike makes s a literal LIKE pattern.
func escapeLike(s string) string {
	return likeEscaper.Replace(s)
}
