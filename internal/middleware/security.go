package middleware

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
)

const MaxJSONBodyBytes int64 = 4096 // Hard 4KB request body limit

const defaultCSP = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; font-src 'self'; object-src 'none'; base-uri 'self'; form-action 'none'; frame-ancestors 'none'"

// APIErrorPayload defines the canonical error response envelope.
type APIErrorPayload struct {
	OK    bool          `json:"ok"`
	Error APIErrorBlock `json:"error"`
}

// APIErrorBlock carries a machine-readable code and safe human-readable message.
type APIErrorBlock struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// WithSecurityHeaders attaches strict CSP and browser hardening headers to every response.
func WithSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", defaultCSP)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "accelerometer=(), camera=(), geolocation=(), gyroscope=(), magnetometer=(), microphone=(), payment=(), usb=()")
		next.ServeHTTP(w, r)
	})
}

// WithRecoverer catches unexpected panics, logs them to stderr, and prevents process termination.
func WithRecoverer(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				logger.Error("recovered panic in HTTP handler", "path", r.URL.Path, "panic", rec)
				WriteJSONError(w, http.StatusInternalServerError, "INTERNAL_ERROR", "internal diagnostic error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// WriteJSON serializes payload as compact UTF-8 JSON with no-store caching by default.
func WriteJSON(w http.ResponseWriter, status int, payload any) {
	h := w.Header()
	h.Set("Content-Type", "application/json; charset=utf-8")
	if h.Get("Cache-Control") == "" {
		h.Set("Cache-Control", "no-store")
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// WriteJSONError writes a standardized JSON error response without internal stack details.
func WriteJSONError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, status, APIErrorPayload{
		OK: false,
		Error: APIErrorBlock{
			Code:    code,
			Message: message,
		},
	})
}

// DecodeStrictJSON enforces Content-Type, caps body size at maxBytes (4KB),
// rejects unknown fields, and forbids trailing JSON tokens.
func DecodeStrictJSON(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) (int, string, error) {
	if maxBytes <= 0 {
		maxBytes = MaxJSONBodyBytes
	}

	if ct := r.Header.Get("Content-Type"); ct != "" {
		mediaType, _, err := mime.ParseMediaType(ct)
		if err != nil || mediaType != "application/json" {
			return http.StatusUnsupportedMediaType, "UNSUPPORTED_MEDIA_TYPE", errors.New("Content-Type must be application/json")
		}
	}

	maxReader := http.MaxBytesReader(w, r.Body, maxBytes)
	defer maxReader.Close()

	limited := io.LimitReader(maxReader, maxBytes+1)
	dec := json.NewDecoder(limited)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", errors.New("request body exceeds 4KB limit")
		}
		if errors.Is(err, io.EOF) {
			return http.StatusBadRequest, "EMPTY_BODY", errors.New("request body must not be empty")
		}
		return http.StatusBadRequest, "INVALID_JSON", errors.New("malformed JSON payload or unknown field")
	}

	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", errors.New("request body exceeds 4KB limit")
		}
		return http.StatusBadRequest, "INVALID_JSON", errors.New("request body must contain a single JSON object")
	}

	return 0, "", nil
}
