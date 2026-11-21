package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/Rowolfs/routing-node-agent/internal/reconcile"
	"github.com/Rowolfs/routing-node-agent/internal/remnawave"
)

type Source interface {
	Snapshot(context.Context) (remnawave.Snapshot, error)
}

func Handler(token string, source Source) http.Handler { return New(token, source, nil) }

func New(token string, source Source, engine *reconcile.Engine) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		respond(w, 200, map[string]string{"status": "ok", "mode": "reconciliation"})
	})
	mux.HandleFunc("GET /v1/discovery", func(w http.ResponseWriter, r *http.Request) {
		want, got := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
			respond(w, 401, map[string]string{"error": "unauthorized"})
			return
		}
		s, err := source.Snapshot(r.Context())
		if err != nil {
			respond(w, 503, map[string]string{"error": err.Error()})
			return
		}
		respond(w, 200, s)
	})
	if engine != nil {
		mux.HandleFunc("GET /v1/runtime", func(w http.ResponseWriter, r *http.Request) {
			want, got := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
				respond(w, 401, map[string]string{"error": "unauthorized"})
				return
			}
			respond(w, 200, engine.Report())
		})
	}
	return mux
}

func respond(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
