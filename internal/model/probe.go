package model

import "time"

type ProbeRequest struct {
	Kind     string   `json:"kind"`
	Outbound Outbound `json:"outbound"`
}
type ProbeResult struct {
	NodeID     string    `json:"node_id"`
	HostID     string    `json:"host_id"`
	Kind       string    `json:"kind"`
	Status     string    `json:"status"`
	CheckedAt  time.Time `json:"checked_at"`
	DurationMS int64     `json:"duration_ms"`
	HTTPStatus int       `json:"http_status,omitempty"`
	Error      string    `json:"error,omitempty"`
	Stale      bool      `json:"stale"`
}
