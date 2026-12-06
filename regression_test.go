package goort_test

import (
	"bytes"
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/internal/privacy"
)

const (
	tenantAlphaID = "11111111-1111-4111-8111-111111111111"
	tenantBetaID  = "22222222-2222-4222-8222-222222222222"
	productID     = "44444444-4444-4444-8444-444444444444"
	idempKey      = "33333333-3333-4333-8333-333333333333"

	tokenAlpha     = "Bearer alpha-create"
	tokenReadOnly  = "Bearer alpha-readonly"
	tokenBeta      = "Bearer beta-create"
	tokenAuthError = "Bearer provider-error"

	errOutOfStock goort.ErrorCode = "ORDER_OUT_OF_STOCK"
)

// §20 Canonical Regression Fixture DTOs
type HealthOutput struct {
	Status string `json:"status"`
}

type MeOutput struct {
	Subject string `json:"subject"`
}

type CreateOrderInput struct {
	Path struct {
		TenantID string `path:"tenantId" goort:"required,uuid"`
	}
	Query struct {
		DryRun bool `query:"dryRun"`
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

type CreateOrderOutput struct {
	OrderID      string `json:"orderId"`
	AmountMicros int64  `json:"amountMicros,string"`
	Status       string `json:"status"`
}

type testCounters struct {
	AuthCalls    atomic.Int64
	AuthzCalls   atomic.Int64
	DecodeCalls  atomic.Int64
	HandlerCalls atomic.Int64
	SideEffects  atomic.Int64
}

func (c *testCounters) reset() {
	c.AuthCalls.Store(0)
	c.AuthzCalls.Store(0)
	c.DecodeCalls.Store(0)
	c.HandlerCalls.Store(0)
	c.SideEffects.Store(0)
}

type mockAuth struct {
	cnt *testCounters
}

func (m *mockAuth) Authenticate(r *http.Request) (goort.Identity, error) {
	if m.cnt != nil {
		m.cnt.AuthCalls.Add(1)
	}
	switch r.Header.Get("Authorization") {
	case tokenAlpha:
		return goort.Identity{Principal: "user-alpha"}, nil
	case tokenReadOnly:
		return goort.Identity{Principal: "user-readonly"}, nil
	case tokenBeta:
		return goort.Identity{Principal: "user-beta"}, nil
	case tokenAuthError:
		return goort.Identity{}, errors.New("idp connection refused")
	default:
		return goort.Identity{}, errors.New("missing or invalid token")
	}
}

func (m *mockAuth) AuthorizeAuth(_ context.Context, id goort.Identity, permission string) error {
	if m.cnt != nil {
		m.cnt.AuthzCalls.Add(1)
	}
	if permission == "" {
		return nil
	}
	if id.Principal == "user-alpha" && permission == "orders:create" {
		return nil
	}
	return errors.New("forbidden")
}

func (m *mockAuth) AuthorizeTenant(_ context.Context, id goort.Identity, tenantID, permission string) error {
	if m.cnt != nil {
		m.cnt.AuthzCalls.Add(1)
	}
	if id.Principal == "user-alpha" && tenantID == tenantAlphaID && permission == "orders:create" {
		return nil
	}
	if id.Principal == "user-beta" && tenantID == tenantBetaID && permission == "orders:create" {
		return nil
	}
	return errors.New("tenant forbidden")
}

func newCanonicalApp(t testing.TB, optsModify ...func(*goort.Options)) (*goort.App, *testCounters) {
	t.Helper()
	cnt := &testCounters{}
	auth := &mockAuth{cnt: cnt}
	opts := goort.Options{
		Authenticator: auth,
		Authorizer:    auth,
		OnDecode: func() {
			cnt.DecodeCalls.Add(1)
		},
	}
	for _, fn := range optsModify {
		fn(&opts)
	}

	app, err := goort.New(opts,
		goort.PublicGet(goort.PublicSpec{
			ID:      "health.get",
			Path:    "/api/health",
			Profile: goort.InteractiveRead,
			Status:  http.StatusOK,
		}, func(ctx context.Context, _ goort.NoInput) (HealthOutput, error) {
			cnt.HandlerCalls.Add(1)
			return HealthOutput{Status: "ok"}, nil
		}),
		goort.AuthGet(goort.AuthSpec{
			ID:      "users.me",
			Path:    "/api/me",
			Profile: goort.InteractiveRead,
			Status:  http.StatusOK,
		}, func(ctx goort.AuthContext, _ goort.NoInput) (MeOutput, error) {
			cnt.HandlerCalls.Add(1)
			return MeOutput{Subject: ctx.Principal()}, nil
		}),
		goort.TenantPost(goort.TenantSpec{
			ID:         "orders.create",
			Path:       "/api/tenants/{tenantId}/orders",
			Permission: "orders:create",
			Profile:    goort.InteractiveWrite,
			Status:     http.StatusCreated,
			Errors: []goort.ErrorSpec{
				{
					Code:   errOutOfStock,
					Status: http.StatusConflict,
					Type:   "https://example.com/problems/out-of-stock",
					Title:  "Product is out of stock",
				},
			},
		}, func(ctx goort.TenantContext, in CreateOrderInput) (CreateOrderOutput, error) {
			cnt.HandlerCalls.Add(1)
			if !ctx.Valid() || ctx.TenantID() != in.Path.TenantID {
				return CreateOrderOutput{}, errors.New("tenant mismatch")
			}
			if in.Body.Note != nil {
				note := *in.Body.Note
				switch {
				case note == "trigger:out_of_stock":
					return CreateOrderOutput{}, fmt.Errorf("wrapped: %w", goort.Fail(errOutOfStock))
				case strings.HasPrefix(note, "trigger:error:"):
					return CreateOrderOutput{}, fmt.Errorf("db error: %s", strings.TrimPrefix(note, "trigger:error:"))
				case strings.HasPrefix(note, "trigger:panic:"):
					panic("panic: " + strings.TrimPrefix(note, "trigger:panic:"))
				case note == "trigger:slow":
					<-ctx.Done()
					return CreateOrderOutput{}, ctx.Err()
				}
			}
			if !in.Query.DryRun {
				cnt.SideEffects.Add(1)
			}
			status := "CREATED"
			if in.Query.DryRun {
				status = "DRY_RUN"
			}
			return CreateOrderOutput{
				OrderID:      "ord-001",
				AmountMicros: in.Body.AmountMicros,
				Status:       status,
			}, nil
		}),
	)
	if err != nil {
		t.Fatalf("goort.New: %v", err)
	}
	return app, cnt
}

func doOrderReq(h http.Handler, body []byte, query string, headers map[string][]string) *httptest.ResponseRecorder {
	target := "/api/tenants/" + tenantAlphaID + "/orders"
	if query != "" {
		target += "?" + query
	}
	req := httptest.NewRequest(http.MethodPost, target, bytes.NewReader(body))
	req.Header.Set("Authorization", tokenAlpha)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", idempKey)
	for k, vals := range headers {
		req.Header.Del(k)
		for _, v := range vals {
			req.Header.Add(k, v)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestGroupC_JSONStrictness(t *testing.T) {
	app, cnt := newCanonicalApp(t)

	invalid := []struct {
		name string
		body []byte
	}{
		{"duplicate_key", []byte(`{"productId":"` + productID + `","quantity":1,"quantity":2,"amountMicros":"100","contactEmail":"a@b.test"}`)},
		{"invalid_utf8", []byte("{\"productId\":\"" + productID + "\",\"quantity\":1,\"amountMicros\":\"100\",\"contactEmail\":\"a@b.test\",\"note\":\"\xff\xfe\"}")},
		{"unknown_field", []byte(`{"productId":"` + productID + `","quantity":1,"amountMicros":"100","contactEmail":"a@b.test","extra":"x"}`)},
		{"case_mismatch", []byte(`{"productId":"` + productID + `","Quantity":1,"amountMicros":"100","contactEmail":"a@b.test"}`)},
		{"multiple_values", []byte(`{"productId":"` + productID + `","quantity":1,"amountMicros":"100","contactEmail":"a@b.test"}{"quantity":2}`)},
		{"trailing_garbage", []byte(`{"productId":"` + productID + `","quantity":1,"amountMicros":"100","contactEmail":"a@b.test"} trailing`)},
		{"type_mismatch", []byte(`{"productId":"` + productID + `","quantity":"one","amountMicros":"100","contactEmail":"a@b.test"}`)},
		{"non_pointer_null", []byte(`{"productId":null,"quantity":1,"amountMicros":"100","contactEmail":"a@b.test"}`)},
		{"missing_required", []byte(`{"productId":"` + productID + `","amountMicros":"100","contactEmail":"a@b.test"}`)},
		{"int64_numeric_literal", []byte(`{"productId":"` + productID + `","quantity":1,"amountMicros":100,"contactEmail":"a@b.test"}`)},
		{"int64_overflow", []byte(`{"productId":"` + productID + `","quantity":1,"amountMicros":"9223372036854775808","contactEmail":"a@b.test"}`)},
	}

	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			cnt.reset()
			rec := doOrderReq(app, tc.body, "", nil)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d (%s)", rec.Code, rec.Body.String())
			}
			if cnt.HandlerCalls.Load() != 0 {
				t.Fatalf("handler must not execute on invalid JSON")
			}
		})
	}

	t.Run("int64_precision_values", func(t *testing.T) {
		for _, val := range []string{"9007199254740993", "9223372036854775807"} {
			body := []byte(`{"productId":"` + productID + `","quantity":2,"amountMicros":"` + val + `","contactEmail":"a@b.test"}`)
			rec := doOrderReq(app, body, "", nil)
			if rec.Code != http.StatusCreated {
				t.Fatalf("amountMicros=%s: expected 201, got %d (%s)", val, rec.Code, rec.Body.String())
			}
			var out map[string]any
			if err := jsonv2.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				t.Fatal(err)
			}
			if out["amountMicros"] != val {
				t.Fatalf("expected %s, got %#v", val, out["amountMicros"])
			}
		}
	})

	t.Run("zero_value_presence_and_nested_array_null", func(t *testing.T) {
		type child struct {
			V string `json:"v" goort:"required"`
		}
		type zeroInput struct {
			Body struct {
				Flag  bool     `json:"flag" goort:"required"`
				Count int32    `json:"count" goort:"required"`
				Text  string   `json:"text" goort:"required"`
				Tags  []string `json:"tags" goort:"required"`
				Child child    `json:"child" goort:"required"`
				Score float64  `json:"score"`
			}
		}
		app2, err := goort.New(goort.Options{}, goort.PublicPost(goort.PublicSpec{
			ID:     "zero.test",
			Path:   "/zero",
			Status: http.StatusOK,
		}, func(_ context.Context, in zeroInput) (HealthOutput, error) {
			return HealthOutput{Status: "ok"}, nil
		}))
		if err != nil {
			t.Fatal(err)
		}

		// Zero values present -> accepted
		okReq := httptest.NewRequest(http.MethodPost, "/zero", bytes.NewReader([]byte(`{"flag":false,"count":0,"text":"","tags":["a"],"child":{"v":""},"score":1.5}`)))
		okReq.Header.Set("Content-Type", "application/json")
		okRec := httptest.NewRecorder()
		app2.ServeHTTP(okRec, okReq)
		if okRec.Code != http.StatusOK {
			t.Fatalf("expected zero values to be accepted, got %d (%s)", okRec.Code, okRec.Body.String())
		}

		// Null element in []string -> rejected
		nullElemReq := httptest.NewRequest(http.MethodPost, "/zero", bytes.NewReader([]byte(`{"flag":false,"count":0,"text":"","tags":[null],"child":{"v":""}}`)))
		nullElemReq.Header.Set("Content-Type", "application/json")
		nullElemRec := httptest.NewRecorder()
		app2.ServeHTTP(nullElemRec, nullElemReq)
		if nullElemRec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 on null array element, got %d", nullElemRec.Code)
		}
	})

	t.Run("output_rejects_NaN_Inf", func(t *testing.T) {
		type floatOut struct {
			Val float64 `json:"val"`
		}
		app3, err := goort.New(goort.Options{}, goort.PublicGet(goort.PublicSpec{
			ID:     "float.nan",
			Path:   "/nan",
			Status: http.StatusOK,
		}, func(_ context.Context, _ goort.NoInput) (floatOut, error) {
			return floatOut{Val: math.NaN()}, nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		app3.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/nan", nil))
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("expected 500 on NaN output, got %d", rec.Code)
		}
	})
}

func TestGroupD_InputIsolation(t *testing.T) {
	app, cnt := newCanonicalApp(t)

	t.Run("body_cannot_override_path_or_header", func(t *testing.T) {
		cnt.reset()
		body := []byte(`{"tenantId":"` + tenantBetaID + `","Idempotency-Key":"99999999-9999-4999-8999-999999999999","productId":"` + productID + `","quantity":1,"amountMicros":"100","contactEmail":"a@b.test"}`)
		rec := doOrderReq(app, body, "", nil)
		if rec.Code != http.StatusBadRequest || cnt.HandlerCalls.Load() != 0 {
			t.Fatalf("expected 400 and 0 handler calls, got %d (%d calls)", rec.Code, cnt.HandlerCalls.Load())
		}
	})

	t.Run("multi_value_query_and_header_rejected", func(t *testing.T) {
		body := []byte(`{"productId":"` + productID + `","quantity":1,"amountMicros":"100","contactEmail":"a@b.test"}`)
		qRec := doOrderReq(app, body, "dryRun=true&dryRun=false", nil)
		if qRec.Code != http.StatusBadRequest || !strings.Contains(qRec.Body.String(), goort.CodeAmbiguousInput) {
			t.Fatalf("expected 400 AMBIGUOUS_INPUT for multi-value query, got %d (%s)", qRec.Code, qRec.Body.String())
		}
		hRec := doOrderReq(app, body, "", map[string][]string{"Idempotency-Key": {idempKey, productID}})
		if hRec.Code != http.StatusBadRequest || !strings.Contains(hRec.Body.String(), goort.CodeAmbiguousInput) {
			t.Fatalf("expected 400 AMBIGUOUS_INPUT for multi-value header, got %d (%s)", hRec.Code, hRec.Body.String())
		}
	})

	t.Run("no_body_route_rejects_body_and_get_body_decl_rejected", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/health", strings.NewReader(`{"x":1}`))
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 on GET with body, got %d", rec.Code)
		}

		type badGetIn struct {
			Body struct {
				X string `json:"x"`
			}
		}
		if _, err := goort.New(goort.Options{}, goort.PublicGet(goort.PublicSpec{ID: "bad.get", Path: "/bad"}, func(_ context.Context, _ badGetIn) (HealthOutput, error) {
			return HealthOutput{Status: "ok"}, nil
		})); err == nil {
			t.Fatal("expected startup error for GET route declaring Body")
		}
	})

	t.Run("content_type_415", func(t *testing.T) {
		body := []byte(`{"productId":"` + productID + `","quantity":1,"amountMicros":"100","contactEmail":"a@b.test"}`)
		rec := doOrderReq(app, body, "", map[string][]string{"Content-Type": {"text/plain"}})
		if rec.Code != http.StatusUnsupportedMediaType {
			t.Fatalf("expected 415, got %d", rec.Code)
		}
	})
}

