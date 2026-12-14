package web

import (
	"encoding/json"
	"io"
	"log"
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
// scanned value and then prints the request headers, request JSON and response
// JSON to the console.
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

	log.Printf("scan webhook headers: %v", r.Header)
	log.Printf("scan webhook request: %s", body)
	log.Printf("scan webhook response: %s", out)
}
