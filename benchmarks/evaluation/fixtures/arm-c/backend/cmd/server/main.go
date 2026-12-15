// Command server runs the GOort starter backend for evaluation Arm C.
// It binds loopback (127.0.0.1:8080) by default and enforces host-header checks.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"example.com/tasks-starter-backend/internal/fixtureauth"
	"example.com/tasks-starter-backend/internal/tasks"
)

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

func main() {
	var (
		addr             string
		allowNonLoopback bool
	)
	defaultAddr := cmp.Or(os.Getenv("TASKS_BACKEND_ADDR"), "127.0.0.1:8080")
	flag.StringVar(&addr, "addr", defaultAddr, "listen address (loopback required unless --allow-non-loopback)")
	flag.BoolVar(&allowNonLoopback, "allow-non-loopback", false, "explicitly allow binding a non-loopback address")
	flag.Parse()

	if !allowNonLoopback && !isLoopbackAddr(addr) {
		log.Fatalf("refusing non-loopback listen address %q without --allow-non-loopback", addr)
	}

	auth := fixtureauth.NewProvider(os.Getenv("TASKS_FIXTURE_SECRET"))
	store := tasks.NewStore()
	app, err := tasks.NewApp(store, auth)
	if err != nil {
		log.Fatalf("init backend: %v", err)
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("listen %s: %v", addr, err)
	}

	srv := &http.Server{
		Addr:              ln.Addr().String(),
		Handler:           guardHost(app, addr),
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

	log.Printf("tasks starter listening on http://%s", ln.Addr().String())
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("serve: %v", err)
	}
}
