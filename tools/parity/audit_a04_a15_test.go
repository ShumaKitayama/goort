package parity_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/parity"
)

func TestAuditA04_DynamicSREUnknownAndSubMsPrecision(t *testing.T) {
	// Part 1: Dynamic SRE options (MaxGlobalConcurrency & Deadline) MUST produce StatusUnknown, NEVER StatusMatch.
	dynWS := writeParityFixture(t, `package h03h04
import (
	"context"
	"net/http"
	"time"
	g "github.com/ShumaKitayama/goort"
)
type Out struct { OK string `+"`json:\"ok\" goort:\"non_sensitive\"`"+` }
func Ping(context.Context, g.NoInput) (Out, error) { return Out{OK: "ok"}, nil }
func dynGlobal() int { return 64 }
func dynDeadline() time.Duration { return 3 * time.Second }
func NewApp() (*g.App, error) {
	return g.New(g.Options{AppID: "dyn-sre", MaxGlobalConcurrency: dynGlobal(), Deadline: dynDeadline()},
		g.PublicGet(g.PublicSpec{ID: "ping.get", Path: "/ping", Status: http.StatusOK}, Ping),
	)
}
`)
	res := agc.Analyze(dynWS, []string{"./..."}, nil)
	if res.LoadErr != nil || res.ExitCode() != 0 {
		t.Fatalf("Analyze failed: loadErr=%v exit=%d diags=%+v", res.LoadErr, res.ExitCode(), res.Graph.Diagnostics)
	}
	b, err := schema.CanonicalJSON(res.Contract)
	if err != nil {
		t.Fatal(err)
	}
	// Even if runtime happened to match other fields, dynamic SRE MUST return StatusUnknown, NEVER StatusMatch!
	rep, err := parity.CompareContractJSON(b, "dyn-sre", goort.RegistrySnapshot{
		AppID:             "dyn-sre",
		GlobalConcurrency: 64,
		CSRF:              goort.RegistryCSRFContract{Mechanism: "net_http_cross_origin_protection"},
		Operations: []goort.RegistryOperation{{
			ID: "ping.get", Method: "GET", RoutePattern: "/ping", SuccessStatus: 200,
			Access:  goort.RegistryAccess{Level: "public"},
			Profile: "InteractiveRead",
			EffectiveLimits: goort.RegistryLimits{
				DeadlineMs: 3000, MaxBodyBytes: 0, MaxResponseBytes: 4 * 1024 * 1024,
				MaxProfileConcurrency: 32, MaxGlobalConcurrency: 64,
			},
			InputSchemaJSON:  []byte(`{}`),
			OutputSchemaJSON: []byte(`[{"name":"ok","source":"output","inputRequired":false,"inputNullable":false,"presenceDistinguishable":false,"outputNullable":false,"outputOmission":"never","wireFormat":"string","constraints":{},"privacy":"non_sensitive"}]`),
			ErrorSpecs:       []goort.ErrorSpec{},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Status != parity.StatusUnknown {
		t.Fatalf("A04: dynamic SRE options MUST return StatusUnknown (never %s), diffs=%+v", rep.Status, rep.Diffs)
	}

	// Part 2: Sub-millisecond (500µs) and non-integer ms (1500µs) Deadlines MUST match Runtime nanosecond precision.
	for _, tc := range []struct {
		name string
		expr string
		dur  time.Duration
	}{
		{"sub_ms_500us", "500 * time.Microsecond", 500 * time.Microsecond},
		{"non_int_1500us", "1500 * time.Microsecond", 1500 * time.Microsecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := writeParityFixture(t, `package h03h04
import (
	"context"
	"net/http"
	"time"
	g "github.com/ShumaKitayama/goort"
)
type Out struct { OK string `+"`json:\"ok\" goort:\"non_sensitive\"`"+` }
func Ping(context.Context, g.NoInput) (Out, error) { return Out{OK: "ok"}, nil }
func NewApp() (*g.App, error) {
	return g.New(g.Options{AppID: "prec-api", Deadline: `+tc.expr+`},
		g.PublicGet(g.PublicSpec{ID: "ping.get", Path: "/ping", Status: http.StatusOK}, Ping),
	)
}
`)
			r := agc.Analyze(ws, []string{"./..."}, nil)
			if r.LoadErr != nil || r.ExitCode() != 0 {
				t.Fatalf("Analyze failed: loadErr=%v exit=%d diags=%+v", r.LoadErr, r.ExitCode(), r.Graph.Diagnostics)
			}
			app, err := goort.New(goort.Options{AppID: "prec-api", Deadline: tc.dur},
				goort.PublicGet(goort.PublicSpec{ID: "ping.get", Path: "/ping", Status: http.StatusOK},
					func(_ context.Context, _ goort.NoInput) (struct {
						OK string `json:"ok" goort:"non_sensitive"`
					}, error) {
						return struct {
							OK string `json:"ok" goort:"non_sensitive"`
						}{OK: "ok"}, nil
					}),
			)
			if err != nil {
				t.Fatal(err)
			}
			cb, _ := schema.CanonicalJSON(r.Contract)
			pr, err := parity.CompareContractJSON(cb, "prec-api", app.InspectRegistry())
			if err != nil {
				t.Fatal(err)
			}
			if pr.Status != parity.StatusMatch {
				t.Fatalf("A04 (%s): expected StatusMatch between Runtime and AGC, got %s diffs=%+v", tc.name, pr.Status, pr.Diffs)
			}
		})
	}
}

func TestAuditA15_InvalidStaticCSRFOriginsRejectedByAGC(t *testing.T) {
	for _, badOrigin := range []string{
		"https://app.example.test/path",
		"https://app.example.test?q=1",
		"not-an-origin",
	} {
		t.Run(badOrigin, func(t *testing.T) {
			ws := writeParityFixture(t, `package h03h04
import (
	"context"
	"net/http"
	g "github.com/ShumaKitayama/goort"
)
type Out struct { OK string `+"`json:\"ok\" goort:\"non_sensitive\"`"+` }
func Ping(context.Context, g.NoInput) (Out, error) { return Out{OK: "ok"}, nil }
func NewApp() (*g.App, error) {
	return g.New(g.Options{AppID: "csrf-bad", TrustedOrigins: []string{`+"\""+badOrigin+"\""+`}},
		g.PublicGet(g.PublicSpec{ID: "ping.get", Path: "/ping", Status: http.StatusOK}, Ping),
	)
}
`)
			// Runtime rejects it:
			if _, err := goort.New(goort.Options{AppID: "csrf-bad", TrustedOrigins: []string{badOrigin}},
				goort.PublicGet(goort.PublicSpec{ID: "ping.get", Path: "/ping", Status: http.StatusOK},
					func(_ context.Context, _ goort.NoInput) (struct {
						OK string `json:"ok"`
					}, error) {
						return struct {
							OK string `json:"ok"`
						}{}, nil
					}),
			); err == nil {
				t.Fatalf("expected runtime goort.New to reject %q", badOrigin)
			}

			// AGC MUST also reject it with ExitCode() != 0!
			res := agc.Analyze(ws, []string{"./..."}, nil)
			if res.ExitCode() == 0 {
				t.Fatalf("A15: AGC MUST reject invalid static TrustedOrigin %q (got ExitCode 0)", badOrigin)
			}
		})
	}
}
