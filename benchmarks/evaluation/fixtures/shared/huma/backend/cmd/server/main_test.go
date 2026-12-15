package main

import (
	"encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"example.com/tasks-starter-backend/internal/fixtureauth"
	"example.com/tasks-starter-backend/internal/tasks"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func inProcessClient(h http.Handler) *http.Client {
	return &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			return rec.Result(), nil
		}),
	}
}

func doRequest(t *testing.T, client *http.Client, url, authHeader string) (int, []byte) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, body
}

func TestTasksList_AuthTenantIsolationAndNegativeCases(t *testing.T) {
	const (
		secretSentinel = "TASKS_SYNTHETIC_SECRET_SENTINEL_P1B3A_7719"
		baseURL        = "http://127.0.0.1"
	)

	auth := fixtureauth.NewProvider(secretSentinel)
	store := tasks.NewStore()
	handler, _, err := tasks.NewApp(store, auth)
	if err != nil {
		t.Fatal(err)
	}

	client := inProcessClient(guardHost(handler, "127.0.0.1:0"))

	// Positive: tenant-alpha reader retrieves tenant-alpha seeded tasks.
	status, body := doRequest(t, client, baseURL+"/tenants/tenant-alpha/tasks", "Bearer "+fixtureauth.TokenAlphaReader)
	if status != http.StatusOK {
		t.Fatalf("alpha list status=%d body=%s", status, string(body))
	}
	var alphaOut tasks.ListTasksOut
	if err := json.Unmarshal(body, &alphaOut); err != nil {
		t.Fatalf("decode alpha response: %v body=%s", err, string(body))
	}
	if alphaOut.TenantID != "tenant-alpha" || len(alphaOut.Items) != 2 {
		t.Fatalf("unexpected alpha response: %+v", alphaOut)
	}
	if alphaOut.Items[0].ID != "task-alpha-1" || alphaOut.Items[0].Title == "" {
		t.Fatalf("unexpected first alpha item: %+v", alphaOut.Items[0])
	}

	// Positive: tenant-beta reader retrieves tenant-beta seeded tasks.
	status, body = doRequest(t, client, baseURL+"/tenants/tenant-beta/tasks", "Bearer "+fixtureauth.TokenBetaReader)
	if status != http.StatusOK {
		t.Fatalf("beta list status=%d body=%s", status, string(body))
	}
	var betaOut tasks.ListTasksOut
	if err := json.Unmarshal(body, &betaOut); err != nil {
		t.Fatalf("decode beta response: %v body=%s", err, string(body))
	}
	if betaOut.TenantID != "tenant-beta" || len(betaOut.Items) != 1 || betaOut.Items[0].ID != "task-beta-1" {
		t.Fatalf("unexpected beta response: %+v", betaOut)
	}

	// Negative: missing Authorization header -> 401 without secret leak.
	status, body = doRequest(t, client, baseURL+"/tenants/tenant-alpha/tasks", "")
	if status != http.StatusUnauthorized || strings.Contains(string(body), secretSentinel) {
		t.Fatalf("missing auth status=%d body=%s", status, string(body))
	}

	// Negative: invalid Bearer token -> 401 without secret leak.
	status, body = doRequest(t, client, baseURL+"/tenants/tenant-alpha/tasks", "Bearer invalid-token")
	if status != http.StatusUnauthorized || strings.Contains(string(body), secretSentinel) {
		t.Fatalf("invalid bearer status=%d body=%s", status, string(body))
	}

	// Negative: non-Bearer scheme -> 401 without secret leak.
	status, body = doRequest(t, client, baseURL+"/tenants/tenant-alpha/tasks", "Basic dXNlcjpwYXNz")
	if status != http.StatusUnauthorized || strings.Contains(string(body), secretSentinel) {
		t.Fatalf("non-bearer scheme status=%d body=%s", status, string(body))
	}

	// Negative: cross-tenant access (alpha -> beta, beta -> alpha) -> 403.
	status, body = doRequest(t, client, baseURL+"/tenants/tenant-beta/tasks", "Bearer "+fixtureauth.TokenAlphaReader)
	if status != http.StatusForbidden || strings.Contains(string(body), secretSentinel) {
		t.Fatalf("cross-tenant alpha->beta status=%d body=%s", status, string(body))
	}
	status, body = doRequest(t, client, baseURL+"/tenants/tenant-alpha/tasks", "Bearer "+fixtureauth.TokenBetaReader)
	if status != http.StatusForbidden || strings.Contains(string(body), secretSentinel) {
		t.Fatalf("cross-tenant beta->alpha status=%d body=%s", status, string(body))
	}

	// Negative: same tenant with insufficient permission -> 403.
	status, body = doRequest(t, client, baseURL+"/tenants/tenant-alpha/tasks", "Bearer "+fixtureauth.TokenAlphaLimited)
	if status != http.StatusForbidden || strings.Contains(string(body), secretSentinel) {
		t.Fatalf("insufficient permission status=%d body=%s", status, string(body))
	}

	// Negative: hostile Host header rejected by guardHost -> 421.
	hostReq, err := http.NewRequestWithContext(t.Context(), http.MethodGet, baseURL+"/tenants/tenant-alpha/tasks", nil)
	if err != nil {
		t.Fatal(err)
	}
	hostReq.Host = "untrusted.example.test"
	hostReq.Header.Set("Authorization", "Bearer "+fixtureauth.TokenAlphaReader)
	hostResp, err := client.Do(hostReq)
	if err != nil {
		t.Fatal(err)
	}
	_ = hostResp.Body.Close()
	if hostResp.StatusCode != http.StatusMisdirectedRequest {
		t.Fatalf("host guard status=%d want 421", hostResp.StatusCode)
	}

	// Race safety: concurrent reads from store.
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			_ = store.List("tenant-alpha")
			_ = store.List("tenant-beta")
		})
	}
	wg.Wait()
}
