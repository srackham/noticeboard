package web

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"noticeboard/internal/localtime"
)

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var console bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&console)
	t.Cleanup(func() { log.SetOutput(prev) })
	return &console
}

func postScan(t *testing.T, h http.Handler, remoteIP, body string) (*httptest.ResponseRecorder, scanResponse) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/scan", strings.NewReader(body))
	req.RemoteAddr = remoteIP + ":54321"
	// The local address of the connection is the source of the response.
	local := &net.TCPAddr{IP: net.ParseIP("192.0.2.141"), Port: 8080}
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, local))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d:\n%s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var resp scanResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response %q: %v", rec.Body.String(), err)
	}
	return rec, resp
}

func TestScanWebhookRecordsOtherType(t *testing.T) {
	srv, sqlDB := newServer(t, nil)
	h := srv.Handler()
	console := captureLog(t)
	looked := ""
	srv.lookupAddr = func(ctx context.Context, ip string) ([]string, error) {
		looked = ip
		return []string{"scanner.lan.", "second.lan."}, nil
	}

	body := `{"code":"vehicle:ABC-123"}`
	rec, resp := postScan(t, h, "192.0.2.10", body)
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	if resp.Code != "Scan code" || resp.CodeValue != "vehicle:ABC-123" {
		t.Errorf("response = %+v, want Scan code and vehicle:ABC-123", resp)
	}

	var timestamp, scannerIP, clientIP, typ, data string
	var consumed int
	if err := sqlDB.QueryRow(`SELECT timestamp, consumed, scanner_ip, client_ip, type, data FROM scans`).
		Scan(&timestamp, &consumed, &scannerIP, &clientIP, &typ, &data); err != nil {
		t.Fatalf("read scan: %v", err)
	}
	if want := localtime.FormatSecondsIn(fixedNow, time.Local); timestamp != want {
		t.Errorf("timestamp = %q, want %q", timestamp, want)
	}
	if consumed != 0 || scannerIP != "192.0.2.10" || clientIP != "" || typ != "vehicle" || data != "ABC-123" {
		t.Errorf("stored scan = consumed %d, %q, %q, %q, %q", consumed, scannerIP, clientIP, typ, data)
	}
	if looked != "192.0.2.10" {
		t.Errorf("DNS lookup IP = %q, want 192.0.2.10", looked)
	}
	var scannerName, gotScannerIP, clientName string
	var gotClientIP sql.NullString
	if err := sqlDB.QueryRow(`SELECT scanner_name, scanner_ip, client_name, client_ip FROM scanners WHERE scanner_ip = '192.0.2.10'`).
		Scan(&scannerName, &gotScannerIP, &clientName, &gotClientIP); err != nil {
		t.Fatalf("read inserted scanner: %v", err)
	}
	if scannerName != "scanner" || gotScannerIP != "192.0.2.10" || clientName != "" || gotClientIP.Valid {
		t.Errorf("scanner = %q/%q/%q/%v, want scanner/192.0.2.10/blank/NULL", scannerName, gotScannerIP, clientName, gotClientIP)
	}

	logged := console.String()
	if !strings.Contains(logged, "192.0.2.10 scan: request: "+body) {
		t.Errorf("console missing request with the request IP: %q", logged)
	}
	if !strings.Contains(logged, "192.0.2.141 scan: response: "+rec.Body.String()) {
		t.Errorf("console missing response with the response IP: %q", logged)
	}
	if !strings.Contains(logged, "scan: QR code: vehicle:ABC-123") {
		t.Errorf("console missing scan line: %q", logged)
	}
}

func TestScanWebhookInvalidJSON(t *testing.T) {
	h, sqlDB := newTestServer(t)
	console := captureLog(t)

	_, resp := postScan(t, h, "192.0.2.10", "not json")
	if resp.Code != "ERROR: Invalid JSON" || resp.CodeValue != "not json" {
		t.Errorf("response = %+v, want ERROR: Invalid JSON and raw body", resp)
	}
	if n := countRows(t, sqlDB, "scans"); n != 0 {
		t.Errorf("scans rows = %d, want 0 for invalid JSON", n)
	}
	if !strings.Contains(console.String(), "scan: request: not json") {
		t.Errorf("console missing raw request: %q", console.String())
	}
}

