package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/Rowolfs/routing-node-agent/internal/remnawave"
	"github.com/Rowolfs/routing-node-agent/internal/server"
)

func main() {
	addr := env("LISTEN_ADDR", "127.0.0.1:18081")
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		client := http.Client{Timeout: 2 * time.Second}
		r, err := client.Get("http://" + addr + "/healthz")
		if err != nil {
			os.Exit(1)
		}
		defer r.Body.Close()
		if r.StatusCode != 200 {
			os.Exit(1)
		}
		return
	}
	b, err := os.ReadFile(env("AGENT_TOKEN_FILE", "/run/secrets/agent-token"))
	if err != nil || len(strings.TrimSpace(string(b))) < 32 {
		slog.Error("agent token file must contain at least 32 characters")
		os.Exit(1)
	}
	srv := &http.Server{Addr: addr, Handler: server.Handler(strings.TrimSpace(string(b)), remnawave.Client{CredentialsFile: env("REMNAWAVE_CREDENTIALS_FILE", "/run/secrets/remnawave.json")}), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	slog.Info("diagnostic agent listening", "address", addr, "mode", "read-only")
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		fmt.Fprintln(os.Stderr, "agent listener failed")
		os.Exit(1)
	}
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
