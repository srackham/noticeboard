// Package scanners is the repository for the scanners table.
package scanners

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"noticeboard/internal/paging"
)

// Scanner is one row of the scanners table.
type Scanner struct {
	ID          int64
	ScannerName string
	ScannerIP   string
	ClientName  string
	ClientIP    string
}

// Values are a scanner's editable column values.
type Values struct {
	ScannerName string
	ScannerIP   string
	ClientName  string
	ClientIP    string
}

// Page is one page of scanners.
type Page struct {
	Scanners []Scanner
	Number   int // page shown, after clamping
	Pages    int // at least 1
	Total    int
	Offset   int // index of the first row on this page, from 0
}

// validIPv4 reports whether s is a dotted-quad IPv4 address.
func validIPv4(s string) bool {
	addr, err := netip.ParseAddr(s)
	return err == nil && addr.Is4()
}

// validateValues normalises and checks a scanner's editable values.
func validateValues(v Values) (Values, FieldErrors) {
	errs := FieldErrors{}

	v.ScannerName = strings.TrimSpace(v.ScannerName)
	v.ClientName = strings.TrimSpace(v.ClientName)

	v.ScannerIP = strings.TrimSpace(v.ScannerIP)
	if !validIPv4(v.ScannerIP) {
		errs["scanner_ip"] = "Scanner IP must be an IPv4 address, such as 192.168.1.10."
	}

	v.ClientIP = strings.TrimSpace(v.ClientIP)
	if !validIPv4(v.ClientIP) {
		errs["client_ip"] = "Client IP must be an IPv4 address, such as 192.168.1.10."
	}

	if len(errs) == 0 {
		return v, nil
	}
	return v, errs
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

// checkUnique reports duplicate scanner_ip or client_ip values held by a
// scanner other than id. Pass 0 for id when creating.
func checkUnique(ctx context.Context, tx *sql.Tx, id int64, scannerIP, clientIP string) (FieldErrors, error) {
	errs := FieldErrors{}
	var n int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM scanners WHERE scanner_ip = ? AND id <> ?`, scannerIP, id).Scan(&n); err != nil {
		return nil, fmt.Errorf("check scanner_ip: %w", err)
	}
	if n > 0 {
		errs["scanner_ip"] = "That scanner IP is already used by another scanner."
	}
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM scanners WHERE client_ip = ? AND id <> ?`, clientIP, id).Scan(&n); err != nil {
		return nil, fmt.Errorf("check client_ip: %w", err)
	}
	if n > 0 {
		errs["client_ip"] = "That client IP is already used by another scanner."
	}
	if len(errs) == 0 {
		return nil, nil
	}
	return errs, nil
}

// ListPage returns one page of scanners. A non-empty search keeps only the rows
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
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM scanners`+where, args...).Scan(&total); err != nil {
		return Page{}, fmt.Errorf("count scanners: %w", err)
	}
	number, pages := paging.Clamp(page, total, size)
	if size < 1 {
		size = 1
	}
	offset := (number - 1) * size

	args = append(args, size, offset)
	rows, err := tx.QueryContext(ctx, `SELECT `+columns+` FROM scanners`+where+
		orderClause(order, desc)+` LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return Page{}, fmt.Errorf("list scanners: %w", err)
	}
	defer rows.Close()

	var scanners []Scanner
	for rows.Next() {
		s, err := scanScanner(rows)
		if err != nil {
			return Page{}, err
		}
		scanners = append(scanners, s)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("list scanners: %w", err)
	}
	return Page{Scanners: scanners, Number: number, Pages: pages, Total: total, Offset: offset}, nil
}

// orderClause returns the ORDER BY clause for a column, or the default order
// when the column is not one of the table's.
func orderClause(column string, desc bool) string {
	direction := ""
	if desc {
		direction = " DESC"
	}
	switch column {
	case "id", "scanner_name", "scanner_ip", "client_name", "client_ip":
		return " ORDER BY " + column + direction + ", id"
	}
	return " ORDER BY id"
}

