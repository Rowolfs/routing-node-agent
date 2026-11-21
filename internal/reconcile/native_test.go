package reconcile

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/Rowolfs/routing-node-agent/internal/model"
	"github.com/Rowolfs/routing-node-agent/internal/remnawave"
	"github.com/Rowolfs/routing-node-agent/internal/xray"
)

func TestNativeCoreRestartRestoredFromJournal(t *testing.T) {
	binary := os.Getenv("XRAY_TEST_BINARY")
	if binary == "" {
		t.Skip("XRAY_TEST_BINARY required")
	}
	directory := t.TempDir()
	sum := sha256.Sum256([]byte(directory))
	socket := "byr-recover-" + hex.EncodeToString(sum[:8])
	config := map[string]any{"log": map[string]string{"loglevel": "none"}, "stats": map[string]any{}, "api": map[string]any{"tag": "api", "services": []string{"HandlerService", "StatsService", "RoutingService"}}, "inbounds": []any{map[string]any{"tag": "api-in", "listen": "@" + socket, "protocol": "tunnel", "settings": map[string]any{"address": "127.0.0.1", "network": "tcp"}}}, "outbounds": []any{map[string]any{"tag": "DIRECT", "protocol": "freedom"}}, "routing": map[string]any{"rules": []any{map[string]any{"inboundTag": []string{"api-in"}, "outboundTag": "api"}}, "balancers": []any{map[string]any{"tag": "foreign", "selector": []string{"FOREIGN"}, "strategy": map[string]string{"type": "leastPing"}}}}, "observatory": map[string]any{"subjectSelector": []string{"FOREIGN"}, "probeURL": "http://127.0.0.1:1", "probeInterval": "1s", "enableConcurrency": true}}
	b, _ := json.Marshal(config)
	file := filepath.Join(directory, "core.json")
	if err := os.WriteFile(file, b, 0600); err != nil {
		t.Fatal(err)
	}
	var cmd *exec.Cmd
	var done chan error
	start := func() {
		cmd = exec.Command(binary, "run", "-config", file)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done = make(chan error, 1)
		current := cmd
		go func() { done <- current.Wait() }()
	}
	stop := func() {
		if cmd == nil || cmd.ProcessState != nil && cmd.ProcessState.Exited() {
			return
		}
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	}
	start()
	t.Cleanup(stop)
	runtime, err := xray.Dial(func(ctx context.Context) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", "\x00"+socket)
	})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	ready := func() {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			_, err := runtime.Uptime(ctx)
			cancel()
			if err == nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("native core not ready")
	}
	ready()
	s := &source{snapshot: remnawave.Snapshot{RoutingHash: "native", OutboundTags: []string{"DIRECT"}, Balancers: []remnawave.Balancer{{Tag: "foreign", Selector: []string{"FOREIGN"}}}}}
	journal := filepath.Join(directory, "agent.json")
	engine, err := New(testNode, journal, runtime, s)
	if err != nil {
		t.Fatal(err)
	}
	desired := desired(1)
	if err := engine.Accept(desired); err != nil {
		t.Fatal(err)
	}
	engine.RunOnce(context.Background())
	if engine.Report().Results[0].Status != "applied" {
		t.Fatalf("initial apply: %+v", engine.Report())
	}
	stop()
	start()
	ready()
	items, err := runtime.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := items[desired.Assignments[0].Outbound.Tag]; exists {
		t.Fatal("core restart unexpectedly retained dynamic outbound")
	}
	// No Backend exists in this test. A fresh agent instance loads its durable
	// accepted revision and ownership receipt and restores the real native core.
	recovered, err := New(testNode, journal, runtime, s)
	if err != nil {
		t.Fatal(err)
	}
	recovered.RunOnce(context.Background())
	if recovered.Report().Results[0].Status != "applied" {
		t.Fatalf("restore: %+v", recovered.Report())
	}
	items, _ = runtime.List(context.Background())
	if _, exists := items[desired.Assignments[0].Outbound.Tag]; !exists {
		t.Fatal("native runtime not restored")
	}
	if err := recovered.Accept(model.Desired{NodeID: testNode, Revision: 2, Assignments: []model.Assignment{}}); err != nil {
		t.Fatal(err)
	}
	recovered.RunOnce(context.Background())
	items, _ = runtime.List(context.Background())
	if _, exists := items[desired.Assignments[0].Outbound.Tag]; exists {
		t.Fatal("owned outbound not removed")
	}
	if _, exists := items["DIRECT"]; !exists {
		t.Fatal("static outbound removed")
	}
}