func TestScanWebhookInvalidTypeAndBlankCode(t *testing.T) {
	h, sqlDB := newTestServer(t)
	console := captureLog(t)

	for _, tc := range []struct {
		body string
		code string
	}{
		{`{"code":"order:123"}`, "order:123"},
		{`{"code":"VISITOR:1"}`, "VISITOR:1"},
		{`{"code":"   "}`, ""},
	} {
		_, resp := postScan(t, h, "192.0.2.11", tc.body)
		if resp.Code != "ERROR: Invalid code type" || resp.CodeValue != tc.code {
			t.Errorf("code %q: response = %+v, want ERROR: Invalid code type", tc.code, resp)
		}
	}

	logged := console.String()
	if !strings.Contains(logged, "scan: invalid code type: order:123") ||
		!strings.Contains(logged, "scan: invalid code type: VISITOR:1") {
		t.Errorf("console missing invalid type lines: %q", logged)
	}

	rows, err := sqlDB.Query(`SELECT scanner_ip, client_ip, type, data FROM scans ORDER BY id`)
	if err != nil {
		t.Fatalf("query scans: %v", err)
	}
	defer rows.Close()
	wantCodes := []string{"order:123", "VISITOR:1", ""}
	i := 0
	for rows.Next() {
		if i >= len(wantCodes) {
			t.Fatalf("too many scan rows")
		}
		var scannerIP, clientIP, typ, data string
		if err := rows.Scan(&scannerIP, &clientIP, &typ, &data); err != nil {
			t.Fatalf("scan row: %v", err)
		}
		if scannerIP != "192.0.2.11" || clientIP != "" || typ != "invalid" || data != wantCodes[i] {
			t.Errorf("scan row %d = %q/%q/%q/%q, want invalid %q", i, scannerIP, clientIP, typ, data, wantCodes[i])
		}
		i++
	}
	if i != len(wantCodes) {
		t.Errorf("scan rows = %d, want %d", i, len(wantCodes))
	}
}

func TestScanWebhookInvalidFXFormat(t *testing.T) {
	h, sqlDB := newTestServer(t)
	console := captureLog(t)

	_, resp := postScan(t, h, "192.0.2.12", `{"code":"fx_start:not-an-ip"}`)
	if resp.Code != "ERROR: Invalid code format" || resp.CodeValue != "fx_start:not-an-ip" {
		t.Errorf("response = %+v, want ERROR: Invalid code format", resp)
	}
	if !strings.Contains(console.String(), "scan: invalid code format: fx_start:not-an-ip") {
		t.Errorf("console missing invalid format line: %q", console.String())
	}
	if n := countRows(t, sqlDB, "scanners"); n != 0 {
		t.Errorf("scanners rows = %d, want 0", n)
	}
	var typ, data, clientIP string
	if err := sqlDB.QueryRow(`SELECT type, data, client_ip FROM scans`).Scan(&typ, &data, &clientIP); err != nil {
		t.Fatalf("read scan: %v", err)
	}
	if typ != "invalid" || data != "fx_start:not-an-ip" || clientIP != "" {
		t.Errorf("stored scan = %q/%q/%q", typ, data, clientIP)
	}
}

func TestScanWebhookInvalidScanKeepsScannerClientIP(t *testing.T) {
	h, sqlDB := newTestServer(t)
	console := captureLog(t)
	exec(t, sqlDB, `INSERT INTO scanners (scanner_name, scanner_ip, client_name, client_ip)
		VALUES ('Front', '192.0.2.16', 'Desk', '198.51.100.16')`)

	_, resp := postScan(t, h, "192.0.2.16", `{"code":"order:123"}`)
	if resp.Code != "ERROR: Invalid code type" {
		t.Errorf("response = %+v, want ERROR: Invalid code type", resp)
	}
	var typ, data, clientIP string
	if err := sqlDB.QueryRow(`SELECT type, data, client_ip FROM scans`).Scan(&typ, &data, &clientIP); err != nil {
		t.Fatalf("read scan: %v", err)
	}
	if typ != "invalid" || data != "order:123" || clientIP != "198.51.100.16" {
		t.Errorf("stored scan = %q/%q/%q, want invalid/order:123/198.51.100.16", typ, data, clientIP)
	}
	if !strings.Contains(console.String(), "scan: invalid code type: order:123") {
		t.Errorf("console missing invalid code type line: %q", console.String())
	}
}

