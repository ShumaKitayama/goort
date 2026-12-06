package otel

import (
	"context"

	"github.com/ShumaKitayama/goort"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/trace"
)

func (a *Adapter) startSpan(ctx context.Context, info goort.RequestInfo) (context.Context, trace.Span) {
	spanName := info.Method
	if info.RoutePattern != "" {
		spanName = info.Method + " " + info.RoutePattern
	}

	attrs := make([]attribute.KeyValue, 0, 4)
	attrs = append(attrs, semconv.HTTPRequestMethodKey.String(info.Method))
	if info.RoutePattern != "" {
		attrs = append(attrs, semconv.HTTPRouteKey.String(info.RoutePattern))
	}
	if info.OperationID != "" {
		attrs = append(attrs, attribute.String("goort.operation.id", info.OperationID))
	}
	if info.Profile != "" {
		attrs = append(attrs, attribute.String("goort.profile", info.Profile))
	}

	return a.tracer.Start(ctx, spanName,
		trace.WithSpanKind(trace.SpanKindServer),
		trace.WithAttributes(attrs...),
	)
}

func finishSpan(span trace.Span, res goort.RequestResult) {
	span.SetAttributes(semconv.HTTPResponseStatusCodeKey.Int(res.Status))
	if res.ErrorCode != "" {
		span.SetAttributes(semconv.ErrorTypeKey.String(res.ErrorCode))
	}
	if res.Status >= 500 {
		// Server-side error per HTTP semconv; description uses only fixed ErrorCode, never raw errors.
		span.SetStatus(codes.Error, res.ErrorCode)
	}
	span.End()
}
