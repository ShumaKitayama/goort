package goort_test

import (
	"bytes"
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	g "github.com/ShumaKitayama/goort"
)

type wireNestedDTO struct {
	Code  string   `json:"code" goort:"required,non_sensitive"`
	Items []string `json:"items,omitzero" goort:"non_sensitive"`
}

type wirePostIn struct {
	Path struct {
		ID int64 `path:"id" goort:"required"`
	}
	Query struct {
		Tag string `query:"tag" goort:"non_sensitive"`
	}
	Headers struct {
		Trace string `header:"X-Trace-Id" goort:"non_sensitive"`
	}
	Body struct {
		Count    int32         `json:"count" goort:"required,min=1,non_sensitive"`
		BigID    int64         `json:"bigId,string" goort:"required,non_sensitive"`
		Score    float64       `json:"score" goort:"required,non_sensitive"`
		When     time.Time     `json:"when" goort:"required,non_sensitive"`
		Optional *string       `json:"optional,omitzero" goort:"non_sensitive"`
		Nullable *string       `json:"nullable" goort:"non_sensitive"`
		Items    []string      `json:"items" goort:"non_sensitive"`
		Nested   wireNestedDTO `json:"nested" goort:"required"`
	}
}

type wireOut struct {
	Method   string        `json:"method" goort:"non_sensitive"`
	BigID    int64         `json:"bigId,string" goort:"non_sensitive"`
	Count    int32         `json:"count" goort:"non_sensitive"`
	Score    float64       `json:"score" goort:"non_sensitive"`
	When     time.Time     `json:"when" goort:"non_sensitive"`
	Omitted  string        `json:"omitted,omitzero" goort:"non_sensitive"`
	Nullable *string       `json:"nullable" goort:"non_sensitive"`
	NilSlice []string      `json:"nilSlice" goort:"non_sensitive"`
	EmptyArr []string      `json:"emptyArr" goort:"non_sensitive"`
	Nested   wireNestedDTO `json:"nested"`
}

type wirePathIDIn struct {
	Path struct {
		ID int64 `path:"id" goort:"required"`
	}
}

const wireErrDomain g.ErrorCode = "WIRE_DOMAIN_ERR"

