package goort_test

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ShumaKitayama/goort"
)

// ---------- Group C: Authorization trust ----------

type rolesAuth struct {
	mu    sync.Mutex
	roles []string
}

func (a *rolesAuth) Authenticate(r *http.Request) (goort.Identity, error) {
	if r.Header.Get("Authorization") != tokenAlpha {
		return goort.Identity{}, errors.New("no")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return goort.Identity{Principal: "user-alpha", Roles: a.roles}, nil
}
func (a *rolesAuth) AuthorizeAuth(context.Context, goort.Identity, string) error { return nil }
func (a *rolesAuth) AuthorizeTenant(_ context.Context, _ goort.Identity, tenantID, _ string) error {
	if tenantID == tenantAlphaID {
		return nil
	}
	return errors.New("no")
}

type tenantIn struct {
	Path struct {
		TenantID string `path:"tenantId" goort:"required,uuid"`
	}
}

func TestGroupC_ContextLifecycleAndScope(t *testing.T) {
	auth := &rolesAuth{roles: []string{"admin", "dev"}}
	var capturedTenant goort.TenantContext
	var capturedAuth goort.AuthContext
	var inReq struct {
		verifyOK, verifyWrongOp, verifyWrongTenant, verifyWrongPerm error
		roleCopyIsolated, forgeryIsTenantCtx                        bool
		cancelledInvalid                                            bool
	}
	cancelReq := make(chan context.CancelFunc, 1)

	app, err := goort.New(goort.Options{Authenticator: auth, Authorizer: auth},
		goort.TenantGet(goort.TenantSpec{ID: "scope.get", Path: "/t/{tenantId}/scope", Permission: "p:read"},
			func(ctx goort.TenantContext, in tenantIn) (HealthOutput, error) {
				capturedTenant = ctx
				inReq.verifyOK = ctx.Verify("scope.get", tenantAlphaID, "p:read")
				inReq.verifyWrongOp = ctx.Verify("other.op", tenantAlphaID, "p:read")
				inReq.verifyWrongTenant = ctx.Verify("scope.get", tenantBetaID, "p:read")
				inReq.verifyWrongPerm = ctx.Verify("scope.get", tenantAlphaID, "p:write")
				r := ctx.Roles()
				r[0] = "TAMPERED"
				inReq.roleCopyIsolated = ctx.Roles()[0] == "admin"
				var derived context.Context = context.WithValue(ctx, struct{ k string }{"k"}, "v")
				_, inReq.forgeryIsTenantCtx = derived.(goort.TenantContext)
				return HealthOutput{Status: "ok"}, nil
			}),
		goort.AuthGet(goort.AuthSpec{ID: "me.scope", Path: "/me-scope"},
			func(ctx goort.AuthContext, _ goort.NoInput) (HealthOutput, error) {
				capturedAuth = ctx
				(<-cancelReq)()
				inReq.cancelledInvalid = !ctx.Valid() && ctx.Principal() == ""
				return HealthOutput{Status: "ok"}, nil
			}),
	)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/t/"+tenantAlphaID+"/scope", nil)
	req.Header.Set("Authorization", tokenAlpha)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", rec.Code, rec.Body.String())
	}
	if inReq.verifyOK != nil {
		t.Errorf("Verify in-scope failed: %v", inReq.verifyOK)
	}
	for name, e := range map[string]error{"op": inReq.verifyWrongOp, "tenant": inReq.verifyWrongTenant, "perm": inReq.verifyWrongPerm} {
		if !errors.Is(e, goort.ErrContextScopeMismatch) {
			t.Errorf("wrong %s must yield ErrContextScopeMismatch, got %v", name, e)
		}
	}
	if !inReq.roleCopyIsolated {
		t.Error("Roles() must return a defensive copy")
	}
	if inReq.forgeryIsTenantCtx {
		t.Error("context.WithValue must not yield a TenantContext")
	}

	// Context retained after the handler returned must be revoked.
	if capturedTenant.Valid() || capturedTenant.Principal() != "" || capturedTenant.TenantID() != "" || capturedTenant.Roles() != nil {
		t.Error("retained TenantContext must be invalid after request end")
	}
	if !errors.Is(capturedTenant.Verify("scope.get", tenantAlphaID, "p:read"), goort.ErrContextInvalid) {
		t.Error("retained TenantContext Verify must fail with ErrContextInvalid")
	}

	// Cancelled request context invalidates the context while the handler still runs.
	ctx, cancel := context.WithCancel(t.Context())
	cancelReq <- cancel
	areq := httptest.NewRequest(http.MethodGet, "/me-scope", nil).WithContext(ctx)
	areq.Header.Set("Authorization", tokenAlpha)
	app.ServeHTTP(httptest.NewRecorder(), areq)
	if !inReq.cancelledInvalid {
		t.Error("cancelled AuthContext must be invalid")
	}
	if capturedAuth.Valid() || errors.Is(capturedAuth.Verify("me.scope"), nil) {
		t.Error("retained AuthContext must be invalid")
	}

	var zeroT goort.TenantContext
	var zeroA goort.AuthContext
	if !errors.Is(zeroT.Verify("x", "y", "z"), goort.ErrContextInvalid) || !errors.Is(zeroA.Verify("x"), goort.ErrContextInvalid) {
		t.Error("zero-value contexts must fail Verify")
	}
}

