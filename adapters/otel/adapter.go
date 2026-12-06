package otel

import (
	"context"
	"net/http"

	"github.com/ShumaKitayama/goort"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

const instrumentationName = "github.com/ShumaKitayama/goort/adapters/otel"

// Options configures the opt-in OpenTelemetry adapter.
// Callers retain full ownership of their TracerProvider and MeterProvider lifecycles.
type Options struct {
	TracerProvider trace.TracerProvider
	MeterProvider  metric.MeterProvider
	Propagator     propagation.TextMapPropagator
}

// Adapter bridges GOort's standard-library Observer boundary to OpenTelemetry tracing and metrics.
type Adapter struct {
	tracer     trace.Tracer
	propagator propagation.TextMapPropagator
	metrics    *instruments
}

// New constructs an Adapter using the supplied providers (or global defaults if nil).
func New(opts Options) (*Adapter, error) {
	tp := opts.TracerProvider
	if tp == nil {
		tp = otel.GetTracerProvider()
	}
	mp := opts.MeterProvider
	if mp == nil {
		mp = otel.GetMeterProvider()
	}
	prop := opts.Propagator
	if prop == nil {
		prop = otel.GetTextMapPropagator()
	}

	inst, err := newInstruments(mp.Meter(instrumentationName))
	if err != nil {
		return nil, err
	}

	return &Adapter{
		tracer:     tp.Tracer(instrumentationName),
		propagator: prop,
		metrics:    inst,
	}, nil
}

// WrapHTTP extracts incoming W3C TraceContext headers before delegating to next.
func (a *Adapter) WrapHTTP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := a.propagator.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// Start implements goort.Observer using only bounded, non-sensitive metadata.
func (a *Adapter) Start(ctx context.Context, info goort.RequestInfo) (context.Context, func(goort.RequestResult)) {
	ctx, span := a.startSpan(ctx, info)
	endMetrics := a.recordStart(ctx, info)

	return ctx, func(res goort.RequestResult) {
		endMetrics(ctx, res)
		finishSpan(span, res)
	}
}
