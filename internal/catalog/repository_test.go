package catalog_test

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/handysof/openpos/internal/catalog"
	"github.com/handysof/openpos/internal/db/dbtest"
	"github.com/handysof/openpos/pkg/pos"
)

func seedTenantAndStore(t *testing.T, tdb *dbtest.DB, tenantID, slug, storeID, storeCode string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339Nano)

	stmts := []struct {
		query string
		args  []any
	}{
		{
			query: "INSERT INTO tenants (id, name, slug, created_at, updated_at) VALUES (?, ?, ?, ?, ?)",
			args:  []any{tenantID, "Tenant " + slug, slug, now, now},
		},
		{
			query: "INSERT INTO currencies (tenant_id, code, name, symbol, decimals, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
			args:  []any{tenantID, "USD", "US Dollar", "$", 2, now, now},
		},
		{
			query: "INSERT INTO stores (id, tenant_id, code, name, currency_code, rounding_mode, cash_rounding_step, active, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			args:  []any{storeID, tenantID, storeCode, "Store " + storeCode, "USD", "half_up", 1, true, now, now},
		},
	}

	for _, s := range stmts {
		if _, err := tdb.DB.ExecContext(ctx, tdb.Rebind(s.query), s.args...); err != nil {
			t.Fatalf("seed failed: %v", err)
		}
	}
}

func int64Ptr(v int64) *int64 { return &v }