func TestGroupC_PrincipalRolesImmutable(t *testing.T) {
	auth := &rolesAuth{roles: []string{"admin", "dev"}}
	var seen []string
	app, err := goort.New(goort.Options{Authenticator: auth, Authorizer: auth},
		goort.AuthGet(goort.AuthSpec{ID: "roles.get", Path: "/roles"},
			func(ctx goort.AuthContext, _ goort.NoInput) (HealthOutput, error) {
				auth.mu.Lock()
				auth.roles[0] = "MUTATED_BY_PROVIDER" // provider-side mutation after authentication
				auth.mu.Unlock()
				seen = ctx.Roles()
				return HealthOutput{Status: "ok"}, nil
			}))
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/roles", nil)
	req.Header.Set("Authorization", tokenAlpha)
	app.ServeHTTP(httptest.NewRecorder(), req)
	if len(seen) != 2 || seen[0] != "admin" {
		t.Fatalf("authorized roles changed after authentication: %v", seen)
	}
}

// ---------- Group D: CSRF ----------

func csrfReq(method, path string, body []byte, hdr map[string]string) *http.Request {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	req.Header.Set("Authorization", tokenAlpha)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", idempKey)
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	return req
}

func TestGroupD_CSRF(t *testing.T) {
	app, cnt := newCanonicalApp(t, func(o *goort.Options) { o.TrustedOrigins = []string{"https://trusted.example.test"} })
	body := []byte(`{"productId":"` + productID + `","quantity":1,"amountMicros":"100","contactEmail":"a@b.test"}`)
	path := "/api/tenants/" + tenantAlphaID + "/orders"

	rejected := []struct {
		name string
		hdr  map[string]string
	}{
		{"cross_site_fetch_metadata", map[string]string{"Sec-Fetch-Site": "cross-site"}},
		{"same_site_other_subdomain", map[string]string{"Sec-Fetch-Site": "same-site"}},
		{"untrusted_origin", map[string]string{"Origin": "https://evil.example.test"}},
		{"origin_null", map[string]string{"Origin": "null"}},
		{"origin_malformed", map[string]string{"Origin": "::::not a url"}},
		{"origin_host_mismatch", map[string]string{"Origin": "http://other.test"}},
	}
	for _, tc := range rejected {
		t.Run("reject_"+tc.name, func(t *testing.T) {
			cnt.reset()
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, csrfReq(http.MethodPost, path, body, tc.hdr))
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "CSRF_REJECTED") ||
				!strings.HasPrefix(rec.Header().Get("Content-Type"), "application/problem+json") {
				t.Fatalf("want 403 CSRF_REJECTED problem+json, got %d %q %s", rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
			}
			for _, v := range tc.hdr {
				if strings.Contains(rec.Body.String(), v) {
					t.Fatalf("response echoes untrusted header value %q", v)
				}
			}
			if cnt.AuthCalls.Load() != 0 || cnt.DecodeCalls.Load() != 0 || cnt.HandlerCalls.Load() != 0 || cnt.SideEffects.Load() != 0 {
				t.Fatalf("CSRF rejection must precede authn/decode/handler: %+v", cnt)
			}
		})
	}

	allowed := []struct {
		name string
		hdr  map[string]string
	}{
		{"same_origin_fetch_metadata", map[string]string{"Sec-Fetch-Site": "same-origin"}},
		{"none_fetch_metadata", map[string]string{"Sec-Fetch-Site": "none"}},
		{"origin_matches_host", map[string]string{"Origin": "http://example.com"}},
		{"trusted_origin", map[string]string{"Origin": "https://trusted.example.test"}},
		{"no_browser_headers", nil},
	}
	for _, tc := range allowed {
		t.Run("allow_"+tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, csrfReq(http.MethodPost, path, body, tc.hdr))
			if rec.Code != http.StatusCreated {
				t.Fatalf("want 201, got %d %s", rec.Code, rec.Body.String())
			}
		})
	}

	t.Run("safe_methods_not_blocked", func(t *testing.T) {
		for _, m := range []string{http.MethodGet, http.MethodHead} {
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, csrfReq(m, "/api/health", nil, map[string]string{"Sec-Fetch-Site": "cross-site"}))
			if rec.Code != http.StatusOK {
				t.Fatalf("%s cross-site safe request got %d", m, rec.Code)
			}
		}
	})

	t.Run("unclean_path_redirect_cannot_bypass", func(t *testing.T) {
		cnt.reset()
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, csrfReq(http.MethodPost, "/api//tenants/"+tenantAlphaID+"/orders", body, map[string]string{"Sec-Fetch-Site": "cross-site"}))
		if cnt.HandlerCalls.Load() != 0 || cnt.SideEffects.Load() != 0 {
			t.Fatalf("handler ran via redirect path (status %d)", rec.Code)
		}
		cnt.reset()
		rec = httptest.NewRecorder()
		app.ServeHTTP(rec, csrfReq(http.MethodPost, path+"/", body, map[string]string{"Sec-Fetch-Site": "cross-site"}))
		if cnt.HandlerCalls.Load() != 0 {
			t.Fatalf("handler ran via trailing slash (status %d)", rec.Code)
		}
	})

	t.Run("mounted_on_outer_mux", func(t *testing.T) {
		outer := http.NewServeMux()
		outer.Handle("/api/", app)
		rec := httptest.NewRecorder()
		outer.ServeHTTP(rec, csrfReq(http.MethodPost, path, body, map[string]string{"Sec-Fetch-Site": "cross-site"}))
		if rec.Code != http.StatusForbidden {
			t.Fatalf("want 403 behind outer mux, got %d", rec.Code)
		}
	})

	t.Run("invalid_trusted_origin_rejected_at_startup", func(t *testing.T) {
		for _, bad := range []string{"*", "https://evil.example.test/path", "not-an-origin", ""} {
			if _, err := goort.New(goort.Options{TrustedOrigins: []string{bad}}, goort.PublicGet(goort.PublicSpec{ID: "h.get", Path: "/h"},
				func(context.Context, goort.NoInput) (HealthOutput, error) { return HealthOutput{}, nil })); err == nil {
				t.Errorf("trusted origin %q must be rejected", bad)
			}
		}
	})
}

