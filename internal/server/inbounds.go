package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
)

// Project public inbound metadata locally; never forward Node credentials.
func mountInboundCatalog(mux *http.ServeMux, token string, source Source, runtime routeTester) {
	mux.HandleFunc("GET /v1/inbounds", func(w http.ResponseWriter, r *http.Request) {
		want, got := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
			respond(w, 401, map[string]string{"error": "unauthorized"})
			return
		}
		reader, ok := source.(interface {
			RawConfig(context.Context) (json.RawMessage, error)
		})
		fail := func() { respond(w, 503, map[string]string{"error": "inbounds_unavailable"}) }
		if !ok {
			fail()
			return
		}
		raw, err := reader.RawConfig(r.Context())
		if err != nil {
			fail()
			return
		}
		var config struct {
			API struct {
				Tag string `json:"tag"`
			} `json:"api"`
			Inbounds []struct {
				Tag      string `json:"tag"`
				Protocol string `json:"protocol"`
			} `json:"inbounds"`
			Routing struct {
				Rules []struct {
					Inbound  json.RawMessage `json:"inboundTag"`
					Outbound string          `json:"outboundTag"`
				} `json:"rules"`
			} `json:"routing"`
		}
		if json.Unmarshal(raw, &config) != nil {
			fail()
			return
		}
		hidden := map[string]bool{"BACKYARD_PROBE_SOCKS": true}
		if config.API.Tag != "" {
			hidden[config.API.Tag] = true
			for _, rule := range config.Routing.Rules {
				if rule.Outbound == config.API.Tag && len(rule.Inbound) > 0 {
					var tags []string
					if json.Unmarshal(rule.Inbound, &tags) != nil {
						var tag string
						if json.Unmarshal(rule.Inbound, &tag) != nil {
							fail()
							return
						}
						tags = []string{tag}
					}
					for _, tag := range tags {
						hidden[tag] = true
					}
				}
			}
		}
		active, err := runtime.RouteTestInputs(r.Context())
		if err != nil {
			fail()
			return
		}
		protocols := map[string]string{}
		for _, in := range config.Inbounds {
			protocols[in.Tag] = in.Protocol
		}
		type item struct {
			Tag      string `json:"tag"`
			Protocol string `json:"protocol"`
		}
		items := []item{}
		for _, tag := range active {
			if protocol, known := protocols[tag]; known && !hidden[tag] && !strings.HasPrefix(tag, "BYR_FBI_") {
				items = append(items, item{tag, protocol})
			}
		}
		respond(w, 200, map[string]any{"inbounds": items})
	})
}
