package telemetry

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

type OTELConfig struct {
	Enabled     bool
	Endpoint    string
	Insecure    bool
	ServiceName string
}

type Setup struct {
	TracerProvider trace.TracerProvider
	Shutdown       func(context.Context) error
}

func Init(ctx context.Context, cfg OTELConfig) (Setup, error) {
	if !cfg.Enabled {
		return Setup{
			TracerProvider: noop.NewTracerProvider(),
			Shutdown:       func(context.Context) error { return nil },
		}, nil
	}
	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint == "" {
		return Setup{}, fmt.Errorf("otel endpoint is required")
	}
	opts := []otlptracehttp.Option{}
	if strings.Contains(endpoint, "://") {
		u, err := url.Parse(endpoint)
		if err != nil {
			return Setup{}, fmt.Errorf("parse otel endpoint: %w", err)
		}
		if u.Host == "" {
			return Setup{}, fmt.Errorf("otel endpoint URL missing host")
		}
		endpoint = u.Host
		if u.Path != "" && u.Path != "/" {
			opts = append(opts, otlptracehttp.WithURLPath(u.Path))
		}
		if u.Scheme == "http" {
			opts = append(opts, otlptracehttp.WithInsecure())
		}
	} else {
		if cfg.Insecure {
			opts = append(opts, otlptracehttp.WithInsecure())
		}
	}
	opts = append(opts, otlptracehttp.WithEndpoint(endpoint))

	exp, err := otlptracehttp.New(ctx, opts...)
	if err != nil {
		return Setup{}, fmt.Errorf("create otlp trace exporter: %w", err)
	}
	svc := strings.TrimSpace(cfg.ServiceName)
	if svc == "" {
		svc = "ai-gateway"
	}
	res, err := resource.New(ctx,
		resource.WithAttributes(
			semconv.ServiceNameKey.String(svc),
			attribute.String("service.component", "gateway"),
		),
	)
	if err != nil {
		_ = exp.Shutdown(ctx)
		return Setup{}, fmt.Errorf("create otel resource: %w", err)
	}
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp),
		sdktrace.WithResource(res),
	)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	otel.SetTracerProvider(tp)
	return Setup{
		TracerProvider: tp,
		Shutdown:       tp.Shutdown,
	}, nil
}

func Tracer(tp trace.TracerProvider) trace.Tracer {
	if tp == nil {
		tp = noop.NewTracerProvider()
	}
	return tp.Tracer("github.com/ai-gateway/ai-gateway/internal/server")
}
