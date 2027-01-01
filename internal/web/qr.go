package web

import (
	"log"
	"net/http"

	qrcode "github.com/skip2/go-qrcode"
)

// handleQR serves a QR code PNG for the text in the t query value.
func (s *Server) handleQR(w http.ResponseWriter, r *http.Request) {
	text := r.URL.Query().Get("t")
	if text == "" {
		http.NotFound(w, r)
		return
	}
	png, err := qrcode.Encode(text, qrcode.Medium, 200)
	if err != nil {
		log.Println(err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Write(png)
}
