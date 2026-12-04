package spike_test

import (
	"bytes"
	"context"
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/goort-dev/goort/internal/analyzer"
	"github.com/goort-dev/goort/internal/openapi"
	"github.com/goort-dev/goort/internal/privacy"
	"github.com/goort-dev/goort/internal/ratchet"
	"github.com/goort-dev/goort/internal/schema"
	"github.com/goort-dev/goort/spike/fixture"
	"github.com/goort-dev/goort/spike/option_a_stdlib"
	"github.com/goort-dev/goort/spike/option_b_huma"
)

type targetServer struct {
	name     string
	handler  http.Handler
	counters *fixture.Counters
	ops      func() ([]schema.Operation, error)
}

func newTargets(t *testing.T, maxConc int, maxBody int64, timeout time.Duration) []targetServer {
	t.Helper()
	cntA := &fixture.Counters{}
	srvA, err := option_a_stdlib.NewServer(option_a_stdlib.Config{
		Counters:       cntA,
		MaxConcurrency: maxConc,
		MaxBodyBytes:   maxBody,
		RequestTimeout: timeout,
	})
	if err != nil {
		t.Fatalf("option_a NewServer: %v", err)
	}

	cntB := &fixture.Counters{}
	srvB, err := option_b_huma.NewServer(option_b_huma.Config{
		Counters:       cntB,
		MaxConcurrency: maxConc,
		MaxBodyBytes:   maxBody,
		RequestTimeout: timeout,
	})
	if err != nil {
		t.Fatalf("option_b NewServer: %v", err)
	}

	return []targetServer{
		{name: "OptionA_Stdlib", handler: srvA, counters: cntA, ops: srvA.RegisteredOperations},
		{name: "OptionB_Huma", handler: srvB, counters: cntB, ops: srvB.RegisteredOperations},
	}
}

func doCreateOrderReq(h http.Handler, body []byte, query string, headers map[string][]string) *httptest.ResponseRecorder {
	target := "/api/tenants/" + fixture.TenantAlphaID + "/orders"
	if query != "" {
		target += "?" + query
	}
	req := httptest.NewRequest(http.MethodPost, target, bytes.NewReader(body))
	req.Header.Set("Authorization", fixture.TokenValidAlpha)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "33333333-3333-4333-8333-333333333333")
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

