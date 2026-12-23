package diag

import (
	"net/http"
	"strconv"
	"time"
)

// HandlePing serves GET /api/v1/ping with zero JSON reflection heap allocations
// and a total body size strictly under 64 bytes (~24 bytes).
func HandlePing(w http.ResponseWriter, _ *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	h.Set("Cache-Control", "no-store")

	var buf [48]byte
	b := append(buf[:0], `{"ts":`...)
	b = strconv.AppendInt(b, time.Now().UnixMicro(), 10)
	b = append(b, '}', '\n')

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(b)
}
