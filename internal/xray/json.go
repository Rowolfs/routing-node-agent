package xray

import (
	"encoding/json"
	"github.com/Rowolfs/routing-node-agent/internal/model"
	"strings"
)

// JSONConfig reconstructs the standard Xray JSON representation of a supported
// normalized outbound. It contains credentials and is only for admin diagnostics.
func JSONConfig(s model.Outbound) (json.RawMessage, error) {
	if _, err := Build(s); err != nil {
		return nil, err
	}
	user := map[string]any{"id": strings.ToLower(s.UUID), "encryption": "none"}
	if s.Flow != "" {
		user["flow"] = s.Flow
	}
	stream := map[string]any{"network": s.Transport, "security": s.Security}
	if s.Security == "tls" {
		tls := map[string]any{"serverName": s.ServerName, "fingerprint": s.Fingerprint}
		if len(s.ALPN) > 0 {
			tls["alpn"] = s.ALPN
		}
		if len(s.CertPins) > 0 {
			tls["pinnedPeerCertSha256"] = strings.Join(s.CertPins, ",")
		}
		if len(s.CertNames) > 0 {
			tls["verifyPeerCertByName"] = strings.Join(s.CertNames, ",")
		}
		stream["tlsSettings"] = tls
	} else {
		stream["realitySettings"] = map[string]any{"serverName": s.ServerName, "fingerprint": s.Fingerprint, "publicKey": s.PublicKey, "shortId": s.ShortID, "spiderX": "/"}
	}
	if s.Transport == "xhttp" {
		x := map[string]any{"host": s.XHTTP.Host, "path": s.XHTTP.Path, "mode": s.XHTTP.Mode}
		if len(s.XHTTP.Extra) > 0 {
			var extra map[string]json.RawMessage
			if err := json.Unmarshal(s.XHTTP.Extra, &extra); err != nil {
				return nil, err
			}
			if extra == nil {
				extra = map[string]json.RawMessage{}
			}
			// Xray replaces the outer XHTTP object with extra, preserving only
			// host/path/mode. Headers must therefore live inside extra too.
			if len(s.XHTTP.Headers) > 0 {
				extra["headers"], _ = json.Marshal(s.XHTTP.Headers)
			}
			x["extra"] = extra
		} else if len(s.XHTTP.Headers) > 0 {
			x["headers"] = s.XHTTP.Headers
		}
		stream["xhttpSettings"] = x
	}
	return json.Marshal(map[string]any{"tag": s.Tag, "protocol": "vless", "settings": map[string]any{"vnext": []any{map[string]any{"address": s.Address, "port": s.Port, "users": []any{user}}}}, "streamSettings": stream})
}
