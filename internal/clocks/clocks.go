// Package clocks is the repository for the clocks table (DESIGN.md section
// 3.1). Writes run in transactions. The database uses BEGIN IMMEDIATE (see
// internal/db), so a check such as the nine-clock limit and the write that
// follows it cannot be interleaved with another writer.
package clocks

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxClocks is the most clocks that may be enabled. The clocks page is a 3×3 grid.
const MaxClocks = 9

// MaxLabelLength is the longest label, in characters.
const MaxLabelLength = 60

// Field names used as keys in Errors. They match the form field names.
const (
	FieldLabel    = "label"
	FieldTimezone = "timezone"
	FieldSort     = "sort"
)

// Errors maps a field name to a message for the user. It is returned as an error when input is invalid.
type Errors map[string]string

// Error joins the messages in field-name order.
func (e Errors) Error() string {
	fields := make([]string, 0, len(e))
	for f := range e {
		fields = append(fields, f)
	}
	sort.Strings(fields)
	msgs := make([]string, 0, len(e))
	for _, f := range fields {
		msgs = append(msgs, e[f])
	}
	return strings.Join(msgs, " ")
}

// Errors that the callers test with errors.Is.
var (
	// ErrNotFound means no clock has the given ID.
	ErrNotFound = errors.New("clock not found")
	// ErrTooManyClocks means nine clocks are already enabled.
	ErrTooManyClocks = errors.New("Nine clocks are already enabled. Disable one first.")
)

// Clock is one clock.
type Clock struct {
	ID       int64
	Label    string
	Timezone string // IANA zone ID, such as "Australia/Sydney"
	Enabled  bool
	Sort     int
}

// queryer is implemented by *sql.DB and *sql.Tx, so reads can run inside a transaction.
type queryer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// validate trims the label and timezone and checks them. It does not check
// uniqueness or the limit.
func validate(label, timezone string) (string, string, Errors) {
	label = strings.TrimSpace(label)
	timezone = strings.TrimSpace(timezone)
	errs := Errors{}

	switch n := utf8.RuneCountInString(label); {
	case n == 0:
		errs[FieldLabel] = "Label is required."
	case n > MaxLabelLength:
		errs[FieldLabel] = fmt.Sprintf("Label must be %d characters or fewer.", MaxLabelLength)
	}

	switch {
	case timezone == "":
		errs[FieldTimezone] = "Time zone is required."
	case timezone == "Local":
		// time.LoadLocation accepts "Local", but it is not a fixed zone.
		errs[FieldTimezone] = "Local is not a fixed zone. Choose a named zone such as Europe/London."
	default:
		if _, err := time.LoadLocation(timezone); err != nil {
			errs[FieldTimezone] = "Unknown time zone. Use an IANA name such as Australia/Sydney."
		}
	}
	return label, timezone, errs
}

// checkUnique reports a duplicate label or time zone held by a clock other than
// id. Pass 0 for id when creating. It returns nil Errors when there are no
// duplicates.
func checkUnique(ctx context.Context, q queryer, id int64, label, timezone string) (Errors, error) {
	errs := Errors{}
	var n int
	if err := q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM clocks WHERE label = ? AND id <> ?`, label, id).Scan(&n); err != nil {
		return nil, fmt.Errorf("check label: %w", err)
	}
	if n > 0 {
		errs[FieldLabel] = "That label is already used by another clock."
	}
	if err := q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM clocks WHERE timezone = ? AND id <> ?`, timezone, id).Scan(&n); err != nil {
		return nil, fmt.Errorf("check timezone: %w", err)
	}
	if n > 0 {
		errs[FieldTimezone] = "That time zone is already on the clocks page."
	}
	if len(errs) == 0 {
		return nil, nil
	}
	return errs, nil
}

// countEnabled returns how many clocks are enabled.
func countEnabled(ctx context.Context, q queryer) (int, error) {
	var n int
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM clocks WHERE enabled = 1`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count enabled clocks: %w", err)
	}
	return n, nil
}

// get returns the clock with the given ID, or ErrNotFound.
func get(ctx context.Context, q queryer, id int64) (Clock, error) {
	var c Clock
	err := q.QueryRowContext(ctx,
		`SELECT id, label, timezone, enabled, sort FROM clocks WHERE id = ?`, id).
		Scan(&c.ID, &c.Label, &c.Timezone, &c.Enabled, &c.Sort)
	if errors.Is(err, sql.ErrNoRows) {
		return Clock{}, ErrNotFound
	}
	if err != nil {
		return Clock{}, fmt.Errorf("read clock: %w", err)
	}
	return c, nil
}

// withTx runs fn in a transaction, which is committed if fn returns nil. Errors
// from fn are returned unchanged, so callers can test them.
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

// ListEnabled returns the enabled clocks in display order.
func ListEnabled(ctx context.Context, db *sql.DB) ([]Clock, error) {
	return query(ctx, db, `SELECT id, label, timezone, enabled, sort FROM clocks WHERE enabled = 1 ORDER BY sort`)
}

// Get returns the clock with the given ID, or ErrNotFound.
func Get(ctx context.Context, db *sql.DB, id int64) (Clock, error) {
	return get(ctx, db, id)
}

func query(ctx context.Context, q queryer, sqlText string, args ...any) ([]Clock, error) {
	rows, err := q.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, fmt.Errorf("list clocks: %w", err)
	}
	defer rows.Close()

	var cs []Clock
	for rows.Next() {
		var c Clock
		if err := rows.Scan(&c.ID, &c.Label, &c.Timezone, &c.Enabled, &c.Sort); err != nil {
			return nil, fmt.Errorf("list clocks: %w", err)
		}
		cs = append(cs, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list clocks: %w", err)
	}
	return cs, nil
}

// Values are a clock's editable column values.
type Values struct {
	Label    string
	Timezone string
	Enabled  bool
	Sort     int
}

// NextSort returns the sort value a new clock takes when it is appended: the
// largest existing sort plus one.
func NextSort(ctx context.Context, db *sql.DB) (int, error) {
	var maxSort int
	if err := db.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(sort), 0) FROM clocks`).Scan(&maxSort); err != nil {
		return 0, fmt.Errorf("read sort: %w", err)
	}
	return maxSort + 1, nil
}

