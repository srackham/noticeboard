package web

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestScanWebhookEchoesScannedCode(t *testing.T) {
	h, _ := newTestServer(t)

	var console bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&console)
	t.Cleanup(func() { log.SetOutput(prev) })

	body := `{"code":"ABC-123"}`
	req := httptest.NewRequest(http.MethodPost, "/api/scan", strings.NewReader(body))
	req.RemoteAddr = "192.0.2.10:54321"
	// The local address of the connection is the source of the response.
	local := &net.TCPAddr{IP: net.ParseIP("192.0.2.141"), Port: 8080}
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, local))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Scanner", "AllCodeRelay")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", got)
	}
	var resp scanResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.Code != "SCAN" || resp.CodeValue != "ABC-123" {
		t.Errorf("response = %+v, want code SCAN and codevalue ABC-123", resp)
	}

	logged := console.String()
	if strings.Contains(logged, "scan webhook ip:") {
		t.Errorf("console still has the separate IP line: %q", logged)
	}
	if !strings.Contains(logged, "192.0.2.10 scan webhook headers: ") ||
		!strings.Contains(logged, "Content-Type:[application/json]") ||
		!strings.Contains(logged, "X-Scanner:[AllCodeRelay]") {
		t.Errorf("console missing request headers with the request IP: %q", logged)
	}
	if !strings.Contains(logged, "192.0.2.10 scan webhook request: "+body) {
		t.Errorf("console missing request with the request IP: %q", logged)
	}
	if !strings.Contains(logged, "192.0.2.141 scan webhook response: "+rec.Body.String()) {
		t.Errorf("console missing response with the response IP: %q", logged)
	}
}

func TestScanWebhookRejectsInvalidJSON(t *testing.T) {
	h, _ := newTestServer(t)

	var console bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&console)
	t.Cleanup(func() { log.SetOutput(prev) })

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/scan", strings.NewReader("not json")))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
	var resp scanResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if resp.CodeValue != "invalid JSON" {
		t.Errorf("codevalue = %q, want invalid JSON", resp.CodeValue)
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
