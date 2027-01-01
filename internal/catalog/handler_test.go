package catalog_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"uuid"

	"github.com/handysof/openpos/internal/catalog"
	"github.com/handysof/openpos/internal/db/dbtest"
	"github.com/handysof/openpos/internal/httpx"
	"github.com/handysof/openpos/pkg/pos"
)

func TestCatalogHTTPHandlers(t *testing.T) {
	dbtest.Run(t, func(t *testing.T, tdb *dbtest.DB) {
		tenantID := uuid.NewV7().String()
		storeID := uuid.NewV7().String()
		seedTenantAndStore(t, tdb, tenantID, "http-shop", storeID, "MAIN")

		svc := catalog.NewService(
			catalog.NewSQLTxManager(tdb.DB),
			catalog.NewSQLRepository(tdb.Driver),
		)
		h := catalog.NewHandler(svc, "USD")

		mux := http.NewServeMux()
		mux.HandleFunc("GET /api/v1/items", h.ListOrLookupItems)
		mux.HandleFunc("POST /api/v1/items", h.CreateItem)
		mux.HandleFunc("GET /api/v1/items/{id}", h.GetItem)
		mux.HandleFunc("PATCH /api/v1/items/{id}", h.UpdateItem)

		server := httpx.ActorMiddleware(pos.Actor{TenantID: tenantID, StoreID: storeID})(mux)

		// 1. POST /api/v1/items -> 201 Created.
		createPayload := `{
			"sku": "MUG-001",
			"name": "Ceramic Mug",
			"unit": "each",
			"price_mode": "fixed",
			"base_price": 1299,
			"attributes": {"colour": "white"},
			"barcodes": ["4000123456789"]
		}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/items", bytes.NewBufferString(createPayload))
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)

		if rec.Code != http.StatusCreated {
			t.Fatalf("POST /api/v1/items status = %d, want 201; body = %s", rec.Code, rec.Body.String())
		}
		var created catalog.Item
		if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
			t.Fatalf("unmarshal created item: %v", err)
		}
		if created.ID == "" || created.SKU != "MUG-001" || created.CurrencyCode != "USD" {
			t.Fatalf("created = %+v", created)
		}

		// Duplicate SKU -> 409 Conflict.
		req = httptest.NewRequest(http.MethodPost, "/api/v1/items", bytes.NewBufferString(createPayload))
		rec = httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusConflict {
			t.Errorf("duplicate POST status = %d, want 409", rec.Code)
		}

		// Invalid JSON -> 400 Bad Request.
		req = httptest.NewRequest(http.MethodPost, "/api/v1/items", bytes.NewBufferString(`{"sku":`))
		rec = httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("invalid JSON POST status = %d, want 400", rec.Code)
		}

		// 2. GET /api/v1/items?query=ceramic -> 200 OK.
		req = httptest.NewRequest(http.MethodGet, "/api/v1/items?query=ceramic", nil)
		rec = httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET ?query status = %d, want 200", rec.Code)
		}
		var listResp struct {
			Items []catalog.Item  `json:"items"`
			Scan  *pos.ScanResult `json:"scan"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
			t.Fatalf("unmarshal search response: %v", err)
		}
		if len(listResp.Items) != 1 || listResp.Items[0].ID != created.ID {
			t.Errorf("search items = %+v, want [created]", listResp.Items)
		}

		// 3. GET /api/v1/items?barcode=4000123456789 -> 200 OK with scan result.
		req = httptest.NewRequest(http.MethodGet, "/api/v1/items?barcode=4000123456789", nil)
		rec = httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET ?barcode status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
		listResp = struct {
			Items []catalog.Item  `json:"items"`
			Scan  *pos.ScanResult `json:"scan"`
		}{}
		if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
			t.Fatalf("unmarshal barcode response: %v", err)
		}
		if len(listResp.Items) != 1 || listResp.Scan == nil || listResp.Scan.Barcode != "4000123456789" {
			t.Errorf("barcode response = %+v", listResp)
		}

		// Unknown barcode -> 404 Not Found.
		req = httptest.NewRequest(http.MethodGet, "/api/v1/items?barcode=0000000000000", nil)
		rec = httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("unknown barcode status = %d, want 404", rec.Code)
		}

		// 4. GET /api/v1/items/{id} -> 200 OK.
		req = httptest.NewRequest(http.MethodGet, "/api/v1/items/"+created.ID, nil)
		rec = httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /{id} status = %d, want 200", rec.Code)
		}

		// 5. PATCH /api/v1/items/{id} -> 200 OK.
		patchPayload := `{"name":"Matte Ceramic Mug","base_price":1499,"attributes":{"colour":"charcoal"}}`
		req = httptest.NewRequest(http.MethodPatch, "/api/v1/items/"+created.ID, bytes.NewBufferString(patchPayload))
		rec = httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("PATCH /{id} status = %d, want 200; body = %s", rec.Code, rec.Body.String())
		}
		var updated catalog.Item
		if err := json.Unmarshal(rec.Body.Bytes(), &updated); err != nil {
			t.Fatalf("unmarshal updated item: %v", err)
		}
		if updated.Name != "Matte Ceramic Mug" || updated.BasePrice == nil || *updated.BasePrice != 1499 {
			t.Errorf("updated = %+v", updated)
		}
		if updated.Attributes["colour"] != "charcoal" {
			t.Errorf("updated attributes = %#v", updated.Attributes)
		}
	})
}
