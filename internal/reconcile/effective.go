package reconcile

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Rowolfs/routing-node-agent/internal/model"
	"github.com/Rowolfs/routing-node-agent/internal/routecontrol"
	"github.com/Rowolfs/routing-node-agent/internal/xray"
	"sort"
	"time"
)

// EffectiveConfig is a diagnostic reconstruction, not an atomic core dump.
// Base components come from Node JSON; only the managed overlay is hash-verified.
type EffectiveConfig struct {
	Config                 json.RawMessage   `json:"config"`
	NodeID                 string            `json:"node_id"`
	Revision               int64             `json:"revision"`
	ObservedAt             time.Time         `json:"observed_at"`
	ManagedTags            []string          `json:"managed_tags"`
	PendingTags            []string          `json:"pending_tags"`
	UnrepresentedOutbounds []string          `json:"unrepresented_outbounds"`
	UnrepresentedInbounds  []string          `json:"unrepresented_inbounds"`
	OmittedBaseTags        []string          `json:"omitted_base_tags"`
	Overrides              map[string]string `json:"balancer_overrides"`
}

func (e *Engine) Effective(ctx context.Context) (EffectiveConfig, error) {
	if !e.mu.TryLock() {
		return EffectiveConfig{}, errors.New("config_busy")
	}
	defer e.mu.Unlock()
	if e.controller == nil {
		return EffectiveConfig{}, errors.New("effective_config_not_ready")
	}
	source, ok := e.source.(interface {
		RawConfig(context.Context) (json.RawMessage, error)
	})
	if !ok {
		return EffectiveConfig{}, errors.New("raw_config_unavailable")
	}
	raw, err := source.RawConfig(ctx)
	if err != nil {
		return EffectiveConfig{}, errors.New("raw_config_unavailable")
	}
	var base map[string]json.RawMessage
	if json.Unmarshal(raw, &base) != nil || base == nil {
		return EffectiveConfig{}, errors.New("invalid_base_config")
	}
	view, err := e.controller.Snapshot(ctx, e.state.Desired.Routing, base["routing"])
	if err != nil {
		return EffectiveConfig{}, err
	}
	result, err := assembleEffective(base, view, e.state.Owners, e.state.Desired)
	if err == nil {
		result.NodeID = e.nodeID
		result.Revision = e.state.Desired.Revision
		result.ObservedAt = time.Now().UTC()
	}
	return result, err
}
func assembleEffective(base map[string]json.RawMessage, view routecontrol.View, owners map[string]Owner, desired model.Desired) (EffectiveConfig, error) {
	result := EffectiveConfig{ManagedTags: []string{}, PendingTags: []string{}, UnrepresentedOutbounds: []string{}, UnrepresentedInbounds: []string{}, OmittedBaseTags: []string{}, Overrides: view.Overrides}
	representedOut, representedIn := map[string]bool{}, map[string]bool{}
	tagOf := func(raw json.RawMessage) string {
		var v struct {
			Tag string `json:"tag"`
		}
		_ = json.Unmarshal(raw, &v)
		return v.Tag
	}
	var outs, ins []json.RawMessage
	if json.Unmarshal(base["outbounds"], &outs) != nil || json.Unmarshal(base["inbounds"], &ins) != nil {
		return result, errors.New("invalid_base_config")
	}
	actualOut := []json.RawMessage{}
	actualIn := []json.RawMessage{}
	for _, out := range outs {
		tag := tagOf(out)
		if tag == routecontrol.BlockTag || view.FallbackJSON[tag] != nil {
			continue
		}
		if _, exists := view.Outbounds[tag]; exists {
			actualOut = append(actualOut, out)
			representedOut[tag] = true
		} else {
			result.OmittedBaseTags = append(result.OmittedBaseTags, tag)
		}
	}
	// Use the journal's actually installed version, including removals still in
	// flight. Never project the latest desired credential as already applied.
	keys := []string{}
	for tag := range owners {
		keys = append(keys, tag)
	}
	sort.Strings(keys)
	for _, tag := range keys {
		owner := owners[tag]
		hash, err := xray.SpecHash(owner.Assignment.Outbound)
		if err != nil || hash != owner.Hash || view.Outbounds[tag] != hash || representedOut[tag] {
			continue
		}
		out, err := xray.JSONConfig(owner.Assignment.Outbound)
		if err != nil {
			return result, err
		}
		actualOut = append(actualOut, out)
		representedOut[tag] = true
		result.ManagedTags = append(result.ManagedTags, tag)
	}
	block, _ := json.Marshal(routecontrol.ProbeBlockJSON())
	actualOut = append(actualOut, block)
	representedOut[routecontrol.BlockTag] = true
	services := []string{}
	for tag := range view.FallbackJSON {
		services = append(services, tag)
	}
	sort.Strings(services)
	for _, tag := range services {
		actualOut = append(actualOut, view.FallbackJSON[tag])
		representedOut[tag] = true
	}
	for _, in := range ins {
		tag := tagOf(in)
		if tag == routecontrol.InboundTag {
			continue
		}
		if _, exists := view.Inbounds[tag]; exists {
			actualIn = append(actualIn, in)
			representedIn[tag] = true
		} else {
			result.OmittedBaseTags = append(result.OmittedBaseTags, tag)
		}
	}
	probe, _ := json.Marshal(routecontrol.ProbeInboundJSON())
	actualIn = append(actualIn, probe)
	representedIn[routecontrol.InboundTag] = true
	for tag := range view.Outbounds {
		if !representedOut[tag] {
			result.UnrepresentedOutbounds = append(result.UnrepresentedOutbounds, tag)
		}
	}
	for tag := range view.Inbounds {
		if !representedIn[tag] {
			result.UnrepresentedInbounds = append(result.UnrepresentedInbounds, tag)
		}
	}
	for _, a := range desired.Assignments {
		h, err := xray.SpecHash(a.Outbound)
		if err != nil || view.Outbounds[a.Outbound.Tag] != h {
			result.PendingTags = append(result.PendingTags, a.Outbound.Tag)
		}
	}
	sort.Strings(result.UnrepresentedOutbounds)
	sort.Strings(result.UnrepresentedInbounds)
	sort.Strings(result.PendingTags)
	sort.Strings(result.OmittedBaseTags)
	// The base map is local to this request, not shared with source or journal.
	base["routing"] = view.Routing
	base["inbounds"], _ = json.Marshal(actualIn)
	base["outbounds"], _ = json.Marshal(actualOut)
	data, err := json.Marshal(base)
	if err != nil {
		return result, errors.New("effective_config_failed")
	}
	result.Config = data
	return result, nil
}