func TestScanWebhookOtherTypeUsesScannerClientIP(t *testing.T) {
	h, sqlDB := newTestServer(t)
	console := captureLog(t)
	exec(t, sqlDB, `INSERT INTO scanners (scanner_name, scanner_ip, client_name, client_ip)
		VALUES ('Front', '192.0.2.13', 'Desk', '198.51.100.13')`)
	exec(t, sqlDB, `INSERT INTO users (id, first_name, last_name, pin)
		VALUES (42, 'Stuart', 'Rackham', '1234')`)

	_, resp := postScan(t, h, "192.0.2.13", `{"code":"  user:42:Stuart Rackham  "}`)
	if resp.Code != "Scan code" || resp.CodeValue != "user:42:Stuart Rackham" {
		t.Errorf("response = %+v", resp)
	}
	var typ, data, clientIP string
	var consumed int
	if err := sqlDB.QueryRow(`SELECT consumed, type, data, client_ip FROM scans`).Scan(&consumed, &typ, &data, &clientIP); err != nil {
		t.Fatalf("read scan: %v", err)
	}
	if consumed != 1 || typ != "user" || data != "42:Stuart Rackham" || clientIP != "198.51.100.13" {
		t.Errorf("stored scan = %d/%q/%q/%q", consumed, typ, data, clientIP)
	}
	var loginTS string
	var loginUserID int64
	if err := sqlDB.QueryRow(`SELECT timestamp, user_id FROM logins`).Scan(&loginTS, &loginUserID); err != nil {
		t.Fatalf("read login: %v", err)
	}
	if want := localtime.FormatIn(fixedNow, time.Local); loginTS != want || loginUserID != 42 {
		t.Errorf("login = %q/%d, want %q/42", loginTS, loginUserID, want)
	}
	if !strings.Contains(console.String(), "scan: QR code: user:42:Stuart Rackham") {
		t.Errorf("console missing scan line: %q", console.String())
	}
}

func TestScanWebhookInvalidOrUnknownUser(t *testing.T) {
	h, sqlDB := newTestServer(t)
	console := captureLog(t)

	for _, tc := range []struct {
		body string
		code string
	}{
		{`{"code":"user:abc:Bad ID"}`, "user:abc:Bad ID"},
		{`{"code":"user:999:Unknown User"}`, "user:999:Unknown User"},
		{`{"code":"user::Blank ID"}`, "user::Blank ID"},
	} {
		_, resp := postScan(t, h, "192.0.2.15", tc.body)
		if resp.Code != "ERROR: Invalid or unknown user" || resp.CodeValue != tc.code {
			t.Errorf("code %q: response = %+v, want ERROR: Invalid or unknown user", tc.code, resp)
		}
	}
	if !strings.Contains(console.String(), "scan: invalid user code: user:abc:Bad ID") {
		t.Errorf("console missing invalid user code line: %q", console.String())
	}
	var n int
	if err := sqlDB.QueryRow(`SELECT COUNT(*) FROM scans WHERE type = 'invalid'`).Scan(&n); err != nil {
		t.Fatalf("count invalid scans: %v", err)
	}
	if n != 3 {
		t.Errorf("invalid scans = %d, want 3", n)
	}
}

func TestScanWebhookValidVisitorRecordsVisit(t *testing.T) {
	h, sqlDB := newTestServer(t)
	console := captureLog(t)
	exec(t, sqlDB, `INSERT INTO scanners (scanner_name, scanner_ip, client_name, client_ip)
		VALUES ('Front', '192.0.2.30', 'Desk', '198.51.100.30')`)
	exec(t, sqlDB, `INSERT INTO visitors (id, name) VALUES (7, 'Jane Doe')`)

	_, resp := postScan(t, h, "192.0.2.30", `{"code":"  visitor:7:Jane Doe  "}`)
	if resp.Code != "Scan code" || resp.CodeValue != "visitor:7:Jane Doe" {
		t.Errorf("response = %+v, want Scan code and visitor:7:Jane Doe", resp)
	}
	var consumed int
	var typ, data, clientIP string
	if err := sqlDB.QueryRow(`SELECT consumed, type, data, client_ip FROM scans`).
		Scan(&consumed, &typ, &data, &clientIP); err != nil {
		t.Fatalf("read scan: %v", err)
	}
	if consumed != 1 || typ != "visitor" || data != "7:Jane Doe" || clientIP != "198.51.100.30" {
		t.Errorf("stored scan = %d/%q/%q/%q", consumed, typ, data, clientIP)
	}
	var visitTS string
	var visitorID int64
	if err := sqlDB.QueryRow(`SELECT timestamp, visitor_id FROM visits`).Scan(&visitTS, &visitorID); err != nil {
		t.Fatalf("read visit: %v", err)
	}
	if want := localtime.FormatIn(fixedNow, time.Local); visitTS != want || visitorID != 7 {
		t.Errorf("visit = %q/%d, want %q/7", visitTS, visitorID, want)
	}
	if !strings.Contains(console.String(), "scan: QR code: visitor:7:Jane Doe") {
		t.Errorf("console missing scan line: %q", console.String())
	}
}

