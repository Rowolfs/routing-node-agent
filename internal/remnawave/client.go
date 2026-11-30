package remnawave

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// Credentials are exported locally from the running Node's s6 environment.
// They are never returned by the diagnostic API.
type Credentials struct {
	Socket     string `json:"socket"`
	Token      string `json:"token"`
	GRPCSocket string `json:"grpc_socket"`
}

type Balancer struct {
	FallbackBalancer string   `json:"-"`
	FallbackTag      string   `json:"fallbackTag,omitempty"`
	Tag              string   `json:"tag"`
	Selector         []string `json:"selector"`
	Strategy         struct {
		Type string `json:"type"`
	} `json:"strategy"`
}

type Snapshot struct {
	Source               string     `json:"source"`
	ObservedAt           time.Time  `json:"observed_at"`
	RoutingHash          string     `json:"routing_hash"`
	Balancers            []Balancer `json:"balancers"`
	OutboundTags         []string   `json:"outbound_tags"`
	APIServices          []string   `json:"api_services"`
	ObservatorySelectors []string   `json:"observatory_selectors"`
}

func ParseCredentials(value string) (Credentials, error) {
	var credentials Credentials
	if json.Unmarshal([]byte(value), &credentials) != nil || credentials.Socket == "" || credentials.Token == "" ||
		strings.ContainsRune(credentials.Socket, '\x00') || credentials.GRPCSocket == "" || strings.ContainsRune(credentials.GRPCSocket, '\x00') {
		return Credentials{}, errors.New("invalid local Remnawave credentials")
	}
	return credentials, nil
}

type Client struct {
	Credentials     Credentials
	CredentialsFile string
}

func (c Client) readConfig(ctx context.Context) ([]byte, error) {
	credentials := c.Credentials
	if c.CredentialsFile != "" {
		b, err := os.ReadFile(c.CredentialsFile)
		if err != nil {
			return nil, errors.New("read local Remnawave credentials")
		}
		if json.Unmarshal(b, &credentials) != nil {
			return nil, errors.New("invalid local Remnawave credentials")
		}
	}
	if credentials.Socket == "" || credentials.Token == "" {
		return nil, errors.New("invalid local Remnawave credentials")
	}
	if strings.ContainsRune(credentials.Socket, '\x00') {
		return nil, errors.New("invalid socket name")
	}
	dialer := &net.Dialer{Timeout: 3 * time.Second}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialer.DialContext(ctx, "unix", "\x00"+strings.TrimPrefix(credentials.Socket, "@"))
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost/internal/get-config?"+url.Values{"token": {credentials.Token}}.Encode(), nil)
	if err != nil {
		return nil, errors.New("create config request")
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, errors.New("Remnawave config socket unavailable; refresh credentials if Node restarted")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Remnawave config returned HTTP %d", res.StatusCode)
	}
	// Full configs include inbound users. Bound memory and expose only the allowlisted summary.
	b, err := io.ReadAll(io.LimitReader(res.Body, 32*1024*1024+1))
	if err != nil || len(b) > 32*1024*1024 {
		return nil, errors.New("config unreadable or exceeds 32 MiB")
	}
	return b, nil
}

func Parse(b []byte) (Snapshot, error) {
	var config struct {
		Routing *struct {
			Balancers []Balancer `json:"balancers"`
		} `json:"routing"`
		Observatory struct {
			SubjectSelector []string `json:"subjectSelector"`
		} `json:"observatory"`
		Outbounds []struct {
			Tag string `json:"tag"`
		} `json:"outbounds"`
		API struct {
			Services []string `json:"services"`
		} `json:"api"`
	}
	if json.Unmarshal(b, &config) != nil || config.Routing == nil {
		return Snapshot{}, errors.New("Remnawave has no valid base routing configuration")
	}
	var raw struct {
		Routing any `json:"routing"`
	}
	_ = json.Unmarshal(b, &raw)
	routing, _ := json.Marshal(raw.Routing)
	hash := sha256.Sum256(routing)
	s := Snapshot{Source: "remnawave-node-2.8.0/internal/get-config", ObservedAt: time.Now().UTC(), RoutingHash: hex.EncodeToString(hash[:]), Balancers: config.Routing.Balancers, OutboundTags: []string{}, APIServices: config.API.Services}
	s.ObservatorySelectors = append([]string{}, config.Observatory.SubjectSelector...)
	if s.Balancers == nil {
		s.Balancers = []Balancer{}
	}
	if s.APIServices == nil {
		s.APIServices = []string{}
	}
	for _, o := range config.Outbounds {
		s.OutboundTags = append(s.OutboundTags, o.Tag)
	}
	return s, nil
}

// RouteSource exposes routing only to the local controller, never raw inbound users.
type RouteSource struct {
	Snapshot  Snapshot
	Routing   json.RawMessage
	APITag    string
	DirectAPI bool
}

func (c Client) Snapshot(ctx context.Context) (Snapshot, error) {
	b, err := c.readConfig(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	return Parse(b)
}
func (c Client) RoutingSource(ctx context.Context) (RouteSource, error) {
	b, err := c.readConfig(ctx)
	if err != nil {
		return RouteSource{}, err
	}
	var raw struct {
		Routing json.RawMessage `json:"routing"`
		API     struct {
			Tag    string `json:"tag"`
			Listen string `json:"listen"`
		} `json:"api"`
	}
	if json.Unmarshal(b, &raw) != nil {
		return RouteSource{}, errors.New("invalid_base_config")
	}
	snapshot, err := Parse(b)
	if err != nil {
		return RouteSource{}, err
	}
	return RouteSource{Snapshot: snapshot, Routing: raw.Routing, APITag: raw.API.Tag, DirectAPI: raw.API.Listen != ""}, nil
}

// RawConfig returns the base configuration held by Remnawave Node. It includes
// credentials and must only be served through the authenticated admin path.
// Runtime gRPC changes are not reflected in this document.
func (c Client) RawConfig(ctx context.Context) (json.RawMessage, error) {
	raw, err := c.readConfig(ctx)
	if err != nil {
		return nil, err
	}
	if !json.Valid(raw) {
		return nil, errors.New("invalid_base_config")
	}
	return json.RawMessage(raw), nil
}
