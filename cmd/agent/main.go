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

	"github.com/Rowolfs/routing-node-agent/internal/control"
	"github.com/Rowolfs/routing-node-agent/internal/reconcile"
	"github.com/Rowolfs/routing-node-agent/internal/remnawave"
	"github.com/Rowolfs/routing-node-agent/internal/server"
	"github.com/Rowolfs/routing-node-agent/internal/xray"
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
	token := strings.TrimSpace(string(b))
	source := remnawave.Client{CredentialsFile: env("REMNAWAVE_CREDENTIALS_FILE", "/run/secrets/remnawave.json")}
	runtime, err := xray.New(source.CredentialsFile)
	if err != nil {
		slog.Error("grpc_client_configuration_failed")
		os.Exit(1)
	}
	defer runtime.Close()
	engine, err := reconcile.New(os.Getenv("NODE_ID"), env("STATE_FILE", "/var/lib/backyard/state.json"), runtime, source)
	if err != nil {
		slog.Error("agent_initialization_failed", "code", err.Error())
		os.Exit(1)
	}
	poller, err := control.New(env("PANEL_URL", "http://127.0.0.1:18080"), token, os.Getenv("NODE_ID"), engine)
	if err != nil {
		slog.Error("control_plane_configuration_failed")
		os.Exit(1)
	}
	srv := &http.Server{Addr: addr, Handler: server.New(token, source, engine), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go engine.Run(ctx)
	go poller.Run(ctx)
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	slog.Info("routing agent listening", "address", addr, "mode", "reconciliation")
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
