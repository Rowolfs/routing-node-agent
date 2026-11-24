package routecontrol

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"github.com/Rowolfs/routing-node-agent/internal/model"
	"github.com/Rowolfs/routing-node-agent/internal/remnawave"
	"github.com/Rowolfs/routing-node-agent/internal/xray"
	"golang.org/x/net/proxy"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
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
	foreignPort := port(t)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "localhost"}, DNSNames: []string{"localhost"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	private, _ := x509.MarshalPKCS8PrivateKey(key)
	certPEM := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}))
	pin := sha256.Sum256(der)
	config["inbounds"] = append(config["inbounds"].([]any), map[string]any{"tag": "foreign-in", "listen": "127.0.0.1", "port": foreignPort, "protocol": "vless", "settings": map[string]any{"decryption": "none", "clients": []any{map[string]any{"id": "11111111-1111-4111-8111-111111111111"}}}, "streamSettings": map[string]any{"network": "tcp", "security": "tls", "tlsSettings": map[string]any{"certificates": []any{map[string]any{"certificate": strings.Split(certPEM, "\n"), "key": strings.Split(keyPEM, "\n")}}}}})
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
	view, viewErr := manager.Snapshot(context.Background(), source.Routing, source.Routing)
	if viewErr != nil || !json.Valid(view.Routing) || view.Inbounds[InboundTag] == "" || view.Outbounds[BlockTag] == "" {
		t.Fatalf("verified runtime view unavailable: %v", viewErr)
	}
	if _, err := manager.Snapshot(context.Background(), json.RawMessage(`{"rules":[]}`), source.Routing); err == nil {
		t.Fatal("unapplied routing shown as effective")
	}
	oldTags, _ := client.Rules(context.Background())
	if _, _, err = manager.Ensure(context.Background(), source, json.RawMessage(`{"rules":[{"type":"field","domain":["regexp:["],"outboundTag":"MAIN"}]}`)); err == nil {
		t.Fatal("invalid routing accepted")
	}
	now, _ := client.Rules(context.Background())
	if len(now) != len(oldTags) || now[0] != oldTags[0] {
		t.Fatal("invalid config changed router")
	}
	manager.Target = target.URL
	spec := model.Outbound{Address: "127.0.0.1", Port: uint32(foreignPort), UUID: "11111111-1111-4111-8111-111111111111", Transport: "tcp", Security: "tls", ServerName: "localhost", Fingerprint: "chrome", CertPins: []string{hex.EncodeToString(pin[:])}}
	result, err := manager.Probe(context.Background(), model.ProbeRequest{Kind: "http", Outbound: spec})
	if err != nil || result.Status != "ok" || result.HTTPStatus != 204 {
		actual, _ := client.Rules(context.Background())
		ins, _ := client.Inbounds(context.Background())
		t.Logf("state=%s tags=%v actual=%v inbound=%s expected=%s", manager.state.Hash, manager.plan.Tags, actual, ins[InboundTag], xray.InboundHash(manager.plan.Inbound))
		t.Fatalf("real proxy GET: %+v %v", result, err)
	}
	inventory, _ := client.List(context.Background())
	for tag := range inventory {
		if strings.HasPrefix(tag, ProbePrefix) {
			t.Fatal("probe outbound leaked")
		}
	}
	before = hits.Load()
	spec.Port = uint32(port(t))
	result, err = manager.Probe(context.Background(), model.ProbeRequest{Kind: "http", Outbound: spec})
	if err != nil || result.Status != "failed" || hits.Load() != before {
		t.Fatalf("failed Host used a direct fallback: %+v %v", result, err)
	}
	result, err = manager.Probe(context.Background(), model.ProbeRequest{Kind: "tcp", Outbound: model.Outbound{Address: "127.0.0.1", Port: uint32(foreignPort)}})
	if err != nil || result.Status != "ok" {
		t.Fatalf("TCP ping: %+v %v", result, err)
	}
	// Simulate an internal bad payload after compilation to exercise the
	// recovery channel when Xray has already cleared its router.
	bad, err := manager.Compiler.compile(context.Background(), map[string]any{"routing": map[string]any{"balancers": []any{map[string]any{"tag": "duplicate", "selector": []string{"MAIN"}, "strategy": map[string]any{"type": "random"}}, map[string]any{"tag": "duplicate", "selector": []string{"MAIN"}, "strategy": map[string]any{"type": "random"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, app := range bad.App {
		if app.Type == "xray.app.router.Config" {
			manager.plan.Router = app
		}
	}
	manager.plan.Tags = []string{"force-apply"}
	if _, _, err = manager.Ensure(context.Background(), source, rawRouting); err == nil || err.Error() != "routing_apply_failed_restored" {
		t.Fatalf("recovery path: %v", err)
	}
	if !request(userPort) {
		t.Fatal("failed update lost the ordinary route")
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
