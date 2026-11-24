package reconcile

import (
	"encoding/json"
	"github.com/Rowolfs/routing-node-agent/internal/model"
	"github.com/Rowolfs/routing-node-agent/internal/routecontrol"
	"github.com/Rowolfs/routing-node-agent/internal/xray"
	"strings"
	"testing"
)

func TestEffectiveProjectionUsesInstalledOwnerInsteadOfDesired(t *testing.T) {
	old := desired(1)
	installed := old.Assignments[0]
	hash, _ := xray.SpecHash(installed.Outbound)
	newer := desired(2)
	newer.Assignments[0].Outbound.UUID = "55555555-5555-4555-8555-555555555555"
	owners := map[string]Owner{installed.Outbound.Tag: {Assignment: installed, Hash: hash, Confirmed: true}}
	baseJSON := `{"inbounds":[{"tag":"api-in","protocol":"tunnel"},{"tag":"gone-in"}],"outbounds":[{"tag":"DIRECT","protocol":"freedom"},{"tag":"gone-out"}],"routing":{"rules":[]},"dns":{"servers":["localhost"]}}`
	base := func() map[string]json.RawMessage {
		var v map[string]json.RawMessage
		_ = json.Unmarshal([]byte(baseJSON), &v)
		return v
	}
	view := routecontrol.View{Routing: json.RawMessage(`{"rules":[{"ruleTag":"BYR_verified"}],"balancers":[{"tag":"PROBE"}]}`), Outbounds: map[string]string{"DIRECT": "base", routecontrol.BlockTag: "service", installed.Outbound.Tag: hash, "unknown-out": "foreign"}, Inbounds: map[string]string{"api-in": "base", routecontrol.InboundTag: "service", "unknown-in": "foreign"}, Overrides: map[string]string{"foreign": "DIRECT"}}
	got, err := assembleEffective(base(), view, owners, newer)
	if err != nil {
		t.Fatal(err)
	}
	text := string(got.Config)
	if !strings.Contains(text, installed.Outbound.UUID) || strings.Contains(text, newer.Assignments[0].Outbound.UUID) {
		t.Fatal("desired credential presented as installed")
	}
	for _, tag := range []string{"BYR_verified", routecontrol.InboundTag, routecontrol.BlockTag, installed.Outbound.Tag} {
		if !strings.Contains(text, tag) {
			t.Fatal("missing effective component", tag)
		}
	}
	for _, tag := range []string{"gone-in", "gone-out", "unknown-in", "unknown-out"} {
		if strings.Contains(text, tag) {
			t.Fatal("invented runtime component", tag)
		}
	}
	if len(got.ManagedTags) != 1 || len(got.PendingTags) != 1 || len(got.UnrepresentedOutbounds) != 1 || len(got.UnrepresentedInbounds) != 1 || len(got.OmittedBaseTags) != 2 {
		t.Fatal("incomplete view not described")
	}
	// A foreign replacement with the same tag must not disclose the old payload
	// as if it were still installed.
	view.Outbounds[installed.Outbound.Tag] = "conflicting-hash"
	got, err = assembleEffective(base(), view, owners, newer)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got.Config), installed.Outbound.UUID) || len(got.ManagedTags) != 0 || len(got.UnrepresentedOutbounds) != 2 {
		t.Fatal("conflicting outbound represented by stale credential")
	}
	delete(view.Outbounds, installed.Outbound.Tag)
	got, err = assembleEffective(base(), view, owners, old)
	if err != nil || len(got.ManagedTags) != 0 || len(got.PendingTags) != 1 {
		t.Fatal("missing outbound presented as applied")
	}
}

func TestEffectiveViewIncludesInternalFallbackOnce(t *testing.T) {
	var base map[string]json.RawMessage
	_ = json.Unmarshal([]byte(`{"inbounds":[],"outbounds":[{"tag":"BYR_FB_test","protocol":"loopback"}],"routing":{}}`), &base)
	raw := json.RawMessage(`{"tag":"BYR_FB_test","protocol":"loopback","settings":{"inboundTag":"BYR_FBI_test"}}`)
	view := routecontrol.View{Routing: json.RawMessage(`{"rules":[]}`), Outbounds: map[string]string{"BYR_FB_test": "hash"}, Inbounds: map[string]string{}, FallbackJSON: map[string]json.RawMessage{"BYR_FB_test": raw}}
	got, err := assembleEffective(base, view, map[string]Owner{}, model.Desired{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(got.Config), `"tag":"BYR_FB_test"`) != 1 || len(got.UnrepresentedOutbounds) != 0 {
		t.Fatal("helper duplicated or missing from effective config")
	}
}