func TestScanWebhookInvalidOrUnknownVisitor(t *testing.T) {
	h, sqlDB := newTestServer(t)
	console := captureLog(t)
	exec(t, sqlDB, `INSERT INTO scanners (scanner_name, scanner_ip, client_name, client_ip)
		VALUES ('Front', '192.0.2.31', 'Desk', '198.51.100.31')`)
	exec(t, sqlDB, `INSERT INTO visitors (id, name) VALUES (1, 'Jane Doe')`)

	for _, tc := range []struct {
		body string
		code string
	}{
		{`{"code":"visitor:abc:Bad ID"}`, "visitor:abc:Bad ID"},
		{`{"code":"visitor:999:Unknown Visitor"}`, "visitor:999:Unknown Visitor"},
		{`{"code":"visitor::Blank ID"}`, "visitor::Blank ID"},
	} {
		_, resp := postScan(t, h, "192.0.2.31", tc.body)
		if resp.Code != "ERROR: Invalid or unknown visitor code" || resp.CodeValue != tc.code {
			t.Errorf("code %q: response = %+v, want ERROR: Invalid or unknown visitor code", tc.code, resp)
		}
	}
	if !strings.Contains(console.String(), "scan: invalid visitor code: visitor:abc:Bad ID") {
		t.Errorf("console missing invalid visitor code line: %q", console.String())
	}
	rows, err := sqlDB.Query(`SELECT type, data, consumed, client_ip FROM scans ORDER BY id`)
	if err != nil {
		t.Fatalf("query scans: %v", err)
	}
	defer rows.Close()
	i := 0
	for rows.Next() {
		var typ, data, clientIP string
		var consumed int
		if err := rows.Scan(&typ, &data, &consumed, &clientIP); err != nil {
			t.Fatalf("scan row: %v", err)
		}
		if typ != "invalid" || consumed != 0 || clientIP != "198.51.100.31" {
			t.Errorf("scan row %d = %q/%q/%d/%q, want invalid with scanner client IP", i, typ, data, consumed, clientIP)
		}
		i++
	}
	if i != 3 {
		t.Errorf("scan rows = %d, want 3", i)
	}
	if n := countRows(t, sqlDB, "visits"); n != 0 {
		t.Errorf("visits rows = %d, want 0 for invalid visitor codes", n)
	}
}

func TestScanWebhookBlankDataJourneyOut(t *testing.T) {
	srv, sqlDB := newServer(t, nil)
	h := srv.Handler()
	srv.lookupAddr = func(ctx context.Context, ip string) ([]string, error) {
		return nil, errors.New("no PTR")
	}

	_, resp := postScan(t, h, "192.0.2.14", `{"code":"journey_out"}`)
	if resp.Code != "Scan code" || resp.CodeValue != "journey_out" {
		t.Errorf("response = %+v", resp)
	}
	var typ, data, clientIP string
	if err := sqlDB.QueryRow(`SELECT type, data, client_ip FROM scans`).Scan(&typ, &data, &clientIP); err != nil {
		t.Fatalf("read scan: %v", err)
	}
	if typ != "journey_out" || data != "" || clientIP != "" {
		t.Errorf("stored scan = %q/%q/%q, want journey_out/blank/blank", typ, data, clientIP)
	}
	var scannerName, scanClientName string
	var scanClientIP sql.NullString
	if err := sqlDB.QueryRow(`SELECT scanner_name, client_name, client_ip FROM scanners WHERE scanner_ip = '192.0.2.14'`).
		Scan(&scannerName, &scanClientName, &scanClientIP); err != nil {
		t.Fatalf("read inserted scanner: %v", err)
	}
	if scannerName != "" || scanClientName != "" || scanClientIP.Valid {
		t.Errorf("scanner = %q/%q/%v, want blank/blank/NULL", scannerName, scanClientName, scanClientIP)
	}
}

