package xray

import (
	"encoding/base64"
	"encoding/json"
	"github.com/Rowolfs/routing-node-agent/internal/model"
	pb "github.com/Rowolfs/routing-node-agent/internal/xraypb"
	"google.golang.org/protobuf/proto"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDiagnosticJSONMatchesInstalledCompiler(t *testing.T) {
	binary := os.Getenv("XRAY_TEST_BINARY")
	if binary == "" {
		t.Skip("XRAY_TEST_BINARY required")
	}
	for _, kind := range []string{"tls", "reality", "xhttp"} {
		t.Run(kind, func(t *testing.T) {
			spec := model.Outbound{Tag: "FOREIGN-BYR-22222222222242228222222222222222", Address: "foreign.example.test", Port: 443, UUID: "11111111-1111-4111-8111-111111111111", Transport: "tcp", Security: "tls", ServerName: "foreign.example.test", Fingerprint: "chrome", ALPN: []string{"h2", "http/1.1"}, CertPins: []string{strings.Repeat("ab", 32)}, CertNames: []string{"foreign.example.test", "*.example.test"}}
			if kind == "reality" {
				spec.Security = "reality"
				spec.Flow = "xtls-rprx-vision"
				spec.PublicKey = base64.RawURLEncoding.EncodeToString([]byte(strings.Repeat("x", 32)))
				spec.ShortID = "1122334455667788"
			}
			if kind == "xhttp" {
				spec.Transport = "xhttp"
				spec.XHTTP = &model.XHTTP{Host: "foreign.example.test", Path: "/test", Mode: "packet-up", Headers: map[string]string{"X-Test": "fixture"}, Extra: json.RawMessage(advancedExtra)}
			}
			raw, err := JSONConfig(spec)
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			input, output := filepath.Join(dir, "in.json"), filepath.Join(dir, "out.pb")
			config, _ := json.Marshal(map[string]any{"outbounds": []json.RawMessage{raw}})
			if err = os.WriteFile(input, config, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err = exec.Command(binary, "convert", "pb", "-o", output, input).Output(); err != nil {
				t.Fatal("diagnostic JSON does not compile", err)
			}
			data, _ := os.ReadFile(output)
			native := &pb.CoreConfig{}
			if err = proto.Unmarshal(data, native); err != nil || len(native.Outbound) != 1 {
				t.Fatal("invalid compiled fixture")
			}
			ours, err := Build(spec)
			if err != nil {
				t.Fatal(err)
			}
			// The native compiler retains an empty proxy_settings message and config
			// defaults not modeled by our wire subset. Compare the actual modeled types.
			n := native.Outbound[0]
			if n.Tag != ours.Tag {
				t.Fatal("tag mismatch")
			}
			osender, nsender := &pb.Sender{}, &pb.Sender{}
			_ = proto.Unmarshal(ours.SenderSettings.Value, osender)
			_ = proto.Unmarshal(n.SenderSettings.Value, nsender)
			if osender.StreamSettings.ProtocolName != nsender.StreamSettings.ProtocolName {
				t.Fatal("network mismatch")
			}
			if !equalTypedSecurity(osender.StreamSettings.SecuritySettings, nsender.StreamSettings.SecuritySettings) {
				t.Fatal("TLS/Reality settings mismatch")
			}
			if len(osender.StreamSettings.TransportSettings) != len(nsender.StreamSettings.TransportSettings) {
				t.Fatal("transport mismatch")
			}
			for i, v := range osender.StreamSettings.TransportSettings {
				nativeTransport := nsender.StreamSettings.TransportSettings[i]
				x, y := &pb.XHTTP{}, &pb.XHTTP{}
				_ = proto.Unmarshal(v.Settings.Value, x)
				_ = proto.Unmarshal(nativeTransport.Settings.Value, y)
				if v.ProtocolName != nativeTransport.ProtocolName || v.Settings.Type != nativeTransport.Settings.Type || !proto.Equal(x, y) {
					t.Fatalf("XHTTP settings mismatch ours=%s native=%s", x, y)
				}
			}
			a, b := &pb.VLESS{}, &pb.VLESS{}
			_ = proto.Unmarshal(ours.ProxySettings.Value, a)
			_ = proto.Unmarshal(n.ProxySettings.Value, b)
			if !proto.Equal(a, b) {
				t.Fatal("VLESS settings mismatch")
			}
		})
	}
}
func equalTypedSecurity(a, b []*pb.Typed) bool {
	if len(a) != len(b) {
		return false
	}
	for i, v := range a {
		if v.Type != b[i].Type {
			return false
		}
		switch v.Type {
		case "xray.transport.internet.tls.Config":
			x, y := &pb.TLS{}, &pb.TLS{}
			_ = proto.Unmarshal(v.Value, x)
			_ = proto.Unmarshal(b[i].Value, y)
			x.ProtoReflect().SetUnknown(nil)
			y.ProtoReflect().SetUnknown(nil)
			if !proto.Equal(x, y) {
				return false
			}
		case "xray.transport.internet.reality.Config":
			x, y := &pb.Reality{}, &pb.Reality{}
			_ = proto.Unmarshal(v.Value, x)
			_ = proto.Unmarshal(b[i].Value, y)
			x.ProtoReflect().SetUnknown(nil)
			y.ProtoReflect().SetUnknown(nil)
			if !proto.Equal(x, y) {
				return false
			}
		default:
			return false
		}
	}
	return true
}
