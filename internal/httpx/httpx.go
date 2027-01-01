package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/handysof/openpos/pkg/pos"
)

const maxJSONBodyBytes = 1 << 20 // 1 MiB

// Header names for optional actor overrides in HTTP requests.
const (
	HeaderTenantID   = "X-Tenant-ID"
	HeaderStoreID    = "X-Store-ID"
	HeaderRegisterID = "X-Register-ID"
	HeaderUserID     = "X-User-ID"
)

// ErrorBody is the structured error envelope returned by WriteError.
type ErrorBody struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail carries a machine-readable code and human-readable message.
type ErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// WriteJSON encodes v as JSON with status and Content-Type: application/json.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError writes a structured JSON error response.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	WriteJSON(w, status, ErrorBody{
		Error: ErrorDetail{
			Code:    code,
			Message: message,
		},
	})
}

// DecodeJSON reads and decodes a single JSON object from r.Body into dst,
// enforcing a size limit and rejecting unknown fields or trailing data.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	if r.Body == nil {
		return errors.New("request body is empty")
	}
	limited := http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(limited)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("request body is empty")
		}
		return fmt.Errorf("invalid JSON: %w", err)
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain a single JSON value")
	}
	return nil
}

// ActorMiddleware attaches a pos.Actor to each request context. It starts from
// defaultActor (for single-tenant offline mode) and allows per-request header
// overrides (X-Tenant-ID, X-Store-ID, X-Register-ID, X-User-ID).
func ActorMiddleware(defaultActor pos.Actor) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			actor := defaultActor
			if v := strings.TrimSpace(r.Header.Get(HeaderTenantID)); v != "" {
				actor.TenantID = v
			}
			if v := strings.TrimSpace(r.Header.Get(HeaderStoreID)); v != "" {
				actor.StoreID = v
			}
			if v := strings.TrimSpace(r.Header.Get(HeaderRegisterID)); v != "" {
				actor.RegisterID = v
			}
			if v := strings.TrimSpace(r.Header.Get(HeaderUserID)); v != "" {
				actor.UserID = v
			}
			next.ServeHTTP(w, r.WithContext(pos.WithActor(r.Context(), actor)))
		})
	}
}