func TestScanWebhookFXStartInsertsScannerWithDNS(t *testing.T) {
	srv, sqlDB := newServer(t, nil)
	h := srv.Handler()
	console := captureLog(t)

	looked := map[string]bool{}
	srv.lookupAddr = func(ctx context.Context, ip string) ([]string, error) {
		deadline, ok := ctx.Deadline()
		if !ok {
			t.Errorf("lookup %s has no deadline", ip)
		} else if d := time.Until(deadline); d > dnsLookupTimeout+time.Second {
			t.Errorf("lookup %s deadline = %v, want about %v", ip, d, dnsLookupTimeout)
		}
		looked[ip] = true
		switch ip {
		case "192.0.2.20":
			return []string{"scanner.lan.", "second.lan."}, nil
		case "198.51.100.20":
			return []string{"client.lan."}, nil
		}
		return nil, errors.New("not found")
	}

	_, resp := postScan(t, h, "192.0.2.20", `{"code":"fx_start:198.51.100.20"}`)
	if resp.Code != "Scan code" || resp.CodeValue != "fx_start:198.51.100.20" {
		t.Errorf("response = %+v", resp)
	}
	if !looked["192.0.2.20"] || !looked["198.51.100.20"] {
		t.Errorf("looked up = %v, want both IPs", looked)
	}
	if !strings.Contains(console.String(), "scan: QR code: fx_start:198.51.100.20") {
		t.Errorf("console missing scan line: %q", console.String())
	}

	var scannerName, clientName, clientIP string
	if err := sqlDB.QueryRow(`SELECT scanner_name, client_name, client_ip FROM scanners WHERE scanner_ip = '192.0.2.20'`).
		Scan(&scannerName, &clientName, &clientIP); err != nil {
		t.Fatalf("read scanner: %v", err)
	}
	if scannerName != "scanner" || clientName != "client" || clientIP != "198.51.100.20" {
		t.Errorf("scanner = %q/%q/%q", scannerName, clientName, clientIP)
	}
	var typ, data, scanClientIP string
	if err := sqlDB.QueryRow(`SELECT type, data, client_ip FROM scans WHERE scanner_ip = '192.0.2.20'`).
		Scan(&typ, &data, &scanClientIP); err != nil {
		t.Fatalf("read scan: %v", err)
	}
	if typ != "fx_start" || data != "198.51.100.20" || scanClientIP != "198.51.100.20" {
		t.Errorf("scan = %q/%q/%q", typ, data, scanClientIP)
	}
}

func TestScanWebhookFXStartDNSFailureStoresBlankNames(t *testing.T) {
	srv, sqlDB := newServer(t, nil)
	h := srv.Handler()
	srv.lookupAddr = func(ctx context.Context, ip string) ([]string, error) {
		return nil, errors.New("no PTR")
	}

	_, resp := postScan(t, h, "192.0.2.21", `{"code":"fx_start:198.51.100.21"}`)
	if resp.Code != "Scan code" {
		t.Errorf("response = %+v", resp)
	}
	var scannerName, clientName, clientIP string
	if err := sqlDB.QueryRow(`SELECT scanner_name, client_name, client_ip FROM scanners WHERE scanner_ip = '192.0.2.21'`).
		Scan(&scannerName, &clientName, &clientIP); err != nil {
		t.Fatalf("read scanner: %v", err)
	}
	if scannerName != "" || clientName != "" || clientIP != "198.51.100.21" {
		t.Errorf("scanner = %q/%q/%q, want blank names and client IP", scannerName, clientName, clientIP)
	}
}

