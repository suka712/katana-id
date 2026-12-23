// Package obs is how Katana's servers show what they are doing: JSON logs
// (slog), Prometheus metrics and OpenTelemetry traces, wired the same way in
// each. The packages they are built from (agenttoken, audit, revbus) offer
// hooks and counts and know nothing of this one.
//
// Nothing here records a token, a grant secret, a session or an email
// address. Keep it so.
package obs

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"gitlab.com/nauri/katana-id/server/internal/httputil"
)

// SetupLogs makes slog, and the standard log package with it, write to w as
// JSON. A line logged with a request's context carries its request and trace
// ids. LOG_LEVEL is debug, info (the default), warn or error; LOG_FORMAT=text
// is easier on the eyes.
func SetupLogs(w io.Writer, service string) {
	var level slog.Level
	bad := level.UnmarshalText([]byte(os.Getenv("LOG_LEVEL"))) != nil && os.Getenv("LOG_LEVEL") != ""
	opts := &slog.HandlerOptions{Level: level}
	var h slog.Handler = slog.NewJSONHandler(w, opts)
	if strings.EqualFold(os.Getenv("LOG_FORMAT"), "text") {
		h = slog.NewTextHandler(w, opts)
	}
	slog.SetDefault(slog.New(contextHandler{h}).With("service", service))
	if bad {
		slog.Warn("LOG_LEVEL is debug, info, warn or error; using info", "got", os.Getenv("LOG_LEVEL"))
	}
}

// Fatal logs and exits, for errors a server can't start with.
func Fatal(msg string, err error) {
	slog.Error(msg, "err", err)
	os.Exit(1)
}

// contextHandler adds the ids found in a line's context.
type contextHandler struct{ slog.Handler }

func (h contextHandler) Handle(ctx context.Context, r slog.Record) error {
	if id := httputil.RequestIDFrom(ctx); id != "" {
		r.AddAttrs(slog.String("request_id", id))
	}
	if sc := trace.SpanContextFromContext(ctx); sc.IsSampled() {
		r.AddAttrs(slog.String("trace_id", sc.TraceID().String()), slog.String("span_id", sc.SpanID().String()))
	}
	return h.Handler.Handle(ctx, r)
}

func (h contextHandler) WithAttrs(a []slog.Attr) slog.Handler {
	return contextHandler{h.Handler.WithAttrs(a)}
}
func (h contextHandler) WithGroup(n string) slog.Handler {
	return contextHandler{h.Handler.WithGroup(n)}
}