// ---------- Group E/F: load shedding, cancellation ----------

type gateT struct {
	entered chan struct{}
	release chan struct{}
	cur     atomic.Int64
	peak    atomic.Int64
}

func newGate() *gateT { return &gateT{entered: make(chan struct{}, 64), release: make(chan struct{})} }

func (g *gateT) hold(ctx context.Context, honourCtx bool) error {
	n := g.cur.Add(1)
	for {
		p := g.peak.Load()
		if n <= p || g.peak.CompareAndSwap(p, n) {
			break
		}
	}
	defer g.cur.Add(-1)
	g.entered <- struct{}{}
	if honourCtx {
		select {
		case <-g.release:
		case <-ctx.Done():
			return ctx.Err()
		}
		return nil
	}
	<-g.release
	return nil
}

type loadApp struct {
	app          *goort.App
	r1, r2, w1   *gateT
	panicHandler atomic.Bool
}

func newLoadApp(t *testing.T, mod func(*goort.Options), honourCtx bool) *loadApp {
	t.Helper()
	la := &loadApp{r1: newGate(), r2: newGate(), w1: newGate()}
	opts := goort.Options{}
	if mod != nil {
		mod(&opts)
	}
	mk := func(g *gateT) func(context.Context, goort.NoInput) (HealthOutput, error) {
		return func(ctx context.Context, _ goort.NoInput) (HealthOutput, error) {
			if la.panicHandler.Load() {
				panic("boom")
			}
			if err := g.hold(ctx, honourCtx); err != nil {
				return HealthOutput{}, err
			}
			return HealthOutput{Status: "ok"}, nil
		}
	}
	app, err := goort.New(opts,
		goort.PublicGet(goort.PublicSpec{ID: "r.one", Path: "/r1", Profile: goort.InteractiveRead}, mk(la.r1)),
		goort.PublicGet(goort.PublicSpec{ID: "r.two", Path: "/r2", Profile: goort.InteractiveRead}, mk(la.r2)),
		goort.PublicPost(goort.PublicSpec{ID: "w.one", Path: "/w1", Profile: goort.InteractiveWrite}, mk(la.w1)),
	)
	if err != nil {
		t.Fatal(err)
	}
	la.app = app
	return la
}

