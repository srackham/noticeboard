package db

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestScannersSchemaAndConstraints(t *testing.T) {
	sqlDB, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sqlDB.Close()

	rows, err := sqlDB.Query(`PRAGMA table_info(scanners)`)
	if err != nil {
		t.Fatalf("table_info: %v", err)
	}
	defer rows.Close()
	columns := map[string]bool{}
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			t.Fatalf("scanner column: %v", err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("table_info rows: %v", err)
	}
	for _, want := range []string{"id", "scanner_ip", "client_ip"} {
		if !columns[want] {
			t.Errorf("scanners has no %s column: %v", want, columns)
		}
	}

	valid := [][2]string{
		{"192.0.2.10", "198.51.100.10"},
		{"192.0.2.11", "198.51.100.11"},
		{"0.0.0.0", "255.255.255.255"},
	}
	for _, pair := range valid {
		if _, err := sqlDB.Exec(`INSERT INTO scanners (scanner_ip, client_ip) VALUES (?, ?)`, pair[0], pair[1]); err != nil {
			t.Errorf("valid insert of %q/%q: %v", pair[0], pair[1], err)
		}
	}
	for _, bad := range []string{
		`INSERT INTO scanners (scanner_ip, client_ip) VALUES ('not-an-ip', '192.0.2.20')`,
		`INSERT INTO scanners (scanner_ip, client_ip) VALUES ('192.0.2.1x', '192.0.2.20')`,
		`INSERT INTO scanners (scanner_ip, client_ip) VALUES (' 192.0.2.1', '192.0.2.20')`,
		`INSERT INTO scanners (scanner_ip, client_ip) VALUES ('192.0.2.20', 'not-an-ip')`,
		`INSERT INTO scanners (scanner_ip, client_ip) VALUES ('192.0.2.20', '192.0.2.1x')`,
		`INSERT INTO scanners (scanner_ip, client_ip) VALUES ('192.0.2.20', ' 192.0.2.1')`,
		// Both IPs are unique.
		`INSERT INTO scanners (scanner_ip, client_ip) VALUES ('192.0.2.10', '192.0.2.21')`,
		`INSERT INTO scanners (scanner_ip, client_ip) VALUES ('192.0.2.21', '198.51.100.10')`,
	} {
		if _, err := sqlDB.Exec(bad); err == nil {
			t.Errorf("insert was accepted, want a constraint failure: %s", bad)
		}
	}

	// client_ip may be NULL, and multiple NULL client_ip values are allowed.
	for _, ip := range []string{"192.0.2.30", "192.0.2.31"} {
		if _, err := sqlDB.Exec(`INSERT INTO scanners (scanner_ip, client_ip) VALUES (?, NULL)`, ip); err != nil {
			t.Errorf("NULL client_ip insert of %q: %v", ip, err)
		}
	}
}
