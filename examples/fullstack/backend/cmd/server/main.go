// Command server runs the standalone P1b-2a GOort backend example.
// It binds loopback (127.0.0.1:8080) by default and supports explicit
// --auth-mode=bearer or --auth-mode=cookie fixture profiles.
package main

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"example.com/goort-fullstack-backend/internal/fixtureauth"
	"example.com/goort-fullstack-backend/internal/tasks"
	"github.com/ShumaKitayama/goort"
)

type sessionLoginReq struct {
	Token string `json:"token"`
}

func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	return err == nil && isLoopbackHost(host)
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func guardHost(next http.Handler, listenAddr string) http.Handler {
	listenHost, _, _ := net.SplitHostPort(listenAddr)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
			if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
				host = host[1 : len(host)-1]
			}
		}
		if !isLoopbackHost(host) && (listenHost == "" || !strings.EqualFold(host, listenHost)) {
			http.Error(w, http.StatusText(http.StatusMisdirectedRequest), http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func buildHandler(mode fixtureauth.Mode, secretSentinel string) (http.Handler, error) {
	auth, err := fixtureauth.NewProvider(mode, secretSentinel)
	if err != nil {
		return nil, err
	}
	store := tasks.NewStore()

	if mode == fixtureauth.ModeBearer {
		return tasks.NewBearerApp(store, auth)
	}

	app, err := tasks.NewCookieApp(store, auth)
	if err != nil {
		return nil, err
	}

	// Fixture-only session login/logout protected by stdlib CrossOriginProtection.
	// UNSUITABLE FOR PRODUCTION: local HTTP without Secure flag.
	csrf := http.NewCrossOriginProtection()
	mux := http.NewServeMux()
	mux.Handle("POST /api/session/login", csrf.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 4096))
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "INVALID_JSON", "Failed to read login payload.")
			return
		}
		var req sessionLoginReq
		if err := json.Unmarshal(body, &req, json.RejectUnknownMembers(true)); err != nil {
			writeProblem(w, http.StatusBadRequest, "INVALID_JSON", "Invalid login JSON.")
			return
		}
		principal, tenantID, _, ok := auth.LookupToken(strings.TrimSpace(req.Token))
		if !ok {
			writeProblem(w, http.StatusUnauthorized, "UNAUTHENTICATED", "Invalid fixture credential.")
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name:     fixtureauth.SessionCookieName,
			Value:    strings.TrimSpace(req.Token),
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   3600,
		})
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		b, _ := json.Marshal(map[string]string{
			"principal": principal,
			"tenantId":  tenantID,
			"mode":      "cookie",
		})
		_, _ = w.Write(b)
	})))
	mux.Handle("POST /api/session/logout", csrf.Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.SetCookie(w, &http.Cookie{
			Name:     fixtureauth.SessionCookieName,
			Value:    "",
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   -1,
		})
		w.WriteHeader(http.StatusNoContent)
	})))
	mux.Handle("/", app)
	return mux, nil
}

func writeProblem(w http.ResponseWriter, status int, code, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	b, _ := json.Marshal(goort.ProblemDetails{
		Type:   "https://goort.dev/problems/" + strings.ToLower(code),
		Title:  http.StatusText(status),
		Status: status,
		Detail: detail,
		Code:   code,
	})
	_, _ = w.Write(b)
}

func main() {
	var (
		addr             string
		authMode         string
		allowNonLoopback bool
	)
	defaultAddr := cmp.Or(os.Getenv("GOORT_BACKEND_ADDR"), "127.0.0.1:8080")
	defaultMode := cmp.Or(os.Getenv("GOORT_AUTH_MODE"), "bearer")

	flag.StringVar(&addr, "addr", defaultAddr, "listen address (loopback required unless --allow-non-loopback)")
	flag.StringVar(&authMode, "auth-mode", defaultMode, "authentication profile: bearer or cookie")
	flag.BoolVar(&allowNonLoopback, "allow-non-loopback", false, "explicitly allow binding a non-loopback address")
	flag.Parse()

	if !allowNonLoopback && !isLoopbackAddr(addr) {
		log.Fatalf("refusing non-loopback listen address %q without --allow-non-loopback", addr)
	}

	handler, err := buildHandler(fixtureauth.Mode(authMode), os.Getenv("GOORT_EXAMPLE_SECRET"))
	if err != nil {
		log.Fatalf("init backend: %v", err)
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("listen %s: %v", addr, err)
	}

	srv := &http.Server{
		Addr:              ln.Addr().String(),
		Handler:           guardHost(handler, addr),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}()

	log.Printf("goort fullstack example listening on http://%s (authMode=%s)", ln.Addr().String(), authMode)
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("serve: %v", err)
	}
}
