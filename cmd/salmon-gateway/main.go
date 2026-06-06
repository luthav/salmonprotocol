package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/luthav/salmonprotocol/internal/auth"
	"github.com/luthav/salmonprotocol/internal/gateway"
	"github.com/luthav/salmonprotocol/internal/monitor"
	"github.com/luthav/salmonprotocol/internal/north"
	ws "github.com/luthav/salmonprotocol/internal/transport/ws"
)

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// loadInnerAuth builds the auth provider from the current env/files. Called at
// startup and on SIGHUP (reload).
func loadInnerAuth() (auth.Authenticator, error) {
	switch os.Getenv("SALMON_AUTH") {
	case "jwt":
		m, err := loadCredMap(envOr("SALMON_JWT_SECRETS", "workers.jwt.json"))
		if err != nil {
			return nil, err
		}
		return auth.NewJWTAuthenticator(m), nil
	default:
		m, err := loadCredMap(envOr("SALMON_ALLOWLIST", "workers.allowlist.json"))
		if err != nil {
			return nil, err
		}
		return auth.NewPubkeyAuthenticator(m), nil
	}
}

func loadCredMap(path string) (map[string]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// protect gates a handler behind a bearer token (Authorization header or ?token=
// query). Empty token disables protection.
func protect(token string, h http.HandlerFunc) http.HandlerFunc {
	if token == "" {
		return h
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token && r.URL.Query().Get("token") != token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		h(w, r)
	}
}

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	addr := envOr("SALMON_ADDR", ":8080")

	inner, err := loadInnerAuth()
	if err != nil {
		slog.Error("load auth", "err", err)
		os.Exit(1)
	}
	authr := auth.NewReloadable(inner)
	gw := gateway.New(authr)

	if d := os.Getenv("SALMON_TASK_TIMEOUT"); d != "" {
		if dur, err := time.ParseDuration(d); err == nil {
			gw.SetTaskTimeout(dur)
			slog.Info("per-task timeout enabled", "timeout", dur)
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// SIGHUP -> reload credentials.
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	go func() {
		for range hup {
			if a, err := loadInnerAuth(); err != nil {
				slog.Error("reload auth failed", "err", err)
			} else {
				authr.Set(a)
				slog.Info("auth reloaded")
			}
		}
	}()

	south := ws.NewServer(gw)
	if n, err := strconv.Atoi(os.Getenv("SALMON_MAX_CONNS")); err == nil && n > 0 {
		south.SetMaxConns(n)
		slog.Info("max worker connections", "limit", n)
	}

	fed := north.New(gw)
	go fed.Run(ctx)
	mon := monitor.New(gw)
	token := os.Getenv("SALMON_MONITOR_TOKEN")

	mux := http.NewServeMux()
	mux.Handle("/salmon", south)
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return fed.Server() }, nil))
	mux.HandleFunc("/api/workers", protect(token, mon.WorkersJSON))
	mux.HandleFunc("/metrics", protect(token, mon.Metrics))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.HandleFunc("/", mon.Dashboard)

	if os.Getenv("SALMON_DEBUG") == "1" {
		mux.HandleFunc("/debug/dispatch", func(w http.ResponseWriter, r *http.Request) {
			var req struct {
				Alias string          `json:"alias"`
				Tool  string          `json:"tool"`
				Input json.RawMessage `json:"input"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			oc, err := gw.Dispatch(r.Context(), req.Alias, req.Tool, req.Input, nil)
			if err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
			if oc.Err != nil {
				http.Error(w, oc.Err.Message, http.StatusBadGateway)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(oc.Result)
		})
	}

	srv := &http.Server{Addr: addr, Handler: mux}
	if tc := tlsConfig(); tc != nil {
		srv.TLSConfig = tc
	}

	// Graceful shutdown.
	go func() {
		<-ctx.Done()
		slog.Info("shutting down")
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()

	slog.Info("salmon gateway listening", "addr", addr, "south", "/salmon", "north", "/mcp",
		"monitor", "/", "tls", srv.TLSConfig != nil)
	if srv.TLSConfig != nil {
		err = srv.ListenAndServeTLS("", "")
	} else {
		err = srv.ListenAndServe()
	}
	if err != nil && err != http.ErrServerClosed {
		slog.Error("server", "err", err)
		os.Exit(1)
	}
}

// tlsConfig builds a TLS config if SALMON_TLS_CERT/SALMON_TLS_KEY are set, and
// enables mutual TLS (client cert required) if SALMON_CLIENT_CA is set.
func tlsConfig() *tls.Config {
	certFile, keyFile := os.Getenv("SALMON_TLS_CERT"), os.Getenv("SALMON_TLS_KEY")
	if certFile == "" || keyFile == "" {
		return nil
	}
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		slog.Error("load TLS keypair", "err", err)
		os.Exit(1)
	}
	cfg := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	if caFile := os.Getenv("SALMON_CLIENT_CA"); caFile != "" {
		caPEM, err := os.ReadFile(caFile)
		if err != nil {
			slog.Error("read client CA", "err", err)
			os.Exit(1)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(caPEM) {
			slog.Error("client CA: no certs parsed")
			os.Exit(1)
		}
		cfg.ClientCAs = pool
		cfg.ClientAuth = tls.RequireAndVerifyClientCert // mTLS
		slog.Info("mutual TLS enabled (client cert required)")
	}
	return cfg
}
