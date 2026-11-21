package reconcile

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Rowolfs/routing-node-agent/internal/model"
	"github.com/Rowolfs/routing-node-agent/internal/remnawave"
	"github.com/Rowolfs/routing-node-agent/internal/xray"
)

const testNode = "11111111-1111-4111-8111-111111111111"
const testID = "22222222-2222-4222-8222-222222222222"
const testHost = "33333333-3333-4333-8333-333333333333"

type fakeRuntime struct {
	items         map[string]string
	adds, removes int
	ambiguous     bool
}

func (f *fakeRuntime) List(context.Context) (map[string]string, error) {
	m := map[string]string{}
	for k, v := range f.items {
		m[k] = v
	}
	return m, nil
}
func (f *fakeRuntime) Add(_ context.Context, s model.Outbound) error {
	h, _ := xray.SpecHash(s)
	if f.items[s.Tag] != "" {
		return errors.New("tag exists")
	}
	f.items[s.Tag] = h
	f.adds++
	if f.ambiguous {
		f.ambiguous = false
		return errors.New("simulated timeout after server committed")
	}
	return nil
}
func (f *fakeRuntime) Remove(_ context.Context, tag string) error {
	delete(f.items, tag)
	f.removes++
	return nil
}
func (f *fakeRuntime) Uptime(context.Context) (uint32, error) { return 100, nil }
func (f *fakeRuntime) Balancer(context.Context, string) ([]string, string, error) {
	return nil, "", nil
}
func (f *fakeRuntime) Observation(context.Context) (map[string]string, error) {
	return nil, errors.New("not exposed")
}

type source struct{ snapshot remnawave.Snapshot }

