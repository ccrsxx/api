package logger_test

import (
	"testing"

	"github.com/ccrsxx/api/internal/logger"
)

func TestGetRequestIDFromContext(t *testing.T) {
	t.Run("Valid RequestID in Context", func(t *testing.T) {
		const want = "req-123"

		ctx := logger.SetRequestIDContext(t.Context(), want)

		got := logger.GetRequestIDFromContext(ctx)

		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("Empty Context (No RequestID Set)", func(t *testing.T) {
		got := logger.GetRequestIDFromContext(t.Context())

		if got != "" {
			t.Errorf("got %q, want empty string", got)
		}
	})
}
