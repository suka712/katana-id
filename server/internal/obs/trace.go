package obs

import (
	"context"
	"log/slog"
	"os"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

const tracerName = "gitlab.com/nauri/katana-id/server"

// defaultSampling is the share of requests traced when OTEL_TRACES_SAMPLER
// doesn't say.
const defaultSampling = 0.01

// SetupTraces sends traces over OTLP to OTEL_EXPORTER_OTLP_ENDPOINT, or does
// nothing if that isn't set. The other standard OTEL_* variables work too.
// Call shutdown last: it sends the spans still waiting.
func SetupTraces(ctx context.Context, service string) (shutdown func(context.Context) error, err error) {
	otel.SetTextMapPropagator(propagation.TraceContext{})
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) { slog.Warn("tracing", "err", err) }))
	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == "" && os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") == "" {
		return func(context.Context) error { return nil }, nil
	}
	exp, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, err
	}
	res, err := resource.New(ctx, resource.WithAttributes(attribute.String("service.name", service)), resource.WithFromEnv(), resource.WithHost())
	if err != nil {
		return nil, err
	}
	opts := []sdktrace.TracerProviderOption{sdktrace.WithBatcher(exp), sdktrace.WithResource(res)}
	if os.Getenv("OTEL_TRACES_SAMPLER") == "" { // else the SDK reads it
		opts = append(opts, sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(defaultSampling))))
	}
	tp := sdktrace.NewTracerProvider(opts...)
	otel.SetTracerProvider(tp)
	return tp.Shutdown, nil
}

func noStage(string) {}

// Stages makes each stage of a verify request a span under the request's
// own, for agenttoken.WithStages.
func Stages(ctx context.Context, stage string) func(code string) {
	if !trace.SpanFromContext(ctx).IsRecording() {
		return noStage
	}
	_, span := otel.Tracer(tracerName).Start(ctx, stage)
	return func(code string) {
		span.SetAttributes(attribute.String("katana.result", code))
		span.End()
	}
}

func markError(span trace.Span, status int) {
	if status >= 500 {
		span.SetStatus(codes.Error, "")
	}
}
