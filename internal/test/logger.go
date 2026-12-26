package test

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/ccrsxx/api/internal/logger"
)

// CaptureJSONLogs installs a production JSON slog handler writing into a buffer
// for the duration of t and restores the original default logger on cleanup.
func CaptureJSONLogs(t *testing.T) *bytes.Buffer {
	t.Helper()

	var buf bytes.Buffer

	orig := slog.Default()

	slog.SetDefault(slog.New(logger.NewHandler(&buf, false)))

	t.Cleanup(func() {
		slog.SetDefault(orig)
	})

	return &buf
}
