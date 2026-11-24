package xray

import (
	"encoding/json"
	"github.com/Rowolfs/routing-node-agent/internal/model"
	pb "github.com/Rowolfs/routing-node-agent/internal/xraypb"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const advancedExtra = `{"xPaddingBytes":"100-200","xPaddingObfsMode":true,"xPaddingKey":"padding","xPaddingHeader":"X-Test-Padding","xPaddingPlacement":"header","xPaddingMethod":"tokenish","noGRPCHeader":true,"noSSEHeader":true,"sessionIDTable":"hex","sessionIDLength":"12-16","sessionIDPlacement":"header","sessionIDKey":"X-Test-Session","seqPlacement":"query","seqKey":"seq","uplinkDataPlacement":"header","uplinkDataKey":"X-Test-Data","uplinkChunkSize":"2048-4096","scMaxEachPostBytes":"4096-8192","scMinPostsIntervalMs":"10-20","scMaxBufferedPosts":32,"scStreamUpServerSecs":"20-30","serverMaxHeaderBytes":32768,"xmux":{"maxConcurrency":"1-2","hMaxRequestTimes":"10-20","hMaxReusableSecs":60,"hKeepAlivePeriod":5}}`

func TestXHTTPMatchesInstalledXrayCompiler(t *testing.T) {
	binary := os.Getenv("XRAY_TEST_BINARY")
	if binary == "" {
		t.Skip("XRAY_TEST_BINARY required")
	}
	for _, extra := range []string{`{}`, advancedExtra} {
		spec := &model.XHTTP{Host: "foreign.example.test", Path: "/test", Mode: "packet-up", Extra: json.RawMessage(extra)}
		ours, err := buildXHTTP(spec)
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		input := filepath.Join(dir, "in.json")
		output := filepath.Join(dir, "out.pb")
		config := map[string]any{"outbounds": []any{map[string]any{"protocol": "freedom", "streamSettings": map[string]any{"network": "xhttp", "xhttpSettings": map[string]any{"host": spec.Host, "path": spec.Path, "mode": spec.Mode, "extra": json.RawMessage(extra)}}}}}
		data, _ := json.Marshal(config)
		if err = os.WriteFile(input, data, 0600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(binary, "convert", "pb", "-o", output, input).CombinedOutput(); err != nil {
			t.Fatalf("compiler: %v %s", err, out)
		}
		data, err = os.ReadFile(output)
		if err != nil {
			t.Fatal(err)
		}
		var expected *pb.XHTTP
		for len(data) > 0 {
			n, w, skip := protowire.ConsumeTag(data)
			if skip < 0 {
				t.Fatal("invalid core protobuf")
			}
			data = data[skip:]
			size := protowire.ConsumeFieldValue(n, w, data)
			if size < 0 {
				t.Fatal("invalid protobuf field")
			}
			if n == 2 {
				raw, _ := protowire.ConsumeBytes(data)
				ob := &pb.Outbound{}
				if err = proto.Unmarshal(raw, ob); err != nil {
					t.Fatal(err)
				}
				sender := &pb.Sender{}
				if err = proto.Unmarshal(ob.SenderSettings.Value, sender); err != nil {
					t.Fatal(err)
				}
				for _, transport := range sender.StreamSettings.TransportSettings {
					if transport.ProtocolName == "splithttp" {
						expected = &pb.XHTTP{}
						if err = proto.Unmarshal(transport.Settings.Value, expected); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			data = data[size:]
		}
		if expected == nil || !proto.Equal(ours, expected) {
			t.Fatalf("native compiler mismatch\nours=%s\ncore=%s", ours, expected)
		}
	}
}