func TestSQLRepositoryCatalogLifecycle(t *testing.T) {
	dbtest.Run(t, func(t *testing.T, tdb *dbtest.DB) {
		ctx := context.Background()
		tenantA := uuid.NewV7().String()
		tenantB := uuid.NewV7().String()
		storeA := uuid.NewV7().String()
		storeB := uuid.NewV7().String()

		seedTenantAndStore(t, tdb, tenantA, "tenant-a", storeA, "MAIN")
		seedTenantAndStore(t, tdb, tenantB, "tenant-b", storeB, "MAIN")

		repo := catalog.NewSQLRepository(tdb.Driver)
		now := time.Now().UTC().Truncate(time.Microsecond)

		// 1. Item group CRUD + tenant isolation.
		grp := catalog.ItemGroup{
			ID:          uuid.NewV7().String(),
			TenantID:    tenantA,
			Name:        "T-Shirts",
			Description: "Cotton crew-neck tees",
			CreatedAt:   now,
			UpdatedAt:   now,
		}
		if err := repo.CreateGroup(ctx, tdb.DB, grp); err != nil {
			t.Fatalf("CreateGroup: %v", err)
		}

		gotGrp, err := repo.GetGroup(ctx, tdb.DB, tenantA, grp.ID)
		if err != nil {
			t.Fatalf("GetGroup: %v", err)
		}
		if gotGrp.Name != grp.Name || gotGrp.Description != grp.Description {
			t.Errorf("GetGroup = %+v, want %+v", gotGrp, grp)
		}
		if _, err := repo.GetGroup(ctx, tdb.DB, tenantB, grp.ID); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("cross-tenant GetGroup err = %v, want ErrNotFound", err)
		}

		// 2. Create items (fixed variant + computed jewelry item with JSON attributes).
		tee := catalog.Item{
			ID:           uuid.NewV7().String(),
			TenantID:     tenantA,
			GroupID:      grp.ID,
			SKU:          "TEE-M-NVY",
			Name:         "Navy Cotton Tee M",
			Unit:         "each",
			PriceMode:    pos.PriceModeFixed,
			BasePrice:    int64Ptr(1999),
			CurrencyCode: "USD",
			TaxClass:     "standard",
			Attributes:   pos.Attributes{"size": "M", "colour": "navy"},
			Tracking:     pos.TrackingNone,
			Stocked:      true,
			Active:       true,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := repo.CreateItem(ctx, tdb.DB, tee); err != nil {
			t.Fatalf("CreateItem(tee): %v", err)
		}

		// Duplicate SKU within same tenant fails with ErrDuplicateSKU.
		dupTee := tee
		dupTee.ID = uuid.NewV7().String()
		if err := repo.CreateItem(ctx, tdb.DB, dupTee); !errors.Is(err, catalog.ErrDuplicateSKU) {
			t.Errorf("duplicate SKU err = %v, want ErrDuplicateSKU", err)
		}

		// Same SKU in another tenant succeeds.
		otherTenantTee := tee
		otherTenantTee.ID = uuid.NewV7().String()
		otherTenantTee.TenantID = tenantB
		otherTenantTee.GroupID = ""
		if err := repo.CreateItem(ctx, tdb.DB, otherTenantTee); err != nil {
			t.Fatalf("same SKU in tenant B should succeed: %v", err)
		}

		ring := catalog.Item{
			ID:           uuid.NewV7().String(),
			TenantID:     tenantA,
			SKU:          "RING-22K-001",
			Name:         "22K Gold Ring",
			Unit:         "g",
			PriceMode:    pos.PriceModeComputed,
			CurrencyCode: "USD",
			Attributes:   pos.Attributes{"metal": "gold", "karat": "22", "weight_g": "12.450"},
			Tracking:     pos.TrackingSerial,
			Stocked:      true,
			Active:       false,
			CreatedAt:    now,
			UpdatedAt:    now,
		}
		if err := repo.CreateItem(ctx, tdb.DB, ring); err != nil {
			t.Fatalf("CreateItem(ring): %v", err)
		}

		// Verify GetItem, GetItemBySKU, JSON attributes, and tenant scoping.
		gotTee, err := repo.GetItem(ctx, tdb.DB, tenantA, tee.ID)
		if err != nil {
			t.Fatalf("GetItem: %v", err)
		}
		if gotTee.Attributes["size"] != "M" || gotTee.Attributes["colour"] != "navy" {
			t.Errorf("Attributes = %#v, want size=M colour=navy", gotTee.Attributes)
		}
		if gotTee.BasePrice == nil || *gotTee.BasePrice != 1999 {
			t.Errorf("BasePrice = %v, want 1999", gotTee.BasePrice)
		}
		if _, err := repo.GetItem(ctx, tdb.DB, tenantB, tee.ID); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("cross-tenant GetItem err = %v, want ErrNotFound", err)
		}

		gotRing, err := repo.GetItemBySKU(ctx, tdb.DB, tenantA, "RING-22K-001")
		if err != nil {
			t.Fatalf("GetItemBySKU: %v", err)
		}
		if gotRing.BasePrice != nil || gotRing.PriceMode != pos.PriceModeComputed || gotRing.Tracking != pos.TrackingSerial {
			t.Errorf("GetItemBySKU = %+v", gotRing)
		}

		// 3. ListItems filters: query, group, activeOnly, pagination.
		byQuery, err := repo.ListItems(ctx, tdb.DB, tenantA, catalog.ListItemsFilter{Query: "cotton"})
		if err != nil {
			t.Fatalf("ListItems(query): %v", err)
		}
		if len(byQuery) != 1 || byQuery[0].ID != tee.ID {
			t.Errorf("ListItems(query=cotton) = %+v, want [tee]", byQuery)
		}

		activeOnly, err := repo.ListItems(ctx, tdb.DB, tenantA, catalog.ListItemsFilter{ActiveOnly: true})
		if err != nil {
			t.Fatalf("ListItems(activeOnly): %v", err)
		}
		if len(activeOnly) != 1 || activeOnly[0].ID != tee.ID {
			t.Errorf("ListItems(activeOnly) = %+v, want [tee]", activeOnly)
		}

		byGroup, err := repo.ListItems(ctx, tdb.DB, tenantA, catalog.ListItemsFilter{GroupID: grp.ID})
		if err != nil {
			t.Fatalf("ListItems(group): %v", err)
		}
		if len(byGroup) != 1 || byGroup[0].ID != tee.ID {
			t.Errorf("ListItems(group) = %+v, want [tee]", byGroup)
		}

		paged, err := repo.ListItems(ctx, tdb.DB, tenantA, catalog.ListItemsFilter{Limit: 1, Offset: 1})
		if err != nil {
			t.Fatalf("ListItems(paged): %v", err)
		}
		if len(paged) != 1 {
			t.Errorf("ListItems(limit=1,offset=1) len = %d, want 1", len(paged))
		}

		// 4. UpdateItem.
		tee.Name = "Navy Cotton Tee M (Updated)"
		tee.BasePrice = int64Ptr(2199)
		tee.UpdatedAt = now.Add(time.Minute)
		if err := repo.UpdateItem(ctx, tdb.DB, tee); err != nil {
			t.Fatalf("UpdateItem: %v", err)
		}
		gotTee, err = repo.GetItem(ctx, tdb.DB, tenantA, tee.ID)
		if err != nil {
			t.Fatalf("GetItem after update: %v", err)
		}
		if gotTee.Name != "Navy Cotton Tee M (Updated)" || *gotTee.BasePrice != 2199 {
			t.Errorf("updated item = %+v", gotTee)
		}

		// 5. Barcodes: add, lookup, list, duplicate error, delete.
		bc := catalog.ItemBarcode{
			ID:        uuid.NewV7().String(),
			TenantID:  tenantA,
			ItemID:    tee.ID,
			Barcode:   "0123456789012",
			CreatedAt: now,
		}
		if err := repo.AddBarcode(ctx, tdb.DB, bc); err != nil {
			t.Fatalf("AddBarcode: %v", err)
		}
		bcDup := bc
		bcDup.ID = uuid.NewV7().String()
		if err := repo.AddBarcode(ctx, tdb.DB, bcDup); !errors.Is(err, catalog.ErrDuplicateBarcode) {
			t.Errorf("duplicate barcode err = %v, want ErrDuplicateBarcode", err)
		}

		byBarcode, err := repo.GetItemByBarcode(ctx, tdb.DB, tenantA, "0123456789012")
		if err != nil {
			t.Fatalf("GetItemByBarcode: %v", err)
		}
		if byBarcode.ID != tee.ID {
			t.Errorf("GetItemByBarcode ID = %s, want %s", byBarcode.ID, tee.ID)
		}

		codes, err := repo.ListBarcodes(ctx, tdb.DB, tenantA, tee.ID)
		if err != nil {
			t.Fatalf("ListBarcodes: %v", err)
		}
		if len(codes) != 1 || codes[0] != "0123456789012" {
			t.Errorf("ListBarcodes = %v, want [0123456789012]", codes)
		}

		if err := repo.DeleteBarcode(ctx, tdb.DB, tenantA, "0123456789012"); err != nil {
			t.Fatalf("DeleteBarcode: %v", err)
		}
		if _, err := repo.GetItemByBarcode(ctx, tdb.DB, tenantA, "0123456789012"); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("GetItemByBarcode after delete err = %v, want ErrNotFound", err)
		}

		// 6. StoreItem overrides: upsert insert, upsert update, delete.
		si := catalog.StoreItem{
			TenantID:      tenantA,
			StoreID:       storeA,
			ItemID:        tee.ID,
			PriceOverride: int64Ptr(1799),
			Available:     true,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if err := repo.UpsertStoreItem(ctx, tdb.DB, si); err != nil {
			t.Fatalf("UpsertStoreItem(insert): %v", err)
		}
		gotSI, err := repo.GetStoreItem(ctx, tdb.DB, tenantA, storeA, tee.ID)
		if err != nil {
			t.Fatalf("GetStoreItem: %v", err)
		}
		if gotSI.PriceOverride == nil || *gotSI.PriceOverride != 1799 || !gotSI.Available {
			t.Errorf("GetStoreItem = %+v", gotSI)
		}

		si.Available = false
		si.PriceOverride = nil
		si.UpdatedAt = now.Add(time.Minute)
		if err := repo.UpsertStoreItem(ctx, tdb.DB, si); err != nil {
			t.Fatalf("UpsertStoreItem(update): %v", err)
		}
		gotSI, err = repo.GetStoreItem(ctx, tdb.DB, tenantA, storeA, tee.ID)
		if err != nil {
			t.Fatalf("GetStoreItem after update: %v", err)
		}
		if gotSI.PriceOverride != nil || gotSI.Available {
			t.Errorf("updated StoreItem = %+v, want nil override & available=false", gotSI)
		}

		if err := repo.DeleteStoreItem(ctx, tdb.DB, tenantA, storeA, tee.ID); err != nil {
			t.Fatalf("DeleteStoreItem: %v", err)
		}
		if _, err := repo.GetStoreItem(ctx, tdb.DB, tenantA, storeA, tee.ID); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("GetStoreItem after delete err = %v, want ErrNotFound", err)
		}
	})
}