// columns are the table's columns, in schema order.
const columns = `id, scanner_name, scanner_ip, client_name, COALESCE(client_ip, '')`

// scanScanner reads one scanner from a row of columns.
func scanScanner(rows *sql.Rows) (Scanner, error) {
	var s Scanner
	err := rows.Scan(&s.ID, &s.ScannerName, &s.ScannerIP, &s.ClientName, &s.ClientIP)
	if err != nil {
		return Scanner{}, fmt.Errorf("read scanner: %w", err)
	}
	return s, nil
}

// Get returns the scanner with the given ID, or ErrNotFound.
func Get(ctx context.Context, db *sql.DB, id int64) (Scanner, error) {
	row := db.QueryRowContext(ctx, `SELECT `+columns+` FROM scanners WHERE id = ?`, id)
	var s Scanner
	err := row.Scan(&s.ID, &s.ScannerName, &s.ScannerIP, &s.ClientName, &s.ClientIP)
	if errors.Is(err, sql.ErrNoRows) {
		return Scanner{}, ErrNotFound
	}
	if err != nil {
		return Scanner{}, fmt.Errorf("read scanner: %w", err)
	}
	return s, nil
}

// Create adds a scanner.
func Create(ctx context.Context, db *sql.DB, v Values) error {
	clean, errs := validateValues(v)
	if len(errs) > 0 {
		return errs
	}
	return withTx(ctx, db, func(tx *sql.Tx) error {
		dup, err := checkUnique(ctx, tx, 0, clean.ScannerIP, clean.ClientIP)
		if err != nil {
			return err
		}
		if len(dup) > 0 {
			return dup
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO scanners (`+insertColumns+`) VALUES (?, ?, ?, ?)`,
			clean.ScannerName, clean.ScannerIP, clean.ClientName, clean.ClientIP)
		if err != nil {
			return fmt.Errorf("create scanner: %w", err)
		}
		return nil
	})
}

// Update changes a scanner's editable values.
func Update(ctx context.Context, db *sql.DB, id int64, v Values) error {
	clean, errs := validateValues(v)
	if len(errs) > 0 {
		return errs
	}
	return withTx(ctx, db, func(tx *sql.Tx) error {
		dup, err := checkUnique(ctx, tx, id, clean.ScannerIP, clean.ClientIP)
		if err != nil {
			return err
		}
		if len(dup) > 0 {
			return dup
		}
		res, err := tx.ExecContext(ctx, `UPDATE scanners SET
			scanner_name = ?, scanner_ip = ?, client_name = ?, client_ip = ?
		WHERE id = ?`,
			clean.ScannerName, clean.ScannerIP, clean.ClientName, clean.ClientIP, id)
		if err != nil {
			return fmt.Errorf("update scanner: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("update scanner: %w", err)
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// Delete removes a scanner.
func Delete(ctx context.Context, db *sql.DB, id int64) error {
	res, err := db.ExecContext(ctx, `DELETE FROM scanners WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete scanner: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("delete scanner: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// insertColumns are the editable columns, in schema order.
const insertColumns = `scanner_name, scanner_ip, client_name, client_ip`

// searchFilter returns the WHERE clause and its arguments for a search. The
// search text is matched literally: LIKE's wildcards in the text are escaped.
func searchFilter(search string) (string, []any) {
	search = strings.TrimSpace(search)
	if search == "" {
		return "", nil
	}
	pattern := "%" + escapeLike(search) + "%"
	where := ` WHERE (CAST(id AS TEXT) LIKE ? ESCAPE '\'
		OR scanner_name LIKE ? ESCAPE '\'
		OR scanner_ip LIKE ? ESCAPE '\'
		OR client_name LIKE ? ESCAPE '\'
		OR client_ip LIKE ? ESCAPE '\')`
	args := []any{pattern, pattern, pattern, pattern, pattern}
	return where, args
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// escapeLike makes s a literal LIKE pattern.
func escapeLike(s string) string {
	return likeEscaper.Replace(s)
}
