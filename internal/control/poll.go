package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Rowolfs/routing-node-agent/internal/model"
	"github.com/Rowolfs/routing-node-agent/internal/reconcile"
)

type Poller struct {
	URL, Token, NodeID string
	Engine             *reconcile.Engine
	client             *http.Client
}

func New(base, token, node string, engine *reconcile.Engine) (*Poller, error) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("control_plane_requires_loopback_until_mtls")
	}
	return &Poller{URL: strings.TrimRight(base, "/"), Token: token, NodeID: node, Engine: engine, client: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func (p *Poller) Once(ctx context.Context) error {
	req, _ := http.NewRequestWithContext(ctx, "GET", p.URL+"/agent/v1/nodes/"+p.NodeID+"/desired", nil)
	req.Header.Set("Authorization", "Bearer "+p.Token)
	response, err := p.client.Do(req)
	if err != nil {
		return errors.New("control_plane_unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return errors.New("desired_state_unavailable")
	}
	b, err := io.ReadAll(io.LimitReader(response.Body, 4*1024*1024+1))
	if err != nil || len(b) > 4*1024*1024 {
		return errors.New("invalid_desired_response")
	}
	var desired model.Desired
	if json.Unmarshal(b, &desired) != nil {
		return errors.New("invalid_desired_response")
	}
	if len(desired.Routing) == 0 {
		seed, seedErr := p.Engine.RoutingSeed(ctx)
		if seedErr != nil {
			return errors.New("routing_seed_unavailable")
		}
		if len(seed) > 0 {
			request, _ := http.NewRequestWithContext(ctx, "POST", p.URL+"/agent/v1/nodes/"+p.NodeID+"/routing/bootstrap", bytes.NewReader(seed))
			request.Header.Set("Authorization", "Bearer "+p.Token)
			request.Header.Set("Content-Type", "application/json")
			reply, err := p.client.Do(request)
			if err != nil {
				return errors.New("routing_bootstrap_unavailable")
			}
			io.Copy(io.Discard, io.LimitReader(reply.Body, 4096))
			reply.Body.Close()
			if reply.StatusCode != 200 {
				return errors.New("routing_bootstrap_failed")
			}
			return nil
		}
	}
	acceptErr := p.Engine.Accept(desired)
	// Report last successfully observed revision, not the revision just accepted.
	// A newer desired revision is acknowledged only after reconciliation.
	report := p.Engine.Report()
	payload, _ := json.Marshal(report)
	post, _ := http.NewRequestWithContext(ctx, "POST", p.URL+"/agent/v1/nodes/"+p.NodeID+"/report", bytes.NewReader(payload))
	post.Header.Set("Authorization", "Bearer "+p.Token)
	post.Header.Set("Content-Type", "application/json")
	reply, err := p.client.Do(post)
	if err != nil {
		return errors.New("report_unavailable")
	}
	io.Copy(io.Discard, io.LimitReader(reply.Body, 4096))
	reply.Body.Close()
	if reply.StatusCode != 200 {
		return errors.New("report_rejected")
	}
	return acceptErr
}
func (p *Poller) Run(ctx context.Context) {
	timer := time.NewTicker(5 * time.Second)
	defer timer.Stop()
	for {
		_ = p.Once(ctx)
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
	}
}