func TestGroupE_AuthorizationAndContextTrust(t *testing.T) {
	app, cnt := newCanonicalApp(t)
	body := []byte(`{"productId":"` + productID + `","quantity":1,"amountMicros":"100","contactEmail":"a@b.test"}`)

	cases := []struct {
		name      string
		token     string
		wantCode  int
		wantAuth  int64
		wantAuthz int64
	}{
		{"unauthenticated", "", http.StatusUnauthorized, 1, 0},
		{"provider_error_fail_closed", tokenAuthError, http.StatusUnauthorized, 1, 0},
		{"insufficient_permission", tokenReadOnly, http.StatusForbidden, 1, 1},
		{"wrong_tenant", tokenBeta, http.StatusForbidden, 1, 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cnt.reset()
			rec := doOrderReq(app, body, "", map[string][]string{"Authorization": {tc.token}})
			if rec.Code != tc.wantCode {
				t.Fatalf("expected %d, got %d (%s)", tc.wantCode, rec.Code, rec.Body.String())
			}
			if tc.wantCode == http.StatusUnauthorized && rec.Header().Get("WWW-Authenticate") == "" {
				t.Fatal("expected WWW-Authenticate header on 401")
			}
			if cnt.AuthCalls.Load() != tc.wantAuth || cnt.AuthzCalls.Load() != tc.wantAuthz {
				t.Fatalf("auth/authz mismatch: auth=%d authz=%d", cnt.AuthCalls.Load(), cnt.AuthzCalls.Load())
			}
			if cnt.DecodeCalls.Load() != 0 || cnt.HandlerCalls.Load() != 0 || cnt.SideEffects.Load() != 0 {
				t.Fatalf("pre-authz boundary violated: decode=%d handler=%d sideEffects=%d", cnt.DecodeCalls.Load(), cnt.HandlerCalls.Load(), cnt.SideEffects.Load())
			}
		})
	}

	t.Run("zero_value_contexts_invalid", func(t *testing.T) {
		var zAuth goort.AuthContext
		var zTenant goort.TenantContext
		if zAuth.Valid() || zTenant.Valid() || zAuth.Principal() != "" || zTenant.TenantID() != "" {
			t.Fatal("zero-value contexts must be invalid")
		}
	})

	t.Run("missing_provider_rejected_at_startup", func(t *testing.T) {
		if _, err := goort.New(goort.Options{}, goort.AuthGet(goort.AuthSpec{ID: "me.get", Path: "/me"}, func(_ goort.AuthContext, _ goort.NoInput) (MeOutput, error) {
			return MeOutput{}, nil
		})); err == nil {
			t.Fatal("expected error when Authenticator missing for AuthGet")
		}
	})
}

