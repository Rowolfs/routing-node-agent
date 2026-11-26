package agenttls

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"regexp"
)

const ServerName = "backyard-node"

type Bundle struct {
	Port     int    `json:"port"`
	Version  int    `json:"version"`
	NodeID   string `json:"node_id"`
	Token    string `json:"token"`
	CACert   string `json:"ca_cert"`
	NodeCert string `json:"node_cert"`
	NodeKey  string `json:"node_key"`
}

func Parse(secret string) (Bundle, *tls.Config, error) {
	var b Bundle
	fail := errors.New("invalid_secret_key")
	if len(secret) == 0 || len(secret) > 32768 {
		return b, nil, fail
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(secret)
	if err != nil {
		return b, nil, fail
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var extra any
	if decoder.Decode(&b) != nil || decoder.Decode(&extra) != io.EOF || b.Version != 1 || b.Port < 1 || b.Port > 65535 || !regexp.MustCompile(`^[a-fA-F0-9]{8}(?:-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}$`).MatchString(b.NodeID) || !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(b.Token) {
		return Bundle{}, nil, fail
	}
	cert, err := tls.X509KeyPair([]byte(b.NodeCert), []byte(b.NodeKey))
	if err != nil || len(cert.Certificate) == 0 {
		return Bundle{}, nil, fail
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(b.CACert)) {
		return Bundle{}, nil, fail
	}
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		return Bundle{}, nil, fail
	}
	if _, err = leaf.Verify(x509.VerifyOptions{DNSName: ServerName, Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
		return Bundle{}, nil, fail
	}
	return b, &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert}, ClientCAs: roots, ClientAuth: tls.RequireAndVerifyClientCert}, nil
}
