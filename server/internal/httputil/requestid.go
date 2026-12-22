package httputil

import (
	"context"
	"net/http"
)

type requestIDKey struct{}

// WithRequestID gives a request an id, in the X-Request-Id response header
// and in the context returned, from where it reaches its logs. An id sent by a
// proxy in front is kept if it looks like one.
func WithRequestID(w http.ResponseWriter, r *http.Request) context.Context {
	id := r.Header.Get("X-Request-Id")
	if !validRequestID(id) {
		id = NewRequestID()
	}
	w.Header().Set("X-Request-Id", id)
	return context.WithValue(r.Context(), requestIDKey{}, id)
}

// RequestIDFrom is the id WithRequestID gave the request, or empty.
func RequestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}

// RequestID is the request's id for an answer's body: the one in its logs,
// or a new one if it has none.
func RequestID(r *http.Request) string {
	if id := RequestIDFrom(r.Context()); id != "" {
		return id
	}
	return NewRequestID()
}

func validRequestID(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for _, c := range []byte(id) {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
