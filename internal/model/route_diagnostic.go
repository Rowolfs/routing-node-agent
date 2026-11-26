package model

type RouteTestRequest struct {
	Inbound    string            `json:"inbound"`
	Network    string            `json:"network"`
	Target     string            `json:"target"`
	Port       uint32            `json:"port"`
	SourceIP   string            `json:"source_ip,omitempty"`
	SourcePort uint32            `json:"source_port,omitempty"`
	Protocol   string            `json:"protocol,omitempty"`
	User       string            `json:"user,omitempty"`
	Attributes map[string]string `json:"attributes,omitempty"`
	LocalIP    string            `json:"local_ip,omitempty"`
	LocalPort  uint32            `json:"local_port,omitempty"`
	VlessRoute uint32            `json:"vless_route,omitempty"`
}
type RouteTestResult struct {
	Outbound     string   `json:"outbound"`
	Groups       []string `json:"outbound_groups"`
	Transition   bool     `json:"transition"`
	FallbackFrom string   `json:"fallback_from,omitempty"`
	FallbackTo   string   `json:"fallback_to,omitempty"`
}
