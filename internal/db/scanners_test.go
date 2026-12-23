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
	for _, want := range []string{"id", "scanner_id", "client_ip"} {
		if !columns[want] {
			t.Errorf("scanners has no %s column: %v", want, columns)
		}
	}

	for _, ip := range []string{"192.0.2.10", "0.0.0.0", "255.255.255.255"} {
		if _, err := sqlDB.Exec(`INSERT INTO scanners (scanner_id, client_ip) VALUES ('Scanner', ?)`, ip); err != nil {
			t.Errorf("valid insert of %q: %v", ip, err)
		}
	}
	for _, bad := range []string{
		`INSERT INTO scanners (scanner_id, client_ip) VALUES ('', '192.0.2.10')`,
		`INSERT INTO scanners (scanner_id, client_ip) VALUES ('Scanner', 'not-an-ip')`,
		`INSERT INTO scanners (scanner_id, client_ip) VALUES ('Scanner', '192.0.2.1x')`,
		`INSERT INTO scanners (scanner_id, client_ip) VALUES ('Scanner', ' 192.0.2.1')`,
	} {
		if _, err := sqlDB.Exec(bad); err == nil {
			t.Errorf("insert was accepted, want a constraint failure: %s", bad)
		}
	}
}
