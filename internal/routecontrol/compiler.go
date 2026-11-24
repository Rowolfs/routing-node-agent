// Package routecontrol owns the effective router and the local probe ingress.
package routecontrol

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/Rowolfs/routing-node-agent/internal/remnawave"
	pb "github.com/Rowolfs/routing-node-agent/internal/xraypb"
	"google.golang.org/protobuf/proto"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const InboundTag = "BACKYARD_PROBE_SOCKS"
const BalancerTag = "PROBE"
const BlockTag = "PROBE_BLOCK"
const ProbePrefix = "PROBE-BYR-"
const ProbePort = 18082

type Compiler struct{ Binary, Assets, WorkDir string }
type Plan struct {
	Fallbacks    map[string]*pb.Outbound
	FallbackJSON map[string]json.RawMessage
	Router       *pb.Typed
	Inbound      *pb.Inbound
	Block        *pb.Outbound
	Tags         []string
	Balancers    []remnawave.Balancer
	Hash         string
	Raw          json.RawMessage
}

func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func (c Compiler) compile(ctx context.Context, config any) (*pb.CoreConfig, error) {
	input, err := json.Marshal(config)
	if err != nil || len(input) > 4*1024*1024 {
		return nil, errors.New("invalid_routing")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	file, err := os.CreateTemp(c.WorkDir, ".routing-compile-*.pb")
	if err != nil {
		return nil, errors.New("routing_compile_failed")
	}
	name := file.Name()
	file.Close()
	defer os.Remove(name)
	cmd := exec.CommandContext(ctx, c.Binary, "convert", "pb", "-o", name, "stdin:")
	cmd.Stdin = bytes.NewReader(input)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	cmd.Env = append(os.Environ(), "GOMAXPROCS=1", "GOMEMLIMIT=64MiB")
	if c.Assets != "" {
		cmd.Env = append(cmd.Env, "XRAY_LOCATION_ASSET="+c.Assets)
	}
	if cmd.Run() != nil {
		return nil, errors.New("routing_compile_failed")
	}
	reader, err := os.Open(name)
	if err != nil {
		return nil, errors.New("routing_compile_failed")
	}
	defer reader.Close()
	output, err := io.ReadAll(io.LimitReader(reader, 32*1024*1024+1))
	if err != nil || len(output) > 32*1024*1024 {
		return nil, errors.New("routing_compile_failed")
	}
	result := &pb.CoreConfig{}
	if proto.Unmarshal(output, result) != nil {
		return nil, errors.New("routing_compile_failed")
	}
	return result, nil
}

func (c Compiler) Baseline(ctx context.Context, source remnawave.RouteSource) (*pb.Typed, error) {
	var raw any
	if json.Unmarshal(source.Routing, &raw) != nil {
		return nil, errors.New("invalid_base_routing")
	}
	compiled, err := c.compile(ctx, map[string]any{"routing": raw})
	if err != nil {
		return nil, err
	}
	for _, app := range compiled.App {
		if app.Type == "xray.app.router.Config" {
			return app, nil
		}
	}
	return nil, errors.New("routing_compile_failed")
}
func (c Compiler) Build(ctx context.Context, source remnawave.RouteSource, owned json.RawMessage) (Plan, error) {
	var base, route map[string]any
	if json.Unmarshal(source.Routing, &base) != nil || json.Unmarshal(owned, &route) != nil || route == nil {
		return Plan{}, errors.New("invalid_routing")
	}
	strategy := func(m map[string]any) string {
		s, _ := m["domainStrategy"].(string)
		if s == "" {
			s = "AsIs"
		}
		return s
	}
	if strategy(base) != strategy(route) {
		return Plan{}, errors.New("domain_strategy_requires_restart")
	}
	system := []any{}
	baseRules, _ := base["rules"].([]any)
	for _, item := range baseRules {
		rule, ok := item.(map[string]any)
		if ok && source.APITag != "" && rule["outboundTag"] == source.APITag {
			system = append(system, rule)
		}
	}
	if len(system) == 0 && !source.DirectAPI {
		return Plan{}, errors.New("api_route_missing")
	}
	rules := append([]any{}, system...)
	rules = append(rules, map[string]any{"type": "field", "inboundTag": []string{InboundTag}, "balancerTag": BalancerTag})
	incoming, ok := route["rules"].([]any)
	if !ok {
		return Plan{}, errors.New("invalid_routing")
	}
	for _, item := range incoming {
		rule, ok := item.(map[string]any)
		if !ok {
			return Plan{}, errors.New("invalid_routing")
		}
		if rule["outboundTag"] == source.APITag || rule["balancerTag"] == BalancerTag {
			continue
		}
		reserved := false
		if tags, ok := rule["inboundTag"].([]any); ok {
			for _, tag := range tags {
				if text, ok := tag.(string); ok && strings.HasPrefix(text, FallbackInboundPrefix) {
					return Plan{}, errors.New("fallback_rule_conflict")
				}
				if tag == InboundTag {
					reserved = true
				}
			}
		}
		if reserved {
			continue
		}
		rules = append(rules, rule)
	}
	tags := []string{}
	for i, item := range rules {
		rule := item.(map[string]any)
		for _, field := range []string{"domain", "sourceDomain"} {
			if values, ok := rule[field].([]any); ok {
				for _, value := range values {
					if text, ok := value.(string); ok && strings.HasPrefix(text, "regexp:") {
						if _, err := regexp.Compile(strings.TrimPrefix(text, "regexp:")); err != nil {
							return Plan{}, errors.New("invalid_routing_regexp")
						}
					}
				}
			}
		}
		delete(rule, "ruleTag")
		raw, _ := json.Marshal(rule)
		tag := strings.Join([]string{"BYR", strconv.Itoa(i), digest(raw)[:16]}, "_")
		rule["ruleTag"] = tag
		tags = append(tags, tag)
	}
	balances := []any{}
	seenBalancers := map[string]bool{}
	if values, ok := route["balancers"].([]any); ok {
		for _, item := range values {
			b, ok := item.(map[string]any)
			if !ok {
				return Plan{}, errors.New("invalid_routing")
			}
			if b["tag"] != BalancerTag {
				name, ok := b["tag"].(string)
				if !ok || name == "" || seenBalancers[name] {
					return Plan{}, errors.New("invalid_routing_balancers")
				}
				if selectors, ok := b["selector"].([]any); ok {
					for _, value := range selectors {
						prefix, ok := value.(string)
						if !ok || strings.HasPrefix(ProbePrefix, prefix) || strings.HasPrefix(BlockTag, prefix) || strings.HasPrefix(FallbackPrefix, prefix) || strings.HasPrefix(prefix, FallbackPrefix) {
							return Plan{}, errors.New("probe_selector_conflict")
						}
					}
				}
				seenBalancers[name] = true
				balances = append(balances, b)
			}
		}
	}
	edges, fallbackRules, fallbackJSON, err := fallbackObjects(balances)
	if err != nil {
		return Plan{}, err
	}
	// Protected API/probe rules come first, then generated fallback dispatch,
	// before catch-all user rules that might otherwise send the stream back.
	boundary := len(system) + 1
	combined := append([]any{}, rules[:boundary]...)
	combined = append(combined, fallbackRules...)
	combined = append(combined, rules[boundary:]...)
	rules = combined
	tags = nil
	for i, item := range rules {
		rule := item.(map[string]any)
		delete(rule, "ruleTag")
		raw, _ := json.Marshal(rule)
		tag := strings.Join([]string{"BYR", strconv.Itoa(i), digest(raw)[:16]}, "_")
		rule["ruleTag"] = tag
		tags = append(tags, tag)
	}
	balances = append(balances, map[string]any{"tag": BalancerTag, "selector": []string{ProbePrefix}, "fallbackTag": BlockTag, "strategy": map[string]any{"type": "random"}})
	route["rules"] = rules
	route["balancers"] = balances
	// ListRule is the runtime fingerprint available through gRPC. Include the
	// whole policy, so balancer-only changes cannot look already applied.
	identity, _ := json.Marshal(route)
	policyHash := digest(identity)[:16]
	for i, item := range rules {
		rule := item.(map[string]any)
		tag := rule["ruleTag"].(string) + "_" + policyHash
		rule["ruleTag"] = tag
		tags[i] = tag
	}
	raw, _ := json.Marshal(route)
	var list struct {
		Balancers []remnawave.Balancer `json:"balancers"`
	}
	_ = json.Unmarshal(raw, &list)
	outbounds := []any{ProbeBlockJSON()}
	names := []string{}
	for tag := range fallbackJSON {
		names = append(names, tag)
	}
	sort.Strings(names)
	for _, tag := range names {
		outbounds = append(outbounds, fallbackJSON[tag])
	}
	for i := range list.Balancers {
		list.Balancers[i].FallbackBalancer = edges[list.Balancers[i].Tag]
	}
	config := map[string]any{"routing": route, "inbounds": []any{ProbeInboundJSON()}, "outbounds": outbounds}
	compiled, err := c.compile(ctx, config)
	if err != nil {
		return Plan{}, err
	}
	plan := Plan{Fallbacks: map[string]*pb.Outbound{}, FallbackJSON: fallbackJSON, Tags: tags, Balancers: list.Balancers, Hash: digest(raw), Raw: raw}
	for _, app := range compiled.App {
		if app.Type == "xray.app.router.Config" {
			plan.Router = app
		}
	}
	for _, in := range compiled.Inbound {
		if in.Tag == InboundTag {
			plan.Inbound = in
		}
	}
	for _, out := range compiled.Outbound {
		if _, ok := fallbackJSON[out.Tag]; ok {
			plan.Fallbacks[out.Tag] = out
		}
		if out.Tag == BlockTag {
			plan.Block = out
		}
	}
	if plan.Router == nil || plan.Inbound == nil || plan.Block == nil {
		return Plan{}, errors.New("routing_compile_failed")
	}
	return plan, nil
}
