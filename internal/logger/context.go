package logger

import "context"

type requestIDContextKey struct{}

func SetRequestIDContext(ctx context.Context, requestID string) context.Context {
	return context.WithValue(ctx, requestIDContextKey{}, requestID)
}

// GetRequestIDFromContext returns the request ID stored in ctx, or "" if unset.
// Uses the two-value type assertion so a missing key safely yields "" without panicking.
func GetRequestIDFromContext(ctx context.Context) string {
	requestID, _ := ctx.Value(requestIDContextKey{}).(string)

	return requestID
}
