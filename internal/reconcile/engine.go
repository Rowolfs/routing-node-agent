package reconcile

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Rowolfs/routing-node-agent/internal/model"
	"github.com/Rowolfs/routing-node-agent/internal/remnawave"
	"github.com/Rowolfs/routing-node-agent/internal/routecontrol"
	"github.com/Rowolfs/routing-node-agent/internal/xray"
)

type Runtime interface {
	List(context.Context) (map[string]string, error)
	Add(context.Context, model.Outbound) error
	Remove(context.Context, string) error
	Uptime(context.Context) (uint32, error)
	Balancer(context.Context, string) ([]string, string, error)
	Observation(context.Context) (map[string]string, error)
}
type Source interface {
	Snapshot(context.Context) (remnawave.Snapshot, error)
}
type Owner struct {
	Assignment model.Assignment `json:"assignment"`
	Hash       string           `json:"hash"`
	Confirmed  bool             `json:"confirmed"`
}
type State struct {
	Version int              `json:"version"`
	Desired model.Desired    `json:"desired"`
	Owners  map[string]Owner `json:"owners"`
}
type Engine struct {
	controller   *routecontrol.Manager
	mu           sync.Mutex
	reportMu     sync.RWMutex
	nodeID, path string
	state        State
	report       model.Report
	runtime      Runtime
	source       Source
	events       []model.Event
}

