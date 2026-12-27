package middleware_test

import (
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/ccrsxx/api/internal/api"
	"github.com/ccrsxx/api/internal/logger"
	"github.com/ccrsxx/api/internal/middleware"
	"github.com/ccrsxx/api/internal/test"
)

func TestLogging(t *testing.T) {
	cases := []struct {
		name       string
		statusCode int
		wantLevel  string
	}{
		{name: "2xx logs at INFO", statusCode: http.StatusOK, wantLevel: "INFO"},
		{name: "4xx logs at WARN", statusCode: http.StatusTeapot, wantLevel: "WARN"},
		{name: "5xx logs at ERROR", statusCode: http.StatusInternalServerError, wantLevel: "ERROR"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buf := test.CaptureJSONLogs(t)

			nextHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.statusCode)

				if _, err := w.Write([]byte("response body")); err != nil {
					t.Fatalf("failed to write response: %v", err)
				}
			})

			r := httptest.NewRequest(http.MethodGet, "/tea", nil)

			r = r.WithContext(logger.SetRequestIDContext(r.Context(), "req-test-1"))

			w := httptest.NewRecorder()

			middleware.Logging(nextHandler).ServeHTTP(w, r)

			if w.Code != tc.statusCode {
				t.Fatalf("got status %d, want %d", w.Code, tc.statusCode)
			}

			var entry map[string]any

			if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
				t.Fatalf("failed to unmarshal log JSON: %v (raw: %s)", err, buf.String())
			}

			if entry["level"] != tc.wantLevel {
				t.Errorf("got level %v, want %s", entry["level"], tc.wantLevel)
			}

			if entry["msg"] != "http request" {
				t.Errorf("got msg %v, want 'http request'", entry["msg"])
			}

			if entry["request_id"] != "req-test-1" {
				t.Errorf("got request_id %v, want req-test-1", entry["request_id"])
			}

			if entry["status_code"] != float64(tc.statusCode) {
				t.Errorf("got status_code %v, want %d", entry["status_code"], tc.statusCode)
			}

			durationMs, ok := entry["duration_ms"].(float64)

			if !ok || durationMs < 0 {
				t.Errorf("expected non-negative numeric duration_ms, got %T (%v)", entry["duration_ms"], entry["duration_ms"])
			}
		})
	}
}

func TestLogging_PanicRecoveryCorrelation(t *testing.T) {
	buf := test.CaptureJSONLogs(t)

	panicHandler := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		panic("boom")
	})

	chain := middleware.RequestID(middleware.Logging(middleware.Recovery(panicHandler)))

	r := httptest.NewRequest(http.MethodPost, "/crash", nil)
	w := httptest.NewRecorder()

	chain.ServeHTTP(w, r)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("got status %d, want 500", w.Code)
	}

	headerID := w.Header().Get("X-Request-Id")

	if headerID == "" {
		t.Fatal("expected X-Request-Id response header")
	}

	var res api.ErrorResponse

	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to unmarshal error response: %v", err)
	}

	if res.Error.ID != headerID {
		t.Errorf("error.id %q != X-Request-Id %q", res.Error.ID, headerID)
	}

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")

	if len(lines) != 2 {
		t.Fatalf("expected 2 log lines (panic + access), got %d:\n%s", len(lines), buf.String())
	}

	for i, line := range lines {
		var entry map[string]any

		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("line %d invalid JSON: %v", i, err)
		}

		if entry["level"] != "ERROR" {
			t.Errorf("line %d got level %v, want ERROR", i, entry["level"])
		}

		if entry["request_id"] != headerID {
			t.Errorf("line %d got request_id %v, want %s", i, entry["request_id"], headerID)
		}
	}
}

func TestLogging_FlushUnwrap(t *testing.T) {
	test.CaptureJSONLogs(t)

	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Fatalf("expected Flush via Unwrap to succeed, got %v", err)
		}
	})

	r := httptest.NewRequest(http.MethodGet, "/sse", nil)
	w := httptest.NewRecorder()

	middleware.Logging(nextHandler).ServeHTTP(w, r)

	if !w.Flushed {
		t.Error("expected underlying ResponseWriter to be flushed")
	}
}

func TestLogging_RequestBody_OmittedOn2xxAndPreservedForHandler(t *testing.T) {
	buf := test.CaptureJSONLogs(t)

	payload := `{"name":"ami","token":"turnstile-secret"}`

	var handlerBody string

	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)

		if err != nil {
			t.Fatalf("failed reading body in handler: %v", err)
		}

		handlerBody = string(b)
		w.WriteHeader(http.StatusOK)
	})

	r := httptest.NewRequest(http.MethodPost, "/contacts", strings.NewReader(payload))

	r.Header.Set("Content-Type", "application/json; charset=utf-8")

	w := httptest.NewRecorder()

	middleware.Logging(nextHandler).ServeHTTP(w, r)

	if handlerBody != payload {
		t.Fatalf("handler got body %q, want %q", handlerBody, payload)
	}

	var entry map[string]any

	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("failed to unmarshal log JSON: %v", err)
	}

	if _, exists := entry["request_body"]; exists {
		t.Errorf("expected request_body to be omitted on 2xx, got %v", entry["request_body"])
	}
}