func (la *loadApp) do(method, path string) int {
	rec := httptest.NewRecorder()
	la.app.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec.Code
}

func (la *loadApp) async(method, path string, wg *sync.WaitGroup, code *int) {
	wg.Go(func() { *code = la.do(method, path) })
}

func TestGroupE_GlobalLimit(t *testing.T) {
	la := newLoadApp(t, func(o *goort.Options) {
		o.MaxGlobalConcurrency = 2
		o.MaxReadConcurrency = 8
		o.MaxWriteConcurrency = 8
	}, true)
	var wg sync.WaitGroup
	var c1, c2 int
	la.async(http.MethodGet, "/r1", &wg, &c1)
	la.async(http.MethodGet, "/r2", &wg, &c2)
	<-la.r1.entered
	<-la.r2.entered
	if code := la.do(http.MethodPost, "/w1"); code != http.StatusServiceUnavailable {
		t.Fatalf("3rd request must hit Global limit: got %d", code)
	}
	if max := la.r1.peak.Load() + la.r2.peak.Load() + la.w1.peak.Load(); max > 2 {
		t.Fatalf("observed concurrency %d exceeds global 2", max)
	}
	close(la.r1.release)
	close(la.r2.release)
	wg.Wait()
	if c1 != 200 || c2 != 200 {
		t.Fatalf("held requests failed: %d %d", c1, c2)
	}
	close(la.w1.release)
	if code := la.do(http.MethodPost, "/w1"); code != http.StatusOK {
		t.Fatalf("service must recover after 503s: got %d", code)
	}
}

func TestGroupE_ProfileSharedAcrossRoutesAndIndependentFromWrite(t *testing.T) {
	la := newLoadApp(t, func(o *goort.Options) {
		o.MaxGlobalConcurrency = 10
		o.MaxReadConcurrency = 1
		o.MaxWriteConcurrency = 1
	}, true)
	var wg sync.WaitGroup
	var c int
	la.async(http.MethodGet, "/r1", &wg, &c)
	<-la.r1.entered
	if code := la.do(http.MethodGet, "/r2"); code != http.StatusServiceUnavailable {
		t.Fatalf("different Read route must share the Read cap: got %d", code)
	}
	// Write profile is independent of the saturated Read profile.
	close(la.w1.release)
	if code := la.do(http.MethodPost, "/w1"); code != http.StatusOK {
		t.Fatalf("Write must not be blocked by Read saturation: got %d", code)
	}
	close(la.r1.release)
	wg.Wait()
}

func TestGroupE_ProfileFailureReturnsGlobalPermit(t *testing.T) {
	la := newLoadApp(t, func(o *goort.Options) {
		o.MaxGlobalConcurrency = 2
		o.MaxReadConcurrency = 1
		o.MaxWriteConcurrency = 5
	}, true)
	var wg sync.WaitGroup
	var c int
	la.async(http.MethodGet, "/r1", &wg, &c)
	<-la.r1.entered
	for range 20 { // each fails at the Profile layer after taking Global; Global must be returned every time
		if code := la.do(http.MethodGet, "/r2"); code != http.StatusServiceUnavailable {
			t.Fatalf("want 503, got %d", code)
		}
	}
	close(la.w1.release)
	if code := la.do(http.MethodPost, "/w1"); code != http.StatusOK {
		t.Fatalf("Global permit leaked on profile failure: write got %d", code)
	}
	close(la.r1.release)
	wg.Wait()
}

