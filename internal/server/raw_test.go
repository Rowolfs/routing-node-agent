package server

import (
	"context"
	"encoding/json"
	"github.com/Rowolfs/routing-node-agent/internal/reconcile"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

type rawSource struct {
	sourceStub
	reads int
}

func (s *rawSource) RawConfig(context.Context) (json.RawMessage, error) {
	s.reads++
	return json.RawMessage(`{"inbounds":[{"id":"test-client-secret"}]}`), nil
}
func TestRawConfigRequiresBearerAndIsNotCached(t *testing.T) {
	s := &rawSource{}
	h := Handler("test-token", s)
	for _, header := range []string{"", "Bearer wrong", "Bearer test-token"} {
		r := httptest.NewRequest("GET", "/v1/config/raw", nil)
		r.Header.Set("Authorization", header)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if header != "Bearer test-token" {
			if w.Code != 401 || s.reads != 0 {
				t.Fatal("unauthorized raw access")
			}
			continue
		}
		if w.Code != 200 || s.reads != 1 || w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Body.String(), "test-client-secret") {
			t.Fatal("raw config unavailable")
		}
	}
}

func TestEffectiveConfigRequiresAgentBearer(t *testing.T) {
	source := &rawSource{}
	engine, err := reconcile.New("11111111-1111-4111-8111-111111111111", filepath.Join(t.TempDir(), "state.json"), nil, source)
	if err != nil {
		t.Fatal(err)
	}
	h := New("test-token", source, engine)
	for _, tc := range []struct {
		header string
		want   int
	}{{"", 401}, {"Bearer wrong", 401}, {"Bearer test-token", 503}} {
		r := httptest.NewRequest("GET", "/v1/config/effective", nil)
		r.Header.Set("Authorization", tc.header)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatalf("got %d want %d", w.Code, tc.want)
		}
	}
	if source.reads != 0 {
		t.Fatal("unready or unauthorized read touched base credentials")
	}
}
