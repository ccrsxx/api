package api_test

import (
	"encoding/json/v2"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ccrsxx/api/internal/api"
	"github.com/ccrsxx/api/internal/logger"
	"github.com/ccrsxx/api/internal/test"
)

func TestLogLevelFromStatusCode(t *testing.T) {
	cases := []struct {
		statusCode int
		want       slog.Level
	}{
		{statusCode: http.StatusOK, want: slog.LevelInfo},
		{statusCode: http.StatusNoContent, want: slog.LevelInfo},
		{statusCode: http.StatusFound, want: slog.LevelInfo},
		{statusCode: http.StatusBadRequest, want: slog.LevelWarn},
		{statusCode: http.StatusTooManyRequests, want: slog.LevelWarn},
		{statusCode: http.StatusInternalServerError, want: slog.LevelError},
		{statusCode: http.StatusBadGateway, want: slog.LevelError},
	}

	for _, tc := range cases {
		if got := api.LogLevelFromStatusCode(tc.statusCode); got != tc.want {
			t.Errorf("LogLevelFromStatusCode(%d) = %v, want %v", tc.statusCode, got, tc.want)
		}
	}
}

func TestHandleHTTPError(t *testing.T) {
	t.Run("PanicError - Standard (Production)", func(t *testing.T) {
		api.Load(false)

		buf := test.CaptureJSONLogs(t)

		r := httptest.NewRequest(http.MethodGet, "/test", nil)

		r = r.WithContext(logger.SetRequestIDContext(r.Context(), "req-panic-1"))

		w := httptest.NewRecorder()

		panicErr := &api.PanicError{
			Message: "Something crashed",
			Stack:   "trace...",
			Value:   "nil pointer",
		}

		api.HandleHTTPError(w, r, panicErr)

		if w.Code != http.StatusInternalServerError {
			t.Errorf("got %d, want %d", w.Code, http.StatusInternalServerError)
		}

		var res api.ErrorResponse

		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("failed to unmarshal response: %v", err)
		}

		if res.Error.Message != "An internal server error occurred" {
			t.Errorf("got message %q, want generic server error", res.Error.Message)
		}

		if res.Error.ID != "req-panic-1" {
			t.Errorf("got error.id %q, want req-panic-1", res.Error.ID)
		}

		var logEntry map[string]any

		if err := json.Unmarshal(buf.Bytes(), &logEntry); err != nil {
			t.Fatalf("failed to unmarshal log JSON: %v (raw: %s)", err, buf.String())
		}

		if logEntry["level"] != "ERROR" {
			t.Errorf("got level %v, want ERROR", logEntry["level"])
		}

		if logEntry["msg"] != "http panic error" {
			t.Errorf("got msg %v, want 'http panic error'", logEntry["msg"])
		}

		if logEntry["error_message"] != "Something crashed" {
			t.Errorf("got error_message %v, want 'Something crashed'", logEntry["error_message"])
		}

		if logEntry["request_id"] != "req-panic-1" {
			t.Errorf("got request_id %v, want req-panic-1", logEntry["request_id"])
		}

		if _, exists := logEntry["error_id"]; exists {
			t.Errorf("unexpected redundant error_id field in log: %v", logEntry)
		}
	})

	t.Run("PanicError - Development Mode (Stack Trace)", func(t *testing.T) {
		api.Load(true)

		defer api.Load(false)

		r := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()

		panicErr := &api.PanicError{
			Message: "Dev Error",
			Stack:   "goroutine stack trace...",
		}

		api.HandleHTTPError(w, r, panicErr)

		if w.Code != http.StatusInternalServerError {
			t.Errorf("got %d, want 500", w.Code)
		}
	})

	t.Run("HttpError - 4xx Logs at WARN and Falls Back to Generated UUID", func(t *testing.T) {
		buf := test.CaptureJSONLogs(t)

		r := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()

		httpErr := &api.HTTPError{
			StatusCode: http.StatusBadRequest,
			Message:    "Invalid ID",
			Details:    []string{"id must be uuid"},
		}

		api.HandleHTTPError(w, r, httpErr)

		if w.Code != http.StatusBadRequest {
			t.Errorf("got %d, want 400", w.Code)
		}

		var res api.ErrorResponse

		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			t.Fatalf("failed to unmarshal response: %v", err)
		}

		if res.Error.Message != httpErr.Message {
			t.Errorf("got message %q, want %q", res.Error.Message, httpErr.Message)
		}

		if res.Error.ID == "" {
			t.Fatal("expected fallback error.id to be generated")
		}

		lines := strings.Split(strings.TrimSpace(buf.String()), "\n")

		if len(lines) != 2 {
			t.Fatalf("expected 2 log lines (fallback warn + handled error), got %d:\n%s", len(lines), buf.String())
		}

		var fallbackEntry map[string]any

		if err := json.Unmarshal([]byte(lines[0]), &fallbackEntry); err != nil {
			t.Fatalf("failed to unmarshal fallback log JSON: %v (raw: %s)", err, lines[0])
		}

		if fallbackEntry["level"] != "WARN" {
			t.Errorf("got fallback level %v, want WARN", fallbackEntry["level"])
		}

		if fallbackEntry["msg"] != "request_id missing from context, generated fallback" {
			t.Errorf("got fallback msg %v, want fallback warning", fallbackEntry["msg"])
		}

		if fallbackEntry["request_id"] != res.Error.ID {
			t.Errorf("got fallback request_id %v, want %s", fallbackEntry["request_id"], res.Error.ID)
		}

		var logEntry map[string]any

		if err := json.Unmarshal([]byte(lines[1]), &logEntry); err != nil {
			t.Fatalf("failed to unmarshal log JSON: %v (raw: %s)", err, lines[1])
		}

		if logEntry["level"] != "WARN" {
			t.Errorf("got level %v, want WARN", logEntry["level"])
		}

		if logEntry["msg"] != "http handled error" {
			t.Errorf("got msg %v, want 'http handled error'", logEntry["msg"])
		}

		if logEntry["error_message"] != "Invalid ID" {
			t.Errorf("got error_message %v, want 'Invalid ID'", logEntry["error_message"])
		}

		if logEntry["request_id"] != res.Error.ID {
			t.Errorf("got request_id %v, want %s", logEntry["request_id"], res.Error.ID)
		}
	})

	t.Run("HttpError - 5xx Logs at ERROR", func(t *testing.T) {
		buf := test.CaptureJSONLogs(t)

		r := httptest.NewRequest(http.MethodGet, "/test", nil)

		r = r.WithContext(logger.SetRequestIDContext(r.Context(), "req-502"))

		w := httptest.NewRecorder()

		httpErr := &api.HTTPError{
			StatusCode: http.StatusBadGateway,
			Message:    "Upstream failure",
		}

		api.HandleHTTPError(w, r, httpErr)

		if w.Code != http.StatusBadGateway {
			t.Errorf("got %d, want 502", w.Code)
		}

		var logEntry map[string]any

		if err := json.Unmarshal(buf.Bytes(), &logEntry); err != nil {
			t.Fatalf("failed to unmarshal log JSON: %v", err)
		}

		if logEntry["level"] != "ERROR" {
			t.Errorf("got level %v, want ERROR", logEntry["level"])
		}

		if logEntry["request_id"] != "req-502" {
			t.Errorf("got request_id %v, want req-502", logEntry["request_id"])
		}
	})

	t.Run("Generic Error - Defaults to 500 and Logs at ERROR", func(t *testing.T) {
		buf := test.CaptureJSONLogs(t)

		r := httptest.NewRequest(http.MethodGet, "/test", nil)
		r = r.WithContext(logger.SetRequestIDContext(r.Context(), "req-generic-1"))
		w := httptest.NewRecorder()
		genericErr := errors.New("database connection failed")

		api.HandleHTTPError(w, r, genericErr)

		if w.Code != http.StatusInternalServerError {
			t.Errorf("got status %d, want 500", w.Code)
		}

		var logEntry map[string]any

		if err := json.Unmarshal(buf.Bytes(), &logEntry); err != nil {
			t.Fatalf("failed to unmarshal log JSON: %v", err)
		}

		if logEntry["level"] != "ERROR" {
			t.Errorf("got level %v, want ERROR", logEntry["level"])
		}

		if logEntry["request_id"] != "req-generic-1" {
			t.Errorf("got request_id %v, want req-generic-1", logEntry["request_id"])
		}
	})

	t.Run("Write Failures (Triggers logErrorResponse)", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/test", nil)

		w1 := &test.ErrorResponseRecorder{ResponseRecorder: httptest.NewRecorder()}

		api.HandleHTTPError(w1, r, &api.HTTPError{StatusCode: 400, Message: "bad"})

		if w1.Code != 400 {
			t.Errorf("got %d, want 400", w1.Code)
		}

		// Panic error and generic error only returns 500.
		// So we can assert that the status code is 500 to confirm the error handling path was followed.

		w2 := &test.ErrorResponseRecorder{ResponseRecorder: httptest.NewRecorder()}

		api.HandleHTTPError(w2, r, &api.PanicError{Message: "crash"})

		if w2.Code != 500 {
			t.Errorf("got %d, want 500", w2.Code)
		}

		w3 := &test.ErrorResponseRecorder{ResponseRecorder: httptest.NewRecorder()}

		api.HandleHTTPError(w3, r, errors.New("generic"))

		if w3.Code != 500 {
			t.Errorf("got %d, want 500", w3.Code)
		}
	})
}

func TestErrorTypes(t *testing.T) {
	t.Run("PanicError.Error()", func(t *testing.T) {
		pe := &api.PanicError{Message: "panic msg"}

		if pe.Error() != "panic msg" {
			t.Errorf("got %q, want %q", pe.Error(), "panic msg")
		}
	})

	t.Run("HttpError.Error()", func(t *testing.T) {
		he := &api.HTTPError{Message: "http msg"}

		if he.Error() != "http msg" {
			t.Errorf("got %q, want %q", he.Error(), "http msg")
		}
	})
}