func TestScanWebhookFXStartUpdatesExistingScannerNamesAndClientIP(t *testing.T) {
	srv, sqlDB := newServer(t, nil)
	h := srv.Handler()
	srv.lookupAddr = func(ctx context.Context, ip string) ([]string, error) {
		switch ip {
		case "192.0.2.22":
			return []string{"updated-scanner.lan."}, nil
		case "198.51.100.22":
			return []string{"updated-client.lan."}, nil
		}
		t.Errorf("unexpected DNS lookup for %s", ip)
		return nil, errors.New("not found")
	}
	exec(t, sqlDB, `INSERT INTO scanners (scanner_name, scanner_ip, client_name, client_ip)
		VALUES ('Old scanner', '192.0.2.22', 'Keep client', '198.51.100.1')`)

	_, resp := postScan(t, h, "192.0.2.22", `{"code":"fx_start:198.51.100.22"}`)
	if resp.Code != "Scan code" {
		t.Errorf("response = %+v", resp)
	}
	var scannerName, clientName, clientIP string
	if err := sqlDB.QueryRow(`SELECT scanner_name, client_name, client_ip FROM scanners WHERE scanner_ip = '192.0.2.22'`).
		Scan(&scannerName, &clientName, &clientIP); err != nil {
		t.Fatalf("read scanner: %v", err)
	}
	if scannerName != "updated-scanner" || clientName != "updated-client" || clientIP != "198.51.100.22" {
		t.Errorf("scanner = %q/%q/%q", scannerName, clientName, clientIP)
	}
}

func TestScanWebhookFXStartClearsOtherScanner(t *testing.T) {
	srv, sqlDB := newServer(t, nil)
	h := srv.Handler()
	srv.lookupAddr = func(ctx context.Context, ip string) ([]string, error) {
		switch ip {
		case "192.0.2.24":
			return []string{"current.lan."}, nil
		case "198.51.100.23":
			return []string{"new-client.lan."}, nil
		}
		t.Errorf("unexpected DNS lookup for %s", ip)
		return nil, errors.New("not found")
	}
	exec(t, sqlDB, `INSERT INTO scanners (scanner_name, scanner_ip, client_name, client_ip)
		VALUES ('Other scanner', '192.0.2.23', 'Other client', '198.51.100.23')`)
	exec(t, sqlDB, `INSERT INTO scanners (scanner_name, scanner_ip, client_name, client_ip)
		VALUES ('Current scanner', '192.0.2.24', 'Current client', '198.51.100.24')`)

	_, resp := postScan(t, h, "192.0.2.24", `{"code":"fx_start:198.51.100.23"}`)
	if resp.Code != "Scan code" {
		t.Errorf("response = %+v", resp)
	}
	var otherScannerName, otherClientName string
	var otherClientIP sql.NullString
	if err := sqlDB.QueryRow(`SELECT scanner_name, client_name, client_ip FROM scanners WHERE scanner_ip = '192.0.2.23'`).
		Scan(&otherScannerName, &otherClientName, &otherClientIP); err != nil {
		t.Fatalf("read other scanner: %v", err)
	}
	if otherScannerName != "Other scanner" {
		t.Errorf("other scanner scanner_name = %q, want unchanged", otherScannerName)
	}
	if otherClientName != "" {
		t.Errorf("other scanner client_name = %q, want blank", otherClientName)
	}
	if otherClientIP.Valid {
		t.Errorf("other scanner client_ip = %q, want NULL", otherClientIP.String)
	}
	var currentName, currentClientName, currentClientIP string
	if err := sqlDB.QueryRow(`SELECT scanner_name, client_name, client_ip FROM scanners WHERE scanner_ip = '192.0.2.24'`).
		Scan(&currentName, &currentClientName, &currentClientIP); err != nil {
		t.Fatalf("read current scanner: %v", err)
	}
	if currentName != "current" || currentClientName != "new-client" || currentClientIP != "198.51.100.23" {
		t.Errorf("current scanner = %q/%q/%q", currentName, currentClientName, currentClientIP)
	}
}

func TestScanWebhookDatabaseErrorOnlyLogs(t *testing.T) {
	h, sqlDB := newTestServer(t)
	console := captureLog(t)
	exec(t, sqlDB, `INSERT INTO scanners (scanner_ip) VALUES ('192.0.2.25')`)
	exec(t, sqlDB, `DROP TABLE scans`)

	_, resp := postScan(t, h, "192.0.2.25", `{"code":"vehicle:DB-FAIL"}`)
	if resp.Code != "Scan code" || resp.CodeValue != "vehicle:DB-FAIL" {
		t.Errorf("response = %+v, want normal reply despite database error", resp)
	}
	if !strings.Contains(console.String(), "scan: database error:") {
		t.Errorf("console missing database error: %q", console.String())
	}
}

func TestScanWebhookAllowsOnlyPOST(t *testing.T) {
	h, _ := newTestServer(t)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/scan", nil))

	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusMethodNotAllowed)
	}
}
