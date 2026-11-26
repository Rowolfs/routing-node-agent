package routecontrol

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"github.com/Rowolfs/routing-node-agent/internal/model"
	"github.com/Rowolfs/routing-node-agent/internal/xray"
	"golang.org/x/net/proxy"
	"io"
	"net"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"
)

func (m *Manager) Probe(ctx context.Context, request model.ProbeRequest) (result model.ProbeResult, err error) {
	if request.Kind != "http" && request.Kind != "tcp" && request.Kind != "speed" {
		return result, errors.New("invalid_probe_kind")
	}
	if !m.mu.TryLock() {
		return result, errors.New("probe_busy")
	}
	defer m.mu.Unlock()
	result = model.ProbeResult{Kind: request.Kind, CheckedAt: time.Now().UTC(), Status: "failed"}
	budget := 12 * time.Second
	if request.Kind == "speed" {
		budget = 40 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	if request.Kind == "tcp" {
		s := request.Outbound
		if s.Address == "" || strings.ContainsAny(s.Address, " /\\\x00\r\n") || s.Port < 1 || s.Port > 65535 {
			return result, errors.New("invalid_probe_target")
		}
		start := time.Now()
		call, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		connection, err := (&net.Dialer{}).DialContext(call, "tcp", net.JoinHostPort(s.Address, strconv.Itoa(int(s.Port))))
		result.DurationMS = time.Since(start).Milliseconds()
		if err != nil {
			result.Error = "tcp_connect_failed"
			if call.Err() != nil {
				result.Error = "probe_timeout"
			}
			return result, nil
		}
		connection.Close()
		result.Status = "ok"
		return result, nil
	}
	if m.plan == nil || m.state.Hash == "" || m.state.Hash != m.plan.Hash {
		return result, errors.New("probe_not_ready")
	}
	rules, err := m.Client.Rules(ctx)
	if err != nil || !reflect.DeepEqual(rules, m.plan.Tags) {
		return result, errors.New("probe_not_ready")
	}
	inbounds, err := m.Client.Inbounds(ctx)
	if err != nil || inbounds[InboundTag] != xray.InboundHash(m.plan.Inbound) {
		return result, errors.New("probe_not_ready")
	}
	if err = m.cleanup(ctx); err != nil {
		return result, err
	}
	items, err := m.Client.List(ctx)
	if err != nil {
		return result, errors.New("probe_not_ready")
	}
	for tag := range items {
		if strings.HasPrefix(tag, ProbePrefix) {
			return result, errors.New("probe_namespace_conflict")
		}
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return result, errors.New("probe_setup_failed")
	}
	spec := request.Outbound
	spec.Tag = ProbePrefix + hex.EncodeToString(id[:])
	hash, err := xray.SpecHash(spec)
	if err != nil {
		return result, errors.New("invalid_probe_outbound")
	}
	m.state.Probe = &Receipt{Tag: spec.Tag, Hash: hash}
	if err = m.save(); err != nil {
		return result, err
	}
	defer func() {
		call, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		if cleanupErr := m.cleanup(call); cleanupErr != nil {
			result.Status = "error"
			result.Error = "probe_cleanup_failed"
			err = nil
		}
	}()
	if err = m.Client.Add(ctx, spec); err != nil {
		return result, errors.New("probe_outbound_failed")
	}
	items, err = m.Client.List(ctx)
	if err != nil || items[spec.Tag] != hash {
		return result, errors.New("probe_outbound_failed")
	}
	route, err := m.Client.ProbeRoute(ctx)
	if err != nil || route != spec.Tag {
		return result, errors.New("probe_route_mismatch")
	}
	d, err := proxy.SOCKS5("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(ProbePort)), nil, &net.Dialer{Timeout: 3 * time.Second})
	if err != nil {
		return result, errors.New("probe_setup_failed")
	}
	transport := &http.Transport{DialContext: d.(proxy.ContextDialer).DialContext, DisableKeepAlives: true, TLSHandshakeTimeout: 4 * time.Second, ResponseHeaderTimeout: 7 * time.Second, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	defer transport.CloseIdleConnections()
	if request.Kind == "speed" {
		transport.DisableKeepAlives = false
		transport.DisableCompression = true
		client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		start := time.Now()
		result.Speed = m.measureSpeed(ctx, client)
		result.DurationMS = time.Since(start).Milliseconds()
		if result.Speed.Download.Status == "ok" && result.Speed.Upload.Status == "ok" {
			result.Status = "ok"
		} else {
			result.Error = "speed_test_failed"
		}
		return result, nil
	}
	client := &http.Client{Transport: transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, m.Target, nil)
	start := time.Now()
	response, err := client.Do(req)
	result.DurationMS = time.Since(start).Milliseconds()
	if err != nil {
		result.Error = "proxy_get_failed"
		var timeout net.Error
		if ctx.Err() != nil || (errors.As(err, &timeout) && timeout.Timeout()) {
			result.Error = "probe_timeout"
		}
		var cert *tls.CertificateVerificationError
		if errors.As(err, &cert) {
			result.Error = "probe_tls_failed"
		}
		if errors.Is(err, io.EOF) {
			result.Error = "proxy_eof"
		}
		return result, nil
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	result.HTTPStatus = response.StatusCode
	if response.StatusCode != 204 {
		result.Error = "unexpected_http_status"
		return result, nil
	}
	result.Status = "ok"
	return result, nil
}
