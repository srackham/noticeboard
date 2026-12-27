// Package scans is the repository for the scans table.
package scans

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"noticeboard/internal/localtime"
	"noticeboard/internal/paging"
	"noticeboard/internal/settings"
)

// Scan is one row of the scans table.
type Scan struct {
	ID        int64
	Timestamp string
	Consumed  bool
	ScannerIP string
	ClientIP  string
	Type      string
	Data      string
}

// Values are a scan's editable column values.
type Values struct {
	Timestamp string
	Consumed  bool
	ScannerIP string
	ClientIP  string
	Type      string
	Data      string
}

// Page is one page of scans.
type Page struct {
	Scans  []Scan
	Number int // page shown, after clamping
	Pages  int // at least 1
	Total  int
	Offset int // index of the first row on this page, from 0
}

// The type values accepted by the scans table.
const (
	TypeUser            = "user"
	TypeVisitor         = "visitor"
	TypeVehicle         = "vehicle"
	TypeDropoffLocation = "dropoff_location"
	TypePickupCount     = "pickup_count"
	TypePickupLocation  = "pickup_location"
	TypePickupHour      = "pickup_hour"
	TypePickupMinutes   = "pickup_minutes"
	TypeOdometerDigit   = "odometer_digit"
	TypeJourneyOut      = "journey_out"
	TypeJourneyIn       = "journey_in"
	TypeJourneyPickup   = "journey_pickup"
	TypeJourneyEnd      = "journey_end"
	TypeInvalid         = "invalid"
	TypeFXStart         = "fx_start"
)

// Types are the accepted scan types, in the schema's order.
var Types = []string{
	TypeUser, TypeVisitor, TypeVehicle, TypeDropoffLocation, TypePickupCount,
	TypePickupLocation, TypePickupHour, TypePickupMinutes, TypeOdometerDigit,
	TypeJourneyOut, TypeJourneyIn, TypeJourneyPickup, TypeJourneyEnd,
	TypeInvalid, TypeFXStart,
}

func validType(s string) bool {
	for _, t := range Types {
		if s == t {
			return true
		}
	}
	return false
}

// storedZone returns the zone configured for stored timestamps.
func storedZone(ctx context.Context, db *sql.DB) (*time.Location, error) {
	st, err := settings.Get(ctx, db)
	if err != nil {
		return nil, err
	}
	return st.Location()
}

// validateValues normalises and checks a scan's editable values.
func validateValues(v Values, loc *time.Location) (Values, FieldErrors) {
	errs := FieldErrors{}

	v.Timestamp = strings.TrimSpace(v.Timestamp)
	if v.Timestamp == "" {
		errs["timestamp"] = "Timestamp is required."
	} else if t, err := localtime.ParseInputSecondsIn(v.Timestamp, time.Now(), loc); err != nil {
		errs["timestamp"] = "Timestamp must be a date and time, such as 2026-12-09 01:05:30, 09/12/2026 01:05, or now."
	} else {
		v.Timestamp = localtime.FormatSecondsIn(t, loc)
	}

	v.ScannerIP = strings.TrimSpace(v.ScannerIP)
	if v.ScannerIP != "" {
		if addr, err := netip.ParseAddr(v.ScannerIP); err != nil || !addr.Is4() {
			errs["scanner_ip"] = "Scanner IP must be an IPv4 address, such as 192.168.1.10, or blank."
		}
	}
	v.ClientIP = strings.TrimSpace(v.ClientIP)
	if v.ClientIP != "" {
		if addr, err := netip.ParseAddr(v.ClientIP); err != nil || !addr.Is4() {
			errs["client_ip"] = "Client IP must be an IPv4 address, such as 192.168.1.10, or blank."
		}
	}

	v.Type = strings.TrimSpace(v.Type)
	if !validType(v.Type) {
		errs["type"] = "Type must be one of the listed scan types."
	}

	v.Data = strings.TrimSpace(v.Data)

	if len(errs) == 0 {
		return v, nil
	}
	return v, errs
}

