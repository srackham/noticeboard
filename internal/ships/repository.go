package ships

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

// Ship is one row of the ships table.
type Ship struct {
	ID        int64
	UpdatedAt string
	ShipName  string
	IMO       string
	ArrivesAt string
	DepartsAt string
	Berth     string
	Agent     string
	Cargo     string
	LastPort  string
	NextPort  string
}

// Values are a ship's editable column values.
type Values struct {
	UpdatedAt string
	ShipName  string
	IMO       string
	ArrivesAt string
	DepartsAt string
	Berth     string
	Agent     string
	Cargo     string
	LastPort  string
	NextPort  string
}

// Page is one page of ships.
type Page struct {
	Ships  []Ship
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

// storedZone returns the zone configured for stored timestamps.
func storedZone(ctx context.Context, db *sql.DB) (*time.Location, error) {
	st, err := settings.Get(ctx, db)
	if err != nil {
		return nil, err
	}
	return st.Location()
}

// validateValues normalises and checks a ship's editable values. A blank
// arrival or departure time is allowed; a blank updated_at and ship name are
// not.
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

	v.ShipName = strings.TrimSpace(v.ShipName)
	if v.ShipName == "" {
		errs["ship_name"] = "Ship name is required."
	}

	v.ArrivesAt = strings.TrimSpace(v.ArrivesAt)
	if v.ArrivesAt != "" {
		if t, err := localtime.ParseInputIn(v.ArrivesAt, time.Now(), loc); err != nil {
			errs["arrives_at"] = "Arrives at must be a date and time, such as 2026-12-09 01:05, 09/12/2026 01:05, or blank."
		} else {
			v.ArrivesAt = localtime.FormatIn(t, loc)
		}
	}
	v.DepartsAt = strings.TrimSpace(v.DepartsAt)
	if v.DepartsAt != "" {
		if t, err := localtime.ParseInputIn(v.DepartsAt, time.Now(), loc); err != nil {
			errs["departs_at"] = "Departs at must be a date and time, such as 2026-12-09 01:05, 09/12/2026 01:05, or blank."
		} else {
			v.DepartsAt = localtime.FormatIn(t, loc)
		}
	}

	v.IMO = strings.TrimSpace(v.IMO)
	v.Berth = strings.TrimSpace(v.Berth)
	v.Agent = strings.TrimSpace(v.Agent)
	v.Cargo = strings.TrimSpace(v.Cargo)
	v.LastPort = strings.TrimSpace(v.LastPort)
	v.NextPort = strings.TrimSpace(v.NextPort)

	if len(errs) == 0 {
		return v, nil
	}
	return v, errs
}

