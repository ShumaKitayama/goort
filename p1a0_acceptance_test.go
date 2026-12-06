package goort_test

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	g "github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/internal/privacy"
)

func TestP1a0_A01_A02_A03_A04_RequiredAndPathRules(t *testing.T) {
	// A03: required *T must be rejected at registration
	type badReqPtr struct {
		Body struct {
			Name *string `json:"name" goort:"required,non_sensitive"`
		}
	}
	if _, err := g.New(g.Options{AppID: "a03-bad"},
		g.PublicPost(g.PublicSpec{ID: "a03.post", Path: "/a03"}, func(context.Context, badReqPtr) (g.NoContent, error) {
			return g.NoContent{}, nil
		}),
	); err == nil {
		t.Fatalf("P1a0-A03: expected registration error for required *string")
	}

	// A04: pointer in Path must be rejected at registration
	type badPathPtr struct {
		Path struct {
			ID *string `path:"id"`
		}
	}
	if _, err := g.New(g.Options{AppID: "a04-bad"},
		g.PublicGet(g.PublicSpec{ID: "a04.get", Path: "/items/{id}"}, func(context.Context, badPathPtr) (g.NoContent, error) {
			return g.NoContent{}, nil
		}),
	); err == nil {
		t.Fatalf("P1a0-A04: expected registration error for pointer in Path")
	}

	// A01 & A02 & A04: required non-pointer T
	handlerCalls := 0
	type validReq struct {
		Path struct {
			ItemID string `path:"itemId" goort:"non_sensitive"`
		}
		Body struct {
			Count int32    `json:"count" goort:"required,non_sensitive"`
			Flag  bool     `json:"flag" goort:"required,non_sensitive"`
			Label string   `json:"label" goort:"required,non_sensitive"`
			Tags  []string `json:"tags" goort:"required,non_sensitive"`
		}
	}
	type outDTO struct {
		OK bool `json:"ok" goort:"non_sensitive"`
	}
	app, err := g.New(g.Options{AppID: "a01-a02-app"},
		g.PublicPost(g.PublicSpec{ID: "a01.post", Path: "/items/{itemId}"}, func(_ context.Context, _ validReq) (outDTO, error) {
			handlerCalls++
			return outDTO{OK: true}, nil
		}),
	)
	if err != nil {
		t.Fatalf("goort.New failed: %v", err)
	}
	srv := httptest.NewServer(app)
	defer srv.Close()

	// A01: missing required key -> 400, handler 0 times
	resp, err := http.Post(srv.URL+"/items/abc", "application/json", strings.NewReader(`{"flag":false,"label":"","tags":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || handlerCalls != 0 {
		t.Fatalf("P1a0-A01 missing: status=%d calls=%d", resp.StatusCode, handlerCalls)
	}

	// A01: explicit null for required field -> 400, handler 0 times
	resp, err = http.Post(srv.URL+"/items/abc", "application/json", strings.NewReader(`{"count":null,"flag":false,"label":"","tags":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || handlerCalls != 0 {
		t.Fatalf("P1a0-A01 null: status=%d calls=%d", resp.StatusCode, handlerCalls)
	}

	// A04: explicit null for required slice -> 400, handler 0 times
	resp, err = http.Post(srv.URL+"/items/abc", "application/json", strings.NewReader(`{"count":0,"flag":false,"label":"","tags":null}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || handlerCalls != 0 {
		t.Fatalf("P1a0-A04 null slice: status=%d calls=%d", resp.StatusCode, handlerCalls)
	}

	// A02: 0 / false / "" without constraints -> 200
	resp, err = http.Post(srv.URL+"/items/abc", "application/json", strings.NewReader(`{"count":0,"flag":false,"label":"","tags":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || handlerCalls != 1 {
		t.Fatalf("P1a0-A02 zero values: status=%d calls=%d", resp.StatusCode, handlerCalls)
	}
}

func TestP1a0_B01_B02_B03_B04_B05_OptionalAndNullability(t *testing.T) {
	// B01: optional non-pointer whose zero value violates constraints must be rejected
	b01Cases := []struct {
		name string
		app  func() (*g.App, error)
	}{
		{"int32 min=1", func() (*g.App, error) {
			type in struct {
				Body struct {
					N int32 `json:"n" goort:"min=1,non_sensitive"`
				}
			}
			return g.New(g.Options{AppID: "b01-int"}, g.PublicPost(g.PublicSpec{ID: "b01.int", Path: "/b01"}, func(context.Context, in) (g.NoContent, error) { return g.NoContent{}, nil }))
		}},
		{"string minLen=1", func() (*g.App, error) {
			type in struct {
				Body struct {
					S string `json:"s" goort:"minLen=1,non_sensitive"`
				}
			}
			return g.New(g.Options{AppID: "b01-str"}, g.PublicPost(g.PublicSpec{ID: "b01.str", Path: "/b01"}, func(context.Context, in) (g.NoContent, error) { return g.NoContent{}, nil }))
		}},
		{"string uuid", func() (*g.App, error) {
			type in struct {
				Body struct {
					U string `json:"u" goort:"uuid,non_sensitive"`
				}
			}
			return g.New(g.Options{AppID: "b01-uuid"}, g.PublicPost(g.PublicSpec{ID: "b01.uuid", Path: "/b01"}, func(context.Context, in) (g.NoContent, error) { return g.NoContent{}, nil }))
		}},
		{"string email", func() (*g.App, error) {
			type in struct {
				Body struct {
					E string `json:"e" goort:"email,non_sensitive"`
				}
			}
			return g.New(g.Options{AppID: "b01-email"}, g.PublicPost(g.PublicSpec{ID: "b01.email", Path: "/b01"}, func(context.Context, in) (g.NoContent, error) { return g.NoContent{}, nil }))
		}},
		{"B05 optional non-pointer object with required child", func() (*g.App, error) {
			type child struct {
				Req string `json:"req" goort:"required,non_sensitive"`
			}
			type in struct {
				Body struct {
					Meta child `json:"meta"`
				}
			}
			return g.New(g.Options{AppID: "b05-obj"}, g.PublicPost(g.PublicSpec{ID: "b05.obj", Path: "/b05"}, func(context.Context, in) (g.NoContent, error) { return g.NoContent{}, nil }))
		}},
	}
	for _, tc := range b01Cases {
		if _, err := tc.app(); err == nil {
			t.Fatalf("P1a0-%s: expected registration rejection", tc.name)
		}
	}

	// B02, B03, B04, B05 runtime HTTP behavior
	type nestedReq struct {
		Code string `json:"code" goort:"required,non_sensitive"`
	}
	type inDTO struct {
		Query struct {
			Tag string `query:"tag" goort:"non_sensitive"`
		}
		Headers struct {
			XNote string `header:"X-Note" goort:"non_sensitive"`
		}
		Body struct {
			PtrMin1 *int32     `json:"ptrMin1" goort:"min=1,non_sensitive"`
			Min0    int32      `json:"min0" goort:"min=0,non_sensitive"`
			Nested  *nestedReq `json:"nested"`
		}
	}
	type outDTO struct {
		GotNil   bool   `json:"gotNil" goort:"non_sensitive"`
		Min0     int32  `json:"min0" goort:"non_sensitive"`
		QueryTag string `json:"queryTag" goort:"non_sensitive"`
		Header   string `json:"header" goort:"non_sensitive"`
	}
	calls := 0
	app, err := g.New(g.Options{AppID: "b02-b05-app"},
		g.PublicPost(g.PublicSpec{ID: "b.post", Path: "/b", Status: http.StatusOK}, func(_ context.Context, in inDTO) (outDTO, error) {
			calls++
			return outDTO{
				GotNil:   in.Body.PtrMin1 == nil,
				Min0:     in.Body.Min0,
				QueryTag: in.Query.Tag,
				Header:   in.Headers.XNote,
			}, nil
		}),
	)
	if err != nil {
		t.Fatalf("goort.New failed: %v", err)
	}
	srv := httptest.NewServer(app)
	defer srv.Close()

	// B02 omit + B03 omit + B04 query="null"
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/b?tag=null", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Note", "null")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(bodyBytes), `"gotNil":true`) || !strings.Contains(string(bodyBytes), `"queryTag":"null"`) {
		t.Fatalf("P1a0-B02/B03/B04 omit+query: status=%d body=%s", resp.StatusCode, string(bodyBytes))
	}

	// B02 null -> 200 nil
	resp, err = http.Post(srv.URL+"/b", "application/json", strings.NewReader(`{"ptrMin1":null}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("P1a0-B02 null: status=%d", resp.StatusCode)
	}

	// B02 0 -> 400
	prevCalls := calls
	resp, err = http.Post(srv.URL+"/b", "application/json", strings.NewReader(`{"ptrMin1":0}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || calls != prevCalls {
		t.Fatalf("P1a0-B02 0: status=%d calls=%d", resp.StatusCode, calls)
	}

	// B02 1 -> 200
	resp, err = http.Post(srv.URL+"/b", "application/json", strings.NewReader(`{"ptrMin1":1}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("P1a0-B02 1: status=%d", resp.StatusCode)
	}

	// B03 min0 explicit null -> 400
	prevCalls = calls
	resp, err = http.Post(srv.URL+"/b", "application/json", strings.NewReader(`{"min0":null}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || calls != prevCalls {
		t.Fatalf("P1a0-B03 null: status=%d calls=%d", resp.StatusCode, calls)
	}

	// B05 nested {} missing required child -> 400, handler not called
	prevCalls = calls
	resp, err = http.Post(srv.URL+"/b", "application/json", strings.NewReader(`{"nested":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || calls != prevCalls {
		t.Fatalf("P1a0-B05 nested empty: status=%d calls=%d", resp.StatusCode, calls)
	}
}

func TestP1a0_C01_to_C07_OutputEnforcementLoopback(t *testing.T) {
	type childOut struct {
		Code string `json:"code" goort:"minLen=2,non_sensitive"`
	}
	type fullOut struct {
		Quantity int32      `json:"quantity" goort:"min=1,non_sensitive"`
		SafeID   int64      `json:"safeId,string" goort:"min=9007199254740993,non_sensitive"`
		OptNote  string     `json:"optNote,omitzero" goort:"minLen=5,non_sensitive"`
		PtrNull  *string    `json:"ptrNull" goort:"minLen=5,non_sensitive"`
		Tags     []string   `json:"tags" goort:"non_sensitive"`
		Items    []childOut `json:"items" goort:"non_sensitive"`
		Secret   string     `json:"secret" goort:"minLen=5,non_sensitive"`
	}
	type inWithPII struct {
		Body struct {
			Mode string                    `json:"mode" goort:"required,non_sensitive"`
			PII  privacy.Sensitive[string] `json:"pii" goort:"required"`
		}
	}

	app, err := g.New(g.Options{AppID: "c-out-app", MaxResponseBytes: 512},
		g.PublicPost(g.PublicSpec{ID: "c.post", Path: "/out", Status: http.StatusOK}, func(_ context.Context, in inWithPII) (fullOut, error) {
			switch in.Body.Mode {
			case "ok":
				return fullOut{Quantity: 1, SafeID: 9007199254740993, Secret: "valid-secret", Items: []childOut{{Code: "ab"}}}, nil
			case "bad-qty":
				return fullOut{Quantity: 0, SafeID: 9007199254740993, Secret: "SECRET-PII-RAW"}, nil
			case "bad-int64":
				// 9007199254740992 == 2^53 (float64 loses precision vs 9007199254740993)
				return fullOut{Quantity: 1, SafeID: 9007199254740992, Secret: "valid-secret"}, nil
			case "bad-nested":
				return fullOut{Quantity: 1, SafeID: 9007199254740993, Secret: "valid-secret", Items: []childOut{{Code: "x"}}}, nil
			case "too-large":
				return fullOut{Quantity: 1, SafeID: 9007199254740993, Secret: strings.Repeat("a", 600)}, nil
			default:
				return fullOut{Quantity: 1, SafeID: 9007199254740993, Secret: "valid-secret"}, nil
			}
		}),
		g.PublicGet(g.PublicSpec{ID: "c.get", Path: "/headcheck", Status: http.StatusOK}, func(_ context.Context, _ g.NoInput) (fullOut, error) {
			return fullOut{Quantity: 0, SafeID: 9007199254740993, Secret: "valid-secret"}, nil
		}),
		g.PublicGet(g.PublicSpec{ID: "c.nocontent", Path: "/nocontent", Status: http.StatusNoContent}, func(_ context.Context, _ g.NoInput) (g.NoContent, error) {
			return g.NoContent{}, nil
		}),
	)
	if err != nil {
		t.Fatalf("goort.New failed: %v", err)
	}
	srv := httptest.NewServer(app)
	defer srv.Close()

	post := func(mode string) (int, string) {
		resp, err := http.Post(srv.URL+"/out", "application/json", bytes.NewReader(fmt.Appendf(nil, `{"mode":%q,"pii":"RAW-SENSITIVE-TOKEN"}`, mode)))
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode, string(b)
	}

	// C02 + C04 (omitzero skipped, ptrNull=null, nil Tags->[])
	if st, body := post("ok"); st != http.StatusOK || !strings.Contains(body, `"tags":[]`) || !strings.Contains(body, `"ptrNull":null`) {
		t.Fatalf("P1a0-C02/C04 failed: status=%d body=%s", st, body)
	}
	// C01 + C06: bad-qty -> 500 INTERNAL_ERROR without leaking raw values or PII
	if st, body := post("bad-qty"); st != http.StatusInternalServerError || strings.Contains(body, "SECRET-PII-RAW") || strings.Contains(body, "RAW-SENSITIVE-TOKEN") {
		t.Fatalf("P1a0-C01/C06 failed: status=%d body=%s", st, body)
	}
	// C05: exact int64 precision (9007199254740992 < 9007199254740993 -> 500)
	if st, body := post("bad-int64"); st != http.StatusInternalServerError {
		t.Fatalf("P1a0-C05 failed: status=%d body=%s", st, body)
	}
	// C03: nested slice element constraint violation -> 500
	if st, body := post("bad-nested"); st != http.StatusInternalServerError {
		t.Fatalf("P1a0-C03 failed: status=%d body=%s", st, body)
	}
	// C07: MaxResponseBytes exceeded -> 500
	if st, body := post("too-large"); st != http.StatusInternalServerError {
		t.Fatalf("P1a0-C07 max response bytes failed: status=%d body=%s", st, body)
	}
	// C07: GET vs HEAD consistency on output violation
	getResp, err := http.Get(srv.URL + "/headcheck")
	if err != nil {
		t.Fatal(err)
	}
	getResp.Body.Close()
	headResp, err := http.Head(srv.URL + "/headcheck")
	if err != nil {
		t.Fatal(err)
	}
	headBody, _ := io.ReadAll(headResp.Body)
	headResp.Body.Close()
	if getResp.StatusCode != http.StatusInternalServerError || headResp.StatusCode != http.StatusInternalServerError || len(headBody) != 0 {
		t.Fatalf("P1a0-C07 GET/HEAD mismatch: get=%d head=%d headBodyLen=%d", getResp.StatusCode, headResp.StatusCode, len(headBody))
	}
	// C07: 204 NoContent
	ncResp, err := http.Get(srv.URL + "/nocontent")
	if err != nil {
		t.Fatal(err)
	}
	ncBody, _ := io.ReadAll(ncResp.Body)
	ncResp.Body.Close()
	if ncResp.StatusCode != http.StatusNoContent || len(ncBody) != 0 {
		t.Fatalf("P1a0-C07 204 failed: status=%d bodyLen=%d", ncResp.StatusCode, len(ncBody))
	}
}

type p1a0TestAuth struct{}

func (p1a0TestAuth) Authenticate(r *http.Request) (g.Identity, error) {
	if r.Header.Get("Authorization") == "Bearer ok" {
		return g.Identity{Principal: "u1"}, nil
	}
	return g.Identity{}, fmt.Errorf("unauthorized")
}

func (p1a0TestAuth) AuthorizeAuth(context.Context, g.Identity, string) error { return nil }
func (p1a0TestAuth) AuthorizeTenant(context.Context, g.Identity, string, string) error {
	return nil
}

func TestP1a0_C04_OutputSerializationDoesNotMutateHandlerPointers(t *testing.T) {
	type itemDTO struct {
		Tags []string `json:"tags" goort:"non_sensitive"`
	}
	type outDTO struct {
		Items  []*itemDTO `json:"items" goort:"non_sensitive"`
		Single *itemDTO   `json:"single" goort:"non_sensitive"`
	}
	elem := &itemDTO{Tags: nil}
	single := &itemDTO{Tags: nil}

	app, err := g.New(g.Options{AppID: "c04-no-mutate"},
		g.PublicGet(g.PublicSpec{ID: "c04.get", Path: "/c04", Status: http.StatusOK}, func(context.Context, g.NoInput) (outDTO, error) {
			return outDTO{
				Items:  []*itemDTO{elem},
				Single: single,
			}, nil
		}),
	)
	if err != nil {
		t.Fatalf("goort.New failed: %v", err)
	}
	srv := httptest.NewServer(app)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/c04")
	if err != nil {
		t.Fatal(err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, string(bodyBytes))
	}
	want := `{"items":[{"tags":[]}],"single":{"tags":[]}}`
	if strings.TrimSpace(string(bodyBytes)) != want {
		t.Fatalf("unexpected response body:\ngot:  %s\nwant: %s", string(bodyBytes), want)
	}
	if elem.Tags != nil {
		t.Fatalf("Finding 1 regression: handler's []*DTO element Tags was mutated from nil to %#v", elem.Tags)
	}
	if single.Tags != nil {
		t.Fatalf("Finding 1 regression: handler's *DTO field Tags was mutated from nil to %#v", single.Tags)
	}
}

func TestP1a0_NamedPointerTypeParity(t *testing.T) {
	type Count *int32
	type inDTO struct {
		Query struct {
			Limit Count `query:"limit" goort:"min=1,non_sensitive"`
		}
		Body struct {
			Count Count `json:"count" goort:"min=1,non_sensitive"`
		}
	}
	type outDTO struct {
		HasLimit bool `json:"hasLimit" goort:"non_sensitive"`
		HasCount bool `json:"hasCount" goort:"non_sensitive"`
	}
	app, err := g.New(g.Options{AppID: "named-ptr-app"},
		g.PublicPost(g.PublicSpec{ID: "namedptr.post", Path: "/namedptr", Status: http.StatusOK}, func(_ context.Context, in inDTO) (outDTO, error) {
			return outDTO{HasLimit: in.Query.Limit != nil, HasCount: in.Body.Count != nil}, nil
		}),
	)
	if err != nil {
		t.Fatalf("goort.New failed for defined pointer type Count *int32: %v", err)
	}
	srv := httptest.NewServer(app)
	defer srv.Close()

	resp, err := http.Post(srv.URL+"/namedptr?limit=5", "application/json", strings.NewReader(`{"count":5}`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), `"hasLimit":true`) || !strings.Contains(string(b), `"hasCount":true`) {
		t.Fatalf("expected 200 with both present, got %d: %s", resp.StatusCode, string(b))
	}

	resp, err = http.Post(srv.URL+"/namedptr", "application/json", strings.NewReader(`{"count":null}`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(b), `"hasLimit":false`) || !strings.Contains(string(b), `"hasCount":false`) {
		t.Fatalf("expected 200 with both nil, got %d: %s", resp.StatusCode, string(b))
	}
}

func TestP1a0_D01_to_D06_EffectiveBodyLimitLoopback(t *testing.T) {
	type bodyIn struct {
		Body struct {
			Name string `json:"name" goort:"non_sensitive"`
		}
	}
	type emptyBodyIn struct {
		Body struct{}
	}

	// D01: InteractiveRead with Body (including empty Body struct{}) rejected at registration
	if _, err := g.New(g.Options{AppID: "d01-bad"},
		g.PublicPost(g.PublicSpec{ID: "d01.post", Path: "/d01", Profile: g.InteractiveRead}, func(context.Context, bodyIn) (g.NoContent, error) {
			return g.NoContent{}, nil
		}),
	); err == nil {
		t.Fatalf("P1a0-D01: expected InteractiveRead+Body rejection")
	}
	if _, err := g.New(g.Options{AppID: "d01-empty"},
		g.PublicPost(g.PublicSpec{ID: "d01.empty", Path: "/d01e", Profile: g.InteractiveRead}, func(context.Context, emptyBodyIn) (g.NoContent, error) {
			return g.NoContent{}, nil
		}),
	); err == nil {
		t.Fatalf("P1a0-D01: expected InteractiveRead+empty Body rejection")
	}

	// D02, D03, D04, D06 over real TCP
	calls := 0
	app, err := g.New(g.Options{
		AppID:         "d-body-app",
		MaxBodyBytes:  12,
		Authenticator: p1a0TestAuth{},
		Authorizer:    p1a0TestAuth{},
	},
		g.PublicPost(g.PublicSpec{ID: "d02.post", Path: "/d02", Status: http.StatusNoContent}, func(_ context.Context, _ bodyIn) (g.NoContent, error) {
			calls++
			return g.NoContent{}, nil
		}),
		g.AuthPost(g.AuthSpec{ID: "d06.post", Path: "/d06", Status: http.StatusNoContent}, func(_ g.AuthContext, _ bodyIn) (g.NoContent, error) {
			calls++
			return g.NoContent{}, nil
		}),
	)
	if err != nil {
		t.Fatalf("goort.New failed: %v", err)
	}
	srv := httptest.NewServer(app)
	defer srv.Close()

	// D02: <=12 bytes -> 200
	resp, err := http.Post(srv.URL+"/d02", "application/json", strings.NewReader(`{"name":"a"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || calls != 1 {
		t.Fatalf("P1a0-D02 <=12 bytes: status=%d calls=%d", resp.StatusCode, calls)
	}

	// D02: >12 bytes -> 413, handler 0 times
	resp, err = http.Post(srv.URL+"/d02", "application/json", strings.NewReader(`{"name":"exceeds-twelve-bytes"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge || calls != 1 {
		t.Fatalf("P1a0-D02 >12 bytes: status=%d calls=%d", resp.StatusCode, calls)
	}

	// D03: raw TCP chunked encoding without Content-Length exceeding 12 bytes -> 413, handler 0 times
	addr := strings.TrimPrefix(srv.URL, "http://")
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	chunk := `{"name":"chunked-exceeds-limit"}`
	rawReq := fmt.Sprintf("POST /d02 HTTP/1.1\r\nHost: %s\r\nContent-Type: application/json\r\nTransfer-Encoding: chunked\r\nConnection: close\r\n\r\n%x\r\n%s\r\n0\r\n\r\n",
		addr, len(chunk), chunk)
	if _, err := io.WriteString(conn, rawReq); err != nil {
		t.Fatal(err)
	}
	httpResp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatal(err)
	}
	httpResp.Body.Close()
	if httpResp.StatusCode != http.StatusRequestEntityTooLarge || calls != 1 {
		t.Fatalf("P1a0-D03 chunked >12 bytes: status=%d calls=%d", httpResp.StatusCode, calls)
	}

	// D06: unauthenticated request with >12 byte body returns 401 BEFORE body limit / handler
	resp, err = http.Post(srv.URL+"/d06", "application/json", strings.NewReader(`{"name":"exceeds-twelve-bytes"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized || calls != 1 {
		t.Fatalf("P1a0-D06 auth before body limit: status=%d calls=%d", resp.StatusCode, calls)
	}
}

func BenchmarkCreateOrderConstrained(b *testing.B) {
	type item struct {
		SKU string `json:"sku" goort:"required,minLen=2,maxLen=32,non_sensitive"`
		Qty int32  `json:"qty" goort:"required,min=1,max=100,non_sensitive"`
	}
	type inDTO struct {
		Body struct {
			OrderID string `json:"orderId" goort:"required,uuid,non_sensitive"`
			Items   []item `json:"items" goort:"required,non_sensitive"`
		}
	}
	type outDTO struct {
		OrderID string `json:"orderId" goort:"uuid,non_sensitive"`
		Total   int32  `json:"total" goort:"min=1,non_sensitive"`
	}
	app, err := g.New(g.Options{AppID: "bench-constrained"},
		g.PublicPost(g.PublicSpec{ID: "orders.create", Path: "/orders", Status: http.StatusCreated}, func(_ context.Context, in inDTO) (outDTO, error) {
			return outDTO{OrderID: in.Body.OrderID, Total: in.Body.Items[0].Qty}, nil
		}),
	)
	if err != nil {
		b.Fatal(err)
	}
	payload := []byte(`{"orderId":"11111111-1111-4111-8111-111111111111","items":[{"sku":"SKU-1","qty":2}]}`)
	b.ReportAllocs()
	for b.Loop() {
		req := httptest.NewRequest(http.MethodPost, "/orders", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			b.Fatalf("unexpected status %d", rec.Code)
		}
	}
}
