package control

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Rowolfs/routing-node-agent/internal/reconcile"
)

// NewRemote enables verified HTTPS explicitly; New retains its legacy
// loopback-only contract for local deployments.
func NewRemote(base, token, node, caFile string, engine *reconcile.Engine) (*Poller, error) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("invalid_remote_control_url")
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	if caFile != "" {
		pem, err := os.ReadFile(caFile)
		if err != nil {
			return nil, errors.New("control_ca_unavailable")
		}
		pool, err := x509.SystemCertPool()
		if err != nil {
			pool = x509.NewCertPool()
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, errors.New("invalid_control_ca")
		}
		config.RootCAs = pool
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = config
	return &Poller{URL: strings.TrimRight(base, "/"), Token: token, NodeID: node, Engine: engine, client: &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

type command struct {
	ID       string    `json:"id"`
	Method   string    `json:"method"`
	Path     string    `json:"path"`
	Body     []byte    `json:"body,omitempty"`
	Deadline time.Time `json:"deadline"`
}
type commandResult struct {
	ID     string `json:"id"`
	Status int    `json:"status"`
	Body   []byte `json:"body"`
}

func allowedCommand(method, path string) bool {
	switch method + " " + path {
	case "GET /v1/discovery", "GET /v1/config/raw", "GET /v1/config/effective", "GET /v1/inbounds", "GET /v1/route-test", "POST /v1/route-test", "POST /v1/rules/validate", "POST /v1/probes":
		return true
	}
	return false
}

// Commands are dispatched directly into the local authenticated handler, never
// into a shell or an arbitrary network URL. Polling is independent of reconcile.
func (p *Poller) RunCommands(ctx context.Context, handler http.Handler) {
	slots := make(chan struct{}, 4)
	for {
		select {
		case <-ctx.Done():
			return
		case slots <- struct{}{}:
		}
		c, err := p.nextCommand(ctx)
		if err != nil || c == nil {
			<-slots
			if err != nil {
				select {
				case <-ctx.Done():
					return
				case <-time.After(2 * time.Second):
				}
			}
			continue
		}
		go func(c command) { defer func() { <-slots }(); p.executeCommand(ctx, handler, c) }(*c)
	}
}
func (p *Poller) nextCommand(ctx context.Context) (*command, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", p.URL+"/agent/v1/nodes/"+p.NodeID+"/commands", nil)
	req.Header.Set("Authorization", "Bearer "+p.Token)
	client := *p.client
	client.Timeout = 25 * time.Second
	response, err := client.Do(req)
	if err != nil {
		return nil, errors.New("command_poll_unavailable")
	}
	defer response.Body.Close()
	if response.StatusCode == 204 {
		return nil, nil
	}
	if response.StatusCode != 200 {
		return nil, errors.New("command_poll_rejected")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 3*1024*1024+1))
	if err != nil || len(data) > 3*1024*1024 {
		return nil, errors.New("invalid_command")
	}
	var c command
	if json.Unmarshal(data, &c) != nil || len(c.ID) != 32 || !allowedCommand(c.Method, c.Path) || len(c.Body) > 2*1024*1024 || c.Deadline.Before(time.Now()) || c.Deadline.After(time.Now().Add(60*time.Second)) {
		return nil, errors.New("invalid_command")
	}
	return &c, nil
}

type boundedResponse struct {
	header   http.Header
	status   int
	body     bytes.Buffer
	overflow bool
}

func (w *boundedResponse) Header() http.Header { return w.header }
func (w *boundedResponse) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}
func (w *boundedResponse) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = 200
	}
	if w.body.Len()+len(b) > 32*1024*1024 {
		w.overflow = true
		return 0, errors.New("response_too_large")
	}
	return w.body.Write(b)
}
func (p *Poller) executeCommand(ctx context.Context, handler http.Handler, c command) {
	operation, cancel := context.WithDeadline(ctx, c.Deadline)
	defer cancel()
	request, err := http.NewRequestWithContext(operation, c.Method, "http://127.0.0.1"+c.Path, bytes.NewReader(c.Body))
	if err != nil {
		return
	}
	request.Header.Set("Authorization", "Bearer "+p.Token)
	request.Header.Set("Content-Type", "application/json")
	out := &boundedResponse{header: make(http.Header)}
	handler.ServeHTTP(out, request)
	if out.status == 0 {
		out.status = 200
	}
	if out.overflow {
		out.status = 502
		out.body.Reset()
		out.body.WriteString(`{"error":"agent_response_too_large"}`)
	}
	data, err := json.Marshal(commandResult{ID: c.ID, Status: out.status, Body: out.body.Bytes()})
	if err != nil || ctx.Err() != nil {
		return
	}
	// Reporting cleanup/results has its own timeout even when the caller expired.
	postCtx, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	post, _ := http.NewRequestWithContext(postCtx, "POST", p.URL+"/agent/v1/nodes/"+p.NodeID+"/result", bytes.NewReader(data))
	post.Header.Set("Authorization", "Bearer "+p.Token)
	post.Header.Set("Content-Type", "application/json")
	client := *p.client
	client.Timeout = 15 * time.Second
	response, err := client.Do(post)
	if err == nil {
		io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		response.Body.Close()
	}
}
