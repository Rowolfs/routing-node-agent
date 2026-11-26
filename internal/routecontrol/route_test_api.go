package routecontrol

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Rowolfs/routing-node-agent/internal/model"
	"github.com/Rowolfs/routing-node-agent/internal/xray"
	pb "github.com/Rowolfs/routing-node-agent/internal/xraypb"
	"net"
	"reflect"
	"sort"
	"strings"
)

func (m *Manager) RouteTestInputs(ctx context.Context) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	items, err := m.Client.Inbounds(ctx)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for tag := range items {
		if tag != InboundTag && !strings.HasPrefix(tag, FallbackInboundPrefix) {
			out = append(out, tag)
		}
	}
	sort.Strings(out)
	return out, nil
}
func (m *Manager) TestRouting(ctx context.Context, b model.RouteTestRequest) (model.RouteTestResult, error) {
	var out model.RouteTestResult
	b.Target = strings.TrimSpace(b.Target)
	if b.Inbound == "" || len(b.Inbound) > 180 || strings.ContainsAny(b.Inbound, "\x00\r\n") || len(b.Target) > 253 || b.Target == "" || strings.ContainsAny(b.Target, " /\\?#@\x00\r\n\t") || b.Port == 0 || b.Port > 65535 || b.SourcePort > 65535 || b.LocalPort > 65535 || b.VlessRoute > 65535 || len(b.Attributes) > 32 || len(b.User) > 512 || len(b.Protocol) > 64 {
		return out, errors.New("invalid_route_test")
	}
	network := int32(2)
	if b.Network == "udp" {
		network = 3
	} else if b.Network != "tcp" {
		return out, errors.New("invalid_route_test")
	}
	for k, v := range b.Attributes {
		if len(k) > 128 || len(v) > 2048 {
			return out, errors.New("invalid_route_test")
		}
	}
	in := &pb.RouteContext{InboundTag: b.Inbound, Network: network, TargetPort: b.Port, SourcePort: b.SourcePort, Protocol: b.Protocol, User: b.User, Attributes: b.Attributes, LocalPort: b.LocalPort, VlessRoute: b.VlessRoute}
	ipBytes := func(text string) ([]byte, error) {
		ip := net.ParseIP(text)
		if ip == nil {
			return nil, errors.New("invalid_route_test")
		}
		if v4 := ip.To4(); v4 != nil {
			return v4, nil
		}
		return ip.To16(), nil
	}
	if ip := net.ParseIP(b.Target); ip != nil {
		raw, _ := ipBytes(b.Target)
		in.TargetIPs = [][]byte{raw}
	} else {
		if strings.Contains(b.Target, ":") {
			return out, errors.New("invalid_route_test")
		}
		in.TargetDomain = b.Target
	}
	if b.SourceIP != "" {
		raw, err := ipBytes(b.SourceIP)
		if err != nil {
			return out, err
		}
		in.SourceIPs = [][]byte{raw}
	}
	if b.LocalIP != "" {
		raw, err := ipBytes(b.LocalIP)
		if err != nil {
			return out, err
		}
		in.LocalIPs = [][]byte{raw}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	reply, err := m.Client.TestRouting(ctx, in)
	if err != nil {
		return out, errors.New("route_test_failed")
	}
	out.Outbound = reply.OutboundTag
	out.Groups = reply.OutboundGroupTags
	if out.Groups == nil {
		out.Groups = []string{}
	}
	_, out.Transition = m.state.Fallbacks[out.Outbound]
	// Resolve only our owned transition against the confirmed applied plan.
	// Drafts and an unconfirmed replacement must never label a runtime result.
	if out.Transition && m.plan != nil && m.state.Hash == m.plan.Hash {
		rules, rulesErr := m.Client.Rules(ctx)
		handlers, handlersErr := m.Client.List(ctx)
		expected := m.plan.Fallbacks[out.Outbound]
		if rulesErr == nil && handlersErr == nil && reflect.DeepEqual(rules, m.plan.Tags) && expected != nil && handlers[out.Outbound] == xray.Hash(expected) && m.state.Fallbacks[out.Outbound].Hash == handlers[out.Outbound] {
			var routing struct {
				Balancers []struct {
					Tag      string `json:"tag"`
					Fallback string `json:"fallbackTag"`
				} `json:"balancers"`
				Rules []struct {
					Inbounds []string `json:"inboundTag"`
					Balancer string   `json:"balancerTag"`
				} `json:"rules"`
			}
			if json.Unmarshal(m.plan.Raw, &routing) == nil {
				for _, b := range routing.Balancers {
					if b.Fallback == out.Outbound {
						out.FallbackFrom = b.Tag
						break
					}
				}
				inbound := FallbackInboundPrefix + strings.TrimPrefix(out.Outbound, FallbackPrefix)
				for _, r := range routing.Rules {
					if len(r.Inbounds) == 1 && r.Inbounds[0] == inbound {
						out.FallbackTo = r.Balancer
						break
					}
				}
			}
		}
	}
	return out, nil
}