func (s *source) Snapshot(context.Context) (remnawave.Snapshot, error) { return s.snapshot, nil }
func setup(t *testing.T) (*Engine, *fakeRuntime, *source, string) {
	t.Helper()
	runtime := &fakeRuntime{items: map[string]string{"FOREIGN": "static", "looks-BYR-ffffffffffffffffffffffffffffffff": "unknown"}}
	s := &source{snapshot: remnawave.Snapshot{RoutingHash: "base", OutboundTags: []string{"FOREIGN"}, Balancers: []remnawave.Balancer{{Tag: "foreign", Selector: []string{"FOREIGN"}}}}}
	path := filepath.Join(t.TempDir(), "state.json")
	e, err := New(testNode, path, runtime, s)
	if err != nil {
		t.Fatal(err)
	}
	return e, runtime, s, path
}
func desired(revision int64) model.Desired {
	return model.Desired{NodeID: testNode, Revision: revision, Assignments: []model.Assignment{{ID: testID, HostID: testHost, Balancer: "foreign", Outbound: model.Outbound{Tag: "FOREIGN-BYR-22222222222242228222222222222222", Address: "127.0.0.1", Port: 443, UUID: "44444444-4444-4444-8444-444444444444", Transport: "tcp", Security: "tls", ServerName: "localhost", Fingerprint: "chrome"}}}}
}
func TestRestoreAfterRuntimeAndAgentRestartWithoutBackend(t *testing.T) {
	e, r, s, path := setup(t)
	d := desired(1)
	if err := e.Accept(d); err != nil {
		t.Fatal(err)
	}
	e.RunOnce(context.Background())
	if e.Report().Results[0].Status != "applied" || r.adds != 1 {
		t.Fatal("assignment not applied")
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("journal permissions")
	}
	e.RunOnce(context.Background())
	if r.adds != 1 {
		t.Fatal("reconciliation is not idempotent")
	}
	delete(r.items, d.Assignments[0].Outbound.Tag)
	restored, err := New(testNode, path, r, s)
	if err != nil {
		t.Fatal(err)
	}
	restored.RunOnce(context.Background())
	if r.adds != 2 || restored.Report().Results[0].Status != "applied" {
		t.Fatal("cached desired not restored after both restarts")
	}
	if err := restored.Accept(model.Desired{NodeID: testNode, Revision: 2, Assignments: []model.Assignment{}}); err != nil {
		t.Fatal(err)
	}
	restored.RunOnce(context.Background())
	if r.items[d.Assignments[0].Outbound.Tag] != "" || r.items["FOREIGN"] != "static" || r.items["looks-BYR-ffffffffffffffffffffffffffffffff"] != "unknown" {
		t.Fatal("removed unknown/static outbound or failed to delete owned one")
	}
}
func TestTagCollisionAndChangedSelectorsNeverOverwriteOthers(t *testing.T) {
	e, r, s, _ := setup(t)
	d := desired(1)
	r.items[d.Assignments[0].Outbound.Tag] = "somebody-else"
	if err := e.Accept(d); err != nil {
		t.Fatal(err)
	}
	e.RunOnce(context.Background())
	if e.Report().Results[0].Error != "ownership_conflict" || r.removes != 0 || r.adds != 0 {
		t.Fatal("unowned collision touched")
	}
	delete(r.items, d.Assignments[0].Outbound.Tag)
	e.RunOnce(context.Background())
	if r.adds != 1 {
		t.Fatal("assignment not applied")
	}
	s.snapshot.Balancers = append(s.snapshot.Balancers, remnawave.Balancer{Tag: "overlap", Selector: []string{"FOREIGN-BYR-"}})
	e.RunOnce(context.Background())
	if e.Report().Results[0].Error != "balancer_or_selector_changed" || r.items[d.Assignments[0].Outbound.Tag] != "" {
		t.Fatal("dangerous selector change not handled")
	}
}
func TestStaleOrConflictingRevisionRejectedAndAmbiguousAddRecovered(t *testing.T) {
	e, r, _, _ := setup(t)
	d := desired(2)
	if err := e.Accept(d); err != nil {
		t.Fatal(err)
	}
	if err := e.Accept(desired(1)); err == nil {
		t.Fatal("stale revision accepted")
	}
	changed := desired(2)
	changed.Assignments[0].Outbound.Port = 444
	if err := e.Accept(changed); err == nil {
		t.Fatal("conflicting revision accepted")
	}
	r.ambiguous = true
	e.RunOnce(context.Background())
	if r.removes != 0 {
		t.Fatal("ambiguous Add caused destructive rollback")
	}
	e.RunOnce(context.Background())
	if e.Report().Results[0].Status != "applied" || r.adds != 1 {
		t.Fatal("ambiguous Add receipt not recovered")
	}
}
func TestModifiedOwnedOutboundIsProtected(t *testing.T) {
	e, r, _, _ := setup(t)
	d := desired(1)
	_ = e.Accept(d)
	e.RunOnce(context.Background())
	r.items[d.Assignments[0].Outbound.Tag] = "external-change"
	_ = e.Accept(model.Desired{NodeID: testNode, Revision: 2, Assignments: []model.Assignment{}})
	e.RunOnce(context.Background())
	if r.items[d.Assignments[0].Outbound.Tag] != "external-change" || e.Report().Results[0].Error != "ownership_conflict" {
		t.Fatal("externally changed handler deleted")
	}
}

func TestObservationSelectorChangeRemovesOnlyOwnedAssignment(t *testing.T) {
	e, r, s, _ := setup(t)
	s.snapshot.Balancers[0].Strategy.Type = "leastPing"
	s.snapshot.ObservatorySelectors = []string{"DIRECT"}
	d := desired(1)
	if err := e.Accept(d); err != nil {
		t.Fatal(err)
	}
	e.RunOnce(context.Background())
	if r.adds != 0 || e.Report().Results[0].Error != "observatory_selector_mismatch" {
		t.Fatal("unobserved assignment accepted")
	}
	s.snapshot.ObservatorySelectors = []string{"FOREIGN"}
	e.RunOnce(context.Background())
	if r.adds != 1 || e.Report().Results[0].Status != "applied" {
		t.Fatal("observed assignment not applied")
	}
	s.snapshot.ObservatorySelectors = nil
	e.RunOnce(context.Background())
	if r.items[d.Assignments[0].Outbound.Tag] != "" || r.items["FOREIGN"] != "static" || r.removes != 1 {
		t.Fatal("observer selector change not reconciled safely")
	}
}
