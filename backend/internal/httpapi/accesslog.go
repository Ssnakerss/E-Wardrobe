package httpapi

import (
	"net/http"
	"time"
)

// AccessLogEntry is a single JSON log entry for HTTP requests.
type AccessLogEntry struct {
	Time       string  `json:"time"`
	Level      string  `json:"level"`
	Msg        string  `json:"msg"`
	Method     string  `json:"method"`
	Path       string  `json:"path"`
	StatusCode int     `json:"status"`
	DurationMs float64 `json:"duration_ms"`
	IP         string  `json:"ip"`
	UserAgent  string  `json:"user_agent,omitempty"`
	RequestID  string  `json:"request_id,omitempty"`
}

// JsonAccessLog returns middleware that writes structured JSON log entries
// for every request to the provided logger.
func JsonAccessLog(logger slogLogger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()

			// Wrap the ResponseWriter to capture the status code
			sw := &statusWriter{ResponseWriter: w, statusCode: http.StatusOK}

			next.ServeHTTP(sw, r)

			duration := time.Since(start)

			entry := AccessLogEntry{
				Time:       start.UTC().Format(time.RFC3339Nano),
				Level:      "info",
				Msg:        "request",
				Method:     r.Method,
				Path:       r.URL.Path,
				StatusCode: sw.statusCode,
				DurationMs: float64(duration.Microseconds()) / 1000.0,
				IP:         clientIP(r, nil),
				UserAgent:  r.UserAgent(),
			}

			// Extract request ID from context (chi middleware.RequestID stores it here)
			if rid := r.Context().Value(requestIDCtxKey); rid != nil {
				entry.RequestID = rid.(string)
			}

			// Log errors
			if sw.statusCode >= 400 {
				entry.Level = "warn"
			}

			logger.LogAccess(entry)
		})
	}
}

// statusWriter wraps http.ResponseWriter to capture the status code.
type statusWriter struct {
	http.ResponseWriter
	statusCode int
}

func (sw *statusWriter) WriteHeader(code int) {
	sw.statusCode = code
	sw.ResponseWriter.WriteHeader(code)
}

// slogLogger is a small interface to avoid importing log/slog in the httpapi package.
type slogLogger interface {
	LogAccess(entry AccessLogEntry)
}

// requestIDCtxKey is the context key used by chi's RequestID middleware.
type requestIDCtxKeyStruct struct{}

var requestIDCtxKey requestIDCtxKeyStruct
