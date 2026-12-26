package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"uuid"

	"github.com/ccrsxx/api/internal/logger"
	"github.com/ccrsxx/api/internal/middleware"
)

func TestRequestID(t *testing.T) {
	t.Run("Generates valid UUID in context and X-Request-Id header", func(t *testing.T) {
		var gotCtxID string

		handler := middleware.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotCtxID = logger.GetRequestIDFromContext(r.Context())
			w.WriteHeader(http.StatusOK)
		}))

		r := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, r)

		headerID := w.Header().Get("X-Request-Id")

		if headerID == "" {
			t.Fatal("expected X-Request-Id response header to be set")
		}

		if _, err := uuid.Parse(headerID); err != nil {
			t.Fatalf("expected valid UUID in X-Request-Id header, got %q: %v", headerID, err)
		}

		if gotCtxID != headerID {
			t.Errorf("context request_id %q does not match header %q", gotCtxID, headerID)
		}
	})

	t.Run("Ignores client-supplied X-Request-Id and generates unique IDs per request", func(t *testing.T) {
		handler := middleware.RequestID(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))

		r1 := httptest.NewRequest(http.MethodGet, "/test", nil)

		r1.Header.Set("X-Request-Id", "spoofed-client-id")

		w1 := httptest.NewRecorder()

		handler.ServeHTTP(w1, r1)

		r2 := httptest.NewRequest(http.MethodGet, "/test", nil)
		w2 := httptest.NewRecorder()

		handler.ServeHTTP(w2, r2)

		id1 := w1.Header().Get("X-Request-Id")
		id2 := w2.Header().Get("X-Request-Id")

		if id1 == "spoofed-client-id" {
			t.Error("expected server to ignore client-supplied X-Request-Id")
		}

		if id1 == id2 {
			t.Errorf("expected unique request IDs per request, got duplicate %q", id1)
		}
	})
}
