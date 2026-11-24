package routecontrol

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Rowolfs/routing-node-agent/internal/xray"
	"sort"
	"strings"
)

const FallbackPrefix = "BYR_FB_"
const FallbackInboundPrefix = "BYR_FBI_"
const fallbackMetadata = "backyardFallbackBalancer"

// Physical Xray objects are generated privately from the logical group edge.
// The dashboard and stored graph expose only source -> target balancer names.
func fallbackObjects(balances []any) (map[string]string, []any, map[string]json.RawMessage, error) {
	edges := map[string]string{}
	known := map[string]bool{}
	for _, item := range balances {
		b := item.(map[string]any)
		name := b["tag"].(string)
		known[name] = true
		if v, exists := b[fallbackMetadata]; exists {
			target, ok := v.(string)
			if !ok {
				return nil, nil, nil, errors.New("invalid_balancer_fallback")
			}
			if target != "" {
				if fallback, _ := b["fallbackTag"].(string); fallback != "" {
					return nil, nil, nil, errors.New("invalid_balancer_fallback")
				}
				edges[name] = target
			}
			delete(b, fallbackMetadata)
		}
	}
	visited := map[string]int{}
	var visit func(string) error
	visit = func(name string) error {
		if visited[name] == 1 {
			return errors.New("balancer_fallback_cycle")
		}
		if visited[name] == 2 {
			return nil
		}
		visited[name] = 1
		if target := edges[name]; target != "" {
			if !known[target] {
				return errors.New("fallback_balancer_unavailable")
			}
			if err := visit(target); err != nil {
				return err
			}
		}
		visited[name] = 2
		return nil
	}
	for name := range edges {
		if err := visit(name); err != nil {
			return nil, nil, nil, err
		}
	}
	names := []string{}
	for name := range edges {
		names = append(names, name)
	}
	sort.Strings(names)
	rules := []any{}
	objects := map[string]json.RawMessage{}
	for _, name := range names {
		id := digest([]byte(name))[:24]
		outTag, inTag := FallbackPrefix+id, FallbackInboundPrefix+id
		raw, _ := json.Marshal(map[string]any{"tag": outTag, "protocol": "loopback", "settings": map[string]any{"inboundTag": inTag}})
		objects[outTag] = raw
		rules = append(rules, map[string]any{"type": "field", "inboundTag": []string{inTag}, "balancerTag": edges[name]})
		for _, item := range balances {
			b := item.(map[string]any)
			if b["tag"] == name {
				b["fallbackTag"] = outTag
			}
		}
	}
	return edges, rules, objects, nil
}
func (m *Manager) ensureFallbacks(ctx context.Context, actual map[string]string) error {
	pending := map[string]Receipt{}
	for tag, out := range m.plan.Fallbacks {
		expected := xray.Hash(out)
		receipt, owned := m.state.Fallbacks[tag]
		if owned && receipt.Hash != expected {
			return errors.New("fallback_ownership_conflict")
		}
		if current, exists := actual[tag]; exists {
			if !owned || current != expected {
				return errors.New("fallback_ownership_conflict")
			}
		} else if !owned {
			pending[tag] = Receipt{Tag: tag, Hash: expected}
		}
	}
	if len(pending) > 0 {
		for tag, r := range pending {
			m.state.Fallbacks[tag] = r
		}
		if err := m.save(); err != nil {
			for tag := range pending {
				delete(m.state.Fallbacks, tag)
			}
			return err
		}
	}
	tags := []string{}
	for tag := range m.plan.Fallbacks {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	for _, tag := range tags {
		if _, present := actual[tag]; present {
			continue
		}
		if err := m.Client.AddRaw(ctx, m.plan.Fallbacks[tag]); err != nil {
			return errors.New("fallback_outbound_failed")
		}
	}
	if len(tags) == 0 {
		return nil
	}
	inventory, err := m.Client.List(ctx)
	if err != nil {
		return errors.New("fallback_outbound_failed")
	}
	for _, tag := range tags {
		if inventory[tag] != m.state.Fallbacks[tag].Hash {
			return errors.New("fallback_outbound_failed")
		}
	}
	return nil
}

// Remove only journaled obsolete handlers after the new router is confirmed.
func (m *Manager) cleanupFallbacks(ctx context.Context) error {
	stale := []string{}
	for tag := range m.state.Fallbacks {
		if _, wanted := m.plan.Fallbacks[tag]; !wanted {
			stale = append(stale, tag)
		}
	}
	if len(stale) == 0 {
		return nil
	}
	sort.Strings(stale)
	actual, err := m.Client.List(ctx)
	if err != nil {
		return errors.New("fallback_cleanup_failed")
	}
	for _, b := range m.plan.Balancers {
		if b.Tag == BalancerTag {
			continue
		}
		_, override, err := m.Client.Balancer(ctx, b.Tag)
		if err != nil {
			return errors.New("fallback_cleanup_failed")
		}
		for _, tag := range stale {
			if override == tag {
				return errors.New("fallback_ownership_conflict")
			}
		}
	}
	for _, tag := range stale {
		if current, present := actual[tag]; present {
			if current != m.state.Fallbacks[tag].Hash {
				return errors.New("fallback_ownership_conflict")
			}
			if err := m.Client.RemoveFallback(ctx, tag); err != nil {
				return errors.New("fallback_cleanup_failed")
			}
		}
	}
	actual, err = m.Client.List(ctx)
	if err != nil {
		return errors.New("fallback_cleanup_failed")
	}
	for _, tag := range stale {
		if _, present := actual[tag]; present {
			return errors.New("fallback_cleanup_failed")
		}
	}
	for _, tag := range stale {
		delete(m.state.Fallbacks, tag)
	}
	return m.save()
}
func validFallbackReceipt(tag string, r Receipt) bool {
	if tag != r.Tag || r.Hash == "" || !strings.HasPrefix(tag, FallbackPrefix) || len(tag) != len(FallbackPrefix)+24 {
		return false
	}
	for _, c := range strings.TrimPrefix(tag, FallbackPrefix) {
		if !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
