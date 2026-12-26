package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"uuid"

	"github.com/ccrsxx/api/internal/logger"
	"github.com/ccrsxx/api/internal/utils"
)

var isDevelopmentMode bool

func Load(isDevelopment bool) {
	isDevelopmentMode = isDevelopment
}

type PanicError struct {
	Value   any
	Stack   string
	Message string
}

func (e *PanicError) Error() string {
	return e.Message
}

type HTTPError struct {
	Message    string
	Details    []string
	StatusCode int
}

func (e *HTTPError) Error() string {
	return e.Message
}

func LogLevelFromStatusCode(statusCode int) slog.Level {
	switch {
	case statusCode >= http.StatusInternalServerError:
		return slog.LevelError
	case statusCode >= http.StatusBadRequest:
		return slog.LevelWarn
	default:
		return slog.LevelInfo
	}
}

func HandleHTTPError(w http.ResponseWriter, r *http.Request, err error) {
	ctx := r.Context()

	requestID := logger.GetRequestIDFromContext(ctx)

	// Fallback when HandleHTTPError is called without middleware.RequestID
	// (e.g. direct unit tests or unmounted routers) so error.id is never empty.
	if requestID == "" {
		requestID = uuid.New().String()
		ctx = logger.SetRequestIDContext(ctx, requestID)

		slog.WarnContext(ctx, "request_id missing from context, generated fallback",
			"path", r.URL.Path,
			"method", r.Method,
		)
	}

	ipAddress := utils.GetIPAddressFromRequest(r)

	if panicErr, ok := errors.AsType[*PanicError](err); ok {
		parsedStack := panicErr.Stack

		if isDevelopmentMode {
			parsedStack = "disabled in development mode"

			fmt.Printf("panic stack trace:\n%s\n", panicErr.Stack)
		}

		slog.ErrorContext(ctx, "http panic error",
			"error_message", panicErr.Message,
			"value", panicErr.Value,
			"stack", parsedStack,
			"error", err,
			"path", r.URL.Path,
			"method", r.Method,
			"ip_address", ipAddress,
		)

		if err := NewErrorResponse(w, http.StatusInternalServerError, "An internal server error occurred", nil, requestID); err != nil {
			logErrorResponse(ctx, err)
		}

		return
	}

	if httpErr, ok := errors.AsType[*HTTPError](err); ok {
		slog.Log(ctx, LogLevelFromStatusCode(httpErr.StatusCode), "http handled error",
			"error_message", httpErr.Message,
			"status_code", httpErr.StatusCode,
			"details", httpErr.Details,
			"error", err,
			"path", r.URL.Path,
			"method", r.Method,
			"ip_address", ipAddress,
		)

		if err := NewErrorResponse(w, httpErr.StatusCode, httpErr.Message, httpErr.Details, requestID); err != nil {
			logErrorResponse(ctx, err)
		}

		return
	}

	// Any unhandled errors

	slog.ErrorContext(ctx, "http unhandled error",
		"error", err,
		"path", r.URL.Path,
		"method", r.Method,
		"ip_address", ipAddress,
	)

	if err := NewErrorResponse(w, http.StatusInternalServerError, "An internal server error occurred", nil, requestID); err != nil {
		logErrorResponse(ctx, err)
	}
}

func logErrorResponse(ctx context.Context, err error) {
	slog.ErrorContext(ctx, "send error response failed", "error", err)
}
