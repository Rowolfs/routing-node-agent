package remnawave

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSnapshotUsesAbstractSocketAndRedactsConfig(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Remnawave abstract sockets require Linux")
	}
	socket := "backyard-test-" + filepath.Base(t.TempDir())
	listener, err := net.Listen("unix", "\x00"+socket)
	if err != nil {
		t.Fatal(err)
	}
	api := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/get-config" || r.URL.Query().Get("token") != "sensitive&token" {
			t.Error("incorrect internal config request")
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(`{"routing":{"balancers":[{"tag":"FOREIGN_BALANCER","selector":["FOREIGN"],"strategy":{"type":"leastPing"}}]},"inbounds":[{"settings":{"clients":[{"id":"sensitive-user"}]},"streamSettings":{"realitySettings":{"privateKey":"private-key"}}}],"outbounds":[{"tag":"FOREIGN","settings":{"password":"password"}}],"api":{"services":["HandlerService"]}}`))
	})}
	go func() { _ = api.Serve(listener) }()
	t.Cleanup(func() { _ = api.Close() })
	path := filepath.Join(t.TempDir(), "credentials.json")
	credentials, _ := json.Marshal(Credentials{Socket: socket, Token: "sensitive&token"})
	if err := os.WriteFile(path, credentials, 0600); err != nil {
		t.Fatal(err)
	}
	snapshot, err := (Client{CredentialsFile: path}).Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Balancers) != 1 || snapshot.Balancers[0].Selector[0] != "FOREIGN" {
		t.Fatalf("incorrect balancers: %+v", snapshot.Balancers)
	}
	encoded, _ := json.Marshal(snapshot)
	for _, secret := range []string{"sensitive-user", "private-key", "password", "sensitive&token"} {
		if strings.Contains(string(encoded), secret) {
			t.Errorf("secret leaked: %s", secret)
		}
	}
}

func TestEmptyOrMalformedConfigIsUnavailable(t *testing.T) {
	for _, input := range []string{`{}`, `null`, `{"routing":null}`, `{"routing":{"balancers":"invalid"}}`, `not JSON`} {
		if _, err := Parse([]byte(input)); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
}

func TestRoutingHashDetectsStrategySettingsChanges(t *testing.T) {
	a, err := Parse([]byte(`{"routing":{"balancers":[{"tag":"group","selector":["prefix"],"strategy":{"type":"leastLoad","settings":{"expected":1}}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	b, err := Parse([]byte(`{"routing":{"balancers":[{"tag":"group","selector":["prefix"],"strategy":{"type":"leastLoad","settings":{"expected":2}}}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if a.RoutingHash == b.RoutingHash {
		t.Fatal("strategy settings change was not detected")
	}
}