// ListPage returns one page of scans. A non-empty search keeps only the rows
// with a value containing it, in any column. The count and the rows are read in
// one transaction, so they agree.
//
// order is one of the table's column names, or "" for the default order
// (timestamp descending). desc reverses it. A name that is not a column is
// ignored.
func ListPage(ctx context.Context, db *sql.DB, page, size int, search, order string, desc bool) (Page, error) {
	where, args := searchFilter(search)

	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Page{}, fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback()

	var total int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM scans`+where, args...).Scan(&total); err != nil {
		return Page{}, fmt.Errorf("count scans: %w", err)
	}
	number, pages := paging.Clamp(page, total, size)
	if size < 1 {
		size = 1
	}
	offset := (number - 1) * size

	args = append(args, size, offset)
	rows, err := tx.QueryContext(ctx, `SELECT `+columns+` FROM scans`+where+
		orderClause(order, desc)+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return Page{}, fmt.Errorf("list scans: %w", err)
	}
	defer rows.Close()

	var scans []Scan
	for rows.Next() {
		s, err := scanScan(rows)
		if err != nil {
			return Page{}, err
		}
		scans = append(scans, s)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("list scans: %w", err)
	}
	return Page{Scans: scans, Number: number, Pages: pages, Total: total, Offset: offset}, nil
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
	case "id", "timestamp", "consumed", "scanner_ip", "client_ip", "type", "data":
		return " ORDER BY " + column + direction + ", id"
	}
	return " ORDER BY timestamp DESC, id"
}

// columns are the table's columns, in schema order.
const columns = `id, timestamp, consumed, scanner_ip, client_ip, type, data`

// scanScan reads one scan from a row of columns.
func scanScan(rows *sql.Rows) (Scan, error) {
	var s Scan
	err := rows.Scan(&s.ID, &s.Timestamp, &s.Consumed, &s.ScannerIP, &s.ClientIP, &s.Type, &s.Data)
	if err != nil {
		return Scan{}, fmt.Errorf("read scan: %w", err)
	}
	return s, nil
}

// Get returns the scan with the given ID, or ErrNotFound.
func Get(ctx context.Context, db *sql.DB, id int64) (Scan, error) {
	row := db.QueryRowContext(ctx, `SELECT `+columns+` FROM scans WHERE id = ?`, id)
	var s Scan
	err := row.Scan(&s.ID, &s.Timestamp, &s.Consumed, &s.ScannerIP, &s.ClientIP, &s.Type, &s.Data)
	if errors.Is(err, sql.ErrNoRows) {
		return Scan{}, ErrNotFound
	}
	if err != nil {
		return Scan{}, fmt.Errorf("read scan: %w", err)
	}
	return s, nil
}

// Create adds a scan.
func Create(ctx context.Context, db *sql.DB, v Values) error {
	loc, err := storedZone(ctx, db)
	if err != nil {
		return err
	}
	clean, errs := validateValues(v, loc)
	if len(errs) > 0 {
		return errs
	}
	_, err = db.ExecContext(ctx, `INSERT INTO scans (`+insertColumns+`) VALUES (?, ?, ?, ?, ?, ?)`,
		clean.Timestamp, clean.Consumed, clean.ScannerIP, clean.ClientIP, clean.Type, clean.Data)
	if err != nil {
		return fmt.Errorf("create scan: %w", err)
	}
	return nil
}

// Update changes a scan's editable values.
func Update(ctx context.Context, db *sql.DB, id int64, v Values) error {
	loc, err := storedZone(ctx, db)
	if err != nil {
		return err
	}
	clean, errs := validateValues(v, loc)
	if len(errs) > 0 {
		return errs
	}
	res, err := db.ExecContext(ctx, `UPDATE scans SET
			timestamp = ?, consumed = ?, scanner_ip = ?, client_ip = ?, type = ?, data = ?
		WHERE id = ?`,
		clean.Timestamp, clean.Consumed, clean.ScannerIP, clean.ClientIP, clean.Type, clean.Data, id)
	if err != nil {
		return fmt.Errorf("update scan: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("update scan: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete removes a scan.
func Delete(ctx context.Context, db *sql.DB, id int64) error {
	res, err := db.ExecContext(ctx, `DELETE FROM scans WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete scan: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete scan: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// insertColumns are the editable columns, in schema order.
const insertColumns = `timestamp, consumed, scanner_ip, client_ip, type, data`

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
		OR CAST(consumed AS TEXT) LIKE ? ESCAPE '\'
		OR scanner_ip LIKE ? ESCAPE '\'
		OR client_ip LIKE ? ESCAPE '\'
		OR type LIKE ? ESCAPE '\'
		OR data LIKE ? ESCAPE '\')`
	args := []any{pattern, pattern, pattern, pattern, pattern, pattern, pattern}
	return where, args
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, `_`, `\_`)

// escapeLike makes s a literal LIKE pattern.
func escapeLike(s string) string {
	return likeEscaper.Replace(s)
}
