package routecontrol

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/Rowolfs/routing-node-agent/internal/remnawave"
	"github.com/Rowolfs/routing-node-agent/internal/xray"
	"golang.org/x/net/proxy"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func port(t *testing.T) int {
	t.Helper()
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}
func TestNativeOwnedRoutingBootstrapAndRecovery(t *testing.T) {
	binary := os.Getenv("XRAY_TEST_BINARY")
	if binary == "" {
		t.Skip("XRAY_TEST_BINARY required")
	}
	// This core is local to the test; the production server is never contacted.
	directory := t.TempDir()
	hash := sha256.Sum256([]byte(directory))
	socket := "owner-test-" + hex.EncodeToString(hash[:8])
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.WriteHeader(204) }))
	defer target.Close()
	userPort := port(t)
	rawRouting := json.RawMessage(`{"rules":[{"type":"field","inboundTag":["api-in"],"outboundTag":"api"},{"type":"field","network":"tcp","outboundTag":"MAIN"}],"balancers":[]}`)
	config := map[string]any{"log": map[string]any{"loglevel": "none"}, "stats": map[string]any{}, "api": map[string]any{"tag": "api", "services": []string{"HandlerService", "StatsService", "RoutingService"}}, "routing": rawRouting, "inbounds": []any{map[string]any{"tag": "api-in", "listen": "@" + socket, "protocol": "tunnel", "settings": map[string]any{"address": "127.0.0.1", "network": "tcp"}}, map[string]any{"tag": "user-socks", "listen": "127.0.0.1", "port": userPort, "protocol": "socks", "settings": map[string]any{"auth": "noauth"}}}, "outbounds": []any{map[string]any{"tag": "MAIN", "protocol": "freedom", "settings": map[string]any{"finalRules": []any{map[string]any{"action": "allow", "ip": []string{"127.0.0.1/32"}}}}}}, "observatory": map[string]any{"subjectSelector": []string{"NO_OBSERVE"}, "probeURL": target.URL, "probeInterval": "1h"}}
	data, _ := json.Marshal(config)
	file := filepath.Join(directory, "core.json")
	_ = os.WriteFile(file, data, 0600)
	var cmd *exec.Cmd
	var done chan error
	start := func() {
		cmd = exec.Command(binary, "run", "-config", file)
		cmd.Stdout = io.Discard
		cmd.Stderr = io.Discard
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done = make(chan error, 1)
		current := cmd
		go func() { done <- current.Wait() }()
	}
	stop := func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	}
	start()
	defer stop()
	dial := func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", "\x00"+socket)
	}
	client, _ := xray.Dial(dial)
	defer client.Close()
	recovery, _ := xray.Dial(dial)
	defer recovery.Close()
	ready := func() {
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			_, err := client.Uptime(ctx)
			cancel()
			if err == nil {
				return
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatal("core not ready")
	}
	ready()
	snapshot, err := remnawave.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	source := remnawave.RouteSource{Snapshot: snapshot, Routing: rawRouting, APITag: "api"}
	manager, err := New(Compiler{Binary: binary}, client, recovery, filepath.Join(directory, "routing.json"))
	if err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	if _, hash, err := manager.Ensure(context.Background(), source, rawRouting); err != nil || hash == "" {
		t.Fatalf("automatic setup: %v", err)
	}
	if cmd.Process.Pid != pid {
		t.Fatal("bootstrap restarted core")
	}
	request := func(p int) bool {
		d, _ := proxy.SOCKS5("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(p)), nil, proxy.Direct)
		tr := &http.Transport{DialContext: d.(proxy.ContextDialer).DialContext, DisableKeepAlives: true}
		defer tr.CloseIdleConnections()
		h := &http.Client{Transport: tr, Timeout: time.Second}
		r, e := h.Get(target.URL)
		if e != nil {
			return false
		}
		defer r.Body.Close()
		return r.StatusCode == 204
	}
	if !request(userPort) {
		t.Fatal("normal routing changed")
	}
	before := hits.Load()
	if request(ProbePort) || hits.Load() != before {
		t.Fatal("empty probe fell through to normal routing")
	}
	oldTags, _ := client.Rules(context.Background())
	if _, _, err = manager.Ensure(context.Background(), source, json.RawMessage(`{"rules":[{"type":"field","domain":["regexp:["],"outboundTag":"MAIN"}]}`)); err == nil {
		t.Fatal("invalid routing accepted")
	}
	now, _ := client.Rules(context.Background())
	if len(now) != len(oldTags) || now[0] != oldTags[0] {
		t.Fatal("invalid config changed router")
	}
	stop()
	start()
	ready()
	// A restarted core has only its base config. A fresh controller restores all
	// service objects and the owned router from desired state without a Backend.
	restored, err := New(Compiler{Binary: binary}, client, recovery, filepath.Join(directory, "routing.json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = restored.Ensure(context.Background(), source, rawRouting); err != nil {
		t.Fatal(err)
	}
	if !request(userPort) || request(ProbePort) {
		t.Fatal("restart restoration failed")
	}
}
