package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"github.com/Rowolfs/routing-node-agent/internal/model"
	"io"
	"net/http"
	"strings"
)

type routeTester interface {
	RouteTestInputs(context.Context) ([]string, error)
	TestRouting(context.Context, model.RouteTestRequest) (model.RouteTestResult, error)
}

func mountRouteTester(mux *http.ServeMux, token string, t routeTester) {
	auth := func(w http.ResponseWriter, r *http.Request) bool {
		want, got := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
			respond(w, 401, map[string]string{"error": "unauthorized"})
			return false
		}
		w.Header().Set("Cache-Control", "no-store")
		return true
	}
	mux.HandleFunc("GET /v1/route-test", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		v, err := t.RouteTestInputs(r.Context())
		if err != nil {
			respond(w, 503, map[string]string{"error": "route_test_unavailable"})
			return
		}
		respond(w, 200, map[string]any{"inbounds": v})
	})
	mux.HandleFunc("POST /v1/route-test", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024))
		d.DisallowUnknownFields()
		var b model.RouteTestRequest
		var tail any
		if d.Decode(&b) != nil || d.Decode(&tail) != io.EOF {
			respond(w, 400, map[string]string{"error": "invalid_route_test"})
			return
		}
		v, err := t.TestRouting(r.Context(), b)
		if err != nil {
			code := 503
			if err.Error() == "invalid_route_test" {
				code = 400
			}
			respond(w, code, map[string]string{"error": err.Error()})
			return
		}
		respond(w, 200, v)
	})
}