func TestWireContract_RealLoopbackHTTP(t *testing.T) {
	now := time.Date(2026, 12, 5, 11, 0, 0, 0, time.UTC)
	app, err := g.New(
		g.Options{AppID: "wire-api"},
		g.PublicGet(g.PublicSpec{ID: "wire.get", Path: "/items/{id}", Status: http.StatusOK},
			func(_ context.Context, in struct {
				Path struct {
					ID int64 `path:"id" goort:"required"`
				}
			}) (wireOut, error) {
				return wireOut{
					Method:   http.MethodGet,
					BigID:    in.Path.ID,
					Count:    3,
					Score:    12.5,
					When:     now,
					Nullable: nil,
					NilSlice: nil,
					EmptyArr: []string{},
					Nested:   wireNestedDTO{Code: "N1"},
				}, nil
			}),
		g.PublicPost(g.PublicSpec{
			ID:     "wire.post",
			Path:   "/items/{id}",
			Status: http.StatusCreated,
			Errors: []g.ErrorSpec{{Code: wireErrDomain, Status: http.StatusConflict, Type: "https://example.com/problems/wire", Title: "Wire conflict"}},
		}, func(_ context.Context, in wirePostIn) (wireOut, error) {
			if in.Body.Count == 99 {
				return wireOut{}, g.Fail(wireErrDomain)
			}
			if in.Body.Count == 98 {
				return wireOut{Score: math.NaN()}, nil
			}
			return wireOut{
				Method:   http.MethodPost,
				BigID:    in.Body.BigID,
				Count:    in.Body.Count,
				Score:    in.Body.Score,
				When:     in.Body.When,
				Nullable: in.Body.Nullable,
				NilSlice: nil,
				EmptyArr: []string{},
				Nested:   in.Body.Nested,
			}, nil
		}),
		g.PublicPut(g.PublicSpec{ID: "wire.put", Path: "/items/{id}", Status: http.StatusOK},
			func(_ context.Context, _ wirePathIDIn) (wireOut, error) {
				return wireOut{Method: http.MethodPut, EmptyArr: []string{}, When: now, Nested: wireNestedDTO{Code: "PUT"}}, nil
			}),
		g.PublicPatch(g.PublicSpec{ID: "wire.patch", Path: "/items/{id}", Status: http.StatusOK},
			func(_ context.Context, _ wirePathIDIn) (wireOut, error) {
				return wireOut{Method: http.MethodPatch, EmptyArr: []string{}, When: now, Nested: wireNestedDTO{Code: "PATCH"}}, nil
			}),
		g.PublicDelete(g.PublicSpec{ID: "wire.delete", Path: "/items/{id}", Status: http.StatusNoContent},
			func(_ context.Context, _ wirePathIDIn) (g.NoContent, error) {
				return g.NoContent{}, nil
			}),
	)
	if err != nil {
		t.Fatalf("g.New failed: %v", err)
	}

	// Cross-check App.InspectRegistry()
	reg := app.InspectRegistry()
	if reg.AppID != "wire-api" || len(reg.Operations) != 5 {
		t.Fatalf("unexpected registry snapshot: appId=%q ops=%d", reg.AppID, len(reg.Operations))
	}

	// Start real loopback TCP HTTP server
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("loopback listen failed (run unsandboxed if blocked): %v", err)
	}
	srv := &http.Server{Handler: app}
	go func() { _ = srv.Serve(ln) }()
	defer func() { _ = srv.Shutdown(context.Background()) }()

	baseURL := "http://" + ln.Addr().String()
	client := &http.Client{Timeout: 5 * time.Second}

	// 1. GET + implicit HEAD
	respGet, err := client.Get(baseURL + "/items/9007199254740993")
	if err != nil {
		t.Fatal(err)
	}
	getBody, _ := io.ReadAll(respGet.Body)
	_ = respGet.Body.Close()
	if respGet.StatusCode != http.StatusOK || !strings.Contains(respGet.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("GET unexpected status=%d ct=%q body=%s", respGet.StatusCode, respGet.Header.Get("Content-Type"), getBody)
	}
	var gotMap map[string]any
	if err := jsonv2.Unmarshal(getBody, &gotMap); err != nil {
		t.Fatal(err)
	}
	if gotMap["bigId"] != "9007199254740993" {
		t.Fatalf("int64 must serialize as JSON string preserving 64-bit precision, got %#v", gotMap["bigId"])
	}
	if _, hasOmitted := gotMap["omitted"]; hasOmitted {
		t.Fatalf("omitzero zero field must be omitted, got %s", getBody)
	}
	if _, hasNullable := gotMap["nullable"]; !hasNullable || gotMap["nullable"] != nil {
		t.Fatalf("nullable nil field without omitzero must be JSON null, got %s", getBody)
	}
	// A05: non-omitted nil slice MUST serialize as [] (empty JSON array), NEVER null
	nilSliceVal, hasNilSlice := gotMap["nilSlice"].([]any)
	if !hasNilSlice || len(nilSliceVal) != 0 {
		t.Fatalf("A05: non-omitted nilSlice must serialize as JSON [], got %#v (body=%s)", gotMap["nilSlice"], getBody)
	}
	emptyArrVal, hasEmptyArr := gotMap["emptyArr"].([]any)
	if !hasEmptyArr || len(emptyArrVal) != 0 {
		t.Fatalf("A05: emptyArr must serialize as JSON [], got %#v", gotMap["emptyArr"])
	}
	nestedMap, ok := gotMap["nested"].(map[string]any)
	if !ok {
		t.Fatalf("expected nested object, got %#v", gotMap["nested"])
	}
	if _, hasNestedOmittedItems := nestedMap["items"]; hasNestedOmittedItems {
		t.Fatalf("A05: omitzero nil slice in nested DTO must be omitted, got %#v", nestedMap)
	}

	respHead, err := client.Head(baseURL + "/items/9007199254740993")
	if err != nil {
		t.Fatal(err)
	}
	headBody, _ := io.ReadAll(respHead.Body)
	_ = respHead.Body.Close()
	if respHead.StatusCode != http.StatusOK || len(headBody) != 0 {
		t.Fatalf("HEAD must return 200 with empty body, got status=%d len=%d", respHead.StatusCode, len(headBody))
	}

	// 2. POST with full DTO + int64 string + RFC3339 + nested
	reqBody := `{"count":2,"bigId":"9007199254740995","score":3.25,"when":"2026-12-05T11:00:00Z","nullable":null,"items":["a"],"nested":{"code":"OK"}}`
	reqPost, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL+"/items/1?tag=x", strings.NewReader(reqBody))
	reqPost.Header.Set("Content-Type", "application/json")
	reqPost.Header.Set("Sec-Fetch-Site", "same-origin")
	respPost, err := client.Do(reqPost)
	if err != nil {
		t.Fatal(err)
	}
	postBytes, _ := io.ReadAll(respPost.Body)
	_ = respPost.Body.Close()
	if respPost.StatusCode != http.StatusCreated {
		t.Fatalf("POST expected 201, got %d body=%s", respPost.StatusCode, postBytes)
	}

	// 3. Declared ErrorSpec -> RFC 9457 application/problem+json
	errBody := `{"count":99,"bigId":"1","score":1.0,"when":"2026-12-05T11:00:00Z","nullable":null,"items":[],"nested":{"code":"ERR"}}`
	reqErr, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL+"/items/1", strings.NewReader(errBody))
	reqErr.Header.Set("Content-Type", "application/json")
	reqErr.Header.Set("Sec-Fetch-Site", "same-origin")
	respErr, err := client.Do(reqErr)
	if err != nil {
		t.Fatal(err)
	}
	errBytes, _ := io.ReadAll(respErr.Body)
	_ = respErr.Body.Close()
	if respErr.StatusCode != http.StatusConflict || !strings.Contains(respErr.Header.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("expected 409 application/problem+json, got %d ct=%q body=%s", respErr.StatusCode, respErr.Header.Get("Content-Type"), errBytes)
	}

	// 4. Framework validation error (min=1 violated) -> 400 Problem Details
	badBody := `{"count":0,"bigId":"1","score":1.0,"when":"2026-12-05T11:00:00Z","nullable":null,"items":[],"nested":{"code":"BAD"}}`
	reqBad, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL+"/items/1", strings.NewReader(badBody))
	reqBad.Header.Set("Content-Type", "application/json")
	reqBad.Header.Set("Sec-Fetch-Site", "same-origin")
	respBad, err := client.Do(reqBad)
	if err != nil {
		t.Fatal(err)
	}
	_ = respBad.Body.Close()
	if respBad.StatusCode != http.StatusBadRequest || !strings.Contains(respBad.Header.Get("Content-Type"), "application/problem+json") {
		t.Fatalf("expected 400 application/problem+json on validation error, got %d ct=%q", respBad.StatusCode, respBad.Header.Get("Content-Type"))
	}

	// 5. Non-finite float64 (NaN) on output -> rejected (500 Problem Details, never invalid JSON NaN)
	nanBody := `{"count":98,"bigId":"1","score":1.0,"when":"2026-12-05T11:00:00Z","nullable":null,"items":[],"nested":{"code":"NAN"}}`
	reqNaN, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL+"/items/1", strings.NewReader(nanBody))
	reqNaN.Header.Set("Content-Type", "application/json")
	reqNaN.Header.Set("Sec-Fetch-Site", "same-origin")
	respNaN, err := client.Do(reqNaN)
	if err != nil {
		t.Fatal(err)
	}
	_ = respNaN.Body.Close()
	if respNaN.StatusCode < 500 {
		t.Fatalf("expected 5xx on non-finite NaN output, got %d", respNaN.StatusCode)
	}

	// 6. PUT, PATCH, and DELETE 204 No Content
	for _, tc := range []struct {
		method string
		want   int
		empty  bool
	}{
		{http.MethodPut, http.StatusOK, false},
		{http.MethodPatch, http.StatusOK, false},
		{http.MethodDelete, http.StatusNoContent, true},
	} {
		req, _ := http.NewRequestWithContext(t.Context(), tc.method, baseURL+"/items/1", bytes.NewReader(nil))
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Fatalf("%s expected status %d, got %d", tc.method, tc.want, resp.StatusCode)
		}
		if tc.empty && len(b) != 0 {
			t.Fatalf("%s 204 must have empty body, got %q", tc.method, b)
		}
	}
	_ = errors.New
}