func New(nodeID, path string, runtime Runtime, source Source) (*Engine, error) {
	if !xray.ValidUUID(nodeID) {
		return nil, errors.New("invalid_node_id")
	}
	e := &Engine{nodeID: nodeID, path: path, runtime: runtime, source: source, state: State{Version: 1, Desired: model.Desired{NodeID: nodeID, Assignments: []model.Assignment{}}, Owners: map[string]Owner{}}}
	b, err := os.ReadFile(path)
	if err == nil {
		if json.Unmarshal(b, &e.state) != nil || e.state.Version != 1 || e.state.Desired.NodeID != nodeID || e.state.Owners == nil {
			return nil, errors.New("invalid_agent_journal")
		}
	} else if !os.IsNotExist(err) {
		return nil, errors.New("agent_journal_unavailable")
	}
	if err = e.validate(e.state.Desired); err != nil {
		return nil, err
	}
	for tag, o := range e.state.Owners {
		if !xray.OwnedTag(tag) || tag != o.Assignment.Outbound.Tag || o.Hash == "" {
			return nil, errors.New("invalid_ownership_journal")
		}
	}
	e.report = model.Report{NodeID: nodeID, Results: []model.Result{}, Balancers: []model.Balancer{}, ManagedTags: []string{}, Events: []model.Event{}}
	return e, nil
}
func (e *Engine) validate(d model.Desired) error {
	if d.NodeID != e.nodeID || d.Revision < 0 || len(d.Assignments) > 100 {
		return errors.New("invalid_desired_state")
	}
	ids, tags := map[string]bool{}, map[string]bool{}
	for _, a := range d.Assignments {
		if !xray.ValidUUID(a.ID) || !xray.ValidUUID(a.HostID) || a.Balancer == "" || ids[a.ID] || tags[a.Outbound.Tag] || !strings.HasSuffix(a.Outbound.Tag, "-BYR-"+strings.ReplaceAll(a.ID, "-", "")) {
			return errors.New("invalid_assignment")
		}
		if _, err := xray.Build(a.Outbound); err != nil {
			return err
		}
		ids[a.ID] = true
		tags[a.Outbound.Tag] = true
	}
	return nil
}
func (e *Engine) Accept(d model.Desired) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.validate(d); err != nil {
		return err
	}
	if d.Assignments == nil {
		d.Assignments = []model.Assignment{}
	}
	if d.Revision < e.state.Desired.Revision {
		return errors.New("stale_revision")
	}
	if d.Revision == e.state.Desired.Revision {
		a, _ := json.Marshal(d)
		b, _ := json.Marshal(e.state.Desired)
		if string(a) != string(b) {
			return errors.New("revision_conflict")
		}
		return nil
	}
	old := e.state.Desired
	e.state.Desired = model.Clone(d)
	if err := e.save(); err != nil {
		e.state.Desired = old
		return err
	}
	return nil
}
func (e *Engine) save() error {
	if err := os.MkdirAll(filepath.Dir(e.path), 0700); err != nil {
		return errors.New("journal_write_failed")
	}
	b, err := json.Marshal(e.state)
	if err != nil {
		return errors.New("journal_write_failed")
	}
	file, err := os.CreateTemp(filepath.Dir(e.path), ".state-*")
	if err != nil {
		return errors.New("journal_write_failed")
	}
	name := file.Name()
	defer os.Remove(name)
	if file.Chmod(0600) != nil {
		file.Close()
		return errors.New("journal_write_failed")
	}
	if _, err = file.Write(b); err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		return errors.New("journal_write_failed")
	}
	if os.Rename(name, e.path) != nil {
		return errors.New("journal_write_failed")
	}
	dir, err := os.Open(filepath.Dir(e.path))
	if err != nil {
		return errors.New("journal_write_failed")
	}
	defer dir.Close()
	if dir.Sync() != nil {
		return errors.New("journal_write_failed")
	}
	return nil
}
func (e *Engine) Report() model.Report {
	e.reportMu.RLock()
	defer e.reportMu.RUnlock()
	return model.Clone(e.report)
}
func (e *Engine) publish(r model.Report) {
	e.reportMu.Lock()
	defer e.reportMu.Unlock()
	e.report = model.Clone(r)
}
func (e *Engine) event(id, op, outcome string) {
	e.events = append(e.events, model.Event{At: time.Now().UTC(), AssignmentID: id, Operation: op, Outcome: outcome})
	if len(e.events) > 100 {
		e.events = e.events[len(e.events)-100:]
	}
}
func (e *Engine) Run(ctx context.Context) {
	timer := time.NewTicker(5 * time.Second)
	defer timer.Stop()
	for {
		e.RunOnce(ctx)
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}
func (e *Engine) RunOnce(ctx context.Context) {
	e.mu.Lock()
	defer e.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	r := model.Report{NodeID: e.nodeID, Revision: e.state.Desired.Revision, ObservedAt: time.Now().UTC(), Results: []model.Result{}, Balancers: []model.Balancer{}, ManagedTags: []string{}, Events: []model.Event{}}
	var inventory map[string]string
	defer func() {
		r.RuntimeTags = []string{}
		for tag := range inventory {
			r.RuntimeTags = append(r.RuntimeTags, tag)
		}
		sort.Strings(r.RuntimeTags)
		for tag := range e.state.Owners {
			r.ManagedTags = append(r.ManagedTags, tag)
		}
		sort.Strings(r.ManagedTags)
		r.Events = append([]model.Event{}, e.events...)
		e.publish(r)
	}()
	if e.save() != nil {
		r.Error = "journal_write_failed"
		return
	}
	snapshot, err := e.source.Snapshot(ctx)
	if err != nil {
		r.Error = "base_config_unavailable"
		return
	}
	r.BaseOutboundTags = append([]string{}, snapshot.OutboundTags...)
	if e.controller != nil && len(e.state.Desired.Routing) > 0 {
		provider, ok := e.source.(interface {
			RoutingSource(context.Context) (remnawave.RouteSource, error)
		})
		if !ok {
			r.Error = "routing_source_unavailable"
			return
		}
		raw, err := provider.RoutingSource(ctx)
		if err != nil {
			r.Error = "base_config_unavailable"
			return
		}
		var hash string
		snapshot, hash, err = e.controller.Ensure(ctx, raw, e.state.Desired.Routing)
		if err != nil {
			r.Error = err.Error()
			return
		}
		r.RoutingReady = true
		r.BalancerFallbackReady = true
		r.StandaloneReady = true
		r.RoutingHash = hash
		r.ProbeReady = true
	}
	r.BaseHash = snapshot.RoutingHash
	r.ObservatorySelectors = append([]string{}, snapshot.ObservatorySelectors...)
	uptime, err := e.runtime.Uptime(ctx)
	if err != nil {
		r.Error = xray.Code(err)
		return
	}
	r.Uptime = uptime
	inventory, err = e.runtime.List(ctx)
	if err != nil {
		r.Error = xray.Code(err)
		return
	}
	r.GRPCReady = true
	static := map[string]bool{}
	for _, tag := range snapshot.OutboundTags {
		static[tag] = true
	}
	groups := map[string]model.Balancer{}
	for _, b := range snapshot.Balancers {
		selected, override, err := e.runtime.Balancer(ctx, b.Tag)
		if err != nil {
			r.Error = xray.Code(err)
			return
		}
		group := model.Balancer{FallbackBalancer: b.FallbackBalancer, FallbackTag: b.FallbackTag, Tag: b.Tag, Selector: b.Selector, Strategy: model.CanonicalStrategy(b.Strategy.Type), Selected: append([]string{}, selected...), Override: override}
		if b.FallbackBalancer != "" {
			group.FallbackTag = ""
		}
		r.Balancers = append(r.Balancers, group)
		groups[b.Tag] = group
	}
	health, _ := e.runtime.Observation(ctx)
	desired := map[string]model.Assignment{}
	for _, a := range e.state.Desired.Assignments {
		desired[a.Outbound.Tag] = a
	}
	// Remove only journaled outbounds. Base profile tags and unknown runtime tags
	// are never touched, including when a tag happens to look like ours.
	ownedTags := []string{}
	for tag := range e.state.Owners {
		ownedTags = append(ownedTags, tag)
	}
	sort.Strings(ownedTags)
	for _, tag := range ownedTags {
		if _, keep := desired[tag]; keep {
			continue
		}
		o := e.state.Owners[tag]
		result := model.Result{ID: o.Assignment.ID, Tag: tag, Status: "removed", Health: "unknown"}
		if static[tag] || (inventory[tag] != "" && inventory[tag] != o.Hash) {
			result.Status = "error"
			result.Error = "ownership_conflict"
		} else if inventory[tag] != "" {
			if err := e.runtime.Remove(ctx, tag); err != nil {
				result.Status = "error"
				result.Error = xray.Code(err)
			} else {
				delete(inventory, tag)
				e.event(result.ID, "remove", "ok")
			}
		}
		if result.Status == "removed" {
			delete(e.state.Owners, tag)
			if e.save() != nil {
				r.Error = "journal_write_failed"
				return
			}
		}
		r.Results = append(r.Results, result)
	}
	for _, a := range e.state.Desired.Assignments {
		if ctx.Err() != nil {
			r.Error = "reconcile_timeout"
			return
		}
		hash, _ := xray.SpecHash(a.Outbound)
		result := model.Result{ID: a.ID, Tag: a.Outbound.Tag, Hash: hash, Status: "applied", Health: "unknown"}
		safe := !static[a.Outbound.Tag]
		group, exists := groups[a.Balancer]
		standalone := a.Balancer == model.StandaloneGroup
		safe = safe && (standalone || (exists && group.Override == ""))
		matches := 0
		for _, g := range snapshot.Balancers {
			for _, prefix := range g.Selector {
				if strings.HasPrefix(a.Outbound.Tag, prefix) {
					matches++
					if g.Tag != a.Balancer {
						safe = false
					}
					break
				}
			}
		}
		safe = safe && ((!standalone && matches == 1) || (standalone && matches == 0))
		observerMismatch := false
		if !standalone && (group.Strategy == "leastPing" || group.Strategy == "leastLoad") {
			observed := false
			for _, prefix := range snapshot.ObservatorySelectors {
				if strings.HasPrefix(a.Outbound.Tag, prefix) {
					observed = true
					break
				}
			}
			if !observed {
				safe = false
				observerMismatch = true
			}
		}
		if !safe {
			result.Status = "error"
			result.Error = "balancer_or_selector_changed"
			if observerMismatch {
				result.Error = "observatory_selector_mismatch"
			}
			// A changed profile must not make a formerly managed tag join another group.
			if o, owned := e.state.Owners[a.Outbound.Tag]; owned && !static[a.Outbound.Tag] && inventory[a.Outbound.Tag] == o.Hash {
				if e.runtime.Remove(ctx, a.Outbound.Tag) == nil {
					delete(inventory, a.Outbound.Tag)
					e.event(a.ID, "remove_invalid_selector", "ok")
				}
			}
			r.Results = append(r.Results, result)
			continue
		}
		o, owned := e.state.Owners[a.Outbound.Tag]
		current, present := inventory[a.Outbound.Tag]
		if present && (!owned || current != o.Hash) {
			result.Status = "error"
			result.Error = "ownership_conflict"
			r.Results = append(r.Results, result)
			continue
		}
		if !present || current != hash {
			old := o
			if present {
				if err := e.runtime.Remove(ctx, a.Outbound.Tag); err != nil {
					result.Status = "error"
					result.Error = xray.Code(err)
					r.Results = append(r.Results, result)
					continue
				}
			}
			e.state.Owners[a.Outbound.Tag] = Owner{Assignment: a, Hash: hash}
			if e.save() != nil {
				r.Error = "journal_write_failed"
				return
			}
			if err := e.runtime.Add(ctx, a.Outbound); err != nil {
				result.Status = "error"
				result.Error = xray.Code(err)
				e.event(a.ID, "add", "error")
				// A timed-out Add may have succeeded. Keep its durable ownership
				// receipt until inventory proves it did not, avoiding destructive rollback.
				actual, listErr := e.runtime.List(ctx)
				if listErr != nil || actual[a.Outbound.Tag] != "" {
					r.Results = append(r.Results, result)
					continue
				}
				if owned && old.Confirmed {
					e.state.Owners[a.Outbound.Tag] = Owner{Assignment: old.Assignment, Hash: old.Hash}
					if e.save() == nil && e.runtime.Add(ctx, old.Assignment.Outbound) == nil {
						old.Confirmed = true
						e.state.Owners[a.Outbound.Tag] = old
						_ = e.save()
						e.event(a.ID, "rollback", "ok")
					}
				}
				r.Results = append(r.Results, result)
				continue
			}
			latest, err := e.runtime.List(ctx)
			if err != nil || latest[a.Outbound.Tag] != hash {
				result.Status = "error"
				result.Error = "runtime_verification_failed"
				r.Results = append(r.Results, result)
				continue
			}
			inventory = latest
			e.state.Owners[a.Outbound.Tag] = Owner{Assignment: a, Hash: hash, Confirmed: true}
			if e.save() != nil {
				r.Error = "journal_write_failed"
				return
			}
			e.event(a.ID, "add", "ok")
		} else if !o.Confirmed {
			o.Confirmed = true
			e.state.Owners[a.Outbound.Tag] = o
			if e.save() != nil {
				r.Error = "journal_write_failed"
				return
			}
		}
		if h := health[a.Outbound.Tag]; h != "" {
			result.Health = h
		} else if !standalone {
			selected, _, _ := e.runtime.Balancer(ctx, a.Balancer)
			for _, tag := range selected {
				if tag == a.Outbound.Tag {
					result.Health = "selected"
				}
			}
		}
		r.Results = append(r.Results, result)
	}
}

func (e *Engine) SetController(m *routecontrol.Manager) { e.controller = m }
func (e *Engine) RoutingSeed(ctx context.Context) (json.RawMessage, error) {
	if e.controller == nil {
		return nil, nil
	}
	provider, ok := e.source.(interface {
		RoutingSource(context.Context) (remnawave.RouteSource, error)
	})
	if !ok {
		return nil, errors.New("routing_source_unavailable")
	}
	source, err := provider.RoutingSource(ctx)
	return source.Routing, err
}