type nestedSensitiveParent struct {
	Public     string
	unexported privacy.Sensitive[string]
	Exported   privacy.Sensitive[string]
}

func TestGroupF_PrivacyAndErrors(t *testing.T) {
	app, _ := newCanonicalApp(t)
	const (
		validSentinel   = "sentinel.secret.999@example.test"
		invalidSentinel = "SENTINEL_INVALID_EMAIL_999"
		errSentinel     = "SENTINEL_ERR_999"
		panicSentinel   = "SENTINEL_PANIC_999"
	)

	// 1. Valid sentinel
	rec1 := doOrderReq(app, []byte(`{"productId":"`+productID+`","quantity":1,"amountMicros":"100","contactEmail":"`+validSentinel+`"}`), "", nil)
	if rec1.Code != http.StatusCreated || strings.Contains(rec1.Body.String(), validSentinel) {
		t.Fatalf("case 1 failed: %d %s", rec1.Code, rec1.Body.String())
	}
	// 2. Invalid email sentinel
	rec2 := doOrderReq(app, []byte(`{"productId":"`+productID+`","quantity":1,"amountMicros":"100","contactEmail":"`+invalidSentinel+`"}`), "", nil)
	if rec2.Code != http.StatusBadRequest || strings.Contains(rec2.Body.String(), invalidSentinel) {
		t.Fatalf("case 2 failed or leaked: %d %s", rec2.Code, rec2.Body.String())
	}
	// 3. Valid sentinel + invalid quantity
	rec3 := doOrderReq(app, []byte(`{"productId":"`+productID+`","quantity":0,"amountMicros":"100","contactEmail":"`+validSentinel+`"}`), "", nil)
	if rec3.Code != http.StatusBadRequest || strings.Contains(rec3.Body.String(), validSentinel) {
		t.Fatalf("case 3 failed or leaked: %d %s", rec3.Code, rec3.Body.String())
	}
	// 4. Internal error with sentinel -> masked 500
	rec4 := doOrderReq(app, []byte(`{"productId":"`+productID+`","quantity":1,"amountMicros":"100","note":"trigger:error:`+errSentinel+`","contactEmail":"`+validSentinel+`"}`), "", nil)
	if rec4.Code != http.StatusInternalServerError || strings.Contains(rec4.Body.String(), errSentinel) || strings.Contains(rec4.Body.String(), validSentinel) {
		t.Fatalf("case 4 failed or leaked: %d %s", rec4.Code, rec4.Body.String())
	}
	// 5. Panic with sentinel -> masked 500
	rec5 := doOrderReq(app, []byte(`{"productId":"`+productID+`","quantity":1,"amountMicros":"100","note":"trigger:panic:`+panicSentinel+`","contactEmail":"`+validSentinel+`"}`), "", nil)
	if rec5.Code != http.StatusInternalServerError || strings.Contains(rec5.Body.String(), panicSentinel) || strings.Contains(rec5.Body.String(), validSentinel) {
		t.Fatalf("case 5 failed or leaked: %d %s", rec5.Code, rec5.Body.String())
	}
	// Declared 409 error
	rec409 := doOrderReq(app, []byte(`{"productId":"`+productID+`","quantity":1,"amountMicros":"100","note":"trigger:out_of_stock","contactEmail":"`+validSentinel+`"}`), "", nil)
	if rec409.Code != http.StatusConflict || !strings.Contains(rec409.Body.String(), string(errOutOfStock)) {
		t.Fatalf("expected 409 ORDER_OUT_OF_STOCK, got %d %s", rec409.Code, rec409.Body.String())
	}

	// Known Limitation (P0a §16.3): Observe unexported Sensitive field fmt leak without hiding it.
	parent := nestedSensitiveParent{
		Public:     "alice",
		unexported: privacy.FromTrustedString(validSentinel),
		Exported:   privacy.FromTrustedString(validSentinel),
	}
	// P0b: the P0a known limitation (unexported field fmt leak) must now be fixed.
	for _, verb := range []string{"%v", "%+v", "%#v"} {
		if out := fmt.Sprintf(verb, parent); strings.Contains(out, validSentinel) {
			t.Fatalf("P0b regression: unexported Sensitive field leaked via %s: %s", verb, out)
		}
	}
}

