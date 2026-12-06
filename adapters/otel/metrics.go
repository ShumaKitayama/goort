package otel

import (
	"context"

	"github.com/ShumaKitayama/goort"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
)

type instruments struct {
	reqDuration  metric.Float64Histogram
	activeReqs   metric.Int64UpDownCounter
	overloadRejs metric.Int64Counter
}

func newInstruments(m metric.Meter) (*instruments, error) {
	dur, err := m.Float64Histogram(
		"http.server.request.duration",
		metric.WithDescription("Duration of HTTP server requests."),
		metric.WithUnit("s"),
	)
	if err != nil {
		return nil, err
	}
	active, err := m.Int64UpDownCounter(
		"http.server.active_requests",
		metric.WithDescription("Number of active HTTP server requests."),
		metric.WithUnit("{request}"),
	)
	if err != nil {
		return nil, err
	}
	overload, err := m.Int64Counter(
		"goort.server.overload.rejections",
		metric.WithDescription("Number of requests rejected by concurrency limiters."),
		metric.WithUnit("{request}"),
	)
	if err != nil {
		return nil, err
	}
	return &instruments{
		reqDuration:  dur,
		activeReqs:   active,
		overloadRejs: overload,
	}, nil
}

func (a *Adapter) recordStart(ctx context.Context, info goort.RequestInfo) func(context.Context, goort.RequestResult) {
	baseAttrs := make([]attribute.KeyValue, 0, 3)
	baseAttrs = append(baseAttrs, semconv.HTTPRequestMethodKey.String(info.Method))
	if info.RoutePattern != "" {
		baseAttrs = append(baseAttrs, semconv.HTTPRouteKey.String(info.RoutePattern))
	}
	if info.OperationID != "" {
		baseAttrs = append(baseAttrs, attribute.String("goort.operation.id", info.OperationID))
	}
	activeOpt := metric.WithAttributes(baseAttrs...)
	a.metrics.activeReqs.Add(ctx, 1, activeOpt)

	return func(endCtx context.Context, res goort.RequestResult) {
		a.metrics.activeReqs.Add(endCtx, -1, activeOpt)

		endAttrs := make([]attribute.KeyValue, 0, len(baseAttrs)+1)
		endAttrs = append(endAttrs, baseAttrs...)
		endAttrs = append(endAttrs, semconv.HTTPResponseStatusCodeKey.Int(res.Status))
		a.metrics.reqDuration.Record(endCtx, res.Duration.Seconds(), metric.WithAttributes(endAttrs...))

		if res.Overloaded {
			a.metrics.overloadRejs.Add(endCtx, 1, activeOpt)
		}
	}
}