// ListPage returns one page of ships. A non-empty search keeps only the rows
// with a value containing it, in any column. The count and the rows are read in
// one transaction, so they agree.
//
// order is one of the table's column names, or "" for the default order
// (arrives_at ascending). desc reverses it. A name that is not a column is
// ignored.
func ListPage(ctx context.Context, db *sql.DB, page, size int, search, order string, desc bool) (Page, error) {
	where, args := searchFilter(search)

	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Page{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	var total int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM ships`+where, args...).Scan(&total); err != nil {
		return Page{}, fmt.Errorf("count ships: %w", err)
	}
	number, pages := paging.Clamp(page, total, size)
	if size < 1 {
		size = 1
	}
	offset := (number - 1) * size

	args = append(args, size, offset)
	rows, err := tx.QueryContext(ctx, `SELECT `+columns+` FROM ships`+where+
		orderClause(order, desc)+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return Page{}, fmt.Errorf("list ships: %w", err)
	}
	defer rows.Close()

	var ships []Ship
	for rows.Next() {
		ship, err := scanShip(rows)
		if err != nil {
			return Page{}, err
		}
		ships = append(ships, ship)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("list ships: %w", err)
	}
	return Page{Ships: ships, Number: number, Pages: pages, Total: total, Offset: offset}, nil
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
	case "id", "updated_at", "ship_name", "imo", "arrives_at", "departs_at",
		"berth", "agent", "cargo", "last_port", "next_port":
		return " ORDER BY " + column + direction + ", id"
	}
	return " ORDER BY arrives_at, id"
}

// columns are the table's columns, in schema order.
const columns = `id, updated_at, ship_name, imo, arrives_at, departs_at,
	berth, agent, cargo, last_port, next_port`

// scanShip reads one ship from a row of columns.
func scanShip(rows *sql.Rows) (Ship, error) {
	var s Ship
	err := rows.Scan(&s.ID, &s.UpdatedAt, &s.ShipName, &s.IMO, &s.ArrivesAt, &s.DepartsAt,
		&s.Berth, &s.Agent, &s.Cargo, &s.LastPort, &s.NextPort)
	if err != nil {
		return Ship{}, fmt.Errorf("read ship: %w", err)
	}
	return s, nil
}

// Get returns the ship with the given ID, or ErrNotFound.
func Get(ctx context.Context, db *sql.DB, id int64) (Ship, error) {
	row := db.QueryRowContext(ctx, `SELECT `+columns+` FROM ships WHERE id = ?`, id)
	var s Ship
	err := row.Scan(&s.ID, &s.UpdatedAt, &s.ShipName, &s.IMO, &s.ArrivesAt, &s.DepartsAt,
		&s.Berth, &s.Agent, &s.Cargo, &s.LastPort, &s.NextPort)
	if errors.Is(err, sql.ErrNoRows) {
		return Ship{}, ErrNotFound
	}
	if err != nil {
		return Ship{}, fmt.Errorf("read ship: %w", err)
	}
	return s, nil
}

// Create adds a ship.
func Create(ctx context.Context, db *sql.DB, v Values) error {
	loc, err := storedZone(ctx, db)
	if err != nil {
		return err
	}
	clean, errs := validateValues(v, loc)
	if len(errs) > 0 {
		return errs
	}
	_, err = db.ExecContext(ctx, `INSERT INTO ships (`+insertColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		clean.UpdatedAt, clean.ShipName, clean.IMO, clean.ArrivesAt, clean.DepartsAt,
		clean.Berth, clean.Agent, clean.Cargo, clean.LastPort, clean.NextPort)
	if err != nil {
		return fmt.Errorf("create ship: %w", err)
	}
	return nil
}

// Update changes a ship's editable values.
func Update(ctx context.Context, db *sql.DB, id int64, v Values) error {
	loc, err := storedZone(ctx, db)
	if err != nil {
		return err
	}
	clean, errs := validateValues(v, loc)
	if len(errs) > 0 {
		return errs
	}
	res, err := db.ExecContext(ctx, `UPDATE ships SET
			updated_at = ?, ship_name = ?, imo = ?, arrives_at = ?, departs_at = ?,
			berth = ?, agent = ?, cargo = ?, last_port = ?, next_port = ?
		WHERE id = ?`,
		clean.UpdatedAt, clean.ShipName, clean.IMO, clean.ArrivesAt, clean.DepartsAt,
		clean.Berth, clean.Agent, clean.Cargo, clean.LastPort, clean.NextPort, id)
	if err != nil {
		return fmt.Errorf("update ship: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update ship: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete removes a ship.
func Delete(ctx context.Context, db *sql.DB, id int64) error {
	res, err := db.ExecContext(ctx, `DELETE FROM ships WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete ship: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete ship: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// insertColumns are the editable columns, in schema order.
const insertColumns = `updated_at, ship_name, imo, arrives_at, departs_at,
	berth, agent, cargo, last_port, next_port`

// Replace clears the table and stores ships in the given order. It is used
// only after a successful parse, so a failure leaves the previous ships in
// place.
func Replace(ctx context.Context, db *sql.DB, ships []Ship) error {
	return withTx(ctx, db, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM ships`); err != nil {
			return fmt.Errorf("clear ships: %w", err)
		}
		stmt, err := tx.PrepareContext(ctx,
			`INSERT INTO ships (`+insertColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return fmt.Errorf("prepare ship insert: %w", err)
		}
		defer stmt.Close()

		for _, s := range ships {
			if _, err := stmt.ExecContext(ctx, s.UpdatedAt, s.ShipName, s.IMO, s.ArrivesAt, s.DepartsAt,
				s.Berth, s.Agent, s.Cargo, s.LastPort, s.NextPort); err != nil {
				return fmt.Errorf("store ship %q: %w", s.ShipName, err)
			}
		}
		return nil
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
		OR ship_name LIKE ? ESCAPE '\'
		OR imo LIKE ? ESCAPE '\'
		OR arrives_at LIKE ? ESCAPE '\'
		OR departs_at LIKE ? ESCAPE '\'
		OR berth LIKE ? ESCAPE '\'
		OR agent LIKE ? ESCAPE '\'
		OR cargo LIKE ? ESCAPE '\'
		OR last_port LIKE ? ESCAPE '\'
		OR next_port LIKE ? ESCAPE '\')`
	args := []any{pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern, pattern}
	return where, args
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, `_`, `\_`)

// escapeLike makes s a literal LIKE pattern.
func escapeLike(s string) string {
	return likeEscaper.Replace(s)
}