func TestGroupG_SREAndHTTP(t *testing.T) {
	t.Run("503_and_permit_release", func(t *testing.T) {
		app, _ := newCanonicalApp(t, func(o *goort.Options) {
			o.MaxConcurrency = 1
			o.Deadline = 2 * time.Second
		})
		slowBody := []byte(`{"productId":"` + productID + `","quantity":1,"amountMicros":"100","note":"trigger:slow","contactEmail":"a@b.test"}`)
		fastBody := []byte(`{"productId":"` + productID + `","quantity":1,"amountMicros":"100","contactEmail":"a@b.test"}`)

		inFlight := make(chan struct{})
		release := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			ctx, cancel := context.WithCancel(t.Context())
			go func() {
				<-release
				cancel()
			}()
			req := httptest.NewRequest(http.MethodPost, "/api/tenants/"+tenantAlphaID+"/orders", bytes.NewReader(slowBody)).WithContext(ctx)
			req.Header.Set("Authorization", tokenAlpha)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", idempKey)
			close(inFlight)
			app.ServeHTTP(httptest.NewRecorder(), req)
		}()

		<-inFlight
		var got503 bool
		for range 100 {
			if rec := doOrderReq(app, fastBody, "", nil); rec.Code == http.StatusServiceUnavailable {
				got503 = true
				break
			}
			time.Sleep(2 * time.Millisecond)
		}
		if !got503 {
			t.Fatal("expected 503 OVERLOADED when concurrency limit reached")
		}
		close(release)
		<-done

		if rec := doOrderReq(app, fastBody, "", nil); rec.Code != http.StatusCreated {
			t.Fatalf("expected 201 after permit release, got %d", rec.Code)
		}
	})

	t.Run("413_chunked_unknown_content_length", func(t *testing.T) {
		app, _ := newCanonicalApp(t, func(o *goort.Options) { o.MaxBodyBytes = 64 })
		pr, pw := io.Pipe()
		go func() {
			_, _ = pw.Write([]byte(`{"productId":"` + productID + `","quantity":1,"amountMicros":"100","note":"` + strings.Repeat("a", 200) + `","contactEmail":"a@b.test"}`))
			_ = pw.Close()
		}()
		req := httptest.NewRequest(http.MethodPost, "/api/tenants/"+tenantAlphaID+"/orders", pr)
		req.ContentLength = -1 // unknown Content-Length (chunked simulation)
		req.Header.Set("Authorization", tokenAlpha)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", idempKey)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Fatalf("expected 413, got %d", rec.Code)
		}
	})

	t.Run("cooperative_cancellation_synctest", func(t *testing.T) {
		app, _ := newCanonicalApp(t, func(o *goort.Options) { o.Deadline = 50 * time.Millisecond })
		synctest.Test(t, func(t *testing.T) {
			slowBody := []byte(`{"productId":"` + productID + `","quantity":1,"amountMicros":"100","note":"trigger:slow","contactEmail":"a@b.test"}`)
			rec := doOrderReq(app, slowBody, "", nil)
			if rec.Code != http.StatusGatewayTimeout {
				t.Fatalf("expected 504, got %d (%s)", rec.Code, rec.Body.String())
			}
		})
	})

	t.Run("HEAD_204_404_405_Allow_mount", func(t *testing.T) {
		app, err := goort.New(goort.Options{},
			goort.PublicGet(goort.PublicSpec{ID: "health.get", Path: "/api/health"}, func(_ context.Context, _ goort.NoInput) (HealthOutput, error) {
				return HealthOutput{Status: "ok"}, nil
			}),
			goort.PublicDelete(goort.PublicSpec{ID: "item.delete", Path: "/api/items/{id}", Status: http.StatusNoContent}, func(_ context.Context, _ struct {
				Path struct {
					ID string `path:"id" goort:"required"`
				}
			}) (goort.NoContent, error) {
				return goort.NoContent{}, nil
			}),
		)
		if err != nil {
			t.Fatal(err)
		}

		// HEAD on GET route -> 200 with empty body
		headRec := httptest.NewRecorder()
		app.ServeHTTP(headRec, httptest.NewRequest(http.MethodHead, "/api/health", nil))
		if headRec.Code != http.StatusOK || headRec.Body.Len() != 0 {
			t.Fatalf("HEAD /api/health: code=%d body=%q", headRec.Code, headRec.Body.String())
		}

		// 204 NoContent -> empty body
		delRec := httptest.NewRecorder()
		app.ServeHTTP(delRec, httptest.NewRequest(http.MethodDelete, "/api/items/123", nil))
		if delRec.Code != http.StatusNoContent || delRec.Body.Len() != 0 {
			t.Fatalf("DELETE 204: code=%d body=%q", delRec.Code, delRec.Body.String())
		}

		// 404 Problem Details
		nfRec := httptest.NewRecorder()
		app.ServeHTTP(nfRec, httptest.NewRequest(http.MethodGet, "/api/missing", nil))
		if nfRec.Code != http.StatusNotFound || !strings.Contains(nfRec.Header().Get("Content-Type"), "application/problem+json") {
			t.Fatalf("404: code=%d ct=%s", nfRec.Code, nfRec.Header().Get("Content-Type"))
		}

		// 405 Problem Details + Allow header
		mnaRec := httptest.NewRecorder()
		app.ServeHTTP(mnaRec, httptest.NewRequest(http.MethodPost, "/api/health", nil))
		if mnaRec.Code != http.StatusMethodNotAllowed || mnaRec.Header().Get("Allow") == "" {
			t.Fatalf("405: code=%d allow=%q", mnaRec.Code, mnaRec.Header().Get("Allow"))
		}

		// Mount on outer ServeMux
		outer := http.NewServeMux()
		outer.Handle("/api/", app)
		mRec := httptest.NewRecorder()
		outer.ServeHTTP(mRec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
		if mRec.Code != http.StatusOK {
			t.Fatalf("outer mount expected 200, got %d", mRec.Code)
		}
	})
}

