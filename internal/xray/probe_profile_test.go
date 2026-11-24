package xray

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	pb "github.com/Rowolfs/routing-node-agent/internal/xraypb"
	"golang.org/x/net/proxy"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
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

func TestNativeProbeProfileIsIsolatedAndFailsClosed(t *testing.T) {
	binary := os.Getenv("XRAY_TEST_BINARY")
	if binary == "" {
		t.Skip("XRAY_TEST_BINARY required")
	}
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.WriteHeader(204) }))
	defer target.Close()
	data, err := os.ReadFile("../../docs/examples/probe-profile-fragment.json")
	if err != nil {
		t.Fatal(err)
	}
	var config map[string]any
	if err = json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	probePort, userPort := freePort(t), freePort(t)
	inbounds := config["inbounds"].([]any)
	inbounds[0].(map[string]any)["port"] = probePort
	directory := t.TempDir()
	hash := sha256.Sum256([]byte(directory))
	socket := "probe-profile-" + hex.EncodeToString(hash[:8])
	config["inbounds"] = append(inbounds, map[string]any{"tag": "api-in", "listen": "@" + socket, "protocol": "tunnel", "settings": map[string]any{"address": "127.0.0.1", "network": "tcp"}}, map[string]any{"tag": "user-socks", "listen": "127.0.0.1", "port": userPort, "protocol": "socks", "settings": map[string]any{"auth": "noauth", "udp": false}})
	freedom := map[string]any{"tag": "MAIN_DIRECT", "protocol": "freedom", "settings": map[string]any{"finalRules": []any{map[string]any{"action": "allow", "ip": []string{"127.0.0.1/32"}}}}}
	config["outbounds"] = append([]any{freedom}, config["outbounds"].([]any)...)
	config["api"] = map[string]any{"tag": "api", "services": []string{"HandlerService", "StatsService"}}
	config["stats"] = map[string]any{}
	config["log"] = map[string]any{"loglevel": "none"}
	routing := config["routing"].(map[string]any)
	routing["rules"] = append(routing["rules"].([]any), map[string]any{"type": "field", "inboundTag": []string{"api-in"}, "outboundTag": "api"}, map[string]any{"type": "field", "network": "tcp", "outboundTag": "MAIN_DIRECT"})
	config["observatory"] = map[string]any{"subjectSelector": []string{"NO_OBSERVATION_TAG"}, "probeURL": target.URL, "probeInterval": "1h"}
	data, _ = json.Marshal(config)
	file := filepath.Join(directory, "core.json")
	if err = os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(binary, "run", "-config", file)
	command.Stdout = io.Discard
	command.Stderr = io.Discard
	if err = command.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	defer func() {
		_ = command.Process.Signal(syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(time.Second):
			_ = command.Process.Kill()
			<-done
		}
	}()
	client, err := Dial(func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", "\x00"+socket)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	deadline := time.Now().Add(8 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		_, err = client.Uptime(ctx)
		cancel()
		if err == nil {
			ready = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !ready {
		t.Fatal("fixture core not ready")
	}
	get := func(port int) bool {
		t.Helper()
		d, err := proxy.SOCKS5("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), nil, &net.Dialer{Timeout: time.Second})
		if err != nil {
			t.Fatal(err)
		}
		transport := &http.Transport{DialContext: d.(proxy.ContextDialer).DialContext, DisableKeepAlives: true}
		defer transport.CloseIdleConnections()
		h := &http.Client{Transport: transport, Timeout: time.Second}
		r, err := h.Get(target.URL)
		if err != nil {
			return false
		}
		defer r.Body.Close()
		return r.StatusCode == 204
	}
	if !get(userPort) {
		t.Fatal("normal route failed before probe")
	}
	before := hits.Load()
	if get(probePort) || hits.Load() != before {
		t.Fatal("empty PROBE balancer fell through to default route")
	}
	// Compile a synthetic freedom outbound only for this local routing test.
	// Production probes will use the selected Host's normalized VLESS outbound.
	tag := "PROBE-BYR-11111111111141118111111111111111"
	freedom["tag"] = tag
	data, _ = json.Marshal(map[string]any{"outbounds": []any{freedom}})
	input, output := filepath.Join(directory, "out.json"), filepath.Join(directory, "out.pb")
	_ = os.WriteFile(input, data, 0600)
	if raw, err := exec.Command(binary, "convert", "pb", "-o", output, input).CombinedOutput(); err != nil {
		t.Fatalf("compile fixture: %v %s", err, raw)
	}
	data, err = os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	var outbound *pb.Outbound
	for len(data) > 0 {
		n, w, k := protowire.ConsumeTag(data)
		if k < 0 {
			t.Fatal("bad protobuf")
		}
		data = data[k:]
		size := protowire.ConsumeFieldValue(n, w, data)
		if size < 0 {
			t.Fatal("bad protobuf")
		}
		if n == 2 {
			raw, _ := protowire.ConsumeBytes(data)
			outbound = &pb.Outbound{}
			if err = proto.Unmarshal(raw, outbound); err != nil {
				t.Fatal(err)
			}
		}
		data = data[size:]
	}
	if outbound == nil {
		t.Fatal("missing compiled outbound")
	}
	if err = client.invoke(context.Background(), "/xray.app.proxyman.command.HandlerService/AddOutbound", &pb.AddRequest{Outbound: outbound}, &pb.Empty{}); err != nil {
		t.Fatal(err)
	}
	if !get(probePort) {
		t.Fatal("PROBE did not use the dynamically added outbound")
	}
	if !get(userPort) {
		t.Fatal("probe changed normal route")
	}
	if err = client.Remove(context.Background(), tag); err != nil {
		t.Fatal(err)
	}
	before = hits.Load()
	if get(probePort) || hits.Load() != before {
		t.Fatal("removed probe outbound fell through to normal route")
	}
	if !get(userPort) {
		t.Fatal("cleanup changed normal route")
	}
}
