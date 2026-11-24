package routecontrol

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Rowolfs/routing-node-agent/internal/xray"
	"reflect"
)

func ProbeInboundJSON() map[string]any {
	return map[string]any{"tag": InboundTag, "listen": "127.0.0.1", "port": ProbePort, "protocol": "socks", "settings": map[string]any{"auth": "noauth", "udp": false}, "sniffing": map[string]any{"enabled": false}}
}
func ProbeBlockJSON() map[string]any { return map[string]any{"tag": BlockTag, "protocol": "blackhole"} }

type View struct {
	FallbackJSON map[string]json.RawMessage
	Routing      json.RawMessage
	Outbounds    map[string]string
	Inbounds     map[string]string
	Overrides    map[string]string
}

// Snapshot validates the last applied policy and service handlers against the
// current core. The same mutex excludes probes and routing replacement.
func (m *Manager) Snapshot(ctx context.Context, owned, base json.RawMessage) (View, error) {
	var v View
	if !m.mu.TryLock() {
		return v, errors.New("config_busy")
	}
	defer m.mu.Unlock()
	key := digest(append(append([]byte{}, owned...), base...))
	if m.plan == nil || m.state.Hash != m.plan.Hash || m.key != key {
		return v, errors.New("effective_config_not_ready")
	}
	rules, err := m.Client.Rules(ctx)
	if err != nil || !reflect.DeepEqual(rules, m.plan.Tags) {
		return v, errors.New("effective_config_not_ready")
	}
	v.Outbounds, err = m.Client.List(ctx)
	if err != nil {
		return v, errors.New("effective_config_not_ready")
	}
	v.Inbounds, err = m.Client.Inbounds(ctx)
	if err != nil {
		return v, errors.New("effective_config_not_ready")
	}
	if v.Inbounds[InboundTag] != xray.InboundHash(m.plan.Inbound) || v.Outbounds[BlockTag] != xray.Hash(m.plan.Block) {
		return v, errors.New("effective_config_not_ready")
	}
	for tag, out := range m.plan.Fallbacks {
		receipt, owned := m.state.Fallbacks[tag]
		if !owned || v.Outbounds[tag] != xray.Hash(out) || receipt.Hash != v.Outbounds[tag] {
			return View{}, errors.New("effective_config_not_ready")
		}
	}
	v.FallbackJSON = map[string]json.RawMessage{}
	for tag, raw := range m.plan.FallbackJSON {
		v.FallbackJSON[tag] = append(json.RawMessage{}, raw...)
	}
	v.Routing = append(json.RawMessage{}, m.plan.Raw...)
	v.Overrides = map[string]string{}
	for _, b := range m.plan.Balancers {
		if b.Tag == BalancerTag {
			continue
		}
		_, target, err := m.Client.Balancer(ctx, b.Tag)
		if err != nil {
			return View{}, errors.New("effective_config_not_ready")
		}
		if target != "" {
			v.Overrides[b.Tag] = target
		}
	}
	return v, nil
}
