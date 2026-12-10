package main_test

import (
	"bytes"
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"example.com/goort-fullstack-backend/internal/fixtureauth"
	"example.com/goort-fullstack-backend/internal/tasks"
)

func TestBackend_DEV02_AuthTenantInt64AndSecretSafety(t *testing.T) {
	const secretSentinel = "GOORT_SYNTHETIC_SECRET_SENTINEL_P1B2A_9981"

	auth, err := fixtureauth.NewProvider(fixtureauth.ModeBearer, secretSentinel)
	if err != nil {
		t.Fatal(err)
	}
	store := tasks.NewStore()
	app, err := tasks.NewBearerApp(store, auth)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(app)
	defer srv.Close()

	// DEV-02a: Public health succeeds without Authorization; /api/me rejects missing/invalid and accepts valid
	resp, err := srv.Client().Get(srv.URL + "/api/health")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("DEV-02a health status=%d want 200", resp.StatusCode)
	}

	respMeUnauth, err := srv.Client().Get(srv.URL + "/api/me")
	if err != nil {
		t.Fatal(err)
	}
	bodyUnauth, _ := io.ReadAll(respMeUnauth.Body)
	_ = respMeUnauth.Body.Close()
	if respMeUnauth.StatusCode != http.StatusUnauthorized || strings.Contains(string(bodyUnauth), secretSentinel) {
		t.Fatalf("DEV-02a/DEV-05a /api/me unauth status=%d body=%s", respMeUnauth.StatusCode, string(bodyUnauth))
	}

	reqMe, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/api/me", nil)
	reqMe.Header.Set("Authorization", "Bearer "+fixtureauth.TokenAlphaWriter)
	respMeAuth, err := srv.Client().Do(reqMe)
	if err != nil {
		t.Fatal(err)
	}
	_ = respMeAuth.Body.Close()
	if respMeAuth.StatusCode != http.StatusOK {
		t.Fatalf("DEV-02a /api/me auth status=%d want 200", respMeAuth.StatusCode)
	}

	// DEV-02b: Correct tenant succeeds; cross-tenant and insufficient permission fail
	reqListOK, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/api/tenants/tenant-alpha/tasks", nil)
	reqListOK.Header.Set("Authorization", "Bearer "+fixtureauth.TokenAlphaReader)
	respListOK, err := srv.Client().Do(reqListOK)
	if err != nil {
		t.Fatal(err)
	}
	listBytes, _ := io.ReadAll(respListOK.Body)
	_ = respListOK.Body.Close()
	if respListOK.StatusCode != http.StatusOK {
		t.Fatalf("DEV-02b reader list tenant-alpha status=%d", respListOK.StatusCode)
	}
	// DEV-02d: int64 > JS safe integer exact string round-trip
	if !strings.Contains(string(listBytes), `"9007199254740993"`) {
		t.Fatalf("DEV-02d expected int64 string 9007199254740993 in %s", string(listBytes))
	}

	// Cross-tenant (alpha-writer accessing tenant-beta) -> 403
	reqCross, _ := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/api/tenants/tenant-beta/tasks", nil)
	reqCross.Header.Set("Authorization", "Bearer "+fixtureauth.TokenAlphaWriter)
	respCross, err := srv.Client().Do(reqCross)
	if err != nil {
		t.Fatal(err)
	}
	_ = respCross.Body.Close()
	if respCross.StatusCode != http.StatusForbidden {
		t.Fatalf("DEV-02b cross-tenant status=%d want 403", respCross.StatusCode)
	}

	// Insufficient permission (alpha-reader creating task) -> 403
	reqNoPerm, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/tenants/tenant-alpha/tasks",
		strings.NewReader(`{"title":"Reader should fail"}`))
	reqNoPerm.Header.Set("Authorization", "Bearer "+fixtureauth.TokenAlphaReader)
	reqNoPerm.Header.Set("Content-Type", "application/json")
	respNoPerm, err := srv.Client().Do(reqNoPerm)
	if err != nil {
		t.Fatal(err)
	}
	_ = respNoPerm.Body.Close()
	if respNoPerm.StatusCode != http.StatusForbidden {
		t.Fatalf("DEV-02b insufficient permission status=%d want 403", respNoPerm.StatusCode)
	}

	// DEV-02c + DEV-05a: Duplicate title yields 409 TASK_DUPLICATE without leaking secretSentinel
	reqCreate, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/tenants/tenant-alpha/tasks",
		strings.NewReader(`{"title":"Verify contract snapshot"}`))
	reqCreate.Header.Set("Authorization", "Bearer "+fixtureauth.TokenAlphaWriter)
	reqCreate.Header.Set("Content-Type", "application/json")
	respDup, err := srv.Client().Do(reqCreate)
	if err != nil {
		t.Fatal(err)
	}
	dupBody, _ := io.ReadAll(respDup.Body)
	_ = respDup.Body.Close()
	if respDup.StatusCode != http.StatusConflict || !strings.Contains(string(dupBody), "TASK_DUPLICATE") {
		t.Fatalf("DEV-02c duplicate expected 409 TASK_DUPLICATE, got %d %s", respDup.StatusCode, string(dupBody))
	}
	if strings.Contains(string(dupBody), secretSentinel) {
		t.Fatalf("DEV-05a secret sentinel leaked in 409 response")
	}

	// Race-safety check on concurrent store reads/writes
	var wg sync.WaitGroup
	for i := range 5 {
		wg.Go(func() {
			_, _ = store.Create("tenant-alpha", "Concurrent "+string(rune('A'+i)), nil)
			_ = store.List("tenant-alpha")
		})
	}
	wg.Wait()
}