// checkSortUnique reports a duplicate sort value held by a clock other than id.
// Pass 0 for id when creating. It returns nil Errors when the value is free.
func checkSortUnique(ctx context.Context, q queryer, id int64, sort int) (Errors, error) {
	var n int
	if err := q.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM clocks WHERE sort = ? AND id <> ?`, sort, id).Scan(&n); err != nil {
		return nil, fmt.Errorf("check sort: %w", err)
	}
	if n > 0 {
		return Errors{FieldSort: "That sort value is already used by another clock."}, nil
	}
	return nil, nil
}

// CreateWith adds a clock with explicit enabled and sort values. It returns
// Errors for invalid, duplicate or clashing input, and ErrTooManyClocks when an
// enabled clock is created while nine are already enabled.
func CreateWith(ctx context.Context, db *sql.DB, v Values) (Clock, error) {
	return create(ctx, db, v.Label, v.Timezone, v.Enabled, v.Sort)
}

// create inserts a clock with an explicit enabled state and sort value. The
// sort must be unique.
func create(ctx context.Context, db *sql.DB, label, timezone string, enabled bool, sortValue int) (Clock, error) {
	label, timezone, errs := validate(label, timezone)
	if len(errs) > 0 {
		return Clock{}, errs
	}

	var c Clock
	err := withTx(ctx, db, func(tx *sql.Tx) error {
		dup, err := checkUnique(ctx, tx, 0, label, timezone)
		if err != nil {
			return err
		}
		if len(dup) > 0 {
			return dup
		}
		if enabled {
			n, err := countEnabled(ctx, tx)
			if err != nil {
				return err
			}
			if n >= MaxClocks {
				return ErrTooManyClocks
			}
		}

		clash, err := checkSortUnique(ctx, tx, 0, sortValue)
		if err != nil {
			return err
		}
		if len(clash) > 0 {
			return clash
		}

		res, err := tx.ExecContext(ctx,
			`INSERT INTO clocks (label, timezone, enabled, sort) VALUES (?, ?, ?, ?)`,
			label, timezone, enabled, sortValue)
		if err != nil {
			return fmt.Errorf("insert clock: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return fmt.Errorf("insert clock: %w", err)
		}
		c = Clock{ID: id, Label: label, Timezone: timezone, Enabled: enabled, Sort: sortValue}
		return nil
	})
	if err != nil {
		return Clock{}, err
	}
	return c, nil
}

// UpdateWith changes every editable value of a clock. Enabling is refused with
// ErrTooManyClocks when nine clocks are already enabled, and a sort value in use by
// another clock is refused with Errors.
func UpdateWith(ctx context.Context, db *sql.DB, id int64, v Values) (Clock, error) {
	return update(ctx, db, id, v.Label, v.Timezone, v.Enabled, v.Sort)
}

// update changes every editable value of a clock.
func update(ctx context.Context, db *sql.DB, id int64, label, timezone string, enabled bool, sort int) (Clock, error) {
	var c Clock
	err := withTx(ctx, db, func(tx *sql.Tx) error {
		cur, err := get(ctx, tx, id)
		if err != nil {
			return err
		}
		label, timezone, errs := validate(label, timezone)
		if len(errs) > 0 {
			return errs
		}
		dup, err := checkUnique(ctx, tx, id, label, timezone)
		if err != nil {
			return err
		}
		if len(dup) > 0 {
			return dup
		}

		if enabled && !cur.Enabled {
			n, err := countEnabled(ctx, tx)
			if err != nil {
				return err
			}
			if n >= MaxClocks {
				return ErrTooManyClocks
			}
		}

		wantSort := cur.Sort
		if sort != cur.Sort {
			clash, err := checkSortUnique(ctx, tx, id, sort)
			if err != nil {
				return err
			}
			if len(clash) > 0 {
				return clash
			}
			wantSort = sort
		}

		if _, err := tx.ExecContext(ctx,
			`UPDATE clocks SET label = ?, timezone = ?, enabled = ?, sort = ? WHERE id = ?`,
			label, timezone, enabled, wantSort, id); err != nil {
			return fmt.Errorf("update clock: %w", err)
		}
		cur.Label, cur.Timezone, cur.Enabled, cur.Sort = label, timezone, enabled, wantSort
		c = cur
		return nil
	})
	if err != nil {
		return Clock{}, err
	}
	return c, nil
}

// Delete removes a clock. It returns ErrNotFound if no clock has the ID.
func Delete(ctx context.Context, db *sql.DB, id int64) error {
	res, err := db.ExecContext(ctx, `DELETE FROM clocks WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete clock: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete clock: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
