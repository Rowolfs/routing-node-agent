package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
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

	"github.com/Rowolfs/routing-node-agent/internal/agenttls"
	"github.com/Rowolfs/routing-node-agent/internal/control"
	"github.com/Rowolfs/routing-node-agent/internal/reconcile"
	"github.com/Rowolfs/routing-node-agent/internal/remnawave"
	"github.com/Rowolfs/routing-node-agent/internal/routecontrol"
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
	var nodeID, token, securePort, panelURL string
	var tlsConfig *tls.Config
	secret := strings.TrimSpace(os.Getenv("SECRET_KEY"))
	enrollment := strings.TrimSpace(os.Getenv("AGENT_ENROLLMENT"))
	if secret != "" && enrollment != "" {
		slog.Error("configure either SECRET_KEY or AGENT_ENROLLMENT")
		os.Exit(1)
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
		var settings struct {
			Version  int    `json:"version"`
			NodeID   string `json:"node_id"`
			PanelURL string `json:"panel_url"`
			Token    string `json:"agent_token"`
		}
		if json.Unmarshal([]byte(enrollment), &settings) != nil || settings.Version != 1 || !xray.ValidUUID(settings.NodeID) || len(strings.TrimSpace(settings.Token)) < 32 {
			slog.Error("valid SECRET_KEY or AGENT_ENROLLMENT is required")
			os.Exit(1)
		}
		nodeID, token, panelURL = settings.NodeID, strings.TrimSpace(settings.Token), settings.PanelURL
	}
	credentials, err := remnawave.ParseCredentials(os.Getenv("REMNAWAVE_CREDENTIALS"))
	if err != nil {
		slog.Error("invalid_remnawave_credentials")
		os.Exit(1)
	}
	source := remnawave.Client{Credentials: credentials}
	runtime, err := xray.New(credentials.GRPCSocket)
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
	recovery, err := xray.New(credentials.GRPCSocket)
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
	if tlsConfig == nil {
		poller, err = control.NewRemote(panelURL, token, nodeID, os.Getenv("CONTROL_CA_PEM"), engine)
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
