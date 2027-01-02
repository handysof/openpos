package httpx_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/handysof/openpos/internal/httpx"
	"github.com/handysof/openpos/pkg/pos"
)

func TestWriteJSONAndError(t *testing.T) {
	rec := httptest.NewRecorder()
	httpx.WriteError(rec, http.StatusNotFound, "not_found", "item not found")

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	var body httpx.ErrorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal error body: %v", err)
	}
	if body.Error.Code != "not_found" || body.Error.Message != "item not found" {
		t.Errorf("body = %+v", body)
	}
}

func TestDecodeJSON(t *testing.T) {
	type payload struct {
		Name string `json:"name"`
	}

	tests := []struct {
		name    string
		body    string
		wantErr bool
	}{
		{name: "valid", body: `{"name":"Widget"}`, wantErr: false},
		{name: "empty", body: ``, wantErr: true},
		{name: "unknown field", body: `{"name":"Widget","extra":1}`, wantErr: true},
		{name: "trailing garbage", body: `{"name":"Widget"}{"name":"Two"}`, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			var dst payload
			err := httpx.DecodeJSON(rec, req, &dst)
			if (err != nil) != tc.wantErr {
				t.Errorf("DecodeJSON() err = %v, wantErr = %v", err, tc.wantErr)
			}
		})
	}
}

func TestActorMiddleware(t *testing.T) {
	defaults := pos.Actor{
		TenantID: "ten-default",
		StoreID:  "store-default",
	}

	var captured pos.Actor
	handler := httpx.ActorMiddleware(defaults)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actor, ok := pos.ActorFromContext(r.Context())
		if !ok {
			t.Fatal("expected actor in context")
		}
		captured = actor
		w.WriteHeader(http.StatusOK)
	}))

	// 1. Falls back to default actor when headers are absent.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	handler.ServeHTTP(httptest.NewRecorder(), req)
	if captured != defaults {
		t.Errorf("default actor = %+v, want %+v", captured, defaults)
	}

	// 2. Overrides fields present in headers.
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set(httpx.HeaderTenantID, "ten-2")
	req2.Header.Set(httpx.HeaderStoreID, "store-2")
	req2.Header.Set(httpx.HeaderRegisterID, "reg-1")
	req2.Header.Set(httpx.HeaderUserID, "user-1")
	handler.ServeHTTP(httptest.NewRecorder(), req2)
	want := pos.Actor{TenantID: "ten-2", StoreID: "store-2", RegisterID: "reg-1", UserID: "user-1"}
	if captured != want {
		t.Errorf("overridden actor = %+v, want %+v", captured, want)
	}
}
