package otel_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ShumaKitayama/goort"
	goortotel "github.com/ShumaKitayama/goort/adapters/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

const (
	tenantAlpha = "11111111-1111-4111-8111-111111111111"
	tenantBeta  = "22222222-2222-4222-8222-222222222222"
	productID   = "44444444-4444-4444-8444-444444444444"
	idempKey    = "33333333-3333-4333-8333-333333333333"
	tokenAlpha  = "Bearer alpha-create"
	tokenBeta   = "Bearer beta-create"
)

type testAuth struct{}

func (testAuth) Authenticate(r *http.Request) (goort.Identity, error) {
	switch r.Header.Get("Authorization") {
	case tokenAlpha:
		return goort.Identity{Principal: "user-alpha"}, nil
	case tokenBeta:
		return goort.Identity{Principal: "user-beta"}, nil
	default:
		return goort.Identity{}, errors.New("unauthorized")
	}
}

func (testAuth) AuthorizeAuth(context.Context, goort.Identity, string) error { return nil }
func (testAuth) AuthorizeTenant(_ context.Context, id goort.Identity, tenantID, _ string) error {
	if id.Principal == "user-alpha" && tenantID == tenantAlpha {
		return nil
	}
	return errors.New("forbidden")
}

type orderIn struct {
	Path struct {
		TenantID string `path:"tenantId" goort:"required,uuid"`
	}
	Headers struct {
		IdempotencyKey string `header:"Idempotency-Key" goort:"required,uuid"`
	}
	Body struct {
		ProductID    string                  `json:"productId" goort:"required,uuid"`
		Quantity     int32                   `json:"quantity" goort:"required,min=1,max=100"`
		AmountMicros int64                   `json:"amountMicros,string" goort:"required,min=1"`
		Note         *string                 `json:"note,omitzero"`
		ContactEmail goort.Sensitive[string] `json:"contactEmail" goort:"required,email"`
	}
}

type orderOut struct {
	OrderID      string `json:"orderId"`
	AmountMicros int64  `json:"amountMicros,string"`
	Status       string `json:"status"`
}

type healthOut struct {
	Status string `json:"status"`
}

type ctxKey struct{}

func newTestRig(t testing.TB, sampler sdktrace.Sampler, modOpts ...func(*goort.Options)) (*goortotel.Adapter, http.Handler, *tracetest.SpanRecorder, *sdkmetric.ManualReader) {
	t.Helper()
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithSpanProcessor(sr),
		sdktrace.WithSampler(sampler),
	)
	mr := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(mr))
	prop := propagation.TraceContext{}

	adapter, err := goortotel.New(goortotel.Options{
		TracerProvider: tp,
		MeterProvider:  mp,
		Propagator:     prop,
	})
	if err != nil {
		t.Fatal(err)
	}

	opts := goort.Options{
		Authenticator: testAuth{},
		Authorizer:    testAuth{},
		Observer:      adapter,
	}
	for _, fn := range modOpts {
		fn(&opts)
	}

	app, err := goort.New(opts,
		goort.PublicGet(goort.PublicSpec{
			ID:     "health.get",
			Path:   "/api/health",
			Status: http.StatusOK,
		}, func(context.Context, goort.NoInput) (healthOut, error) {
			return healthOut{Status: "ok"}, nil
		}),
		goort.TenantPost(goort.TenantSpec{
			ID:         "orders.create",
			Path:       "/api/tenants/{tenantId}/orders",
			Permission: "orders:create",
			Status:     http.StatusCreated,
		}, func(ctx goort.TenantContext, in orderIn) (orderOut, error) {
			if in.Body.Note != nil {
				switch {
				case strings.HasPrefix(*in.Body.Note, "err:"):
					return orderOut{}, fmt.Errorf("db failed: %s", *in.Body.Note)
				case strings.HasPrefix(*in.Body.Note, "panic:"):
					panic("boom: " + *in.Body.Note)
				}
			}
			return orderOut{
				OrderID:      "ord-001",
				AmountMicros: in.Body.AmountMicros,
				Status:       "CREATED",
			}, nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}

	// Wrap with WithContext middleware + W3C TraceContext extraction to test copy-resilience.
	handler := adapter.WrapHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r2 := r.WithContext(context.WithValue(r.Context(), ctxKey{}, "copied"))
		app.ServeHTTP(w, r2)
	}))
	return adapter, handler, sr, mr
}

