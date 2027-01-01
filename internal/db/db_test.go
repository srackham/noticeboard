package db

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

// latestVersion is the number of migrations the binary knows.
func latestVersion(t *testing.T) int {
	t.Helper()
	migs, err := loadMigrations()
	if err != nil {
		t.Fatalf("loadMigrations: %v", err)
	}
	return len(migs)
}

func userVersion(t *testing.T, sqlDB *sql.DB) int {
	t.Helper()
	var v int
	if err := sqlDB.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		t.Fatalf("user_version: %v", err)
	}
	return v
}

func TestOpenAppliesAllMigrations(t *testing.T) {
	sqlDB, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sqlDB.Close()

	if got, want := userVersion(t, sqlDB), latestVersion(t); got != want {
		t.Errorf("user_version = %d, want %d", got, want)
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	sqlDB, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sqlDB.Close()

	if err := Migrate(sqlDB); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
	if got, want := userVersion(t, sqlDB), latestVersion(t); got != want {
		t.Errorf("user_version = %d, want %d", got, want)
	}
}

func TestNewerSchemaIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	if _, err := raw.Exec(`PRAGMA user_version = 99`); err != nil {
		t.Fatalf("set user_version: %v", err)
	}
	raw.Close()

	if _, err := Open(path); !errors.Is(err, ErrNewerSchema) {
		t.Errorf("Open error = %v, want ErrNewerSchema", err)
	}
}

// TestAdminTableHasPasswordOnly checks the schema the application expects.
func TestAdminTableHasPasswordOnly(t *testing.T) {
	sqlDB, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sqlDB.Close()

	rows, err := sqlDB.Query(`PRAGMA table_info(admins)`)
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
			t.Fatalf("scan column: %v", err)
		}
		columns[name] = true
	}
	if columns["username"] || columns["email"] {
		t.Errorf("admins columns = %v, want no username or email column", columns)
	}
	if !columns["password_hash"] {
		t.Errorf("admins columns = %v, want password_hash", columns)
	}
}

func TestAdminMigrationRemovesUsernameAndKeepsPassword(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	migs, err := loadMigrations()
	if err != nil {
		t.Fatalf("loadMigrations: %v", err)
	}
	for _, m := range migs {
		if m.version > 23 {
			break
		}
		if _, err := raw.Exec(m.sql); err != nil {
			t.Fatalf("apply %s: %v", m.name, err)
		}
	}
	if _, err := raw.Exec(`
		INSERT INTO admins (id, username, password_hash) VALUES (1, 'old-name', 'stored-hash');
		PRAGMA user_version = 23;`); err != nil {
		t.Fatalf("seed old data: %v", err)
	}
	raw.Close()

	sqlDB, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sqlDB.Close()

	var hash string
	if err := sqlDB.QueryRow(`SELECT password_hash FROM admins WHERE id = 1`).Scan(&hash); err != nil {
		t.Fatalf("read migrated admin: %v", err)
	}
	if hash != "stored-hash" {
		t.Errorf("migrated password_hash = %q, want stored-hash", hash)
	}

	rows, err := sqlDB.Query(`PRAGMA table_info(admins)`)
	if err != nil {
		t.Fatalf("table_info: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			t.Fatalf("scan column: %v", err)
		}
		if name == "username" {
			t.Error("admins still has a username column after migration")
		}
	}
}

func TestXratesSchemaAndDefaults(t *testing.T) {
	sqlDB, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sqlDB.Close()

	var base, codes, schedule, key string
	if err := sqlDB.QueryRow(`SELECT base_currency, currency_codes, xrates_schedule, rates_key FROM settings WHERE id = 1`).
		Scan(&base, &codes, &schedule, &key); err != nil {
		t.Fatalf("read settings: %v", err)
	}
	if base != "NZD" || codes != "USD,AUD,CNY,EUR,JPY" || schedule != "01:00" || key != "" {
		t.Errorf("settings = %q, %q, %q, %q; want the exchange-rate defaults", base, codes, schedule, key)
	}

	rows, err := sqlDB.Query(`PRAGMA table_info(xrates)`)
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
			t.Fatalf("scan column: %v", err)
		}
		columns[name] = true
	}
	for _, want := range []string{"id", "updated_at", "rate", "currency_code"} {
		if !columns[want] {
			t.Errorf("xrates columns = %v, want %q", columns, want)
		}
	}
}

