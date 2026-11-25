package routecontrol

import (
	"context"
	"encoding/json"
	"errors"
)

// ValidateRule compiles a candidate with the installed core without touching runtime or journals.
func (m *Manager) ValidateRule(ctx context.Context, raw json.RawMessage) error {
	var rule map[string]any
	if len(raw) > 65536 || json.Unmarshal(raw, &rule) != nil || len(rule) == 0 {
		return errors.New("invalid_rule_match")
	}
	for _, key := range []string{"outboundTag", "balancerTag", "ruleTag"} {
		if _, ok := rule[key]; ok {
			return errors.New("rule_target_in_match")
		}
	}
	rule["type"] = "field"
	rule["outboundTag"] = "DIRECT"
	m.mu.Lock()
	defer m.mu.Unlock()
	_, err := m.Compiler.compile(ctx, map[string]any{"routing": map[string]any{"rules": []any{rule}}})
	return err
}
