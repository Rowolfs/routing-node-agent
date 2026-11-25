package server

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

type ruleValidator interface {
	ValidateRule(context.Context, json.RawMessage) error
}

func mountRuleValidation(mux *http.ServeMux, token string, validator ruleValidator) {
	mux.HandleFunc("POST /v1/rules/validate", func(w http.ResponseWriter, r *http.Request) {
		want, got := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || subtle.ConstantTimeCompare(want[:], got[:]) != 1 {
			respond(w, 401, map[string]string{"error": "unauthorized"})
			return
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128*1024))
		decoder.DisallowUnknownFields()
		var b struct {
			Rule json.RawMessage `json:"rule"`
		}
		var tail any
		if decoder.Decode(&b) != nil || decoder.Decode(&tail) != io.EOF {
			respond(w, 400, map[string]string{"error": "invalid_rule_match"})
			return
		}
		if err := validator.ValidateRule(r.Context(), b.Rule); err != nil {
			respond(w, 400, map[string]string{"error": "rule_validation_failed"})
			return
		}
		respond(w, 200, map[string]bool{"valid": true})
	})
}
