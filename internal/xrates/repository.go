package xrates

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"noticeboard/internal/localtime"
	"noticeboard/internal/paging"
	"noticeboard/internal/settings"
)

// Rate is one row of the xrates table.
type Rate struct {
	ID           int64
	UpdatedAt    string
	Rate         float64
	CurrencyCode string
}

// Values are a rate's editable column values.
type Values struct {
	UpdatedAt    string
	Rate         float64
	CurrencyCode string
}

// Page is one page of rates.
type Page struct {
	Rates  []Rate
	Number int // page shown, after clamping
	Pages  int // at least 1
	Total  int
	Offset int // index of the first row on this page, from 0
}

// queryer is implemented by *sql.DB and *sql.Tx.
type queryer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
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

// validCurrencyCode reports whether code is three uppercase ASCII letters.
func validCurrencyCode(code string) bool {
	if len(code) != 3 {
		return false
	}
	for _, r := range code {
		if r < 'A' || r > 'Z' {
			return false
		}
	}
	return true
}

// storedZone returns the zone configured for stored timestamps.
func storedZone(ctx context.Context, db *sql.DB) (*time.Location, error) {
	st, err := settings.Get(ctx, db)
	if err != nil {
		return nil, err
	}
	return st.Location()
}

// validateValues normalises and checks a rate's editable values.
func validateValues(v Values, loc *time.Location) (Values, FieldErrors) {
	errs := FieldErrors{}

	v.UpdatedAt = strings.TrimSpace(v.UpdatedAt)
	if v.UpdatedAt == "" {
		errs["updated_at"] = "Updated at is required."
	} else if t, err := localtime.ParseInputIn(v.UpdatedAt, time.Now(), loc); err != nil {
		errs["updated_at"] = "Updated at must be a date and time, such as 2026-12-09 01:05, 09/12/2026 01:05, or now."
	} else {
		v.UpdatedAt = localtime.FormatIn(t, loc)
	}

	if math.IsNaN(v.Rate) || math.IsInf(v.Rate, 0) || v.Rate <= 0 {
		errs["rate"] = "Rate must be a positive number."
	}

	v.CurrencyCode = strings.ToUpper(strings.TrimSpace(v.CurrencyCode))
	if !validCurrencyCode(v.CurrencyCode) {
		errs["currency_code"] = "Currency code must be three letters."
	}

	if len(errs) == 0 {
		return v, nil
	}
	return v, errs
}

// checkCodeUnique reports a duplicate currency code held by a rate other than id.
// Pass 0 for id when creating.
func checkCodeUnique(ctx context.Context, q queryer, id int64, code string) (FieldErrors, error) {
	var n int
	if err := q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM xrates WHERE currency_code = ? AND id <> ?`, code, id).Scan(&n); err != nil {
		return nil, fmt.Errorf("check currency code: %w", err)
	}
	if n > 0 {
		return FieldErrors{"currency_code": "That currency code already exists."}, nil
	}
	return nil, nil
}

// ListPage returns one page of rates. A non-empty search keeps only the rows
// with a value containing it, in any column. The count and the rows are read in
// one transaction, so they agree.
//
// order is one of the table's column names, or "" for the default order
// (currency code ascending). desc reverses it. A name that is not a column is
// ignored.
func ListPage(ctx context.Context, db *sql.DB, page, size int, search, order string, desc bool) (Page, error) {
	where, args := searchFilter(search)

	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Page{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	var total int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM xrates`+where, args...).Scan(&total); err != nil {
		return Page{}, fmt.Errorf("count rates: %w", err)
	}
	number, pages := paging.Clamp(page, total, size)
	if size < 1 {
		size = 1
	}
	offset := (number - 1) * size

	args = append(args, size, offset)
	rows, err := tx.QueryContext(ctx,
		`SELECT id, updated_at, rate, currency_code FROM xrates`+where+
			orderClause(order, desc)+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return Page{}, fmt.Errorf("list rates: %w", err)
	}
	defer rows.Close()

	var rates []Rate
	for rows.Next() {
		var r Rate
		if err := rows.Scan(&r.ID, &r.UpdatedAt, &r.Rate, &r.CurrencyCode); err != nil {
			return Page{}, fmt.Errorf("list rates: %w", err)
		}
		rates = append(rates, r)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("list rates: %w", err)
	}
	return Page{Rates: rates, Number: number, Pages: pages, Total: total, Offset: offset}, nil
}

// orderClause returns the ORDER BY clause for a column, or the default order
// when the column is not one of the table's. The ID breaks ties, so a column
// with repeated values still pages deterministically.
func orderClause(column string, desc bool) string {
	direction := ""
	if desc {
		direction = " DESC"
	}
	switch column {
	case "id", "updated_at", "rate", "currency_code":
		return " ORDER BY " + column + direction + ", id"
	}
	return " ORDER BY currency_code"
}

// Get returns the rate with the given ID, or ErrNotFound.
func Get(ctx context.Context, db *sql.DB, id int64) (Rate, error) {
	var r Rate
	err := db.QueryRowContext(ctx,
		`SELECT id, updated_at, rate, currency_code FROM xrates WHERE id = ?`, id).
		Scan(&r.ID, &r.UpdatedAt, &r.Rate, &r.CurrencyCode)
	if errors.Is(err, sql.ErrNoRows) {
		return Rate{}, ErrNotFound
	}
	if err != nil {
		return Rate{}, fmt.Errorf("read rate: %w", err)
	}
	return r, nil
}

