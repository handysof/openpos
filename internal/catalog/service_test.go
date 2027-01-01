package catalog_test

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/handysof/openpos/internal/catalog"
	"github.com/handysof/openpos/internal/db"
	"github.com/handysof/openpos/pkg/pos"
)

// fakeTxManager runs transactions in-memory with no *sql.DB dependency.
type fakeTxManager struct{}

func (fakeTxManager) DB() db.DBTX { return nil }
func (fakeTxManager) WithTx(ctx context.Context, fn func(ctx context.Context, tx db.DBTX) error) error {
	return fn(ctx, nil)
}

// memRepo is an in-memory Repository fake for pure service unit tests.
type memRepo struct {
	groups     map[string]catalog.ItemGroup   // tenantID+":"+id
	items      map[string]catalog.Item        // tenantID+":"+id
	barcodes   map[string]catalog.ItemBarcode // tenantID+":"+barcode
	storeItems map[string]catalog.StoreItem   // tenantID+":"+storeID+":"+itemID
}

func newMemRepo() *memRepo {
	return &memRepo{
		groups:     make(map[string]catalog.ItemGroup),
		items:      make(map[string]catalog.Item),
		barcodes:   make(map[string]catalog.ItemBarcode),
		storeItems: make(map[string]catalog.StoreItem),
	}
}

func (m *memRepo) CreateGroup(_ context.Context, _ db.DBTX, g catalog.ItemGroup) error {
	m.groups[g.TenantID+":"+g.ID] = g
	return nil
}

func (m *memRepo) GetGroup(_ context.Context, _ db.DBTX, tenantID, id string) (catalog.ItemGroup, error) {
	g, ok := m.groups[tenantID+":"+id]
	if !ok {
		return catalog.ItemGroup{}, catalog.ErrNotFound
	}
	return g, nil
}

func (m *memRepo) ListGroups(_ context.Context, _ db.DBTX, tenantID string) ([]catalog.ItemGroup, error) {
	var out []catalog.ItemGroup
	for _, g := range m.groups {
		if g.TenantID == tenantID {
			out = append(out, g)
		}
	}
	return out, nil
}

func (m *memRepo) CreateItem(_ context.Context, _ db.DBTX, item catalog.Item) error {
	for _, existing := range m.items {
		if existing.TenantID == item.TenantID && existing.SKU == item.SKU {
			return catalog.ErrDuplicateSKU
		}
	}
	item.Barcodes = nil
	m.items[item.TenantID+":"+item.ID] = item
	return nil
}

func (m *memRepo) GetItem(_ context.Context, _ db.DBTX, tenantID, id string) (catalog.Item, error) {
	item, ok := m.items[tenantID+":"+id]
	if !ok {
		return catalog.Item{}, catalog.ErrNotFound
	}
	return item, nil
}

func (m *memRepo) GetItemBySKU(_ context.Context, _ db.DBTX, tenantID, sku string) (catalog.Item, error) {
	for _, item := range m.items {
		if item.TenantID == tenantID && item.SKU == sku {
			return item, nil
		}
	}
	return catalog.Item{}, catalog.ErrNotFound
}

func (m *memRepo) ListItems(_ context.Context, _ db.DBTX, tenantID string, filter catalog.ListItemsFilter) ([]catalog.Item, error) {
	var out []catalog.Item
	q := strings.ToLower(strings.TrimSpace(filter.Query))
	for _, item := range m.items {
		if item.TenantID != tenantID {
			continue
		}
		if filter.GroupID != "" && item.GroupID != filter.GroupID {
			continue
		}
		if filter.ActiveOnly && !item.Active {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(item.Name), q) && !strings.Contains(strings.ToLower(item.SKU), q) {
			continue
		}
		out = append(out, item)
	}
	return out, nil
}

func (m *memRepo) UpdateItem(_ context.Context, _ db.DBTX, item catalog.Item) error {
	key := item.TenantID + ":" + item.ID
	if _, ok := m.items[key]; !ok {
		return catalog.ErrNotFound
	}
	item.Barcodes = nil
	m.items[key] = item
	return nil
}

func (m *memRepo) AddBarcode(_ context.Context, _ db.DBTX, bc catalog.ItemBarcode) error {
	key := bc.TenantID + ":" + bc.Barcode
	if _, exists := m.barcodes[key]; exists {
		return catalog.ErrDuplicateBarcode
	}
	m.barcodes[key] = bc
	return nil
}

func (m *memRepo) GetItemByBarcode(_ context.Context, _ db.DBTX, tenantID, barcode string) (catalog.Item, error) {
	bc, ok := m.barcodes[tenantID+":"+barcode]
	if !ok {
		return catalog.Item{}, catalog.ErrNotFound
	}
	return m.GetItem(context.Background(), nil, tenantID, bc.ItemID)
}

