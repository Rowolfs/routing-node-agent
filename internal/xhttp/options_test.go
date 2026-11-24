package xhttp

import (
	"encoding/json"
	"testing"
)

func TestClientOverrideAndNestedExtra(t *testing.T) {
	base, raw, err := Split(json.RawMessage(`{"path":"/outer","mode":"packet-up","headers":{"outer":"ignored"},"extra":{"xPaddingKey":"profile","headers":{"profile":"ignored"}}}`), json.RawMessage(`{"xPaddingKey":"client","xPaddingBytes":"100-200","noGRPCHeader":false,"sessionIDTable":"hex","sessionIDLength":"8-12"}`))
	if err != nil {
		t.Fatal(err)
	}
	o, err := Parse(raw, "packet-up")
	if err != nil {
		t.Fatal(err)
	}
	if o.XPaddingKey != "client" || o.XPaddingBytes != (Range{100, 200}) || o.SessionIDTable != "0123456789abcdef" || base["headers"] != nil || string(base["path"]) != "\"/outer\"" {
		t.Fatal("incorrect extra override")
	}
	for _, input := range []string{`{"xPaddingBytes":"200-100"}`, `{"xPaddingBytes":-1}`, `{"scMaxEachPostBytes":2147483648}`, `{"xmux":{"maxConnections":2,"maxConcurrency":3}}`, `{"noGRPCHeader":"false"}`, `{"unknownTransportOption":true}`, `{"seqPlacement":"unknown"}`, `{"sessionIDTable":"hex","sessionIDLength":2}`} {
		if _, err := Parse(json.RawMessage(input), "packet-up"); err == nil {
			t.Errorf("invalid input accepted: %s", input)
		}
	}
	if _, err := Parse(json.RawMessage(`{"uplinkDataPlacement":"header"}`), "stream-up"); err == nil {
		t.Fatal("incompatible mode accepted")
	}
}
func TestCanonicalOptionsAreStable(t *testing.T) {
	o, err := Parse(nil, "auto")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(o)
	again, err := Parse(b, "auto")
	if err != nil {
		t.Fatal(err)
	}
	c, _ := json.Marshal(again)
	if string(b) != string(c) {
		t.Fatal("normalization is not idempotent")
	}
	if o.Xmux.MaxConnections != (Range{6, 6}) || o.XPaddingPlacement != "queryInHeader" {
		t.Fatal("upstream defaults missing")
	}
}

func TestNullExtraUsesTransportDefaults(t *testing.T) {
	_, raw, err := Split(json.RawMessage(`{"path":"/x","mode":"auto","extra":null}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Parse(raw, "auto"); err != nil {
		t.Fatal(err)
	}
}