// Create adds a rate.
func Create(ctx context.Context, db *sql.DB, v Values) error {
	loc, err := storedZone(ctx, db)
	if err != nil {
		return err
	}
	clean, errs := validateValues(v, loc)
	if len(errs) > 0 {
		return errs
	}
	return withTx(ctx, db, func(tx *sql.Tx) error {
		dup, err := checkCodeUnique(ctx, tx, 0, clean.CurrencyCode)
		if err != nil {
			return err
		}
		if len(dup) > 0 {
			return dup
		}
		_, err = tx.ExecContext(ctx,
			`INSERT INTO xrates (updated_at, rate, currency_code) VALUES (?, ?, ?)`,
			clean.UpdatedAt, clean.Rate, clean.CurrencyCode)
		if err != nil {
			return fmt.Errorf("create rate: %w", err)
		}
		return nil
	})
}

// Update changes a rate's editable values.
func Update(ctx context.Context, db *sql.DB, id int64, v Values) error {
	loc, err := storedZone(ctx, db)
	if err != nil {
		return err
	}
	clean, errs := validateValues(v, loc)
	if len(errs) > 0 {
		return errs
	}
	return withTx(ctx, db, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM xrates WHERE id = ?`, id).Scan(&n); err != nil {
			return fmt.Errorf("check rate: %w", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		dup, err := checkCodeUnique(ctx, tx, id, clean.CurrencyCode)
		if err != nil {
			return err
		}
		if len(dup) > 0 {
			return dup
		}
		_, err = tx.ExecContext(ctx,
			`UPDATE xrates SET updated_at = ?, rate = ?, currency_code = ? WHERE id = ?`,
			clean.UpdatedAt, clean.Rate, clean.CurrencyCode, id)
		if err != nil {
			return fmt.Errorf("update rate: %w", err)
		}
		return nil
	})
}

// Delete removes a rate.
func Delete(ctx context.Context, db *sql.DB, id int64) error {
	res, err := db.ExecContext(ctx, `DELETE FROM xrates WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete rate: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete rate: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// AllRates returns every stored rate keyed by currency code.
func AllRates(ctx context.Context, db *sql.DB) (map[string]Rate, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, updated_at, rate, currency_code FROM xrates`)
	if err != nil {
		return nil, fmt.Errorf("read rates: %w", err)
	}
	defer rows.Close()

	rates := make(map[string]Rate)
	for rows.Next() {
		var r Rate
		if err := rows.Scan(&r.ID, &r.UpdatedAt, &r.Rate, &r.CurrencyCode); err != nil {
			return nil, fmt.Errorf("read rates: %w", err)
		}
		rates[r.CurrencyCode] = r
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read rates: %w", err)
	}
	return rates, nil
}

// Replace clears the table and stores one row for each configured code plus the
// base currency. It is used only after a successful fetch, so a failure leaves
// the previous rates in place.
func Replace(ctx context.Context, db *sql.DB, updatedAt time.Time, rates map[string]float64, codes []string, base string) error {
	loc, err := storedZone(ctx, db)
	if err != nil {
		return err
	}
	timestamp := localtime.FormatIn(updatedAt, loc)
	return withTx(ctx, db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM xrates`); err != nil {
			return fmt.Errorf("clear rates: %w", err)
		}
		stmt, err := tx.PrepareContext(ctx,
			`INSERT INTO xrates (updated_at, rate, currency_code) VALUES (?, ?, ?)`)
		if err != nil {
			return fmt.Errorf("prepare rate insert: %w", err)
		}
		defer stmt.Close()

		seen := make(map[string]bool)
		insert := func(code string) error {
			code = strings.ToUpper(strings.TrimSpace(code))
			if code == "" || seen[code] {
				return nil
			}
			seen[code] = true
			rate, ok := rates[code]
			if !ok {
				return fmt.Errorf("no rate for %s", code)
			}
			if math.IsNaN(rate) || math.IsInf(rate, 0) || rate <= 0 {
				return fmt.Errorf("rate for %s is not positive", code)
			}
			if _, err := stmt.ExecContext(ctx, timestamp, rate, code); err != nil {
				return fmt.Errorf("store rate for %s: %w", code, err)
			}
			return nil
		}
		for _, code := range codes {
			if err := insert(code); err != nil {
				return err
			}
		}
		return insert(base)
	})
}

// searchFilter returns the WHERE clause and its arguments for a search. The
// search text is matched literally: LIKE's wildcards in the text are escaped.
func searchFilter(search string) (string, []any) {
	search = strings.TrimSpace(search)
	if search == "" {
		return "", nil
	}
	pattern := "%" + escapeLike(search) + "%"
	where := ` WHERE (CAST(id AS TEXT) LIKE ? ESCAPE '\'
		OR updated_at LIKE ? ESCAPE '\'
		OR CAST(rate AS TEXT) LIKE ? ESCAPE '\'
		OR currency_code LIKE ? ESCAPE '\')`
	return where, []any{pattern, pattern, pattern, pattern}
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, `_`, `\_`)

// escapeLike makes s a literal LIKE pattern.
func escapeLike(s string) string {
	return likeEscaper.Replace(s)
}
