package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"noticeboard/internal/localtime"
	"noticeboard/internal/scans"
	"noticeboard/internal/settings"
)

// scanRequest is the body AllCodeRelay posts for each scanned code.
type scanRequest struct {
	Code string `json:"code"`
}

// scanResponse is the reply AllCodeRelay expects: the code type and the value
// to display.
type scanResponse struct {
	Code      string `json:"code"`
	CodeValue string `json:"codevalue"`
}

const dnsLookupTimeout = 2 * time.Second

// handleScan serves the AllCodeRelay webhook. It records each scan and prints,
// to the console, the request source IP with the request headers and JSON, and
// the response source IP with the response JSON.
func (s *Server) handleScan(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	var resp scanResponse
	if err != nil {
		log.Printf("scan: error: invalid JSON: %v", err)
		resp = scanResponse{Code: "ERROR: Invalid JSON", CodeValue: string(body)}
	} else {
		var req scanRequest
		if err := json.Unmarshal(body, &req); err != nil {
			resp = scanResponse{Code: "ERROR: Invalid JSON", CodeValue: string(body)}
		} else {
			resp = s.processScan(r.Context(), strings.TrimSpace(req.Code), clientIP(r))
		}
	}

	out, err := json.Marshal(resp)
	if err != nil {
		s.serverError(w, r, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(out)
	// Send the response before logging it, so the console shows the reply after
	// the scanner has it.
	_ = http.NewResponseController(w).Flush()

	reqIP := clientIP(r)
	respIP := localIP(r)
	if respIP == "" {
		respIP = "unknown"
	}
	log.Printf("%s scan: request: %s", reqIP, body)
	log.Printf("%s scan: response: %s", respIP, out)
}

// processScan parses a scanned code, records the scan and returns its reply.
func (s *Server) processScan(ctx context.Context, code, reqIP string) scanResponse {
	scanType, scanData := parseScanCode(code)
	clientIP := ""
	userID := int64(0)
	visitorID := int64(0)
	resp := scanResponse{CodeValue: code}

	switch {
	case !slices.Contains(scans.Types, scanType):
		log.Printf("scan: invalid code type: %s", code)
		resp.Code = "ERROR: Invalid code type"
		scanType, scanData = scans.TypeInvalid, code
	case scanType == scans.TypeFXStart:
		if !isIPv4(scanData) {
			log.Printf("scan: invalid code format: %s", code)
			resp.Code = "ERROR: Invalid code format"
			scanType, scanData = scans.TypeInvalid, code
		} else {
			clientIP = scanData
		}
	case scanType == scans.TypeUser:
		id, ok := s.userID(ctx, scanData)
		if !ok {
			log.Printf("scan: invalid user code: %s", code)
			resp.Code = "ERROR: Invalid or unknown user"
			scanType, scanData = scans.TypeInvalid, code
		} else {
			userID = id
		}
	case scanType == scans.TypeVisitor:
		id, ok := s.visitorID(ctx, scanData)
		if !ok {
			log.Printf("scan: invalid visitor code: %s", code)
			resp.Code = "ERROR: Invalid or unknown visitor code"
			scanType, scanData = scans.TypeInvalid, code
		} else {
			visitorID = id
		}
	}

	s.recordWebhookScan(ctx, reqIP, scanType, scanData, clientIP, userID, visitorID)

	if scanType != scans.TypeInvalid {
		log.Printf("scan: QR code: %s", code)
		resp.Code = "Scan code"
	}
	return resp
}

// userID returns the numeric user ID at the start of data when it has a row in
// the users table.
func (s *Server) userID(ctx context.Context, data string) (int64, bool) {
	return s.recordID(ctx, "users", data)
}

// visitorID returns the numeric visitor ID at the start of data when it has a
// row in the visitors table.
func (s *Server) visitorID(ctx context.Context, data string) (int64, bool) {
	return s.recordID(ctx, "visitors", data)
}

// recordID returns the numeric ID at the start of data when it has a row in the
// named table.
func (s *Server) recordID(ctx context.Context, table, data string) (int64, bool) {
	idPart, _, _ := strings.Cut(data, ":")
	id, err := strconv.ParseInt(idPart, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	var one int
	err = s.db.QueryRowContext(ctx, `SELECT 1 FROM `+table+` WHERE id = ?`, id).Scan(&one)
	switch {
	case err == nil:
		return id, true
	case errors.Is(err, sql.ErrNoRows):
		return 0, false
	default:
		log.Printf("scan: database error: %v", err)
		return 0, false
	}
}

func parseScanCode(code string) (typ, data string) {
	if before, after, ok := strings.Cut(code, ":"); ok {
		return before, after
	}
	return code, ""
}

func isIPv4(s string) bool {
	addr, err := netip.ParseAddr(s)
	return err == nil && addr.Is4()
}

// recordWebhookScan writes the scan, and maintains the scanners table.
func (s *Server) recordWebhookScan(ctx context.Context, reqIP, scanType, scanData, clientIP string, userID, visitorID int64) string {
	ts := s.scanTimestamp(ctx)

	if scanType == scans.TypeFXStart {
		s.recordFXStart(ctx, ts, reqIP, clientIP, scanType, scanData)
		return clientIP
	}

	scannerExists := true
	scannerName := ""
	err := s.db.QueryRowContext(ctx,
		`SELECT COALESCE(client_ip, '') FROM scanners WHERE scanner_ip = ?`, reqIP).Scan(&clientIP)
	switch {
	case err == nil:
	case errors.Is(err, sql.ErrNoRows):
		scannerExists = false
		clientIP = ""
		if scanType != scans.TypeInvalid {
			dnsCtx, cancel := context.WithTimeout(ctx, dnsLookupTimeout)
			scannerName = s.reverseLookup(dnsCtx, reqIP)
			cancel()
		}
	default:
		log.Printf("scan: database error: %v", err)
		clientIP = ""
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		log.Printf("scan: database error: %v", err)
		return clientIP
	}
	defer tx.Rollback()

	if scanType != scans.TypeInvalid && !scannerExists {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO scanners (scanner_name, scanner_ip, client_name, client_ip) VALUES (?, ?, '', NULL)`,
			scannerName, reqIP); err != nil {
			log.Printf("scan: database error: %v", err)
			return clientIP
		}
	}

	consumed := 0
	if userID > 0 {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO logins (timestamp, user_id) VALUES (?, ?)`,
			ts[:len(localtime.Layout)], userID); err != nil {
			log.Printf("scan: database error: %v", err)
			return clientIP
		}
		consumed = 1
	}
	if visitorID > 0 {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO visits (timestamp, visitor_id) VALUES (?, ?)`,
			ts[:len(localtime.Layout)], visitorID); err != nil {
			log.Printf("scan: database error: %v", err)
			return clientIP
		}
		consumed = 1
	}

	if err := insertScan(ctx, tx, ts, reqIP, clientIP, scanType, scanData, consumed); err != nil {
		log.Printf("scan: database error: %v", err)
		return clientIP
	}
	if err := tx.Commit(); err != nil {
		log.Printf("scan: database error: %v", err)
	}
	return clientIP
}

func (s *Server) recordFXStart(ctx context.Context, ts, scannerIP, clientIP, scanType, scanData string) {
	var exists bool
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM scanners WHERE scanner_ip = ?`, scannerIP).Scan(&one)
	switch {
	case err == nil:
		exists = true
	case errors.Is(err, sql.ErrNoRows):
		exists = false
	default:
		log.Printf("scan: database error: %v", err)
		return
	}

	dnsCtx, cancel := context.WithTimeout(ctx, dnsLookupTimeout)
	scannerName := s.reverseLookup(dnsCtx, scannerIP)
	clientName := s.reverseLookup(dnsCtx, clientIP)
	cancel()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		log.Printf("scan: database error: %v", err)
		return
	}
	defer tx.Rollback()

	// client_ip is unique; clear any other scanner holding this client IP.
	if _, err := tx.ExecContext(ctx,
		`UPDATE scanners SET client_ip = NULL, client_name = '' WHERE client_ip = ? AND scanner_ip <> ?`,
		clientIP, scannerIP); err != nil {
		log.Printf("scan: database error: %v", err)
		return
	}

	if exists {
		_, err = tx.ExecContext(ctx,
			`UPDATE scanners SET scanner_name = ?, client_name = ?, client_ip = ? WHERE scanner_ip = ?`,
			scannerName, clientName, clientIP, scannerIP)
	} else {
		_, err = tx.ExecContext(ctx,
			`INSERT INTO scanners (scanner_name, scanner_ip, client_name, client_ip) VALUES (?, ?, ?, ?)`,
			scannerName, scannerIP, clientName, clientIP)
	}
	if err != nil {
		log.Printf("scan: database error: %v", err)
		return
	}

	if err := insertScan(ctx, tx, ts, scannerIP, clientIP, scanType, scanData, 0); err != nil {
		log.Printf("scan: database error: %v", err)
		return
	}
	if err := tx.Commit(); err != nil {
		log.Printf("scan: database error: %v", err)
	}
}

func insertScan(ctx context.Context, tx *sql.Tx, ts, scannerIP, clientIP, scanType, scanData string, consumed int) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO scans (timestamp, consumed, scanner_ip, client_ip, type, data)
		VALUES (?, ?, ?, ?, ?, ?)`,
		ts, consumed, scannerIP, clientIP, scanType, scanData)
	if err != nil {
		return fmt.Errorf("insert scan: %w", err)
	}
	return nil
}

func (s *Server) reverseLookup(ctx context.Context, ip string) string {
	if s.lookupAddr == nil {
		return ""
	}
	names, err := s.lookupAddr(ctx, ip)
	if err != nil || len(names) == 0 {
		return ""
	}
	host, _, _ := strings.Cut(strings.TrimSpace(names[0]), ".")
	return host
}

func (s *Server) scanTimestamp(ctx context.Context) string {
	st, err := settings.Get(ctx, s.db)
	if err != nil {
		log.Printf("scan: database error: %v", err)
		return localtime.FormatSeconds(s.now())
	}
	loc, err := st.Location()
	if err != nil {
		log.Printf("scan: time zone error: %v", err)
		return localtime.FormatSeconds(s.now())
	}
	return localtime.FormatSecondsIn(s.now(), loc)
}

// localIP returns the host part of the local address of the connection the
// request arrived on, which is the source address the response is sent from.
// Proxy headers are not trusted. It returns "" when the request did not arrive
// on a real connection.
func localIP(r *http.Request) string {
	addr, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr)
	if !ok {
		return ""
	}
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return addr.String()
	}
	return host
}
