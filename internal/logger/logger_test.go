package logger_test

import (
	"bytes"
	"encoding/json/v2"
	"log/slog"
	"strings"
	"testing"

	"github.com/ccrsxx/api/internal/logger"
)

func TestNewHandler_ProductionJSON(t *testing.T) {
	t.Run("Standard level and msg keys with request_id", func(t *testing.T) {
		var buf bytes.Buffer

		l := slog.New(logger.NewHandler(&buf, false))

		ctx := logger.SetRequestIDContext(t.Context(), "req-abc-123")

		l.InfoContext(ctx, "hello world", "key", "value")

		var entry map[string]any

		if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
			t.Fatalf("failed to unmarshal log JSON: %v (raw: %s)", err, buf.String())
		}

		if entry["level"] != "INFO" {
			t.Errorf("got level %v, want INFO", entry["level"])
		}

		if entry["msg"] != "hello world" {
			t.Errorf("got msg %v, want 'hello world'", entry["msg"])
		}

		if entry["request_id"] != "req-abc-123" {
			t.Errorf("got request_id %v, want req-abc-123", entry["request_id"])
		}

		if _, exists := entry["severity"]; exists {
			t.Errorf("unexpected GCP severity key in log: %v", entry)
		}

		if _, exists := entry["message"]; exists {
			t.Errorf("unexpected GCP message key in log: %v", entry)
		}
	})

	t.Run("Omits request_id when absent and suppresses Debug in production", func(t *testing.T) {
		var buf bytes.Buffer

		l := slog.New(logger.NewHandler(&buf, false))

		l.DebugContext(t.Context(), "debug should be hidden")

		if buf.Len() != 0 {
			t.Fatalf("expected debug log to be suppressed in production, got: %s", buf.String())
		}

		l.InfoContext(t.Context(), "no request id")

		var entry map[string]any

		if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
			t.Fatalf("failed to unmarshal log JSON: %v", err)
		}

		if _, exists := entry["request_id"]; exists {
			t.Errorf("expected request_id to be omitted, got %v", entry["request_id"])
		}
	})

	t.Run("Preserves contextHandler across WithAttrs and WithGroup", func(t *testing.T) {
		var buf bytes.Buffer

		l := slog.New(logger.NewHandler(&buf, false)).With("component", "api").WithGroup("meta")

		ctx := logger.SetRequestIDContext(t.Context(), "req-nested")

		l.InfoContext(ctx, "grouped event", "detail", "ok")

		var entry map[string]any

		if err := json.Unmarshal(buf.Bytes(), &entry); err != nil {
			t.Fatalf("failed to unmarshal log JSON: %v", err)
		}

		if entry["component"] != "api" {
			t.Errorf("got component %v, want api", entry["component"])
		}

		meta, ok := entry["meta"].(map[string]any)

		if !ok {
			t.Fatalf("expected meta group object, got %T (%v)", entry["meta"], entry["meta"])
		}

		if meta["request_id"] != "req-nested" {
			t.Errorf("got meta.request_id %v, want req-nested", meta["request_id"])
		}
	})
}

func TestNewHandler_DevelopmentText(t *testing.T) {
	var buf bytes.Buffer

	l := slog.New(logger.NewHandler(&buf, true))

	ctx := logger.SetRequestIDContext(t.Context(), "req-dev-1")

	l.DebugContext(ctx, "dev debug message")

	out := buf.String()

	if !strings.Contains(out, "level=DEBUG") {
		t.Errorf("expected DEBUG level in text output, got: %s", out)
	}

	if !strings.Contains(out, "request_id=req-dev-1") {
		t.Errorf("expected request_id in text output, got: %s", out)
	}
}

func TestLoad(t *testing.T) {
	orig := slog.Default()

	t.Cleanup(func() {
		slog.SetDefault(orig)
	})

	logger.Load(true)

	if !slog.Default().Enabled(t.Context(), slog.LevelDebug) {
		t.Error("expected debug level enabled in development mode")
	}

	logger.Load(false)

	if slog.Default().Enabled(t.Context(), slog.LevelDebug) {
		t.Error("expected debug level disabled in production mode")
	}

	if !slog.Default().Enabled(t.Context(), slog.LevelInfo) {
		t.Error("expected info level enabled in production mode")
	}
}
