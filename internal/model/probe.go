package model

import "time"

type ProbeRequest struct {
	Kind     string   `json:"kind"`
	Outbound Outbound `json:"outbound"`
}
type TransferResult struct {
	Stage      string  `json:"stage,omitempty"`
	Status     string  `json:"status"`
	Bytes      int64   `json:"bytes"`
	DurationMS int64   `json:"duration_ms"`
	Mbps       float64 `json:"mbps"`
	Limited    bool    `json:"limited"`
	HTTPStatus int     `json:"http_status,omitempty"`
	Error      string  `json:"error,omitempty"`
}
type SpeedResult struct {
	Download TransferResult `json:"download"`
	Upload   TransferResult `json:"upload"`
}
type ProbeResult struct {
	Stage      string       `json:"stage,omitempty"`
	Speed      *SpeedResult `json:"speed,omitempty"`
	NodeID     string       `json:"node_id"`
	HostID     string       `json:"host_id"`
	Kind       string       `json:"kind"`
	Status     string       `json:"status"`
	CheckedAt  time.Time    `json:"checked_at"`
	DurationMS int64        `json:"duration_ms"`
	HTTPStatus int          `json:"http_status,omitempty"`
	Error      string       `json:"error,omitempty"`
	Stale      bool         `json:"stale"`
}