func (m *memRepo) ListBarcodes(_ context.Context, _ db.DBTX, tenantID, itemID string) ([]string, error) {
	var codes []string
	for _, bc := range m.barcodes {
		if bc.TenantID == tenantID && bc.ItemID == itemID {
			codes = append(codes, bc.Barcode)
		}
	}
	sort.Strings(codes)
	return codes, nil
}

func (m *memRepo) DeleteBarcode(_ context.Context, _ db.DBTX, tenantID, barcode string) error {
	key := tenantID + ":" + barcode
	if _, ok := m.barcodes[key]; !ok {
		return catalog.ErrNotFound
	}
	delete(m.barcodes, key)
	return nil
}

func (m *memRepo) UpsertStoreItem(_ context.Context, _ db.DBTX, si catalog.StoreItem) error {
	m.storeItems[si.TenantID+":"+si.StoreID+":"+si.ItemID] = si
	return nil
}

func (m *memRepo) GetStoreItem(_ context.Context, _ db.DBTX, tenantID, storeID, itemID string) (catalog.StoreItem, error) {
	si, ok := m.storeItems[tenantID+":"+storeID+":"+itemID]
	if !ok {
		return catalog.StoreItem{}, catalog.ErrNotFound
	}
	return si, nil
}

func (m *memRepo) DeleteStoreItem(_ context.Context, _ db.DBTX, tenantID, storeID, itemID string) error {
	key := tenantID + ":" + storeID + ":" + itemID
	if _, ok := m.storeItems[key]; !ok {
		return catalog.ErrNotFound
	}
	delete(m.storeItems, key)
	return nil
}

type customWeightBarcodeParser struct {
	targetItemID string
}

func (p customWeightBarcodeParser) Parse(_ context.Context, code string) (pos.ScanResult, error) {
	// Example prefix "20" = weight-embedded barcode with 0.250 kg.
	if strings.HasPrefix(code, "20") {
		qty := pos.Quantity(250)
		return pos.ScanResult{
			ItemID:   p.targetItemID,
			Barcode:  code,
			Quantity: &qty,
		}, nil
	}
	return pos.ScanResult{}, catalog.ErrNotFound
}

type customMetalPriceResolver struct {
	ratePerGram int64
}

func (r customMetalPriceResolver) Resolve(_ context.Context, req pos.PriceRequest) (pos.Money, error) {
	// Unit price computed from quantity (in thousandths of grams) * ratePerGram / 1000.
	amount := (int64(req.Quantity) * r.ratePerGram) / pos.QuantityScale
	return pos.Money{Amount: amount, Currency: req.Item.CurrencyCode}, nil
}

func TestServiceRequiresTenantContext(t *testing.T) {
	svc := catalog.NewService(fakeTxManager{}, newMemRepo())
	if _, err := svc.CreateGroup(context.Background(), catalog.CreateGroupInput{Name: "G"}); !errors.Is(err, catalog.ErrMissingTenant) {
		t.Errorf("CreateGroup without tenant err = %v, want ErrMissingTenant", err)
	}
	if _, err := svc.SearchItems(context.Background(), catalog.ListItemsFilter{}); !errors.Is(err, catalog.ErrMissingTenant) {
		t.Errorf("SearchItems without tenant err = %v, want ErrMissingTenant", err)
	}
}

