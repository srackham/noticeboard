package scans

import (
	"testing"
)

func TestClientIPValidation(t *testing.T) {
	sqlDB := newTestDB(t)
	ctx := t.Context()

	if err := Create(ctx, sqlDB, Values{
		Timestamp: "2026-12-23 15:45", ClientIP: "not-an-ip", Type: TypeVisitor, Data: "QR",
	}); err == nil {
		t.Fatal("Create with bad client_ip succeeded, want a field error")
	} else if errs, ok := err.(FieldErrors); !ok || errs["client_ip"] == "" {
		t.Errorf("Create with bad client_ip = %v, want a client_ip field error", err)
	}

	if err := Create(ctx, sqlDB, Values{
		Timestamp: "2026-12-23 15:45", ClientIP: "", Type: TypeVisitor, Data: "QR",
	}); err != nil {
		t.Errorf("Create with blank client_ip: %v", err)
	}
}