func TestXratesCheckConstraints(t *testing.T) {
	sqlDB, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sqlDB.Close()

	if _, err := sqlDB.Exec(`INSERT INTO xrates (updated_at, rate, currency_code) VALUES ('2024-06-01 14:05', 1.5, 'NZD')`); err != nil {
		t.Fatalf("valid insert: %v", err)
	}
	for _, bad := range []string{
		`INSERT INTO xrates (updated_at, rate, currency_code) VALUES ('2024-06-01 14:05', 2, 'NZD')`,
		`INSERT INTO xrates (updated_at, rate, currency_code) VALUES ('2024-06-01 14:05', 0, 'AUD')`,
		`INSERT INTO xrates (updated_at, rate, currency_code) VALUES ('2024-06-01 14:05', 1, 'aud')`,
		`INSERT INTO xrates (updated_at, rate, currency_code) VALUES ('', 1, 'AUD')`,
	} {
		if _, err := sqlDB.Exec(bad); err == nil {
			t.Errorf("insert was accepted, want a constraint failure: %s", bad)
		}
	}
}

func TestShipsSchemaAndDefaults(t *testing.T) {
	sqlDB, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sqlDB.Close()

	var schedule string
	if err := sqlDB.QueryRow(`SELECT ships_schedule FROM settings WHERE id = 1`).Scan(&schedule); err != nil {
		t.Fatalf("read ships_schedule: %v", err)
	}
	if schedule != "01:00" {
		t.Errorf("default ships_schedule = %q, want 01:00", schedule)
	}

	rows, err := sqlDB.Query(`PRAGMA table_info(ships)`)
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
			t.Fatalf("scan column: %v", err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("table_info rows: %v", err)
	}
	for _, want := range []string{
		"id", "updated_at", "ship_name", "imo", "arrives_at", "departs_at",
		"berth", "agent", "cargo", "last_port", "next_port",
	} {
		if !columns[want] {
			t.Errorf("ships has no %s column: %v", want, columns)
		}
	}

	if _, err := sqlDB.Exec(`INSERT INTO ships (updated_at, ship_name) VALUES ('2026-12-05 04:56', 'KORIMAKO')`); err != nil {
		t.Fatalf("valid insert: %v", err)
	}
	if _, err := sqlDB.Exec(`INSERT INTO ships (updated_at, ship_name) VALUES ('', 'KORIMAKO')`); err == nil {
		t.Error("an empty updated_at was accepted, want a CHECK failure")
	}
}

// TestSettingsRejectBadTablePageSize checks the CHECK constraint on the new
// column, which holds even when the row is written by an external client.
func TestSettingsRejectBadTablePageSize(t *testing.T) {
	sqlDB, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sqlDB.Close()

	var size int
	if err := sqlDB.QueryRow(`SELECT table_page_size FROM settings WHERE id = 1`).Scan(&size); err != nil {
		t.Fatalf("read table_page_size: %v", err)
	}
	if size != 20 {
		t.Errorf("default table_page_size = %d, want 20", size)
	}

	for _, bad := range []int{4, 101} {
		if _, err := sqlDB.Exec(`UPDATE settings SET table_page_size = ? WHERE id = 1`, bad); err == nil {
			t.Errorf("table_page_size %d was accepted, want a CHECK failure", bad)
		}
	}
}

