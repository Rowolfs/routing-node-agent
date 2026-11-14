package server

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/Rowolfs/routing-node-agent/internal/remnawave"
)

type sourceStub struct{ calls int }

func (s *sourceStub) Snapshot(context.Context) (remnawave.Snapshot, error) {
	s.calls++
	return remnawave.Snapshot{Balancers: []remnawave.Balancer{}}, nil
}

func TestDiscoveryRequiresBearerBeforeAccessingRemnawave(t *testing.T) {
	source := &sourceStub{}
	handler := Handler("test-token", source)
	for _, header := range []string{"", "Bearer wrong", "Basic test-token", "test-token"} {
		req := httptest.NewRequest("GET", "/v1/discovery", nil)
		req.Header.Set("Authorization", header)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != 401 {
			t.Errorf("header %q: status %d", header, res.Code)
		}
	}
	if source.calls != 0 {
		t.Fatal("unauthorized request accessed Node config")
	}
	req := httptest.NewRequest("GET", "/v1/discovery", nil)
	req.Header.Set("Authorization", "Bearer test-token")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != 200 || source.calls != 1 {
		t.Fatalf("authorized discovery failed: %d", res.Code)
	}
}
