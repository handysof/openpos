package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/handysof/openpos/internal/catalog"
	"github.com/handysof/openpos/internal/db/dbtest"
	"github.com/handysof/openpos/pkg/pos"
)

func TestSeedDefaultsIdempotentAndServerRoutes(t *testing.T) {
	dbtest.Run(t, func(t *testing.T, tdb *dbtest.DB) {
		ctx := context.Background()

		actor1, err := seedDefaults(ctx, tdb.DB, tdb.Driver, "USD")
		if err != nil {
			t.Fatalf("seedDefaults(1): %v", err)
		}
		if actor1.TenantID == "" || actor1.StoreID == "" {
			t.Fatalf("seedDefaults returned empty IDs: %+v", actor1)
		}

		// Second call must be idempotent and return the same tenant/store.
		actor2, err := seedDefaults(ctx, tdb.DB, tdb.Driver, "USD")
		if err != nil {
			t.Fatalf("seedDefaults(2): %v", err)
		}
		if actor2 != actor1 {
			t.Errorf("seedDefaults(2) = %+v, want %+v", actor2, actor1)
		}

		handler := newHTTPHandler(tdb.DB, tdb.Driver, "USD", actor1)

		// 1. GET /healthz.
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /healthz status = %d, want 200", rec.Code)
		}

		// 2. POST /api/v1/items (default single-tenant mode, no headers needed).
		body := `{"sku":"APPLE-FUJI","name":"Fuji Apple","unit":"kg","price_mode":"fixed","base_price":350,"barcodes":["500001"]}`
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/items", bytes.NewBufferString(body)))
		if rec.Code != http.StatusCreated {
			t.Fatalf("POST /api/v1/items status = %d, want 201; body = %s", rec.Code, rec.Body.String())
		}
		var created catalog.Item
		if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
			t.Fatalf("unmarshal created item: %v", err)
		}

		// 3. GET /api/v1/items?query=apple.
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/items?query=apple", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET ?query status = %d, want 200", rec.Code)
		}

		// 4. GET /api/v1/items?barcode=500001.
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/items?barcode=500001", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET ?barcode status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
		var scanResp struct {
			Items []catalog.Item  `json:"items"`
			Scan  *pos.ScanResult `json:"scan"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &scanResp); err != nil {
			t.Fatalf("unmarshal barcode response: %v", err)
		}
		if len(scanResp.Items) != 1 || scanResp.Items[0].ID != created.ID || scanResp.Scan == nil {
			t.Errorf("unexpected barcode response: %+v", scanResp)
		}

		// 5. GET /api/v1/items/{id}.
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/items/"+created.ID, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /{id} status = %d, want 200", rec.Code)
		}

		// 6. PATCH /api/v1/items/{id}.
		rec = httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodPatch, "/api/v1/items/"+created.ID, bytes.NewBufferString(`{"base_price":399}`)))
		if rec.Code != http.StatusOK {
			t.Fatalf("PATCH status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
		var patched catalog.Item
		if err := json.Unmarshal(rec.Body.Bytes(), &patched); err != nil {
			t.Fatalf("unmarshal patched item: %v", err)
		}
		if patched.BasePrice == nil || *patched.BasePrice != 399 {
			t.Errorf("patched base_price = %v, want 399", patched.BasePrice)
		}
	})
}