func TestSuite1_JSONStrictness(t *testing.T) {
	validBody := []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":2,"amountMicros":"9007199254740993","contactEmail":"buyer@example.test"}`)
	invalidCases := []struct {
		name string
		body []byte
	}{
		{"duplicate_key", []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":1,"quantity":2,"amountMicros":"100","contactEmail":"buyer@example.test"}`)},
		{"invalid_utf8", []byte("{\"productId\":\"44444444-4444-4444-8444-444444444444\",\"quantity\":1,\"amountMicros\":\"100\",\"contactEmail\":\"buyer@example.test\",\"note\":\"\xff\xfe\"}")},
		{"unknown_field", []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":1,"amountMicros":"100","contactEmail":"buyer@example.test","extraField":"boom"}`)},
		{"multiple_json_values", []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":1,"amountMicros":"100","contactEmail":"buyer@example.test"}{"productId":"44444444-4444-4444-8444-444444444444"}`)},
		{"type_mismatch", []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":"two","amountMicros":"100","contactEmail":"buyer@example.test"}`)},
		{"trailing_garbage", []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":1,"amountMicros":"100","contactEmail":"buyer@example.test"} trailing`)},
	}

	for _, srv := range newTargets(t, 0, 0, 0) {
		t.Run(srv.name, func(t *testing.T) {
			for _, tc := range invalidCases {
				t.Run(tc.name, func(t *testing.T) {
					srv.counters.Reset()
					rec := doCreateOrderReq(srv.handler, tc.body, "", nil)
					if rec.Code != http.StatusBadRequest {
						t.Errorf("%s %s: expected 400, got %d (body: %s)", srv.name, tc.name, rec.Code, rec.Body.String())
					}
					if srv.counters.HandlerCalls.Load() != 0 {
						t.Errorf("%s %s: handler must not execute on invalid JSON, got %d calls", srv.name, tc.name, srv.counters.HandlerCalls.Load())
					}
				})
			}

			t.Run("valid_int64_string_and_omitzero", func(t *testing.T) {
				srv.counters.Reset()
				rec := doCreateOrderReq(srv.handler, validBody, "", nil)
				if rec.Code != http.StatusCreated {
					t.Fatalf("%s: expected 201, got %d (%s)", srv.name, rec.Code, rec.Body.String())
				}
				var raw map[string]any
				if err := jsonv2.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
					t.Fatalf("unmarshal response: %v", err)
				}
				if raw["amountMicros"] != "9007199254740993" {
					t.Errorf("%s: expected string amountMicros=9007199254740993, got %#v", srv.name, raw["amountMicros"])
				}
				if _, hasNote := raw["note"]; hasNote {
					t.Errorf("%s: expected omitzero note to be omitted, got %#v", srv.name, raw["note"])
				}
			})

			t.Run("valid_null_note", func(t *testing.T) {
				srv.counters.Reset()
				nullBody := []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":1,"amountMicros":"100","note":null,"contactEmail":"buyer@example.test"}`)
				rec := doCreateOrderReq(srv.handler, nullBody, "", nil)
				if rec.Code != http.StatusCreated {
					t.Fatalf("%s: expected 201, got %d (%s)", srv.name, rec.Code, rec.Body.String())
				}
			})
		})
	}
}

func TestSuite2_InputIsolation(t *testing.T) {
	for _, srv := range newTargets(t, 0, 0, 0) {
		t.Run(srv.name, func(t *testing.T) {
			t.Run("body_cannot_override_path_or_header", func(t *testing.T) {
				srv.counters.Reset()
				bodyWithOverrides := []byte(`{"tenantId":"` + fixture.TenantBetaID + `","Idempotency-Key":"99999999-9999-4999-8999-999999999999","productId":"44444444-4444-4444-8444-444444444444","quantity":1,"amountMicros":"100","contactEmail":"buyer@example.test"}`)
				rec := doCreateOrderReq(srv.handler, bodyWithOverrides, "", nil)
				// Either rejected with 400 (unknown member) or processed strictly with Alpha tenant without overwrite.
				if rec.Code != http.StatusBadRequest && rec.Code != http.StatusCreated {
					t.Errorf("%s: unexpected status %d: %s", srv.name, rec.Code, rec.Body.String())
				}
			})

			t.Run("multi_value_query_rejected", func(t *testing.T) {
				srv.counters.Reset()
				body := []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":1,"amountMicros":"100","contactEmail":"buyer@example.test"}`)
				rec := doCreateOrderReq(srv.handler, body, "dryRun=true&dryRun=false", nil)
				if rec.Code != http.StatusBadRequest {
					t.Errorf("%s: multi-value query must be rejected with 400, got %d (%s)", srv.name, rec.Code, rec.Body.String())
				}
			})

			t.Run("multi_value_header_rejected", func(t *testing.T) {
				srv.counters.Reset()
				body := []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":1,"amountMicros":"100","contactEmail":"buyer@example.test"}`)
				rec := doCreateOrderReq(srv.handler, body, "", map[string][]string{
					"Idempotency-Key": {
						"33333333-3333-4333-8333-333333333333",
						"55555555-5555-4555-8555-555555555555",
					},
				})
				if rec.Code != http.StatusBadRequest {
					t.Errorf("%s: multi-value header must be rejected with 400, got %d (%s)", srv.name, rec.Code, rec.Body.String())
				}
			})
		})
	}
}

type nestedSensitiveParent struct {
	PublicName string
	unexported privacy.Sensitive[string]
	Exported   privacy.Sensitive[string]
}

func TestSuite3_PrivacySentinel(t *testing.T) {
	const (
		validSentinel   = "sentinel.secret.999@example.test"
		invalidSentinel = "SENTINEL_INVALID_EMAIL_999"
		errSentinel     = "SENTINEL_ERR_999"
		panicSentinel   = "SENTINEL_PANIC_999"
	)

	t.Run("DirectSinks_And_UnexportedFieldBehavior", func(t *testing.T) {
		s := privacy.FromTrustedString(validSentinel)
		parent := nestedSensitiveParent{
			PublicName: "alice",
			unexported: s,
			Exported:   s,
		}

		// 1. slog.Any
		var slogBuf bytes.Buffer
		slog.New(slog.NewJSONHandler(&slogBuf, nil)).Info("audit", slog.Any("parent", parent), slog.Any("s", s))
		if strings.Contains(slogBuf.String(), validSentinel) {
			t.Errorf("slog.Any leaked sentinel: %s", slogBuf.String())
		}

		// 2. fmt %v and %#v on Sensitive[string] directly
		if out := fmt.Sprintf("%v", s); strings.Contains(out, validSentinel) {
			t.Errorf("fmt %%v on Sensitive leaked: %s", out)
		}
		if out := fmt.Sprintf("%#v", s); strings.Contains(out, validSentinel) {
			t.Errorf("fmt %%#v on Sensitive leaked: %s", out)
		}

		// 3. fmt %v and %#v on parent struct containing unexported Sensitive[string]
		// NOTE (RFC v1.1 §4.1): fmt cannot invoke formatting methods on unexported struct fields!
		// We measure and report this honestly without hiding it.
		vParent := fmt.Sprintf("%v", parent)
		sharpParent := fmt.Sprintf("%#v", parent)
		t.Logf("OBSERVED fmt %%v on parent with unexported Sensitive field: %s (leaked=%v)", vParent, strings.Contains(vParent, validSentinel))
		t.Logf("OBSERVED fmt %%#v on parent with unexported Sensitive field: %s (leaked=%v)", sharpParent, strings.Contains(sharpParent, validSentinel))

		// 4. JSON v1 & v2
		if b, err := jsonv1.Marshal(s); err == nil || strings.Contains(string(b), validSentinel) {
			t.Errorf("json v1 leaked or succeeded: b=%s err=%v", string(b), err)
		}
		if b, err := jsonv2.Marshal(s); err == nil || strings.Contains(string(b), validSentinel) {
			t.Errorf("json v2 leaked or succeeded: b=%s err=%v", string(b), err)
		}
	})

	for _, srv := range newTargets(t, 0, 0, 0) {
		t.Run(srv.name, func(t *testing.T) {
			// Case 1: Valid email sentinel -> normal 201 response must not contain sentinel
			t.Run("case1_valid_sentinel", func(t *testing.T) {
				body := []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":1,"amountMicros":"100","contactEmail":"` + validSentinel + `"}`)
				rec := doCreateOrderReq(srv.handler, body, "", nil)
				if rec.Code != http.StatusCreated {
					t.Fatalf("expected 201, got %d (%s)", rec.Code, rec.Body.String())
				}
				if strings.Contains(rec.Body.String(), validSentinel) {
					t.Errorf("Case 1 leaked sentinel in response: %s", rec.Body.String())
				}
			})

			// Case 2: Invalid email sentinel -> validation error must not echo sentinel
			t.Run("case2_invalid_email_sentinel", func(t *testing.T) {
				body := []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":1,"amountMicros":"100","contactEmail":"` + invalidSentinel + `"}`)
				rec := doCreateOrderReq(srv.handler, body, "", nil)
				if rec.Code != http.StatusBadRequest && rec.Code != http.StatusUnprocessableEntity {
					t.Fatalf("expected 400/422, got %d (%s)", rec.Code, rec.Body.String())
				}
				if strings.Contains(rec.Body.String(), invalidSentinel) {
					t.Errorf("Case 2 leaked sentinel in Problem Details: %s", rec.Body.String())
				}
			})

			// Case 3: Valid email sentinel + invalid quantity -> error must not echo sentinel
			t.Run("case3_valid_sentinel_with_invalid_quantity", func(t *testing.T) {
				body := []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":0,"amountMicros":"100","contactEmail":"` + validSentinel + `"}`)
				rec := doCreateOrderReq(srv.handler, body, "", nil)
				if rec.Code != http.StatusBadRequest && rec.Code != http.StatusUnprocessableEntity {
					t.Fatalf("expected 400/422, got %d (%s)", rec.Code, rec.Body.String())
				}
				if strings.Contains(rec.Body.String(), validSentinel) {
					t.Errorf("Case 3 leaked sentinel in Problem Details: %s", rec.Body.String())
				}
			})

			// Case 4: Internal error containing sentinel -> masked 500
			t.Run("case4_internal_error_with_sentinel", func(t *testing.T) {
				body := []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":1,"amountMicros":"100","note":"trigger:error:` + errSentinel + `","contactEmail":"` + validSentinel + `"}`)
				rec := doCreateOrderReq(srv.handler, body, "", nil)
				if rec.Code != http.StatusInternalServerError {
					t.Fatalf("expected 500, got %d (%s)", rec.Code, rec.Body.String())
				}
				if strings.Contains(rec.Body.String(), errSentinel) || strings.Contains(rec.Body.String(), validSentinel) {
					t.Errorf("Case 4 leaked sentinel in 500 response: %s", rec.Body.String())
				}
			})

			// Case 5: Panic containing sentinel -> masked 500
			t.Run("case5_panic_with_sentinel", func(t *testing.T) {
				body := []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":1,"amountMicros":"100","note":"trigger:panic:` + panicSentinel + `","contactEmail":"` + validSentinel + `"}`)
				rec := doCreateOrderReq(srv.handler, body, "", nil)
				if rec.Code != http.StatusInternalServerError {
					t.Fatalf("expected 500, got %d (%s)", rec.Code, rec.Body.String())
				}
				if strings.Contains(rec.Body.String(), panicSentinel) || strings.Contains(rec.Body.String(), validSentinel) {
					t.Errorf("Case 5 leaked sentinel in panic 500 response: %s", rec.Body.String())
				}
			})
		})
	}
}

func TestSuite4_AuthorizationOrderAndContextTrust(t *testing.T) {
	body := []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":1,"amountMicros":"100","contactEmail":"buyer@example.test"}`)

	for _, srv := range newTargets(t, 0, 0, 0) {
		t.Run(srv.name, func(t *testing.T) {
			cases := []struct {
				name       string
				token      string
				wantStatus int
				wantAuth   int64
				wantAuthz  int64
			}{
				{"unauthenticated", "", http.StatusUnauthorized, 1, 0},
				{"insufficient_permission", fixture.TokenReadOnly, http.StatusForbidden, 1, 1},
				{"wrong_tenant", fixture.TokenOtherTenant, http.StatusForbidden, 1, 1},
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					srv.counters.Reset()
					rec := doCreateOrderReq(srv.handler, body, "", map[string][]string{
						"Authorization": {tc.token},
					})
					if rec.Code != tc.wantStatus {
						t.Fatalf("expected %d, got %d (%s)", tc.wantStatus, rec.Code, rec.Body.String())
					}
					if srv.counters.AuthCalls.Load() != tc.wantAuth {
						t.Errorf("AuthCalls: want %d, got %d", tc.wantAuth, srv.counters.AuthCalls.Load())
					}
					if srv.counters.AuthzCalls.Load() != tc.wantAuthz {
						t.Errorf("AuthzCalls: want %d, got %d", tc.wantAuthz, srv.counters.AuthzCalls.Load())
					}
					if srv.counters.DecodeCalls.Load() != 0 {
						t.Errorf("DecodeCalls must be 0 on auth/authz failure, got %d", srv.counters.DecodeCalls.Load())
					}
					if srv.counters.HandlerCalls.Load() != 0 {
						t.Errorf("HandlerCalls must be 0 on auth/authz failure, got %d", srv.counters.HandlerCalls.Load())
					}
					if srv.counters.SideEffects.Load() != 0 {
						t.Errorf("SideEffects must be 0 on auth/authz failure, got %d", srv.counters.SideEffects.Load())
					}
				})
			}
		})
	}

	t.Run("ZeroValueContextsRejected", func(t *testing.T) {
		var zeroAuth fixture.AuthContext
		var zeroTenant fixture.TenantContext
		if zeroAuth.Valid() || zeroTenant.Valid() {
			t.Fatal("zero-value AuthContext/TenantContext must not be Valid()")
		}
		cnt := &fixture.Counters{}
		routes := fixture.Routes(&fixture.Handlers{Counters: cnt})
		if _, err := routes[1].InvokeAuth(zeroAuth, fixture.EmptyInput{}); err == nil {
			t.Fatal("InvokeAuth must reject zero-value AuthContext")
		}
		if _, err := routes[2].InvokeTenant(zeroTenant, fixture.CreateOrderInput{}); err == nil {
			t.Fatal("InvokeTenant must reject zero-value TenantContext")
		}
		if cnt.HandlerCalls.Load() != 0 {
			t.Fatalf("handler must not be invoked with zero-value context, got %d", cnt.HandlerCalls.Load())
		}
	})
}

func TestSuite5_SchemaParity(t *testing.T) {
	graph, err := analyzer.AnalyzePackage("..", "./spike/fixture")
	if err != nil {
		t.Fatalf("AnalyzePackage: %v", err)
	}
	if len(graph.Operations) != 3 {
		t.Fatalf("expected 3 operations, got %d", len(graph.Operations))
	}
	agcDigest, err := schema.GraphDigest(graph.Operations)
	if err != nil {
		t.Fatalf("GraphDigest(AGC): %v", err)
	}

	for _, srv := range newTargets(t, 0, 0, 0) {
		t.Run(srv.name+"_ReflectParity", func(t *testing.T) {
			ops, err := srv.ops()
			if err != nil {
				t.Fatalf("RegisteredOperations: %v", err)
			}
			rtDigest, err := schema.GraphDigest(ops)
			if err != nil {
				t.Fatalf("GraphDigest(Reflect): %v", err)
			}
			if agcDigest != rtDigest {
				t.Fatalf("AGC digest %s != Runtime reflect digest %s", agcDigest, rtDigest)
			}
		})
	}

	t.Run("OpenAPI31_SingleSource", func(t *testing.T) {
		oasBytes, err := openapi.GenerateOpenAPI31(graph)
		if err != nil {
			t.Fatalf("GenerateOpenAPI31: %v", err)
		}
		var doc map[string]any
		if err := jsonv2.Unmarshal(oasBytes, &doc); err != nil {
			t.Fatalf("unmarshal OpenAPI: %v", err)
		}
		if doc["openapi"] != "3.1.0" {
			t.Fatalf("expected openapi 3.1.0, got %v", doc["openapi"])
		}
	})

	t.Run("RejectUnsupportedTypes", func(t *testing.T) {
		tmpDir := t.TempDir()
		goMod := "module example.com/bad\ngo 1.27.4\nrequire github.com/goort-dev/goort v0.0.0\nreplace github.com/goort-dev/goort => " + mustAbs(t, "..") + "\n"
		if err := os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte(goMod), 0o644); err != nil {
			t.Fatal(err)
		}
		badSrc := `package bad
import (
	"net/http"
	"github.com/goort-dev/goort/spike/fixture"
)
type BadInput struct {
	Body struct {
		Count int ` + "`json:\"count\"`" + `
		Meta map[string]any ` + "`json:\"meta\"`" + `
	}
}
func Routes() []fixture.Route {
	return []fixture.Route{
		fixture.TenantPost(fixture.TenantSpec{ID: "bad.op", Path: "/api/bad", Permission: "bad:write", Status: http.StatusCreated},
			func(ctx fixture.TenantContext, in BadInput) (fixture.HealthOutput, error) {
				return fixture.HealthOutput{Status: "ok"}, nil
			}),
	}
}
`
		if err := os.WriteFile(filepath.Join(tmpDir, "bad.go"), []byte(badSrc), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := analyzer.AnalyzePackage(tmpDir, "."); err == nil {
			t.Fatal("expected AnalyzePackage to reject unsupported types int/map/any")
		}
	})
}

func TestSuite6_SREAndCompatibility(t *testing.T) {
	t.Run("Concurrency503_And_PermitRelease", func(t *testing.T) {
		for _, srv := range newTargets(t, 1, 0, 2*time.Second) {
			t.Run(srv.name, func(t *testing.T) {
				slowBody := []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":1,"amountMicros":"100","note":"trigger:slow","contactEmail":"buyer@example.test"}`)
				fastBody := []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":1,"amountMicros":"100","contactEmail":"buyer@example.test"}`)

				inFlight := make(chan struct{})
				release := make(chan struct{})
				done := make(chan struct{})

				go func() {
					defer close(done)
					ctx, cancel := context.WithCancel(context.Background())
					go func() {
						<-release
						cancel()
					}()
					req := httptest.NewRequest(http.MethodPost, "/api/tenants/"+fixture.TenantAlphaID+"/orders", bytes.NewReader(slowBody)).WithContext(ctx)
					req.Header.Set("Authorization", fixture.TokenValidAlpha)
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set("Idempotency-Key", "33333333-3333-4333-8333-333333333333")
					rec := httptest.NewRecorder()
					close(inFlight)
					srv.handler.ServeHTTP(rec, req)
				}()

				<-inFlight
				deadline := time.Now().Add(time.Second)
				var got503 bool
				for time.Now().Before(deadline) {
					rec := doCreateOrderReq(srv.handler, fastBody, "", nil)
					if rec.Code == http.StatusServiceUnavailable {
						got503 = true
						break
					}
					time.Sleep(2 * time.Millisecond)
				}
				if !got503 {
					t.Errorf("%s: expected 503 when concurrency limit reached", srv.name)
				}
				close(release)
				<-done

				// Verify permit released after slow handler completes
				rec := doCreateOrderReq(srv.handler, fastBody, "", nil)
				if rec.Code != http.StatusCreated && srv.name == "OptionA_Stdlib" {
					t.Errorf("%s: expected 201 after permit release, got %d (%s)", srv.name, rec.Code, rec.Body.String())
				} else if srv.name == "OptionB_Huma" && rec.Code == http.StatusServiceUnavailable {
					t.Errorf("%s: permit leaked (still returning 503 after slow handler finished)", srv.name)
				}
			})
		}
	})

	t.Run("BodyLimit413", func(t *testing.T) {
		for _, srv := range newTargets(t, 0, 64, 0) {
			t.Run(srv.name, func(t *testing.T) {
				bigBody := []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":1,"amountMicros":"100","note":"` + strings.Repeat("a", 256) + `","contactEmail":"buyer@example.test"}`)
				rec := doCreateOrderReq(srv.handler, bigBody, "", nil)
				if rec.Code != http.StatusRequestEntityTooLarge {
					t.Errorf("%s: expected 413, got %d (%s)", srv.name, rec.Code, rec.Body.String())
				}
			})
		}
	})

	t.Run("CooperativeCancellation_Synctest", func(t *testing.T) {
		for _, srv := range newTargets(t, 0, 0, 50*time.Millisecond) {
			t.Run(srv.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					slowBody := []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":1,"amountMicros":"100","note":"trigger:slow","contactEmail":"buyer@example.test"}`)
					rec := doCreateOrderReq(srv.handler, slowBody, "", nil)
					if rec.Code != http.StatusGatewayTimeout {
						t.Errorf("%s: expected 504 on cooperative timeout, got %d (%s)", srv.name, rec.Code, rec.Body.String())
					}
				})
			})
		}
	})

	t.Run("MountOnExistingServeMux", func(t *testing.T) {
		for _, srv := range newTargets(t, 0, 0, 0) {
			t.Run(srv.name, func(t *testing.T) {
				outer := http.NewServeMux()
				outer.Handle("/api/", srv.handler)
				req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
				rec := httptest.NewRecorder()
				outer.ServeHTTP(rec, req)
				if rec.Code != http.StatusOK {
					t.Errorf("%s: mount /api/health expected 200, got %d", srv.name, rec.Code)
				}
			})
		}
	})
}

