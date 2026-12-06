package goort_test

import (
	"bytes"
	jsonv2 "encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort"
)

func FuzzStrictJSONBody(f *testing.F) {
	f.Add([]byte(`{"productId":"` + productID + `","quantity":1,"amountMicros":"100","contactEmail":"a@b.test"}`))
	f.Add([]byte(`{}`))
	f.Add([]byte(`null`))
	f.Add([]byte(`{"productId":"` + productID + `","quantity":1,"quantity":2,"amountMicros":"100","contactEmail":"a@b.test"}`))
	f.Add([]byte("{\"note\":\"\xff\xfe\"}"))
	f.Add([]byte(`{"productId":"` + productID + `","quantity":1,"amountMicros":100,"contactEmail":"SENTINEL_FUZZ_SECRET"}`))

	app, cnt := newCanonicalApp(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		const fuzzSentinel = "SENTINEL_FUZZ_SECRET"
		cnt.reset()

		// 1. Unauthenticated request must never decode or invoke handler regardless of body.
		unauthReq := httptest.NewRequest(http.MethodPost, "/api/tenants/"+tenantAlphaID+"/orders", bytes.NewReader(data))
		unauthReq.Header.Set("Content-Type", "application/json")
		unauthReq.Header.Set("Idempotency-Key", idempKey)
		unauthRec := httptest.NewRecorder()
		app.ServeHTTP(unauthRec, unauthReq)
		if unauthRec.Code != http.StatusUnauthorized || cnt.DecodeCalls.Load() != 0 || cnt.HandlerCalls.Load() != 0 {
			t.Fatalf("auth bypass or decode before auth: code=%d decode=%d handler=%d", unauthRec.Code, cnt.DecodeCalls.Load(), cnt.HandlerCalls.Load())
		}

		// 2. Authenticated request: must never panic, never echo sentinel, never execute handler on 4xx.
		cnt.reset()
		rec := doOrderReq(app, data, "", nil)
		if rec.Code >= 400 && rec.Code < 500 && cnt.HandlerCalls.Load() != 0 {
			t.Fatalf("handler executed on 4xx (%d)", rec.Code)
		}
		if strings.Contains(rec.Body.String(), fuzzSentinel) {
			t.Fatalf("response echoed sentinel: %s", rec.Body.String())
		}
		// Any 201 must only come from valid JSON object with valid email & positive quantity.
		if rec.Code == http.StatusCreated && bytes.Contains(data, []byte(fuzzSentinel)) {
			t.Fatalf("invalid email sentinel accepted as 201")
		}
	})
}

func FuzzSensitiveDecode(f *testing.F) {
	f.Add([]byte(`"buyer@example.test"`))
	f.Add([]byte(`"SENTINEL_FUZZ_EMAIL"`))
	f.Add([]byte(`12345`))
	f.Add([]byte(`null`))
	f.Add([]byte(`{"nested":"SENTINEL_FUZZ_EMAIL"}`))
	f.Add([]byte("\"\xff\xfe\""))

	f.Fuzz(func(t *testing.T, data []byte) {
		var s goort.Sensitive[string]
		err := jsonv2.Unmarshal(data, &s)
		if err != nil && bytes.Contains(data, []byte("SENTINEL_FUZZ_EMAIL")) {
			if strings.Contains(err.Error(), "SENTINEL_FUZZ_EMAIL") {
				t.Fatalf("decode error leaked input: %v", err)
			}
		}
		// Never leak via fmt or marshal regardless of input.
		if strings.Contains(s.String(), "SENTINEL_FUZZ_EMAIL") || strings.Contains(s.GoString(), "SENTINEL_FUZZ_EMAIL") {
			t.Fatalf("Sensitive formatter leaked input")
		}
		if b, merr := jsonv2.Marshal(s); merr == nil || bytes.Contains(b, []byte("SENTINEL_FUZZ_EMAIL")) {
			t.Fatalf("Sensitive marshaling succeeded or leaked")
		}
	})
}
