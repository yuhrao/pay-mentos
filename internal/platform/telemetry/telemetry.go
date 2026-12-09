// Package telemetry sets up Opentelemetry tracing, and carries trace context across the hops that aren't HTTP or gRPC calls
package telemetry

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.37.0"
)

type Options struct {
	Service string
	Version string
	Env     string
}

func Setup(ctx context.Context, o Options) (shutdown func(ctx context.Context) error, err error) {
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{}, propagation.Baggage{},
	))

	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") == "" {
		return func(ctx context.Context) error { return nil }, nil
	}

	exporter, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, fmt.Errorf("telemetry: %w", err)
	}

	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(cause error) {
		slog.Warn("telemetry", "err", cause)
	}))

	res := resource.NewWithAttributes(
		semconv.SchemaURL,
		semconv.ServiceName(o.Service),
		semconv.ServiceVersion(o.Version),
		semconv.DeploymentEnvironmentName(o.Env),
	)

	ratio := 1.0
	if o.Env == "production" {
		ratio = 0.1
	}
	provider := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(ratio))),
	)

	otel.SetTracerProvider(provider)

	shutdownFunc := func(ctx context.Context) error {
		err := provider.Shutdown(ctx)
		if err != nil {
			return fmt.Errorf("telemetry: %w", err)
		}
		return nil
	}

	return shutdownFunc, nil
}
