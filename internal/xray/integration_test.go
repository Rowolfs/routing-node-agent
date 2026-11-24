package xray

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
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Rowolfs/routing-node-agent/internal/model"
	pb "github.com/Rowolfs/routing-node-agent/internal/xraypb"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	return port
}
func TestNativeXrayVLESSTLSAndXHTTP(t *testing.T) {
	binary := os.Getenv("XRAY_TEST_BINARY")
	if binary == "" {
		t.Skip("XRAY_TEST_BINARY required for native Xray integration")
	}
	for _, scenario := range []string{"tcp", "xhttp", "xhttp-advanced"} {
		t.Run(scenario, func(t *testing.T) {
			transport := strings.TrimSuffix(scenario, "-advanced")
			directory := t.TempDir()
			serverPort := freePort(t)
			socketHash := sha256.Sum256([]byte(directory))
			socket := "byr-go-" + hex.EncodeToString(socketHash[:8]) + transport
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
			var probes atomic.Int32
			probe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { probes.Add(1); w.WriteHeader(204) }))
			defer probe.Close()
			stream := map[string]any{"network": transport, "security": "tls", "tlsSettings": map[string]any{"certificates": []any{map[string]any{"certificate": strings.Split(certPEM, "\n"), "key": strings.Split(keyPEM, "\n")}}}}
			if transport == "xhttp" {
				stream["xhttpSettings"] = map[string]any{"path": "/test", "mode": "auto"}
				if scenario == "xhttp-advanced" {
					stream["xhttpSettings"] = map[string]any{"path": "/test", "mode": "packet-up", "extra": json.RawMessage(advancedExtra)}
				}
			}
			config := map[string]any{"log": map[string]any{"loglevel": "debug"}, "stats": map[string]any{}, "api": map[string]any{"tag": "api", "services": []string{"HandlerService", "StatsService", "RoutingService", "ObservatoryService"}}, "inbounds": []any{map[string]any{"tag": "api-in", "listen": "@" + socket, "protocol": "tunnel", "settings": map[string]any{"address": "127.0.0.1", "network": "tcp"}}, map[string]any{"tag": "foreign-server", "listen": "127.0.0.1", "port": serverPort, "protocol": "vless", "settings": map[string]any{"decryption": "none", "clients": []any{map[string]any{"id": "11111111-1111-4111-8111-111111111111"}}}, "streamSettings": stream}}, "outbounds": []any{map[string]any{"tag": "DIRECT", "protocol": "freedom", "settings": map[string]any{"finalRules": []any{map[string]any{"action": "allow", "ip": []string{"127.0.0.1/32"}}}}}}, "routing": map[string]any{"rules": []any{map[string]any{"inboundTag": []string{"api-in"}, "outboundTag": "api"}}, "balancers": []any{map[string]any{"tag": "group", "selector": []string{"TEST-BYR-"}, "strategy": map[string]string{"type": "leastPing"}}}}, "observatory": map[string]any{"subjectSelector": []string{"TEST-BYR-"}, "probeURL": probe.URL, "probeInterval": "1s", "enableConcurrency": true}}
			b, _ := json.Marshal(config)
			file := filepath.Join(directory, "config.json")
			_ = os.WriteFile(file, b, 0600)
			logFile, _ := os.Create(filepath.Join(directory, "xray.log"))
			defer logFile.Close()
			cmd := exec.Command(binary, "run", "-config", file)
			cmd.Stdout = logFile
			cmd.Stderr = logFile
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			t.Cleanup(func() {
				_ = cmd.Process.Signal(syscall.SIGTERM)
				select {
				case <-done:
				case <-time.After(2 * time.Second):
					_ = cmd.Process.Kill()
					<-done
				}
			})
			client, err := Dial(func(ctx context.Context) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", "\x00"+socket)
			})
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			ctx := context.Background()
			deadline := time.Now().Add(10 * time.Second)
			ready := false
			for time.Now().Before(deadline) {
				call, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
				_, err := client.Uptime(call)
				cancel()
				if err == nil {
					ready = true
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			if !ready {
				t.Fatal("native Xray not ready")
			}
			spec := model.Outbound{Tag: "TEST-BYR-22222222222242228222222222222222", Address: "127.0.0.1", Port: uint32(serverPort), UUID: "11111111-1111-4111-8111-111111111111", Transport: transport, Security: "tls", ServerName: "localhost", Fingerprint: "chrome", CertPins: []string{hex.EncodeToString(pin[:])}}
			if transport == "xhttp" {
				spec.XHTTP = &model.XHTTP{Path: "/test", Mode: "auto"}
				if scenario == "xhttp-advanced" {
					spec.XHTTP.Mode = "packet-up"
					spec.XHTTP.Extra = json.RawMessage(advancedExtra)
				}
			}
			if err := client.Add(ctx, spec); err != nil {
				t.Fatal(err)
			}
			inventory, err := client.List(ctx)
			if err != nil {
				t.Fatal(err)
			}
			hash, _ := SpecHash(spec)
			if inventory[spec.Tag] != hash {
				t.Fatal("native protobuf round-trip/hash mismatch")
			}
			healthy := false
			deadline = time.Now().Add(12 * time.Second)
			for time.Now().Before(deadline) {
				chosen, _, err := client.Balancer(ctx, "group")
				if err != nil {
					t.Fatal(err)
				}
				for _, tag := range chosen {
					if tag == spec.Tag {
						healthy = true
					}
				}
				if healthy {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			if !healthy || probes.Load() == 0 {
				logData, _ := os.ReadFile(filepath.Join(directory, "xray.log"))

				for _, line := range strings.Split(string(logData), "\n") {
					if strings.Contains(line, "failed") || strings.Contains(line, "certificate") || strings.Contains(line, "error") || strings.Contains(line, "handshake") {
						t.Log(line)
					}
				}
				states, err := client.Observation(ctx)
				detail := &pb.ObservationResponse{}
				_ = client.invoke(ctx, "/xray.core.app.observatory.command.ObservatoryService/GetOutboundStatus", &pb.Empty{}, detail)
				for _, s := range detail.GetStatus().GetStatus() {
					t.Log(s.LastErrorReason)
				}
				t.Fatalf("native VLESS %s did not relay a probe, status=%v err=%v", transport, states, err)
			}
			if err := client.Remove(ctx, spec.Tag); err != nil {
				t.Fatal(err)
			}
			inventory, _ = client.List(ctx)
			if _, exists := inventory[spec.Tag]; exists {
				t.Fatal("remove did not update runtime")
			}
			chosen, _, _ := client.Balancer(ctx, "group")
			if len(chosen) != 0 {
				t.Fatal("removed outbound still selected")
			}
		})
	}
}