func TestServicePriceModesAndOverrides(t *testing.T) {
	repo := newMemRepo()
	fixedNow := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	svc := catalog.NewService(fakeTxManager{}, repo, catalog.WithClock(func() time.Time { return fixedNow }))

	ctx := pos.WithActor(context.Background(), pos.Actor{
		TenantID: "ten-1",
		StoreID:  "store-1",
	})

	// Fixed-price item without base_price fails.
	if _, err := svc.CreateItem(ctx, catalog.CreateItemInput{
		SKU:          "BAD-FIXED",
		Name:         "Missing Price",
		PriceMode:    pos.PriceModeFixed,
		CurrencyCode: "USD",
	}); !errors.Is(err, catalog.ErrPriceRequired) {
		t.Fatalf("fixed item without base_price err = %v, want ErrPriceRequired", err)
	}

	// Open-price item requires cashier override at resolution time.
	cable, err := svc.CreateItem(ctx, catalog.CreateItemInput{
		SKU:          "CABLE-CUT",
		Name:         "Cut-to-order Cable",
		Unit:         "m",
		PriceMode:    pos.PriceModeOpen,
		CurrencyCode: "USD",
	})
	if err != nil {
		t.Fatalf("CreateItem(open): %v", err)
	}
	if _, err := svc.ResolvePrice(ctx, cable.ID, pos.Quantity(pos.QuantityScale), nil); !errors.Is(err, catalog.ErrPriceRequired) {
		t.Errorf("open price with nil override err = %v, want ErrPriceRequired", err)
	}
	openPrice, err := svc.ResolvePrice(ctx, cable.ID, pos.Quantity(pos.QuantityScale), int64Ptr(1250))
	if err != nil {
		t.Fatalf("ResolvePrice(open): %v", err)
	}
	if openPrice.Amount != 1250 || openPrice.Currency != "USD" {
		t.Errorf("open price = %+v, want 1250 USD", openPrice)
	}

	// Computed-price item fails with default resolver.
	chain, err := svc.CreateItem(ctx, catalog.CreateItemInput{
		SKU:          "GOLD-CHAIN-22K",
		Name:         "22K Gold Chain",
		Unit:         "g",
		PriceMode:    pos.PriceModeComputed,
		CurrencyCode: "USD",
		Attributes:   pos.Attributes{"metal": "gold", "karat": "22"},
		Tracking:     pos.TrackingSerial,
	})
	if err != nil {
		t.Fatalf("CreateItem(computed): %v", err)
	}
	if _, err := svc.ResolvePrice(ctx, chain.ID, pos.Quantity(12450), nil); !errors.Is(err, catalog.ErrComputedPriceUnsupported) {
		t.Errorf("computed price with default resolver err = %v, want ErrComputedPriceUnsupported", err)
	}

	// Custom PriceResolver plugin resolves computed price.
	customSvc := catalog.NewService(
		fakeTxManager{},
		repo,
		catalog.WithPriceResolver(customMetalPriceResolver{ratePerGram: 8000}),
	)
	computed, err := customSvc.ResolvePrice(ctx, chain.ID, pos.Quantity(12500), nil)
	if err != nil {
		t.Fatalf("custom ResolvePrice: %v", err)
	}
	if computed.Amount != 100000 || computed.Currency != "USD" {
		t.Errorf("computed price = %+v, want 100000 USD", computed)
	}
}

func TestServiceCustomBarcodeParserAndVariants(t *testing.T) {
	repo := newMemRepo()
	ctx := pos.WithActor(context.Background(), pos.Actor{TenantID: "ten-1", StoreID: "store-1"})

	baseSvc := catalog.NewService(fakeTxManager{}, repo)
	grp, err := baseSvc.CreateGroup(ctx, catalog.CreateGroupInput{Name: "Deli Cheese"})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}

	cheese, err := baseSvc.CreateItem(ctx, catalog.CreateItemInput{
		GroupID:      grp.ID,
		SKU:          "CHEESE-CHEDDAR",
		Name:         "Aged Cheddar",
		Unit:         "kg",
		PriceMode:    pos.PriceModeFixed,
		BasePrice:    int64Ptr(1600),
		CurrencyCode: "usd",
		Attributes:   pos.Attributes{"origin": "vermont"},
	})
	if err != nil {
		t.Fatalf("CreateItem: %v", err)
	}
	if cheese.CurrencyCode != "USD" {
		t.Errorf("CurrencyCode = %q, want normalized USD", cheese.CurrencyCode)
	}

	// Inject custom weight-embedded BarcodeParser plugin.
	pluginSvc := catalog.NewService(
		fakeTxManager{},
		repo,
		catalog.WithBarcodeParser(customWeightBarcodeParser{targetItemID: cheese.ID}),
	)
	found, scan, err := pluginSvc.LookupBarcode(ctx, "2000123002509")
	if err != nil {
		t.Fatalf("LookupBarcode(plugin): %v", err)
	}
	if found.ID != cheese.ID {
		t.Errorf("found ID = %s, want %s", found.ID, cheese.ID)
	}
	if scan.Quantity == nil || *scan.Quantity != 250 {
		t.Errorf("scan.Quantity = %v, want 250 (0.250 kg)", scan.Quantity)
	}

	// Partial update preserves untouched fields and enforces price mode rules.
	newName := "Sharp Aged Cheddar"
	updated, err := baseSvc.UpdateItem(ctx, cheese.ID, catalog.UpdateItemInput{
		Name:       &newName,
		Attributes: pos.Attributes{"origin": "vermont", "aged_months": 24},
	})
	if err != nil {
		t.Fatalf("UpdateItem: %v", err)
	}
	if updated.Name != newName || updated.GroupID != grp.ID || updated.Attributes["aged_months"] != 24 {
		t.Errorf("UpdateItem = %+v", updated)
	}
	if _, err := baseSvc.UpdateItem(ctx, cheese.ID, catalog.UpdateItemInput{
		ClearBasePrice: true,
	}); !errors.Is(err, catalog.ErrPriceRequired) {
		t.Errorf("clearing base_price on fixed item err = %v, want ErrPriceRequired", err)
	}
}