func TestGroupH_ConcurrencyAndRace(t *testing.T) {
	app, _ := newCanonicalApp(t)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			body := []byte(fmt.Sprintf(`{"productId":"%s","quantity":%d,"amountMicros":"9007199254740993","contactEmail":"u%d@example.test"}`, productID, (i%10)+1, i))
			rec := doOrderReq(app, body, "", nil)
			if rec.Code != http.StatusCreated {
				t.Errorf("worker %d: expected 201, got %d", i, rec.Code)
			}
		})
		wg.Go(func() {
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
			if rec.Code != http.StatusOK {
				t.Errorf("health worker %d: expected 200, got %d", i, rec.Code)
			}
		})
	}
	wg.Wait()
}

func BenchmarkHealth(b *testing.B) {
	app, _ := newCanonicalApp(b)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("unexpected status %d", rec.Code)
		}
	}
}

func BenchmarkCreateOrder(b *testing.B) {
	app, _ := newCanonicalApp(b)
	body := []byte(`{"productId":"` + productID + `","quantity":2,"amountMicros":"9007199254740993","contactEmail":"buyer@example.test"}`)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		req := httptest.NewRequest(http.MethodPost, "/api/tenants/"+tenantAlphaID+"/orders", bytes.NewReader(body))
		req.Header.Set("Authorization", tokenAlpha)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", idempKey)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			b.Fatalf("unexpected status %d: %s", rec.Code, rec.Body.String())
		}
	}
}
