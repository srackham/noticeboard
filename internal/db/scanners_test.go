package db

import (
	"database/sql"
	"path/filepath"
	"slices"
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
	var names []string
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			t.Fatalf("scanner column: %v", err)
		}
		columns[name] = true
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("table_info rows: %v", err)
	}
	if want := []string{"id", "scanner_name", "scanner_ip", "client_name", "client_ip"}; !slices.Equal(names, want) {
		t.Errorf("scanners columns = %v, want %v", names, want)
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

	// Names are optional and may be blank or omitted.
	if _, err := sqlDB.Exec(`INSERT INTO scanners (scanner_name, scanner_ip, client_name, client_ip) VALUES ('Front desk', '192.0.2.40', 'Reception', '198.51.100.40')`); err != nil {
		t.Errorf("named insert: %v", err)
	}
	var scannerName, clientName string
	if err := sqlDB.QueryRow(`SELECT scanner_name, client_name FROM scanners WHERE scanner_ip = '192.0.2.40'`).Scan(&scannerName, &clientName); err != nil {
		t.Fatalf("read names: %v", err)
	}
	if scannerName != "Front desk" || clientName != "Reception" {
		t.Errorf("stored names = %q/%q", scannerName, clientName)
	}
	var blankScannerName, blankClientName string
	if err := sqlDB.QueryRow(`SELECT scanner_name, client_name FROM scanners WHERE scanner_ip = '192.0.2.10'`).Scan(&blankScannerName, &blankClientName); err != nil {
		t.Fatalf("read blank names: %v", err)
	}
	if blankScannerName != "" || blankClientName != "" {
		t.Errorf("default names = %q/%q, want blank", blankScannerName, blankClientName)
	}
}
