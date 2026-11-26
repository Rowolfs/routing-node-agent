package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/Rowolfs/routing-node-agent/internal/model"
)

type desiredReceiver interface {
	Accept(model.Desired) error
	RoutingSeed(context.Context) (json.RawMessage, error)
}

// Push adds only durable desired-state delivery and routing bootstrap. The engine
// still owns validation, revision ordering, reconciliation and ownership.
func Push(base http.Handler, token string, engine desiredReceiver) http.Handler {
	mux := http.NewServeMux()
	authorized := func(w http.ResponseWriter, r *http.Request) bool {
		want, got := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
			respond(w, 401, map[string]string{"error": "unauthorized"})
			return false
		}
		return true
	}
	mux.HandleFunc("GET /v1/routing/seed", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(w, r) {
			return
		}
		seed, err := engine.RoutingSeed(r.Context())
		if err != nil || len(seed) == 0 {
			respond(w, 503, map[string]string{"error": "routing_seed_unavailable"})
			return
		}
		respond(w, 200, seed)
	})
	mux.HandleFunc("POST /v1/desired", func(w http.ResponseWriter, r *http.Request) {
		if !authorized(w, r) {
			return
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4*1024*1024))
		decoder.DisallowUnknownFields()
		var desired model.Desired
		var extra any
		if decoder.Decode(&desired) != nil || decoder.Decode(&extra) != io.EOF {
			respond(w, 400, map[string]string{"error": "invalid_desired_state"})
			return
		}
		if err := engine.Accept(desired); err != nil {
			respond(w, 409, map[string]string{"error": "desired_state_rejected"})
			return
		}
		respond(w, 200, map[string]bool{"accepted": true})
	})
	mux.Handle("/", base)
	return mux
}
