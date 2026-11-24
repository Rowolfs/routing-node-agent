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
	pb "github.com/Rowolfs/routing-node-agent/internal/xraypb"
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
	config := map[string]any{"log": map[string]any{"loglevel": "none"}, "stats": map[string]any{}, "api": map[string]any{"tag": "api", "services": []string{"HandlerService", "StatsService", "RoutingService", "ObservatoryService"}}, "routing": rawRouting, "inbounds": []any{map[string]any{"tag": "api-in", "listen": "@" + socket, "protocol": "tunnel", "settings": map[string]any{"address": "127.0.0.1", "network": "tcp"}}, map[string]any{"tag": "user-socks", "listen": "127.0.0.1", "port": userPort, "protocol": "socks", "settings": map[string]any{"auth": "noauth"}}}, "outbounds": []any{map[string]any{"tag": "MAIN", "protocol": "freedom", "settings": map[string]any{"finalRules": []any{map[string]any{"action": "allow", "ip": []string{"127.0.0.1/32"}}}}}}, "observatory": map[string]any{"subjectSelector": []string{"NO_OBSERVE"}, "probeURL": target.URL, "probeInterval": "200ms"}}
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
	// New dynamically loaded pools share one observatory. No profile reload is
	// needed for a new pool or for observing a handler added after startup.
	block, err := restored.Compiler.compile(context.Background(), map[string]any{"outbounds": []any{map[string]any{"tag": "BLOCK", "protocol": "blackhole"}}})
	if err != nil || client.AddRaw(context.Background(), block.Outbound[0]) != nil {
		t.Fatal("fallback setup failed")
	}
	memberTag := "NO_OBSERVE-G1--BYR-22222222222242228222222222222222"
	policy := func(strategy string) json.RawMessage {
		raw, _ := json.Marshal(map[string]any{"rules": []any{map[string]any{"type": "field", "network": "tcp", "balancerTag": "pool"}}, "balancers": []any{map[string]any{"tag": "pool", "selector": []string{"NO_OBSERVE-G1-"}, "fallbackTag": "BLOCK", "strategy": map[string]any{"type": strategy}}}})
		return raw
	}
	for _, strategy := range []string{"random", "roundRobin", "leastPing", "leastLoad"} {
		if _, _, err := restored.Ensure(context.Background(), source, policy(strategy)); err != nil {
			t.Fatalf("%s empty pool apply: %v", strategy, err)
		}
		if request(userPort) {
			t.Fatal("empty pool did not use BLOCK fallback", strategy)
		}
		if _, _, err := client.Balancer(context.Background(), "pool"); err != nil {
			t.Fatal("pool diagnostics unsupported", strategy, err)
		}
	}
	freedomSettings := map[string]any{"finalRules": []any{map[string]any{"action": "allow", "ip": []string{"127.0.0.1/32"}}}}
	candidateConfig := map[string]any{"outbounds": []any{map[string]any{"tag": memberTag, "protocol": "freedom", "settings": freedomSettings}}}
	candidate, err := restored.Compiler.compile(context.Background(), candidateConfig)
	if err != nil || client.AddRaw(context.Background(), candidate.Outbound[0]) != nil {
		t.Fatal("dynamic observer member failed")
	}
	observed := false
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		health, _ := client.Observation(context.Background())
		if health[memberTag] == "up" {
			observed = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !observed {
		t.Fatal("existing observatory did not detect newly added pool member")
	}
	for _, strategy := range []string{"random", "roundRobin", "leastPing", "leastLoad"} {
		if _, _, err := restored.Ensure(context.Background(), source, policy(strategy)); err != nil {
			t.Fatal("pool strategy apply", strategy, err)
		}
		if !request(userPort) {
			t.Fatal("healthy pool member not selected", strategy)
		}
		view, err := restored.Snapshot(context.Background(), policy(strategy), source.Routing)
		if err != nil || view.Outbounds[memberTag] == "" {
			t.Fatal("effective view lost new balancer", strategy, err)
		}
	}
	if err = client.Remove(context.Background(), memberTag); err != nil {
		t.Fatal(err)
	}
	if request(userPort) {
		t.Fatal("removed last member did not activate fallback")
	}

	// Adding/removing only a balancer must still replace the running router.
	// Rule contents stay identical throughout this sequence.
	var unchangedRules map[string]any
	_ = json.Unmarshal(policy("leastLoad"), &unchangedRules)
	unchangedRules["balancers"] = append(unchangedRules["balancers"].([]any), map[string]any{"tag": "extra-pool", "selector": []string{"NO_OBSERVE-extra-"}, "strategy": map[string]any{"type": "random"}, "fallbackTag": "BLOCK"})
	withExtra, _ := json.Marshal(unchangedRules)
	if _, _, err := restored.Ensure(context.Background(), source, withExtra); err != nil {
		t.Fatal("balancer-only create failed", err)
	}
	if _, _, err := client.Balancer(context.Background(), "extra-pool"); err != nil {
		t.Fatal("new pool was only reported but not installed", err)
	}
	if _, _, err := restored.Ensure(context.Background(), source, policy("leastLoad")); err != nil {
		t.Fatal("balancer-only delete failed", err)
	}
	if _, _, err := client.Balancer(context.Background(), "extra-pool"); err == nil {
		t.Fatal("deleted pool remains in runtime")
	}

	// Logical A -> B/C fallbacks are compiled into internal loopback handlers.
	// The client still issues the same HTTP request through the original SOCKS.
	chainPolicy := func(a, b string) json.RawMessage {
		groups := []any{}
		for _, name := range []string{"A", "B", "C"} {
			g := map[string]any{"tag": name, "selector": []string{"NO_OBSERVE-" + name + "-"}, "strategy": map[string]any{"type": "random"}, "fallbackTag": "BLOCK"}
			target := ""
			if name == "A" {
				target = a
			}
			if name == "B" {
				target = b
			}
			if target != "" {
				delete(g, "fallbackTag")
				g[fallbackMetadata] = target
			}
			groups = append(groups, g)
		}
		raw, _ := json.Marshal(map[string]any{"rules": []any{map[string]any{"type": "field", "network": "tcp", "balancerTag": "A"}}, "balancers": groups})
		return raw
	}
	inboundsBefore, _ := client.Inbounds(context.Background())
	wanted, err := restored.Compiler.Build(context.Background(), source, chainPolicy("B", ""))
	if err != nil || len(wanted.Fallbacks) != 1 {
		t.Fatal("logical fallback compilation failed", err)
	}
	var alias string
	for tag, out := range wanted.Fallbacks {
		alias = tag
		if err = client.AddRaw(context.Background(), out); err != nil {
			t.Fatal(err)
		}
	}
	// An unknown preexisting handler is not adopted, even with the expected hash.
	if _, _, err = restored.Ensure(context.Background(), source, chainPolicy("B", "")); err == nil || err.Error() != "fallback_ownership_conflict" {
		t.Fatal("foreign fallback adopted", err)
	}
	if inventory, _ := client.List(context.Background()); inventory[alias] == "" {
		t.Fatal("foreign fallback was removed")
	}
	if err = client.RemoveFallback(context.Background(), alias); err != nil {
		t.Fatal(err)
	}
	if _, _, err = restored.Ensure(context.Background(), source, chainPolicy("B", "")); err != nil {
		t.Fatal(err)
	}
	inboundsAfter, _ := client.Inbounds(context.Background())
	if len(inboundsBefore) != len(inboundsAfter) {
		t.Fatal("fallback unexpectedly opened another ingress")
	}
	var installed State
	data, _ = os.ReadFile(restored.Path)
	_ = json.Unmarshal(data, &installed)
	if len(installed.Fallbacks) != 1 {
		t.Fatal("fallback ownership is not durable")
	}
	addMember := func(name string) *pb.Outbound {
		t.Helper()
		tag := "NO_OBSERVE-" + name + "--BYR-33333333333343338333333333333333"
		compiled, err := restored.Compiler.compile(context.Background(), map[string]any{"outbounds": []any{map[string]any{"tag": tag, "protocol": "freedom", "settings": freedomSettings}}})
		if err != nil {
			t.Fatal(err)
		}
		if err = client.AddRaw(context.Background(), compiled.Outbound[0]); err != nil {
			t.Fatal(err)
		}
		return compiled.Outbound[0]
	}
	bMember := addMember("B")
	if !request(userPort) {
		t.Fatal("empty A did not reach healthy B through loopback")
	}
	if _, _, err = restored.Ensure(context.Background(), source, chainPolicy("C", "")); err != nil {
		t.Fatal(err)
	}
	if request(userPort) {
		t.Fatal("retargeting A still uses old healthy B")
	}
	cMember := addMember("C")
	if !request(userPort) {
		t.Fatal("retargeted A cannot reach healthy C")
	}
	if _, _, err = restored.Ensure(context.Background(), source, chainPolicy("B", "A")); err == nil || err.Error() != "balancer_fallback_cycle" {
		t.Fatal("cycle accepted by Agent", err)
	}
	if !request(userPort) {
		t.Fatal("rejected cycle damaged previous route")
	}
	if err = client.Remove(context.Background(), bMember.Tag); err != nil {
		t.Fatal(err)
	}
	if _, _, err = restored.Ensure(context.Background(), source, chainPolicy("B", "C")); err != nil {
		t.Fatal(err)
	}
	if !request(userPort) || len(restored.state.Fallbacks) != 2 {
		t.Fatal("A -> B -> C chain failed")
	}
	view, err = restored.Snapshot(context.Background(), chainPolicy("B", "C"), source.Routing)
	if err != nil || len(view.FallbackJSON) != 2 || strings.Contains(string(view.Routing), fallbackMetadata) {
		t.Fatal("effective fallback JSON incorrect", err)
	}
	// Both a controller restart and a genuine core restart preserve the chain.
	restored, err = New(Compiler{Binary: binary}, client, recovery, restored.Path)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = restored.Ensure(context.Background(), source, chainPolicy("B", "C")); err != nil || !request(userPort) {
		t.Fatal("controller restart lost fallback", err)
	}
	stop()
	start()
	ready()
	if err = client.AddRaw(context.Background(), cMember); err != nil {
		t.Fatal(err)
	}
	if _, _, err = restored.Ensure(context.Background(), source, chainPolicy("B", "C")); err != nil || !request(userPort) {
		t.Fatal("core restart lost fallback", err)
	}
	if _, _, err = restored.Ensure(context.Background(), source, chainPolicy("", "")); err != nil {
		t.Fatal(err)
	}
	inventory, _ = client.List(context.Background())
	for tag := range inventory {
		if strings.HasPrefix(tag, FallbackPrefix) {
			t.Fatal("obsolete fallback handler remains")
		}
	}
	if len(restored.state.Fallbacks) != 0 {
		t.Fatal("obsolete ownership remains")
	}

}