func TestLogging_RequestBody_RedactedOnError(t *testing.T) {
	buf := test.CaptureJSONLogs(t)

	payload := `{"name":"ami","email":"ami@example.com","token":"cf-token","nested":{"password":"pw","safe":"ok"},"items":[{"client_secret":"s1","count":2}]}`
	var handlerBody string

	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)

		if err != nil {
			t.Fatalf("failed reading body in handler: %v", err)
		}

		handlerBody = string(b)
		w.WriteHeader(http.StatusBadRequest)
	})

	r := httptest.NewRequest(http.MethodPost, "/contacts", strings.NewReader(payload))

	r.Header.Set("Content-Type", "application/json; charset=utf-8")

	w := httptest.NewRecorder()

	middleware.Logging(nextHandler).ServeHTTP(w, r)

	if handlerBody != payload {
		t.Fatalf("handler got body %q, want %q", handlerBody, payload)
	}

	var entry map[string]any

	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("failed to unmarshal log JSON: %v", err)
	}

	rawLoggedBody, ok := entry["request_body"].(string)

	if !ok {
		t.Fatalf("expected request_body JSON string, got %T (%v)", entry["request_body"], entry["request_body"])
	}

	var loggedBody map[string]any

	if err := json.Unmarshal([]byte(rawLoggedBody), &loggedBody); err != nil {
		t.Fatalf("expected request_body to contain valid JSON, got %q: %v", rawLoggedBody, err)
	}

	if loggedBody["name"] != "ami" || loggedBody["email"] != "ami@example.com" {
		t.Errorf("expected safe fields preserved, got %v", loggedBody)
	}

	if loggedBody["token"] != "[REDACTED]" {
		t.Errorf("expected token redacted, got %v", loggedBody["token"])
	}

	nested, ok := loggedBody["nested"].(map[string]any)

	if !ok {
		t.Fatalf("expected nested map, got %T", loggedBody["nested"])
	}

	if nested["password"] != "[REDACTED]" || nested["safe"] != "ok" {
		t.Errorf("unexpected nested redaction: %v", nested)
	}

	items, ok := loggedBody["items"].([]any)

	if !ok || len(items) != 1 {
		t.Fatalf("expected items slice of len 1, got %v", loggedBody["items"])
	}

	firstItem, ok := items[0].(map[string]any)

	if !ok {
		t.Fatalf("expected map item, got %T", items[0])
	}

	if firstItem["client_secret"] != "[REDACTED]" || firstItem["count"] != float64(2) {
		t.Errorf("unexpected array item redaction: %v", firstItem)
	}
}

func TestLogging_RequestBody_EncodeError(t *testing.T) {
	restore := middleware.SetJSONMarshal(func(v any, opts ...json.Options) ([]byte, error) {
		return nil, errors.New("marshal error")
	})

	defer restore()

	buf := test.CaptureJSONLogs(t)

	payload := `{"name":"ami","token":"cf-token"}`

	var handlerBody string

	nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := io.ReadAll(r.Body)

		if err != nil {
			t.Fatalf("failed reading body in handler: %v", err)
		}

		handlerBody = string(b)

		w.WriteHeader(http.StatusBadRequest)
	})

	r := httptest.NewRequest(http.MethodPost, "/contacts", strings.NewReader(payload))

	r.Header.Set("Content-Type", "application/json")

	w := httptest.NewRecorder()

	middleware.Logging(nextHandler).ServeHTTP(w, r)

	if handlerBody != payload {
		t.Fatalf("handler got body %q, want %q", handlerBody, payload)
	}

	var entry map[string]any

	if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
		t.Fatalf("failed to unmarshal log JSON: %v", err)
	}

	if entry["request_body"] != "[failed to encode body]" {
		t.Errorf("got request_body %v, want %q", entry["request_body"], "[failed to encode body]")
	}
}

func TestLogging_RequestBody_MalformedJSON(t *testing.T) {
	cases := []struct {
		name     string
		payload  string
		wantBody string
	}{
		{
			name:     "safe malformed JSON logged as raw string",
			payload:  `{"name": broken`,
			wantBody: `{"name": broken`,
		},
		{
			name:     "malformed JSON containing sensitive term is redacted",
			payload:  `{"name":"ami","token":"cf-secret", broken`,
			wantBody: "[REDACTED]",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buf := test.CaptureJSONLogs(t)

			var handlerBody string

			nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, err := io.ReadAll(r.Body)
				if err != nil {
					t.Fatalf("failed reading body in handler: %v", err)
				}

				handlerBody = string(b)
				w.WriteHeader(http.StatusBadRequest)
			})

			r := httptest.NewRequest(http.MethodPut, "/contacts", strings.NewReader(tc.payload))

			r.Header.Set("Content-Type", "application/json")

			w := httptest.NewRecorder()

			middleware.Logging(nextHandler).ServeHTTP(w, r)

			if handlerBody != tc.payload {
				t.Fatalf("handler got body %q, want %q", handlerBody, tc.payload)
			}

			var entry map[string]any

			if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
				t.Fatalf("failed to unmarshal log JSON: %v", err)
			}

			if entry["request_body"] != tc.wantBody {
				t.Errorf("got request_body %v, want %q", entry["request_body"], tc.wantBody)
			}
		})
	}
}

