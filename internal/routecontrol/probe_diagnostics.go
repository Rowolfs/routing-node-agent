package routecontrol

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"syscall"
)

const (
	phaseSetup int32 = iota
	phaseConnect
	phaseTLS
	phaseRequestHeaders
	phaseUploadBody
	phaseResponseHeaders
	phaseDownloadBody
	phaseUploadResponse
)

type probeTrace struct{ phase atomic.Int32 }

func (t *probeTrace) stage() string {
	switch t.phase.Load() {
	case phaseConnect:
		return "connect"
	case phaseTLS:
		return "tls"
	case phaseRequestHeaders:
		return "request_headers"
	case phaseUploadBody:
		return "upload_body"
	case phaseResponseHeaders:
		return "response_headers"
	case phaseDownloadBody:
		return "download_body"
	case phaseUploadResponse:
		return "response_body"
	}
	return "setup"
}
func tracedProbeContext(ctx context.Context, upload bool) (context.Context, *probeTrace) {
	t := &probeTrace{}
	trace := &httptrace.ClientTrace{
		GetConn:           func(string) { t.phase.Store(phaseConnect) },
		GotConn:           func(httptrace.GotConnInfo) { t.phase.Store(phaseRequestHeaders) },
		TLSHandshakeStart: func() { t.phase.Store(phaseTLS) },
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			if err == nil {
				t.phase.Store(phaseRequestHeaders)
			}
		},
		WroteHeaders: func() {
			if upload {
				t.phase.Store(phaseUploadBody)
			} else {
				t.phase.Store(phaseResponseHeaders)
			}
		},
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			if info.Err == nil {
				t.phase.Store(phaseResponseHeaders)
			}
		},
	}
	return httptrace.WithClientTrace(ctx, trace), t
}

// Return only allowlisted codes: network error text may contain URLs, addresses
// or credentials and must never be persisted or forwarded to the dashboard.
func probeFailureCode(ctx context.Context, err error, fallback string) string {
	if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
		return "speed_canceled"
	}
	var timeout net.Error
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout()) {
		return "probe_timeout"
	}
	var verify *tls.CertificateVerificationError
	var authority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	if errors.As(err, &verify) || errors.As(err, &authority) || errors.As(err, &hostname) || errors.As(err, &invalid) {
		return "probe_tls_certificate"
	}
	var record tls.RecordHeaderError
	var alert tls.AlertError
	if errors.As(err, &record) || errors.As(err, &alert) || strings.Contains(err.Error(), "tls:") {
		return "probe_tls_failed"
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return "proxy_eof"
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return "connection_refused"
	}
	if errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) {
		return "connection_reset"
	}
	var dns *net.DNSError
	if errors.As(err, &dns) {
		return "dns_failed"
	}
	if strings.Contains(strings.ToLower(err.Error()), "socks") {
		return "proxy_tunnel_failed"
	}
	return fallback
}
