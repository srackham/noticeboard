package db

import (
	"path/filepath"
	"testing"
)

func TestScansClientIPCheck(t *testing.T) {
	sqlDB, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer sqlDB.Close()

	for _, ip := range []string{"192.0.2.10", "255.255.255.255", ""} {
		if _, err := sqlDB.Exec(`INSERT INTO scans
				(timestamp, scanner_ip, client_ip, type, data)
			VALUES ('2026-12-23 15:45', '192.0.2.5', ?, 'user', 'QR')`, ip); err != nil {
			t.Errorf("valid insert of client_ip %q: %v", ip, err)
		}
	}
	for _, ip := range []string{"not-an-ip", "192.0.2.1x", " 192.0.2.1"} {
		if _, err := sqlDB.Exec(`INSERT INTO scans
				(timestamp, scanner_ip, client_ip, type, data)
			VALUES ('2026-12-23 15:45', '192.0.2.5', ?, 'user', 'QR')`, ip); err == nil {
			t.Errorf("insert of client_ip %q was accepted, want a constraint failure", ip)
		}
	}
}
