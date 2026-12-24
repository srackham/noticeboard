package db

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestHintsSchemaAndSeed(t *testing.T) {
	sqlDB, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sqlDB.Close()

	rows, err := sqlDB.Query(`PRAGMA table_info(hints)`)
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
			t.Fatalf("hint column: %v", err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("table_info rows: %v", err)
	}
	for _, want := range []string{"id", "form", "field", "hint"} {
		if !columns[want] {
			t.Errorf("hints has no %s column: %v", want, columns)
		}
	}
	rows.Close()

	var n int
	if err := sqlDB.QueryRow(`SELECT COUNT(*) FROM hints WHERE form = 'settings'`).Scan(&n); err != nil {
		t.Fatalf("count settings hints: %v", err)
	}
	if n != 10 {
		t.Errorf("seeded settings hints = %d, want 10", n)
	}
	var total int
	if err := sqlDB.QueryRow(`SELECT COUNT(*) FROM hints`).Scan(&total); err != nil {
		t.Fatalf("count hints: %v", err)
	}
	if total != 38 {
		t.Errorf("seeded hints = %d, want 38", total)
	}
	var mismatch int
	if err := sqlDB.QueryRow(`SELECT COUNT(*) FROM hints WHERE form <> 'settings' AND hint <> field`).Scan(&mismatch); err != nil {
		t.Fatalf("check CRUD default hints: %v", err)
	}
	if mismatch != 0 {
		t.Errorf("CRUD hints not equal to field name: %d", mismatch)
	}
	var hint string
	if err := sqlDB.QueryRow(`SELECT hint FROM hints WHERE form = 'settings' AND field = 'title'`).Scan(&hint); err != nil {
		t.Fatalf("read title hint: %v", err)
	}
	if hint != "Leave blank to hide the header" {
		t.Errorf("title hint = %q", hint)
	}

	for _, bad := range []string{
		`INSERT INTO hints (form, field, hint) VALUES ('', 'x', 'y')`,
		`INSERT INTO hints (form, field, hint) VALUES ('x', '', 'y')`,
		`INSERT INTO hints (form, field, hint) VALUES ('x', 'y', '')`,
		`INSERT INTO hints (form, field, hint) VALUES ('settings', 'title', 'duplicate')`,
	} {
		if _, err := sqlDB.Exec(bad); err == nil {
			t.Errorf("insert was accepted, want a constraint failure: %s", bad)
		}
	}
}