func orderReq(body []byte, token string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/api/tenants/"+tenantAlpha+"/orders", bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", idempKey)
	return req
}

func TestGroupG_OTelSpansPropagationAndMetrics(t *testing.T) {
	_, handler, sr, mr := newTestRig(t, sdktrace.AlwaysSample())

	// 1. W3C TraceContext propagation + canonical route preservation across WithContext copy
	validBody := []byte(`{"productId":"` + productID + `","quantity":1,"amountMicros":"100","contactEmail":"a@b.test"}`)
	req := orderReq(validBody, tokenAlpha)
	const wantTraceID = "4bf92f3577b34da6a3ce929d0e0e4736"
	req.Header.Set("traceparent", "00-"+wantTraceID+"-00f067aa0ba902b7-01")

	outer := http.NewServeMux()
	outer.Handle("/api/", handler)
	rec := httptest.NewRecorder()
	outer.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d %s", rec.Code, rec.Body.String())
	}

	// 2. 404, 405, 403 outcomes
	outer.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/unknown/"+tenantAlpha, nil))
	outer.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/health", nil))
	outer.ServeHTTP(httptest.NewRecorder(), orderReq(validBody, tokenBeta))

	spans := sr.Ended()
	if len(spans) != 4 {
		t.Fatalf("want 4 spans, got %d", len(spans))
	}

	// Verify first span has propagated trace ID & canonical http.route (not raw tenantAlpha)
	s0 := spans[0]
	if s0.SpanContext().TraceID().String() != wantTraceID {
		t.Errorf("traceparent not propagated: got %s, want %s", s0.SpanContext().TraceID(), wantTraceID)
	}
	if s0.Name() != "POST /api/tenants/{tenantId}/orders" {
		t.Errorf("unexpected span name: %q", s0.Name())
	}
	assertAttr(t, s0.Attributes(), "http.route", "/api/tenants/{tenantId}/orders")
	assertAttr(t, s0.Attributes(), "goort.operation.id", "orders.create")

	// Verify 404/405 spans do not record raw URLs
	for _, sp := range spans[1:3] {
		for _, a := range sp.Attributes() {
			if strings.Contains(a.Value.AsString(), tenantAlpha) {
				t.Errorf("raw tenant ID leaked into span attribute %s=%s", a.Key, a.Value.AsString())
			}
		}
	}

	// Verify metrics collected
	var rm metricdata.ResourceMetrics
	if err := mr.Collect(t.Context(), &rm); err != nil {
		t.Fatal(err)
	}
	seenMetrics := map[string]bool{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			seenMetrics[m.Name] = true
		}
	}
	for _, want := range []string{"http.server.request.duration", "http.server.active_requests"} {
		if !seenMetrics[want] {
			t.Errorf("missing metric %q", want)
		}
	}
}

