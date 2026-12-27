package middleware

import (
	"bytes"
	"encoding/json/v2"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/ccrsxx/api/internal/api"
	"github.com/ccrsxx/api/internal/utils"
)

const (
	redactedValue        = "[REDACTED]"
	bodyTooLargeValue    = "[body too large to log]"
	bodyEncodeErrorValue = "[failed to encode body]"
	maxLoggedBodyBytes   = 4096
)

// jsonMarshal is a package-level function that can be overridden in tests
// to simulate marshal errors.
var jsonMarshal = json.Marshal

var sensitiveBodyKeys = []string{
	"token",
	"secret",
	"password",
}

type wrappedWriter struct {
	http.ResponseWriter
	statusCode  int
	wroteHeader bool
}

func (w *wrappedWriter) WriteHeader(statusCode int) {
	// net/http only honors the first WriteHeader; guard statusCode so logs match the wire.
	if !w.wroteHeader {
		w.statusCode = statusCode
		w.wroteHeader = true
	}

	w.ResponseWriter.WriteHeader(statusCode)
}

func (w *wrappedWriter) Write(b []byte) (int, error) {
	// First Write implicitly commits 200 OK in net/http.
	if !w.wroteHeader {
		w.wroteHeader = true
	}

	return w.ResponseWriter.Write(b)
}

// Unwrap provides access to the underlying ResponseWriter
// To preserve compatibility with http.ResponseWriter wrappers
// Like http.CloseNotifier, http.Flusher, etc.
func (w *wrappedWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// restoredBody stitches peeked bytes back onto the unread request body while
// preserving the original body's Close() method.
type restoredBody struct {
	io.Reader
	io.Closer
}

type peekedBody struct {
	raw       []byte
	truncated bool
}

func (b peekedBody) present() bool {
	return len(b.raw) > 0 || b.truncated
}

func (b peekedBody) sanitized() string {
	// Never log partial raw bytes: truncated JSON cannot be parsed to redact secrets.
	if b.truncated {
		return bodyTooLargeValue
	}

	var parsed any

	// Preserve malformed JSON as raw text for 400 debugging unless it mentions a sensitive term.
	if err := json.Unmarshal(b.raw, &parsed); err != nil {
		raw := string(b.raw)

		if containsSensitiveTerm(raw) {
			return redactedValue
		}

		return raw
	}

	// Marshal back to a JSON string so Loki keeps one `request_body` field instead of
	// flattening arbitrary endpoint keys into `request_body_*` sidebar fields.
	encoded, err := jsonMarshal(redactJSONValue(parsed))

	if err != nil {
		return bodyEncodeErrorValue
	}

	return string(encoded)
}

func Logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		body := peekRequestBody(r)

		wrapped := &wrappedWriter{
			ResponseWriter: w,
			statusCode:     http.StatusOK,
		}

		next.ServeHTTP(wrapped, r)

		ipAddress := utils.GetIPAddressFromRequest(r)

		durationMs := float64(time.Since(start).Microseconds()) / 1000

		attrs := []any{
			"path", r.URL.Path,
			"method", r.Method,
			"ip_address", ipAddress,
			"status_code", wrapped.statusCode,
			"duration_ms", durationMs,
		}

		// Only parse/redact bodies on 4xx/5xx so healthy traffic pays zero JSON overhead.
		if wrapped.statusCode >= http.StatusBadRequest && body.present() {
			attrs = append(attrs, "request_body", body.sanitized())
		}

		slog.Log(r.Context(), api.LogLevelFromStatusCode(wrapped.statusCode), "http request", attrs...)
	})
}

func shouldPeekBody(r *http.Request) bool {
	if r.Body == nil || r.ContentLength == 0 {
		return false
	}

	switch r.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch:
	default:
		return false
	}

	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))

	return err == nil && mediaType == "application/json"
}

func peekRequestBody(r *http.Request) peekedBody {
	if !shouldPeekBody(r) {
		return peekedBody{}
	}

	// Fast path: skip buffering known-large payloads so handlers read straight from the socket.
	if r.ContentLength > maxLoggedBodyBytes {
		return peekedBody{truncated: true}
	}

	originalBody := r.Body

	// Read cap+1 bytes to detect oversized chunked payloads without buffering the rest;
	// MultiReader replays the peeked prefix seamlessly before the remaining stream.
	buf, err := io.ReadAll(io.LimitReader(originalBody, maxLoggedBodyBytes+1))

	// Always restore r.Body before checking err so any partial bytes read
	// before a mid-stream failure are preserved for the downstream handler.
	r.Body = restoredBody{
		Reader: io.MultiReader(bytes.NewReader(buf), originalBody),
		Closer: originalBody,
	}

	if err != nil {
		return peekedBody{}
	}

	if len(buf) > maxLoggedBodyBytes {
		return peekedBody{truncated: true}
	}

	return peekedBody{raw: buf}
}

// redactJSONValue recursively redacts sensitive keys across nested objects and
// arrays in place (safe because json.Unmarshal allocates a fresh tree per log).
func redactJSONValue(v any) any {
	switch val := v.(type) {
	case map[string]any:
		for k, item := range val {
			if containsSensitiveTerm(k) {
				val[k] = redactedValue
			} else {
				val[k] = redactJSONValue(item)
			}
		}

		return val
	case []any:
		for i, item := range val {
			val[i] = redactJSONValue(item)
		}

		return val
	default:
		return v
	}
}

func containsSensitiveTerm(s string) bool {
	lower := strings.ToLower(s)

	for _, term := range sensitiveBodyKeys {
		if strings.Contains(lower, term) {
			return true
		}
	}

	return false
}
