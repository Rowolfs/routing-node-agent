package control

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/Rowolfs/routing-node-agent/internal/model"
	"github.com/Rowolfs/routing-node-agent/internal/reconcile"
	"github.com/Rowolfs/routing-node-agent/internal/remnawave"
	"github.com/Rowolfs/routing-node-agent/internal/xray"
)

type runtimeStub struct{ items map[string]string }

func (r *runtimeStub) List(context.Context) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range r.items {
		out[k] = v
	}
	return out, nil
}
func (r *runtimeStub) Add(_ context.Context, s model.Outbound) error {
	h, _ := xray.SpecHash(s)
	r.items[s.Tag] = h
	return nil
}
func (r *runtimeStub) Remove(_ context.Context, tag string) error { delete(r.items, tag); return nil }
func (r *runtimeStub) Uptime(context.Context) (uint32, error)     { return 10, nil }
func (r *runtimeStub) Balancer(context.Context, string) ([]string, string, error) {
	return nil, "", nil
}
func (r *runtimeStub) Observation(context.Context) (map[string]string, error) {
	return nil, errors.New("disabled")
}

type snapshotStub struct{}

func (snapshotStub) Snapshot(context.Context) (remnawave.Snapshot, error) {
	return remnawave.Snapshot{Balancers: []remnawave.Balancer{{Tag: "foreign", Selector: []string{"FOREIGN"}}}}, nil
}
func TestPollingAcknowledgesOnlyObservedRevisionAndRetainsCacheOnFailure(t *testing.T) {
	node := "11111111-1111-4111-8111-111111111111"
	id := "22222222-2222-4222-8222-222222222222"
	tag := "FOREIGN-BYR-22222222222242228222222222222222"
	desired := model.Desired{NodeID: node, Revision: 1, Assignments: []model.Assignment{{ID: id, HostID: "33333333-3333-4333-8333-333333333333", Balancer: "foreign", Outbound: model.Outbound{Tag: tag, Address: "example.com", Port: 443, UUID: "44444444-4444-4444-8444-444444444444", Transport: "tcp", Security: "tls", ServerName: "example.com", Fingerprint: "chrome"}}}}
	runtime := &runtimeStub{items: map[string]string{}}
	engine, err := reconcile.New(node, filepath.Join(t.TempDir(), "state.json"), runtime, snapshotStub{})
	if err != nil {
		t.Fatal(err)
	}
	var reports []model.Report
	fail := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Fatal("missing agent token")
		}
		if fail {
			w.WriteHeader(503)
			return
		}
		if r.Method == "GET" {
			_ = json.NewEncoder(w).Encode(desired)
			return
		}
		var report model.Report
		_ = json.NewDecoder(r.Body).Decode(&report)
		reports = append(reports, report)
		w.WriteHeader(200)
	}))
	defer server.Close()
	poller, err := New(server.URL, "test-token", node, engine)
	if err != nil {
		t.Fatal(err)
	}
	if err = poller.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(reports) != 1 || reports[0].Revision != 0 {
		t.Fatal("new desired falsely acknowledged as applied")
	}
	engine.RunOnce(context.Background())
	if err = poller.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	if reports[1].Revision != 1 || reports[1].Results[0].Status != "applied" {
		t.Fatal("observed result not reported")
	}
	fail = true
	delete(runtime.items, tag)
	if err = poller.Once(context.Background()); err == nil {
		t.Fatal("upstream failure ignored")
	}
	engine.RunOnce(context.Background())
	if runtime.items[tag] == "" {
		t.Fatal("backend outage discarded cached desired")
	}
	if _, err := New("http://example.com", "test-token", node, engine); err == nil {
		t.Fatal("insecure remote control URL accepted")
	}
}
