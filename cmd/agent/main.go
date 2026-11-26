package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"github.com/Rowolfs/routing-node-agent/internal/agenttls"
	"github.com/Rowolfs/routing-node-agent/internal/routecontrol"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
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
	nodeID := os.Getenv("NODE_ID")
	token := ""
	securePort := "18083"
	var tlsConfig *tls.Config
	secret := strings.TrimSpace(os.Getenv("SECRET_KEY"))
	if path := os.Getenv("SECRET_KEY_FILE"); secret == "" && path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			slog.Error("secret_key_unavailable")
			os.Exit(1)
		}
		secret = strings.TrimSpace(string(b))
	}
	if secret != "" {
		bundle, config, err := agenttls.Parse(secret)
		if err != nil {
			slog.Error("invalid_secret_key")
			os.Exit(1)
		}
		nodeID = bundle.NodeID
		securePort = strconv.Itoa(bundle.Port)
		token = bundle.Token
		tlsConfig = config
	} else {
		b, err := os.ReadFile(env("AGENT_TOKEN_FILE", "/run/secrets/agent-token"))
		if err != nil || len(strings.TrimSpace(string(b))) < 32 {
			slog.Error("agent_token_unavailable")
			os.Exit(1)
		}
		token = strings.TrimSpace(string(b))
	}
	source := remnawave.Client{CredentialsFile: env("REMNAWAVE_CREDENTIALS_FILE", "/run/secrets/remnawave.json")}
	runtime, err := xray.New(source.CredentialsFile)
	if err != nil {
		slog.Error("grpc_client_configuration_failed")
		os.Exit(1)
	}
	defer runtime.Close()
	engine, err := reconcile.New(nodeID, env("STATE_FILE", "/var/lib/backyard/state.json"), runtime, source)
	if err != nil {
		slog.Error("agent_initialization_failed", "code", err.Error())
		os.Exit(1)
	}
	compiler := routecontrol.Compiler{Binary: env("XRAY_COMPILER", "/opt/backyard/runtime/xray"), Assets: env("XRAY_ASSETS", "/opt/backyard/runtime"), WorkDir: filepath.Dir(env("STATE_FILE", "/var/lib/backyard/state.json"))}
	if len(os.Args) == 2 && os.Args[1] == "preflight-routing" {
		sourceData, err := source.RoutingSource(context.Background())
		if err != nil {
			slog.Error("routing_preflight_source_failed")
			os.Exit(1)
		}
		plan, err := compiler.Build(context.Background(), sourceData, sourceData.Routing)
		if err != nil {
			slog.Error("routing_preflight_failed", "code", err.Error())
			os.Exit(1)
		}
		fmt.Printf("routing preflight ok: rules=%d balancers=%d hash=%s\n", len(plan.Tags), len(plan.Balancers), plan.Hash)
		return
	}
	recovery, err := xray.New(source.CredentialsFile)
	if err != nil {
		slog.Error("recovery_channel_failed")
		os.Exit(1)
	}
	defer recovery.Close()
	manager, err := routecontrol.New(compiler, runtime, recovery, filepath.Join(filepath.Dir(env("STATE_FILE", "/var/lib/backyard/state.json")), "routing.json"))
	if err != nil {
		slog.Error("routing_journal_failed")
		os.Exit(1)
	}
	engine.SetController(manager)
	var poller *control.Poller
	remote := false
	if tlsConfig == nil {
		base := env("PANEL_URL", "http://127.0.0.1:18080")
		remote = strings.HasPrefix(base, "https://")
		if remote {
			poller, err = control.NewRemote(base, token, nodeID, os.Getenv("CONTROL_CA_FILE"), engine)
		} else {
			poller, err = control.New(base, token, nodeID, engine)
		}
		if err != nil {
			slog.Error("control_plane_configuration_failed")
			os.Exit(1)
		}
	}
	srv := &http.Server{Addr: addr, Handler: server.New(token, source, engine, manager), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 55 * time.Second, IdleTimeout: 30 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	var secureServer *http.Server
	if tlsConfig != nil {
		listener, err := net.Listen("tcp", ":"+env("NODE_PORT", securePort))
		if err != nil {
			slog.Error("agent_tls_listener_failed")
			os.Exit(1)
		}
		secureServer = &http.Server{Handler: server.Push(srv.Handler, token, engine), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 30 * time.Second}
		go func() {
			if err := secureServer.Serve(tls.NewListener(listener, tlsConfig)); err != nil && err != http.ErrServerClosed {
				slog.Error("agent_tls_listener_failed")
				stop()
			}
		}()
	}
	go engine.Run(ctx)
	if poller != nil {
		go poller.Run(ctx)
	}
	if remote {
		go poller.RunCommands(ctx, srv.Handler)
	}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if secureServer != nil {
			_ = secureServer.Shutdown(shutdown)
		}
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
