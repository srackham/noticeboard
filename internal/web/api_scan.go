package web

import (
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
)

// scanRequest is the body AllCodeRelay posts for each scanned code.
type scanRequest struct {
	Code string `json:"code"`
}

// scanResponse is the reply AllCodeRelay expects: the code type and the value
// to display. The scanner does not send a type, so the type is "SCAN".
type scanResponse struct {
	Code      string `json:"code"`
	CodeValue string `json:"codevalue"`
}

// handleScan serves the AllCodeRelay webhook. It answers each scan with the
// scanned value and then prints, to the console, the request source IP with
// the request headers and JSON, and the response source IP with the response
// JSON.
func (s *Server) handleScan(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "cannot read request body", http.StatusBadRequest)
		return
	}

	status := http.StatusOK
	resp := scanResponse{Code: "SCAN"}
	var req scanRequest
	if err := json.Unmarshal(body, &req); err != nil {
		status = http.StatusBadRequest
		resp.CodeValue = "invalid JSON"
	} else {
		resp.CodeValue = req.Code
	}

	out, err := json.Marshal(resp)
	if err != nil {
		s.serverError(w, r, err)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(out)
	// Send the response before logging it, so the console shows the reply after
	// the scanner has it.
	_ = http.NewResponseController(w).Flush()

	reqIP := clientIP(r)
	respIP := localIP(r)
	if respIP == "" {
		respIP = "unknown"
	}
	log.Printf("%s scan webhook headers: %v", reqIP, r.Header)
	log.Printf("%s scan webhook request: %s", reqIP, body)
	log.Printf("%s scan webhook response: %s", respIP, out)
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