// TestSettingsRejectBadTablePollSeconds checks the CHECK constraint on the
// table poll interval, which holds even when the row is written by an external
// client.
func TestSettingsRejectBadTablePollSeconds(t *testing.T) {
	sqlDB, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sqlDB.Close()

	var seconds int
	if err := sqlDB.QueryRow(`SELECT table_poll_seconds FROM settings WHERE id = 1`).Scan(&seconds); err != nil {
		t.Fatalf("read table_poll_seconds: %v", err)
	}
	if seconds != 5 {
		t.Errorf("default table_poll_seconds = %d, want 5", seconds)
	}

	for _, bad := range []int{0, 60} {
		if _, err := sqlDB.Exec(`UPDATE settings SET table_poll_seconds = ? WHERE id = 1`, bad); err == nil {
			t.Errorf("table_poll_seconds %d was accepted, want a CHECK failure", bad)
		}
	}
}

func TestScansSchemaAndConstraints(t *testing.T) {
	sqlDB, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sqlDB.Close()

	rows, err := sqlDB.Query(`PRAGMA table_info(scans)`)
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
			t.Fatalf("scan column: %v", err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("table_info rows: %v", err)
	}
	for _, want := range []string{"id", "timestamp", "consumed", "scanner_ip", "client_ip", "type", "data"} {
		if !columns[want] {
			t.Errorf("scans has no %s column: %v", want, columns)
		}
	}

	for _, typ := range []string{"user", "visitor", "vehicle", "dropoff_location", "pickup_count", "pickup_location", "pickup_hour", "pickup_minutes", "odometer_digit", "journey_out", "journey_in", "journey_pickup", "journey_end", "invalid", "fx_start"} {
		if _, err := sqlDB.Exec(`INSERT INTO scans (timestamp, scanner_ip, type, data) VALUES ('2026-12-23 15:45', '192.0.2.5', ?, 'QR')`, typ); err != nil {
			t.Errorf("valid insert of type %q: %v", typ, err)
		}
	}
	for _, bad := range []string{
		`INSERT INTO scans (timestamp, scanner_ip, type, data) VALUES ('', '192.0.2.5', 'user', 'QR')`,
		`INSERT INTO scans (timestamp, scanner_ip, type, data) VALUES ('2026-12-23 15:45', '192.0.2.5', 'order', 'QR')`,
		`INSERT INTO scans (timestamp, scanner_ip, type, data) VALUES ('2026-12-23 15:45', '192.0.2.5', 'sentinel', 'QR')`,
		`INSERT INTO scans (timestamp, scanner_ip, type, data) VALUES ('2026-12-23 15:45', '192.0.2.5', 'fx', 'QR')`,
		`INSERT INTO scans (timestamp, scanner_ip, consumed, type, data) VALUES ('2026-12-23 15:45', '192.0.2.5', 2, 'user', 'QR')`,
		`INSERT INTO scans (timestamp, scanner_ip, type, data) VALUES ('2026-12-23 15:45', 'not-an-ip', 'user', 'QR')`,
		`INSERT INTO scans (timestamp, scanner_ip, client_ip, type, data) VALUES ('2026-12-23 15:45', '192.0.2.5', NULL, 'fx_start', 'QR')`,
		`INSERT INTO scans (timestamp, scanner_ip, type, data) VALUES ('2026-12-23 15:45', '192.0.2.6', 'user', NULL)`,
	} {
		if _, err := sqlDB.Exec(bad); err == nil {
			t.Errorf("insert was accepted, want a constraint failure: %s", bad)
		}
	}

	// client_ip and data default to blank and may be empty strings.
	if _, err := sqlDB.Exec(`INSERT INTO scans (timestamp, scanner_ip, type, data) VALUES ('2026-12-23 15:45', '192.0.2.7', 'user', '')`); err != nil {
		t.Errorf("empty data insert: %v", err)
	}
	var clientIP string
	if err := sqlDB.QueryRow(`SELECT client_ip FROM scans WHERE scanner_ip = '192.0.2.7'`).Scan(&clientIP); err != nil {
		t.Fatalf("read default client_ip: %v", err)
	}
	if clientIP != "" {
		t.Errorf("default client_ip = %q, want blank", clientIP)
	}
}