func TestGroupG_OTelOverloadAndSentinelProtection(t *testing.T) {
	const sentinelEmail = "sentinel.otel.999@example.test"
	const sentinelErr = "SENTINEL_OTEL_ERR_999"
	const sentinelPanic = "SENTINEL_OTEL_PANIC_999"

	_, handler, sr, mr := newTestRig(t, sdktrace.AlwaysSample(), func(o *goort.Options) {
		o.MaxWriteConcurrency = 1
	})

	cases := []struct {
		name  string
		body  string
		token string
		hdr   map[string]string
		code  int
	}{
		{"ok", `{"productId":"` + productID + `","quantity":1,"amountMicros":"100","contactEmail":"` + sentinelEmail + `"}`, tokenAlpha, nil, 201},
		{"bad_json", `{"productId":"` + sentinelEmail + `",`, tokenAlpha, nil, 400},
		{"validation_err", `{"productId":"` + productID + `","quantity":0,"amountMicros":"100","contactEmail":"` + sentinelEmail + `"}`, tokenAlpha, nil, 400},
		{"unauthenticated", `{"productId":"` + productID + `","quantity":1,"amountMicros":"100","contactEmail":"` + sentinelEmail + `"}`, "", nil, 401},
		{"forbidden", `{"productId":"` + productID + `","quantity":1,"amountMicros":"100","contactEmail":"` + sentinelEmail + `"}`, tokenBeta, nil, 403},
		{"handler_err", `{"productId":"` + productID + `","quantity":1,"amountMicros":"100","note":"err:` + sentinelErr + `","contactEmail":"` + sentinelEmail + `"}`, tokenAlpha, nil, 500},
		{"panic", `{"productId":"` + productID + `","quantity":1,"amountMicros":"100","note":"panic:` + sentinelPanic + `","contactEmail":"` + sentinelEmail + `"}`, tokenAlpha, nil, 500},
	}

	for _, tc := range cases {
		req := orderReq([]byte(tc.body), tc.token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.code {
			t.Fatalf("%s: expected %d, got %d (%s)", tc.name, tc.code, rec.Code, rec.Body.String())
		}
	}

	// Verify 5xx spans have Error status without raw error text, and zero sentinel leakage across all spans/metrics
	for _, sp := range sr.Ended() {
		if sp.Status().Code == codes.Error {
			if strings.Contains(sp.Status().Description, sentinelErr) || strings.Contains(sp.Status().Description, sentinelPanic) {
				t.Fatalf("sentinel leaked in span status description: %s", sp.Status().Description)
			}
		}
		for _, a := range sp.Attributes() {
			val := a.Value.AsString()
			for _, sec := range []string{sentinelEmail, sentinelErr, sentinelPanic, tokenAlpha, tokenBeta, tenantAlpha} {
				if strings.Contains(val, sec) {
					t.Fatalf("sensitive/high-cardinality value %q leaked in span attr %s=%s", sec, a.Key, val)
				}
			}
		}
		if len(sp.Events()) != 0 {
			t.Fatalf("unexpected span events: %+v", sp.Events())
		}
	}

	var rm metricdata.ResourceMetrics
	if err := mr.Collect(t.Context(), &rm); err != nil {
		t.Fatal(err)
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			raw := fmt.Sprintf("%+v", m.Data)
			for _, sec := range []string{sentinelEmail, sentinelErr, sentinelPanic, tokenAlpha, tenantAlpha} {
				if strings.Contains(raw, sec) {
					t.Fatalf("sensitive/high-cardinality value %q leaked in metric %s", sec, m.Name)
				}
			}
		}
	}
}

func TestGroupG_OTelOverloadMetric(t *testing.T) {
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
	mr := sdkmetric.NewManualReader()
	mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(mr))
	adapter, err := goortotel.New(goortotel.Options{TracerProvider: tp, MeterProvider: mp})
	if err != nil {
		t.Fatal(err)
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	app, err := goort.New(goort.Options{MaxWriteConcurrency: 1, Observer: adapter},
		goort.PublicPost(goort.PublicSpec{ID: "slow.post", Path: "/slow", Profile: goort.InteractiveWrite},
			func(context.Context, goort.NoInput) (healthOut, error) {
				entered <- struct{}{}
				<-release
				return healthOut{Status: "ok"}, nil
			}))
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	wg.Go(func() {
		app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/slow", nil))
	})
	<-entered
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/slow", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}
	close(release)
	wg.Wait()

	var rm metricdata.ResourceMetrics
	if err := mr.Collect(t.Context(), &rm); err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == "goort.server.overload.rejections" {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("expected goort.server.overload.rejections metric")
	}
}

func assertAttr(t *testing.T, attrs []attribute.KeyValue, key, want string) {
	t.Helper()
	for _, a := range attrs {
		if string(a.Key) == key {
			if a.Value.AsString() != want {
				t.Errorf("attr %s: got %q, want %q", key, a.Value.AsString(), want)
			}
			return
		}
	}
	t.Errorf("missing attr %s", key)
}

func BenchmarkCreateOrder_OTelAlwaysSample(b *testing.B) {
	_, handler, _, _ := newTestRig(b, sdktrace.AlwaysSample())
	body := []byte(`{"productId":"` + productID + `","quantity":2,"amountMicros":"9007199254740993","contactEmail":"buyer@example.test"}`)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		req := orderReq(body, tokenAlpha)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			b.Fatalf("unexpected status %d", rec.Code)
		}
	}
}

func BenchmarkCreateOrder_OTelNeverSample(b *testing.B) {
	_, handler, _, _ := newTestRig(b, sdktrace.NeverSample())
	body := []byte(`{"productId":"` + productID + `","quantity":2,"amountMicros":"9007199254740993","contactEmail":"buyer@example.test"}`)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		req := orderReq(body, tokenAlpha)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			b.Fatalf("unexpected status %d", rec.Code)
		}
	}
}

var _ = time.Second
