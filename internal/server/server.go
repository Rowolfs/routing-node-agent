package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"github.com/Rowolfs/routing-node-agent/internal/model"
	"io"
	"net/http"
	"strings"

	"github.com/Rowolfs/routing-node-agent/internal/reconcile"
	"github.com/Rowolfs/routing-node-agent/internal/remnawave"
)

type Source interface {
	Snapshot(context.Context) (remnawave.Snapshot, error)
}

func Handler(token string, source Source) http.Handler { return New(token, source, nil) }

type Prober interface {
	Probe(context.Context, model.ProbeRequest) (model.ProbeResult, error)
}

func New(token string, source Source, engine *reconcile.Engine, diagnostic ...Prober) http.Handler {
	mux := http.NewServeMux()
	if len(diagnostic) > 0 {
		if tester, ok := diagnostic[0].(routeTester); ok {
			mountRouteTester(mux, token, tester)
			mountInboundCatalog(mux, token, source, tester)
		}
		if validator, ok := diagnostic[0].(ruleValidator); ok {
			mountRuleValidation(mux, token, validator)
		}
	}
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
	mux.HandleFunc("GET /v1/config/raw", func(w http.ResponseWriter, r *http.Request) {
		want, got := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
			respond(w, 401, map[string]string{"error": "unauthorized"})
			return
		}
		reader, ok := source.(interface {
			RawConfig(context.Context) (json.RawMessage, error)
		})
		if !ok {
			respond(w, 503, map[string]string{"error": "raw_config_unavailable"})
			return
		}
		raw, err := reader.RawConfig(r.Context())
		if err != nil {
			respond(w, 503, map[string]string{"error": "raw_config_unavailable"})
			return
		}
		respond(w, 200, raw)
	})
	if engine != nil {
		mux.HandleFunc("GET /v1/config/effective", func(w http.ResponseWriter, r *http.Request) {
			want, got := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
				respond(w, 401, map[string]string{"error": "unauthorized"})
				return
			}
			result, err := engine.Effective(r.Context())
			if err != nil {
				code := 503
				if err.Error() == "config_busy" {
					code = 409
				}
				respond(w, code, map[string]string{"error": err.Error()})
				return
			}
			respond(w, 200, result)
		})
		mux.HandleFunc("GET /v1/runtime", func(w http.ResponseWriter, r *http.Request) {
			want, got := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
				respond(w, 401, map[string]string{"error": "unauthorized"})
				return
			}
			respond(w, 200, engine.Report())
		})
	}
	if len(diagnostic) > 0 && diagnostic[0] != nil {
		mux.HandleFunc("POST /v1/probes", func(w http.ResponseWriter, r *http.Request) {
			want, got := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
				respond(w, 401, map[string]string{"error": "unauthorized"})
				return
			}
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256*1024))
			decoder.DisallowUnknownFields()
			var body model.ProbeRequest
			var tail any
			if decoder.Decode(&body) != nil || decoder.Decode(&tail) != io.EOF {
				respond(w, 400, map[string]string{"error": "invalid_probe_request"})
				return
			}
			result, err := diagnostic[0].Probe(r.Context(), body)
			if err != nil {
				code := 503
				if errors.Is(err, context.Canceled) {
					code = 408
				}
				if err.Error() == "probe_busy" {
					code = 409
				}
				if strings.HasPrefix(err.Error(), "invalid_") {
					code = 400
				}
				respond(w, code, map[string]string{"error": err.Error()})
				return
			}
			respond(w, 200, result)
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
