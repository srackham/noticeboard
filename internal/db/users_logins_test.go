package db

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestUsersAndLoginsSchemaAndCascade(t *testing.T) {
	sqlDB, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sqlDB.Close()

	for _, want := range []struct {
		table   string
		columns []string
	}{
		{"users", []string{"id", "first_name", "last_name", "pin", "phone", "email"}},
		{"logins", []string{"id", "timestamp", "user_id"}},
	} {
		rows, err := sqlDB.Query(`PRAGMA table_info(` + want.table + `)`)
		if err != nil {
			t.Fatalf("table_info(%s): %v", want.table, err)
		}
		var names []string
		for rows.Next() {
			var cid, notnull, pk int
			var name, typ string
			var dflt any
			if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
				t.Fatalf("scan column: %v", err)
			}
			names = append(names, name)
		}
		rows.Close()
		if !slices.Equal(names, want.columns) {
			t.Errorf("%s columns = %v, want %v", want.table, names, want.columns)
		}
	}

	if _, err := sqlDB.Exec(`INSERT INTO users (pin, first_name, last_name, phone, email)
		VALUES ('0123', 'Ada', 'Lovelace', '555-0100', 'ada@example.com')`); err != nil {
		t.Fatalf("insert valid user: %v", err)
	}
	for _, bad := range []string{
		`INSERT INTO users (pin, first_name, last_name) VALUES ('123', 'Ada', 'Lovelace')`,
		`INSERT INTO users (pin, first_name, last_name) VALUES ('12a4', 'Ada', 'Lovelace')`,
		`INSERT INTO users (pin, first_name, last_name) VALUES ('12345', 'Ada', 'Lovelace')`,
		`INSERT INTO users (pin, first_name, last_name) VALUES ('1234', '', 'Lovelace')`,
		`INSERT INTO users (pin, first_name, last_name) VALUES ('1234', 'Ada', '')`,
	} {
		if _, err := sqlDB.Exec(bad); err == nil {
			t.Errorf("insert accepted, want constraint failure: %s", bad)
		}
	}

	var userID int64
	if err := sqlDB.QueryRow(`SELECT id FROM users WHERE pin = '0123'`).Scan(&userID); err != nil {
		t.Fatalf("read user id: %v", err)
	}
	if _, err := sqlDB.Exec(`INSERT INTO logins (timestamp, user_id) VALUES ('2026-12-09 01:05', ?)`, userID); err != nil {
		t.Fatalf("insert login: %v", err)
	}
	if _, err := sqlDB.Exec(`INSERT INTO logins (timestamp, user_id) VALUES ('2026-12-09 01:05', 999999)`); err == nil {
		t.Error("login for a missing user was accepted, want foreign key failure")
	}

	if _, err := sqlDB.Exec(`DELETE FROM users WHERE id = ?`, userID); err != nil {
		t.Fatalf("delete user: %v", err)
	}
	var n int
	if err := sqlDB.QueryRow(`SELECT COUNT(*) FROM logins`).Scan(&n); err != nil {
		t.Fatalf("count logins: %v", err)
	}
	if n != 0 {
		t.Errorf("logins after deleting their user = %d, want 0", n)
	}
}
