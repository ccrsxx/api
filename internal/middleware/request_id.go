package middleware

import (
	"net/http"
	"uuid"

	"github.com/ccrsxx/api/internal/logger"
)

func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := uuid.New().String()

		ctxWithRequestID := logger.SetRequestIDContext(r.Context(), requestID)

		w.Header().Set("X-Request-Id", requestID)

		next.ServeHTTP(w, r.WithContext(ctxWithRequestID))
	})
}