func TestBackend_DEV03b_CookieAndCSRFProtection(t *testing.T) {
	auth, err := fixtureauth.NewProvider(fixtureauth.ModeCookie, "")
	if err != nil {
		t.Fatal(err)
	}
	store := tasks.NewStore()
	app, err := tasks.NewCookieApp(store, auth)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(app)
	defer srv.Close()

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}

	// Hostile Origin on state-changing POST must be rejected with 403 CSRF_REJECTED
	reqHostile, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/tenants/tenant-alpha/tasks",
		bytes.NewBufferString(`{"title":"CSRF attack"}`))
	reqHostile.Header.Set("Content-Type", "application/json")
	reqHostile.Header.Set("Origin", "https://evil.example.test")
	reqHostile.AddCookie(&http.Cookie{Name: fixtureauth.SessionCookieName, Value: fixtureauth.TokenAlphaWriter})
	respHostile, err := client.Do(reqHostile)
	if err != nil {
		t.Fatal(err)
	}
	hostileBody, _ := io.ReadAll(respHostile.Body)
	_ = respHostile.Body.Close()
	if respHostile.StatusCode != http.StatusForbidden || !strings.Contains(string(hostileBody), "CSRF_REJECTED") {
		t.Fatalf("DEV-03b expected 403 CSRF_REJECTED for hostile Origin, got %d %s", respHostile.StatusCode, string(hostileBody))
	}

	// Same-origin POST with valid session cookie succeeds (201)
	reqSame, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+"/api/tenants/tenant-alpha/tasks",
		bytes.NewBufferString(`{"title":"Valid cookie task"}`))
	reqSame.Header.Set("Content-Type", "application/json")
	reqSame.Header.Set("Origin", srv.URL)
	reqSame.AddCookie(&http.Cookie{Name: fixtureauth.SessionCookieName, Value: fixtureauth.TokenAlphaWriter})
	respSame, err := client.Do(reqSame)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Item tasks.TaskItem `json:"item"`
	}
	rawSame, _ := io.ReadAll(respSame.Body)
	_ = respSame.Body.Close()
	if respSame.StatusCode != http.StatusCreated {
		t.Fatalf("DEV-03b expected 201 for same-origin cookie mutation, got %d %s", respSame.StatusCode, string(rawSame))
	}
	if err := json.Unmarshal(rawSame, &out); err != nil || out.Item.Title != "Valid cookie task" {
		t.Fatalf("DEV-03b decode failed: %v %s", err, string(rawSame))
	}
}