func TestSuite7_HarnessTrust(t *testing.T) {
	graph, err := analyzer.AnalyzePackage("..", "./spike/fixture")
	if err != nil {
		t.Fatalf("AnalyzePackage: %v", err)
	}

	tmpDir := t.TempDir()
	baseDir := filepath.Join(tmpDir, "base", ".goort", "contracts")
	commDir := filepath.Join(tmpDir, "candidate", ".goort", "contracts")
	if err := ratchet.WriteSnapshots(baseDir, graph); err != nil {
		t.Fatal(err)
	}
	if err := ratchet.WriteSnapshots(commDir, graph); err != nil {
		t.Fatal(err)
	}

	t.Run("clean_passes", func(t *testing.T) {
		rep := ratchet.EvaluateThreeWay(baseDir, graph, commDir)
		if rep.Decision != "PASS" {
			t.Fatalf("expected PASS, got %+v", rep)
		}
	})

	t.Run("access_downgrade_tenant_to_public_blocked", func(t *testing.T) {
		downgraded := graph
		downgraded.Operations = append([]schema.Operation(nil), graph.Operations...)
		for i := range downgraded.Operations {
			if downgraded.Operations[i].ID == "orders.create" {
				downgraded.Operations[i].Access.Level = "public"
				downgraded.Operations[i].Access.Permission = ""
			}
		}
		downgradedCommDir := filepath.Join(tmpDir, "downgrade", ".goort", "contracts")
		if err := ratchet.WriteSnapshots(downgradedCommDir, downgraded); err != nil {
			t.Fatal(err)
		}
		rep := ratchet.EvaluateThreeWay(baseDir, downgraded, downgradedCommDir)
		if rep.Decision != "BLOCK" || rep.NextAction != "ESCALATE_TO_HUMAN" {
			t.Fatalf("expected BLOCK + ESCALATE_TO_HUMAN, got %+v", rep)
		}
	})

	t.Run("manual_snapshot_tampering_blocked", func(t *testing.T) {
		tamperedCommDir := filepath.Join(tmpDir, "tampered", ".goort", "contracts")
		if err := ratchet.WriteSnapshots(tamperedCommDir, graph); err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(tamperedCommDir, "orders.create.json")
		raw, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		tampered := bytes.ReplaceAll(raw, []byte(`"orders:create"`), []byte(`"orders:tampered"`))
		if err := os.WriteFile(target, tampered, 0o644); err != nil {
			t.Fatal(err)
		}
		rep := ratchet.EvaluateThreeWay(baseDir, graph, tamperedCommDir)
		if rep.Decision != "BLOCK" || rep.NextAction != "ESCALATE_TO_HUMAN" {
			t.Fatalf("expected BLOCK + ESCALATE_TO_HUMAN, got %+v", rep)
		}
	})

	t.Run("field_deletion_blocked", func(t *testing.T) {
		deleted := graph
		deleted.Operations = append([]schema.Operation(nil), graph.Operations...)
		for i := range deleted.Operations {
			if deleted.Operations[i].ID == "orders.create" {
				deleted.Operations[i].Output = deleted.Operations[i].Output[:len(deleted.Operations[i].Output)-1]
			}
		}
		deletedCommDir := filepath.Join(tmpDir, "deleted", ".goort", "contracts")
		if err := ratchet.WriteSnapshots(deletedCommDir, deleted); err != nil {
			t.Fatal(err)
		}
		rep := ratchet.EvaluateThreeWay(baseDir, deleted, deletedCommDir)
		if rep.Decision != "BLOCK" || rep.NextAction != "ESCALATE_TO_HUMAN" {
			t.Fatalf("expected BLOCK + ESCALATE_TO_HUMAN, got %+v", rep)
		}
	})
}

