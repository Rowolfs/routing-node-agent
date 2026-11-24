package server

import (
	"context"
	"github.com/Rowolfs/routing-node-agent/internal/model"
	"net/http/httptest"
	"strings"
	"testing"
)

type probeStub struct{ calls int }

func (s *probeStub) Probe(context.Context, model.ProbeRequest) (model.ProbeResult, error) {
	s.calls++
	return model.ProbeResult{Kind: "tcp", Status: "ok"}, nil
}
func TestProbeAuthenticationAndStrictPayload(t *testing.T) {
	p := &probeStub{}
	h := New("test-token", nil, nil, p)
	for _, tc := range []struct {
		token, body string
		code        int
	}{{"", `{"kind":"tcp"}`, 401}, {"Bearer test-token", `{"kind":"tcp","url":"http://arbitrary-target"}`, 400}, {"Bearer test-token", `{"kind":"tcp"} {}`, 400}, {"Bearer test-token", `{"kind":"tcp"}`, 200}} {
		r := httptest.NewRequest("POST", "/v1/probes", strings.NewReader(tc.body))
		r.Header.Set("Authorization", tc.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatalf("got %d want %d", w.Code, tc.code)
		}
	}
	if p.calls != 1 {
		t.Fatalf("invalid request reached prober: %d", p.calls)
	}
}
