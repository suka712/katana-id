package obs

import (
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5/middleware"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"gitlab.com/nauri/katana-id/server/internal/httputil"
)

// HTTP is how a server's requests are logged, counted and traced.
type HTTP struct {
	Metrics *Metrics
	// Route names what a request matched, such as "/v1/grants/{id}", once it
	// has been routed. Never the path itself: ids in it would make endless
	// metrics.
	Route func(*http.Request) string
	// Quiet routes are logged at debug level: checks and probes, which come by
	// the thousand and are counted anyway. Server errors are always logged.
	Quiet map[string]bool
	// Public servers don't let a caller's traceparent decide what is traced:
	// its trace is linked to, not joined.
	Public bool
	// Streams are routes whose answers go on until someone hangs up, so how
	// long they took says nothing.
	Streams map[string]bool
}

// Wrap gives next a request id, a log line, metrics and a span per request.
// A panic becomes a logged 500.
func (h HTTP) Wrap(next http.Handler) http.Handler {
	tracer := otel.Tracer(tracerName)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ctx := httputil.WithRequestID(w, r)
		opts := []trace.SpanStartOption{trace.WithSpanKind(trace.SpanKindServer), trace.WithTimestamp(start)}
		if r.Header.Get("Traceparent") != "" {
			remote := propagation.TraceContext{}.Extract(ctx, propagation.HeaderCarrier(r.Header))
			if h.Public {
				opts = append(opts, trace.WithLinks(trace.LinkFromContext(remote)))
			} else {
				ctx = remote
			}
		}
		ctx, span := tracer.Start(ctx, r.Method, opts...)
		r = r.WithContext(ctx)
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

		defer func() {
			p := recover()
			if p != nil && p != http.ErrAbortHandler {
				slog.ErrorContext(ctx, "panic", "panic", p, "stack", string(debug.Stack()))
				if ww.Status() == 0 {
					httputil.NewProblem(http.StatusInternalServerError, "internal", "Something went wrong.").Write(ww, httputil.RequestID(r))
				}
			}
			status := ww.Status()
			if status == 0 { // nothing written: net/http sends 200
				status = http.StatusOK
			}
			took := time.Since(start)
			route := h.Route(r)
			if route == "" {
				route = "unmatched"
			}
			method := knownMethod(r.Method)
			h.Metrics.requests.WithLabelValues(route, method, strconv.Itoa(status)).Inc()
			if !h.Streams[route] {
				h.Metrics.requestSeconds.WithLabelValues(route).Observe(took.Seconds())
			}
			if span.IsRecording() {
				span.SetName(method + " " + route)
				span.SetAttributes(attribute.String("http.request.method", method), attribute.String("http.route", route), attribute.Int("http.response.status_code", status))
				markError(span, status)
			}
			span.End()
			level := slog.LevelInfo
			switch {
			case status >= 500:
				level = slog.LevelError
			case h.Quiet[route]:
				level = slog.LevelDebug
			}
			if slog.Default().Enabled(ctx, level) {
				slog.LogAttrs(ctx, level, "request", slog.String("method", method), slog.String("route", route), slog.Int("status", status),
					slog.Float64("ms", float64(took.Microseconds())/1000), slog.Int("bytes", ww.BytesWritten()))
			}
			if p == http.ErrAbortHandler {
				panic(p) // net/http's way to drop the connection
			}
		}()
		next.ServeHTTP(ww, r)
	})
}

// knownMethod keeps made-up methods out of the metrics.
func knownMethod(m string) string {
	switch m {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
		return m
	}
	return "other"
}