func TestGroupE_PanicReleasesPermits(t *testing.T) {
	la := newLoadApp(t, func(o *goort.Options) { o.MaxGlobalConcurrency = 1; o.MaxReadConcurrency = 1 }, true)
	la.panicHandler.Store(true)
	for range 5 {
		if code := la.do(http.MethodGet, "/r1"); code != http.StatusInternalServerError {
			t.Fatalf("want masked 500, got %d", code)
		}
	}
	la.panicHandler.Store(false)
	close(la.r1.release)
	if code := la.do(http.MethodGet, "/r1"); code != http.StatusOK {
		t.Fatalf("permits leaked after panic: got %d", code)
	}
}

func TestGroupF_ClientCancelReleasesPermitAndUpstreamDeadline(t *testing.T) {
	la := newLoadApp(t, func(o *goort.Options) { o.MaxReadConcurrency = 1 }, true)

	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	wg.Go(func() {
		la.app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/r1", nil).WithContext(ctx))
	})
	<-la.r1.entered
	cancel()
	wg.Wait()
	close(la.r2.release)
	if code := la.do(http.MethodGet, "/r2"); code != http.StatusOK {
		t.Fatalf("permit must be released after client cancel: got %d", code)
	}

	// Upstream deadline shorter than the profile timeout must be honoured (504).
	dctx, dcancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
	defer dcancel()
	rec := httptest.NewRecorder()
	la.app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/r1", nil).WithContext(dctx))
	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("upstream deadline: want 504, got %d", rec.Code)
	}
}

func TestGroupF_NonCooperativeHandlerKeepsPermit(t *testing.T) {
	la := newLoadApp(t, func(o *goort.Options) { o.MaxWriteConcurrency = 1; o.Deadline = 30 * time.Millisecond }, false)
	var wg sync.WaitGroup
	var c int
	la.async(http.MethodPost, "/w1", &wg, &c)
	<-la.w1.entered
	time.Sleep(120 * time.Millisecond) // well past the 30ms deadline; handler ignores ctx
	if code := la.do(http.MethodPost, "/w1"); code != http.StatusServiceUnavailable {
		t.Fatalf("permit must be held until the handler really exits: got %d", code)
	}
	if la.w1.peak.Load() != 1 {
		t.Fatalf("observed concurrency %d, want 1", la.w1.peak.Load())
	}
	close(la.w1.release)
	wg.Wait()
	if code := la.do(http.MethodPost, "/w1"); code != http.StatusOK {
		t.Fatalf("recovery after handler exit failed: %d", code)
	}
}

type unwrapWriter struct{ http.ResponseWriter }

func (u unwrapWriter) Unwrap() http.ResponseWriter { return u.ResponseWriter }

func TestGroupF_ResponseControllerCompatibility(t *testing.T) {
	app, _ := newCanonicalApp(t)
	// 1. Non-supporting writer (httptest.ResponseRecorder) still serves correctly.
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("recorder: %d", rec.Code)
	}
	// 2. Real server behind a wrapper that exposes Unwrap.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		app.ServeHTTP(unwrapWriter{w}, r)
	}))
	defer ts.Close()
	client := ts.Client()
	resp, err := client.Get(ts.URL + "/api/health")
	if err != nil {
		t.Skipf("BLOCKED: loopback networking unavailable: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("wrapped real server: %d", resp.StatusCode)
	}
}

func TestGroupF_BodyAndResponseLimits(t *testing.T) {
	body := []byte(`{"productId":"` + productID + `","quantity":1,"amountMicros":"100","contactEmail":"a@b.test"}`)
	exact, _ := newCanonicalApp(t, func(o *goort.Options) { o.MaxBodyBytes = int64(len(body)) })
	if rec := doOrderReq(exact, body, "", nil); rec.Code != http.StatusCreated {
		t.Fatalf("body == limit must pass: %d %s", rec.Code, rec.Body.String())
	}
	under, _ := newCanonicalApp(t, func(o *goort.Options) { o.MaxBodyBytes = int64(len(body)) - 1 })
	if rec := doOrderReq(under, body, "", nil); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("body > limit must be 413: %d", rec.Code)
	}
	small, _ := newCanonicalApp(t, func(o *goort.Options) { o.MaxResponseBytes = 10 })
	rec := doOrderReq(small, body, "", nil)
	if rec.Code != http.StatusInternalServerError || strings.Contains(rec.Body.String(), "orderId") {
		t.Fatalf("oversize response must be masked 500 without partial JSON: %d %s", rec.Code, rec.Body.String())
	}
	app, _ := newCanonicalApp(t)
	if rec := doOrderReq(app, body, "", map[string][]string{"Content-Encoding": {"gzip"}}); rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("unsupported Content-Encoding: want 415, got %d", rec.Code)
	}
}