func TestLogging_StatusCodeMatchesFirstCommittedHeader(t *testing.T) {
	cases := []struct {
		name       string
		handler    http.HandlerFunc
		wantStatus int
	}{
		{
			name: "second WriteHeader is ignored after first WriteHeader",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusCreated)
				w.WriteHeader(http.StatusInternalServerError)
			},
			wantStatus: http.StatusCreated,
		},
		{
			name: "WriteHeader is ignored after implicit 200 Write",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				if _, err := w.Write([]byte("streaming chunk")); err != nil {
					t.Fatalf("failed to write response: %v", err)
				}
				w.WriteHeader(http.StatusInternalServerError)
			},
			wantStatus: http.StatusOK,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buf := test.CaptureJSONLogs(t)

			r := httptest.NewRequest(http.MethodGet, "/stream", nil)

			w := httptest.NewRecorder()

			middleware.Logging(tc.handler).ServeHTTP(w, r)

			if w.Code != tc.wantStatus {
				t.Fatalf("recorder got status %d, want %d", w.Code, tc.wantStatus)
			}

			var entry map[string]any

			if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
				t.Fatalf("failed to unmarshal log JSON: %v", err)
			}

			if entry["status_code"] != float64(tc.wantStatus) {
				t.Errorf("logged status_code %v, want %d (matching wire status)", entry["status_code"], tc.wantStatus)
			}

			if entry["level"] != "INFO" {
				t.Errorf("logged level %v, want INFO", entry["level"])
			}
		})
	}
}

func TestLogging_RequestBody_LargePayloads(t *testing.T) {
	largePayload := `{"data":"` + strings.Repeat("a", 4096+100) + `"}`

	cases := []struct {
		name          string
		contentLength int64
	}{
		{name: "known Content-Length skips buffering", contentLength: int64(len(largePayload))},
		{name: "chunked unknown Content-Length preserves full body", contentLength: -1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buf := test.CaptureJSONLogs(t)

			var handlerBody string

			nextHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, err := io.ReadAll(r.Body)

				if err != nil {
					t.Fatalf("failed reading body in handler: %v", err)
				}

				handlerBody = string(b)

				w.WriteHeader(http.StatusBadRequest)
			})

			r := httptest.NewRequest(http.MethodPatch, "/contents", strings.NewReader(largePayload))

			r.ContentLength = tc.contentLength

			r.Header.Set("Content-Type", "application/json")

			w := httptest.NewRecorder()

			middleware.Logging(nextHandler).ServeHTTP(w, r)

			if handlerBody != largePayload {
				t.Fatalf("handler got len %d, want %d", len(handlerBody), len(largePayload))
			}

			var entry map[string]any

			if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
				t.Fatalf("failed to unmarshal log JSON: %v", err)
			}

			if entry["request_body"] != "[body too large to log]" {
				t.Errorf("got request_body %v, want %q", entry["request_body"], "[body too large to log]")
			}
		})
	}
}

func TestLogging_RequestBody_SkippedCases(t *testing.T) {
	cases := []struct {
		name        string
		method      string
		contentType string
		body        io.ReadCloser
		contentLen  int64
	}{
		{
			name:        "GET method skipped",
			method:      http.MethodGet,
			contentType: "application/json",
			body:        io.NopCloser(strings.NewReader(`{"a":1}`)),
			contentLen:  7,
		},
		{
			name:        "non-JSON content type skipped",
			method:      http.MethodPost,
			contentType: "text/plain",
			body:        io.NopCloser(strings.NewReader("hello")),
			contentLen:  5,
		},
		{
			name:        "empty body skipped",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        http.NoBody,
			contentLen:  0,
		},
		{
			name:        "nil body skipped",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        nil,
			contentLen:  -1,
		},
		{
			name:        "body read error skipped gracefully",
			method:      http.MethodPost,
			contentType: "application/json",
			body:        io.NopCloser(iotest.ErrReader(errors.New("connection reset"))),
			contentLen:  -1,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buf := test.CaptureJSONLogs(t)

			nextHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusBadRequest)
			})

			r := httptest.NewRequest(tc.method, "/test", nil)

			r.Body = tc.body
			r.ContentLength = tc.contentLen

			r.Header.Set("Content-Type", tc.contentType)

			w := httptest.NewRecorder()

			middleware.Logging(nextHandler).ServeHTTP(w, r)

			var entry map[string]any

			if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
				t.Fatalf("failed to unmarshal log JSON: %v", err)
			}

			if _, exists := entry["request_body"]; exists {
				t.Errorf("expected request_body to be omitted, got %v", entry["request_body"])
			}
		})
	}
}
