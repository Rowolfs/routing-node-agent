package model

import (
	"encoding/json"
	"strings"
	"time"
)

// Outbound is the supported, normalized VLESS client contract. It contains a
// credential: never include it in diagnostics or browser responses.
type Outbound struct {
	Tag         string   `json:"tag"`
	Address     string   `json:"address"`
	Port        uint32   `json:"port"`
	UUID        string   `json:"uuid"`
	Flow        string   `json:"flow"`
	Transport   string   `json:"transport"`
	Security    string   `json:"security"`
	ServerName  string   `json:"server_name"`
	Fingerprint string   `json:"fingerprint"`
	ALPN        []string `json:"alpn,omitempty"`
	PublicKey   string   `json:"public_key,omitempty"`
	ShortID     string   `json:"short_id,omitempty"`
	CertPins    []string `json:"cert_pins,omitempty"`
	CertNames   []string `json:"cert_names,omitempty"`
	XHTTP       *XHTTP   `json:"xhttp,omitempty"`
}
type XHTTP struct {
	Host    string            `json:"host"`
	Path    string            `json:"path"`
	Mode    string            `json:"mode"`
	Headers map[string]string `json:"headers,omitempty"`
	Extra   json.RawMessage   `json:"extra,omitempty"`
}

const StandaloneGroup = "@outbound"

type Assignment struct {
	ID       string   `json:"id"`
	HostID   string   `json:"host_id"`
	Balancer string   `json:"balancer"`
	Outbound Outbound `json:"outbound"`
}
type Desired struct {
	NodeID      string          `json:"node_id"`
	Revision    int64           `json:"revision"`
	Assignments []Assignment    `json:"assignments"`
	Routing     json.RawMessage `json:"routing,omitempty"`
}
type Result struct {
	ID     string `json:"id"`
	Tag    string `json:"tag"`
	Hash   string `json:"hash,omitempty"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	Health string `json:"health"`
}
type Event struct {
	At           time.Time `json:"at"`
	AssignmentID string    `json:"assignment_id,omitempty"`
	Operation    string    `json:"operation"`
	Outcome      string    `json:"outcome"`
}
type Balancer struct {
	FallbackBalancer string   `json:"fallback_balancer,omitempty"`
	FallbackTag      string   `json:"fallback_tag,omitempty"`
	Tag              string   `json:"tag"`
	Selector         []string `json:"selector"`
	Strategy         string   `json:"strategy"`
	Selected         []string `json:"selected"`
	Override         string   `json:"override,omitempty"`
}
type Report struct {
	StandaloneReady       bool       `json:"standalone_ready,omitempty"`
	BalancerFallbackReady bool       `json:"balancer_fallback_ready,omitempty"`
	BaseOutboundTags      []string   `json:"base_outbound_tags"`
	RoutingReady          bool       `json:"routing_ready"`
	RoutingHash           string     `json:"routing_hash,omitempty"`
	ProbeReady            bool       `json:"probe_ready"`
	NodeID                string     `json:"node_id"`
	Revision              int64      `json:"revision"`
	ObservedAt            time.Time  `json:"observed_at"`
	GRPCReady             bool       `json:"grpc_ready"`
	Uptime                uint32     `json:"xray_uptime"`
	BaseHash              string     `json:"base_hash"`
	Balancers             []Balancer `json:"balancers"`
	Results               []Result   `json:"results"`
	ManagedTags           []string   `json:"managed_tags"`
	RuntimeTags           []string   `json:"runtime_tags"`
	Error                 string     `json:"error,omitempty"`
	Events                []Event    `json:"events"`
	ObservatorySelectors  []string   `json:"observatory_selectors"`
}

func Clone[T any](value T) T {
	b, _ := json.Marshal(value)
	var v T
	_ = json.Unmarshal(b, &v)
	return v
}

func CanonicalStrategy(value string) string {
	switch strings.ToLower(value) {
	case "", "random":
		return "random"
	case "roundrobin":
		return "roundRobin"
	case "leastping":
		return "leastPing"
	case "leastload":
		return "leastLoad"
	}
	return value
}
