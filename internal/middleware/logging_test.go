package middleware

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ccrsxx/api/internal/api"
	"github.com/ccrsxx/api/internal/logger"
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

			Logging(nextHandler).ServeHTTP(w, r)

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

	chain := RequestID(Logging(Recovery(panicHandler)))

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

func TestWrappedWriter_Unwrap(t *testing.T) {
	// This covers the Unwrap method in logging.go
	w := httptest.NewRecorder()

	wrapped := &wrappedWriter{
		ResponseWriter: w,
		statusCode:     http.StatusOK,
	}

	// Verify that unwrapping returns the original ResponseWriter
	if wrapped.Unwrap() != w {
		t.Error("Unwrap() did not return the underlying ResponseWriter")
	}
}