// ---------- Group G (core boundary): observer ----------

type recObserver struct {
	mu     sync.Mutex
	starts []goort.RequestInfo
	ends   []goort.RequestResult
	panicS bool
	panicE bool
}

func (o *recObserver) Start(ctx context.Context, info goort.RequestInfo) (context.Context, func(goort.RequestResult)) {
	if o.panicS {
		panic("observer start " + tenantAlphaID)
	}
	o.mu.Lock()
	o.starts = append(o.starts, info)
	o.mu.Unlock()
	return ctx, func(r goort.RequestResult) {
		if o.panicE {
			panic("observer end")
		}
		o.mu.Lock()
		o.ends = append(o.ends, r)
		o.mu.Unlock()
	}
}

func TestGroupG_ObserverCanonicalRouteAndOutcomes(t *testing.T) {
	obs := &recObserver{}
	app, _ := newCanonicalApp(t, func(o *goort.Options) { o.Observer = obs })
	body := []byte(`{"productId":"` + productID + `","quantity":1,"amountMicros":"100","contactEmail":"a@b.test"}`)

	doOrderReq(app, body, "", nil)                                                                          // 201
	doOrderReq(app, body, "", map[string][]string{"Authorization": {tokenBeta}})                            // 403
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/nope/"+tenantAlphaID, nil)) // 404
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/health", nil))         // 405

	obs.mu.Lock()
	defer obs.mu.Unlock()
	if len(obs.starts) != 4 || len(obs.ends) != 4 {
		t.Fatalf("want 4 start/end pairs, got %d/%d", len(obs.starts), len(obs.ends))
	}
	for _, s := range obs.starts[:2] {
		if s.RoutePattern != "/api/tenants/{tenantId}/orders" || s.OperationID != "orders.create" || s.Method != http.MethodPost || s.Profile != "InteractiveWrite" {
			t.Errorf("canonical route info wrong: %+v", s)
		}
	}
	for _, s := range obs.starts {
		if strings.Contains(s.RoutePattern, tenantAlphaID) || strings.Contains(s.OperationID, tenantAlphaID) {
			t.Errorf("raw tenant id leaked into observation: %+v", s)
		}
	}
	if obs.ends[0].Status != 201 || obs.ends[1].Status != 403 || obs.ends[1].ErrorCode != "FORBIDDEN" ||
		obs.ends[2].Status != 404 || obs.ends[3].Status != 405 {
		t.Errorf("unexpected outcomes: %+v", obs.ends)
	}
}

func TestGroupG_ObserverOverloadAndPanicIsolation(t *testing.T) {
	obs := &recObserver{}
	la := newLoadApp(t, func(o *goort.Options) { o.Observer = obs; o.MaxWriteConcurrency = 1 }, true)
	var wg sync.WaitGroup
	var c int
	la.async(http.MethodPost, "/w1", &wg, &c)
	<-la.w1.entered
	if code := la.do(http.MethodPost, "/w1"); code != http.StatusServiceUnavailable {
		t.Fatalf("want 503, got %d", code)
	}
	close(la.w1.release)
	wg.Wait()
	obs.mu.Lock()
	overloaded := 0
	for _, e := range obs.ends {
		if e.Overloaded && e.ErrorCode == "OVERLOADED" {
			overloaded++
		}
	}
	obs.mu.Unlock()
	if overloaded != 1 {
		t.Fatalf("want exactly one overloaded observation, got %d", overloaded)
	}

	// Observer panics (start and end) must not affect responses or permits.
	for _, mode := range []string{"start", "end"} {
		bad := &recObserver{panicS: mode == "start", panicE: mode == "end"}
		la2 := newLoadApp(t, func(o *goort.Options) { o.Observer = bad; o.MaxReadConcurrency = 1; o.MaxGlobalConcurrency = 1 }, true)
		close(la2.r1.release)
		for range 3 {
			if code := la2.do(http.MethodGet, "/r1"); code != http.StatusOK {
				t.Fatalf("observer %s panic changed outcome: %d", mode, code)
			}
		}
	}
}
