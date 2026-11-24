package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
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