func TestServiceEndToEndWithSQLiteAndPostgres(t *testing.T) {
	dbtest.Run(t, func(t *testing.T, tdb *dbtest.DB) {
		tenantID := uuid.NewV7().String()
		storeID := uuid.NewV7().String()
		seedTenantAndStore(t, tdb, tenantID, "acme", storeID, "MAIN")

		svc := catalog.NewService(
			catalog.NewSQLTxManager(tdb.DB),
			catalog.NewSQLRepository(tdb.Driver),
		)
		ctx := pos.WithActor(context.Background(), pos.Actor{
			TenantID: tenantID,
			StoreID:  storeID,
		})

		grp, err := svc.CreateGroup(ctx, catalog.CreateGroupInput{Name: "Beverages"})
		if err != nil {
			t.Fatalf("CreateGroup: %v", err)
		}

		item, err := svc.CreateItem(ctx, catalog.CreateItemInput{
			GroupID:      grp.ID,
			SKU:          "COF-LATTE-L",
			Name:         "Large Latte",
			Unit:         "each",
			PriceMode:    pos.PriceModeFixed,
			BasePrice:    int64Ptr(450),
			CurrencyCode: "USD",
			Attributes:   pos.Attributes{"size": "L", "milk": "oat"},
			Barcodes:     []string{"990001", "990002"},
		})
		if err != nil {
			t.Fatalf("CreateItem: %v", err)
		}

		// Lookup by barcode via DefaultBarcodeParser.
		found, scan, err := svc.LookupBarcode(ctx, "990002")
		if err != nil {
			t.Fatalf("LookupBarcode: %v", err)
		}
		if found.ID != item.ID || scan.Barcode != "990002" || len(found.Barcodes) != 2 {
			t.Errorf("LookupBarcode = (%+v, %+v)", found, scan)
		}

		// Base price -> store override -> unavailable.
		price, err := svc.ResolvePrice(ctx, item.ID, pos.Quantity(pos.QuantityScale), nil)
		if err != nil {
			t.Fatalf("ResolvePrice(base): %v", err)
		}
		if price.Amount != 450 || price.Currency != "USD" {
			t.Errorf("base price = %+v, want 450 USD", price)
		}

		if _, err := svc.SetStoreItem(ctx, catalog.SetStoreItemInput{
			ItemID:        item.ID,
			PriceOverride: int64Ptr(495),
			Available:     true,
		}); err != nil {
			t.Fatalf("SetStoreItem(override): %v", err)
		}
		price, err = svc.ResolvePrice(ctx, item.ID, pos.Quantity(pos.QuantityScale), nil)
		if err != nil {
			t.Fatalf("ResolvePrice(override): %v", err)
		}
		if price.Amount != 495 {
			t.Errorf("override price = %d, want 495", price.Amount)
		}

		if _, err := svc.SetStoreItem(ctx, catalog.SetStoreItemInput{
			ItemID:    item.ID,
			Available: false,
		}); err != nil {
			t.Fatalf("SetStoreItem(unavailable): %v", err)
		}
		if _, err := svc.ResolvePrice(ctx, item.ID, pos.Quantity(pos.QuantityScale), nil); !errors.Is(err, catalog.ErrItemUnavailable) {
			t.Errorf("ResolvePrice(unavailable) err = %v, want ErrItemUnavailable", err)
		}
	})
}