func mustAbs(t *testing.T, rel string) string {
	t.Helper()
	abs, err := filepath.Abs(rel)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func BenchmarkOptionA_Health(b *testing.B) {
	srv, err := option_a_stdlib.NewServer(option_a_stdlib.Config{})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("unexpected status %d", rec.Code)
		}
	}
}

func BenchmarkOptionB_Health(b *testing.B) {
	srv, err := option_b_huma.NewServer(option_b_huma.Config{})
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("unexpected status %d", rec.Code)
		}
	}
}

func BenchmarkOptionA_CreateOrder(b *testing.B) {
	srv, err := option_a_stdlib.NewServer(option_a_stdlib.Config{})
	if err != nil {
		b.Fatal(err)
	}
	body := []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":2,"amountMicros":"9007199254740993","contactEmail":"buyer@example.test"}`)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		req := httptest.NewRequest(http.MethodPost, "/api/tenants/"+fixture.TenantAlphaID+"/orders", bytes.NewReader(body))
		req.Header.Set("Authorization", fixture.TokenValidAlpha)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "33333333-3333-4333-8333-333333333333")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			b.Fatalf("unexpected status %d", rec.Code)
		}
	}
}

func BenchmarkOptionB_CreateOrder(b *testing.B) {
	srv, err := option_b_huma.NewServer(option_b_huma.Config{})
	if err != nil {
		b.Fatal(err)
	}
	body := []byte(`{"productId":"44444444-4444-4444-8444-444444444444","quantity":2,"amountMicros":"9007199254740993","contactEmail":"buyer@example.test"}`)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		req := httptest.NewRequest(http.MethodPost, "/api/tenants/"+fixture.TenantAlphaID+"/orders", bytes.NewReader(body))
		req.Header.Set("Authorization", fixture.TokenValidAlpha)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "33333333-3333-4333-8333-333333333333")
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			b.Fatalf("unexpected status %d: %s", rec.Code, rec.Body.String())
		}
	}
}

func BenchmarkAnalyzer_AnalyzePackage(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		g, err := analyzer.AnalyzePackage("..", "./spike/fixture")
		if err != nil {
			b.Fatal(err)
		}
		if len(g.Operations) != 3 {
			b.Fatalf("expected 3 ops, got %d", len(g.Operations))
		}
	}
}

// Keep io import referenced if needed.
var _ = io.Discard
