package logger

import (
	"context"
	"io"
	"log/slog"
	"os"
)

type contextHandler struct {
	slog.Handler
}

func (h *contextHandler) Handle(ctx context.Context, r slog.Record) error {
	if requestID := GetRequestIDFromContext(ctx); requestID != "" {
		// Clone before mutating per the slog.Handler contract so shared records aren't modified in place.
		r = r.Clone()
		r.AddAttrs(slog.String("request_id", requestID))
	}

	return h.Handler.Handle(ctx, r)
}

// Re-wrap the inner handler on WithAttrs and WithGroup so derived loggers
// (e.g. slog.With(...)) don't silently drop contextHandler and lose request_id.
func (h *contextHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &contextHandler{Handler: h.Handler.WithAttrs(attrs)}
}

func (h *contextHandler) WithGroup(name string) slog.Handler {
	return &contextHandler{Handler: h.Handler.WithGroup(name)}
}

// NewHandler creates a context-aware slog.Handler writing to w.
// Development uses human-readable text output at DEBUG level; production uses
// structured JSON at INFO level for log aggregation (e.g. Alloy/Loki).
func NewHandler(w io.Writer, isDevelopment bool) slog.Handler {
	if isDevelopment {
		return &contextHandler{
			Handler: slog.NewTextHandler(w, &slog.HandlerOptions{
				Level: slog.LevelDebug,
			}),
		}
	}

	return &contextHandler{
		Handler: slog.NewJSONHandler(w, &slog.HandlerOptions{
			Level: slog.LevelInfo,
		}),
	}
}

func Load(isDevelopment bool) {
	logger := slog.New(NewHandler(os.Stdout, isDevelopment))

	slog.SetDefault(logger)
}
