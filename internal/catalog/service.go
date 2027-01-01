package catalog

import (
	"context"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/handysof/openpos/internal/db"
	"github.com/handysof/openpos/internal/money"
	"github.com/handysof/openpos/pkg/pos"
)

// Option configures a Service.
type Option func(*Service)

// WithPriceResolver overrides the default PriceResolver plugin.
func WithPriceResolver(r pos.PriceResolver) Option {
	return func(s *Service) {
		if r != nil {
			s.priceResolver = r
		}
	}
}

// WithBarcodeParser overrides the default BarcodeParser plugin.
func WithBarcodeParser(p pos.BarcodeParser) Option {
	return func(s *Service) {
		if p != nil {
			s.barcodeParser = p
		}
	}
}

// WithClock overrides the clock used for timestamps (useful in tests).
func WithClock(now func() time.Time) Option {
	return func(s *Service) {
		if now != nil {
			s.now = now
		}
	}
}

// Service implements product catalog business rules and coordinates
// repositories and plugins without depending on *sql.DB.
type Service struct {
	tx            TxManager
	repo          Repository
	priceResolver pos.PriceResolver
	barcodeParser pos.BarcodeParser
	now           func() time.Time
}

// NewService constructs a catalog Service with default barcode and price plugins.
func NewService(tx TxManager, repo Repository, opts ...Option) *Service {
	s := &Service{
		tx:            tx,
		repo:          repo,
		priceResolver: NewDefaultPriceResolver(tx, repo),
		barcodeParser: NewDefaultBarcodeParser(tx, repo),
		now:           func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

func requireTenant(ctx context.Context) (pos.Actor, error) {
	actor, ok := pos.ActorFromContext(ctx)
	if !ok || strings.TrimSpace(actor.TenantID) == "" {
		return pos.Actor{}, ErrMissingTenant
	}
	return actor, nil
}

// CreateGroup creates a variant item group for the current tenant.
func (s *Service) CreateGroup(ctx context.Context, in CreateGroupInput) (ItemGroup, error) {
	actor, err := requireTenant(ctx)
	if err != nil {
		return ItemGroup{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return ItemGroup{}, fmt.Errorf("%w: group name is required", ErrInvalidInput)
	}

	now := s.now().UTC()
	group := ItemGroup{
		ID:          uuid.NewV7().String(),
		TenantID:    actor.TenantID,
		Name:        name,
		Description: strings.TrimSpace(in.Description),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.repo.CreateGroup(ctx, s.tx.DB(), group); err != nil {
		return ItemGroup{}, err
	}
	return group, nil
}

// GetGroup retrieves an item group by ID for the current tenant.
func (s *Service) GetGroup(ctx context.Context, id string) (ItemGroup, error) {
	actor, err := requireTenant(ctx)
	if err != nil {
		return ItemGroup{}, err
	}
	if strings.TrimSpace(id) == "" {
		return ItemGroup{}, fmt.Errorf("%w: group id is required", ErrInvalidInput)
	}
	return s.repo.GetGroup(ctx, s.tx.DB(), actor.TenantID, id)
}

// ListGroups returns all item groups for the current tenant.
func (s *Service) ListGroups(ctx context.Context) ([]ItemGroup, error) {
	actor, err := requireTenant(ctx)
	if err != nil {
		return nil, err
	}
	return s.repo.ListGroups(ctx, s.tx.DB(), actor.TenantID)
}

// CreateItem validates and creates a catalog item along with any initial
// barcodes inside a single transaction.
func (s *Service) CreateItem(ctx context.Context, in CreateItemInput) (Item, error) {
	actor, err := requireTenant(ctx)
	if err != nil {
		return Item{}, err
	}

	sku := strings.TrimSpace(in.SKU)
	name := strings.TrimSpace(in.Name)
	if sku == "" {
		return Item{}, fmt.Errorf("%w: sku is required", ErrInvalidInput)
	}
	if name == "" {
		return Item{}, fmt.Errorf("%w: name is required", ErrInvalidInput)
	}

	unit := strings.TrimSpace(in.Unit)
	if unit == "" {
		unit = "each"
	}

	priceMode := in.PriceMode
	if priceMode == "" {
		priceMode = pos.PriceModeFixed
	}
	if !priceMode.Valid() {
		return Item{}, fmt.Errorf("%w: invalid price_mode %q", ErrInvalidInput, priceMode)
	}
	if err := validatePrice(priceMode, in.BasePrice); err != nil {
		return Item{}, err
	}

	cur, err := money.NewCurrency(strings.TrimSpace(in.CurrencyCode), 2)
	if err != nil {
		return Item{}, fmt.Errorf("%w: invalid currency_code %q: %v", ErrInvalidInput, in.CurrencyCode, err)
	}

	tracking := in.Tracking
	if tracking == "" {
		tracking = pos.TrackingNone
	}
	if !tracking.Valid() {
		return Item{}, fmt.Errorf("%w: invalid tracking %q", ErrInvalidInput, tracking)
	}

	barcodes, err := normalizeBarcodes(in.Barcodes)
	if err != nil {
		return Item{}, err
	}

	now := s.now().UTC()
	item := Item{
		ID:           uuid.NewV7().String(),
		TenantID:     actor.TenantID,
		GroupID:      strings.TrimSpace(in.GroupID),
		SKU:          sku,
		Name:         name,
		Unit:         unit,
		PriceMode:    priceMode,
		BasePrice:    cloneInt64Ptr(in.BasePrice),
		CurrencyCode: cur.Code,
		TaxClass:     strings.TrimSpace(in.TaxClass),
		Attributes:   in.Attributes,
		Tracking:     tracking,
		Stocked:      in.Stocked,
		Active:       true,
		Barcodes:     barcodes,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	err = s.tx.WithTx(ctx, func(ctx context.Context, tx db.DBTX) error {
		if item.GroupID != "" {
			if _, err := s.repo.GetGroup(ctx, tx, actor.TenantID, item.GroupID); err != nil {
				return fmt.Errorf("group %s: %w", item.GroupID, err)
			}
		}
		if err := s.repo.CreateItem(ctx, tx, item); err != nil {
			return err
		}
		for _, code := range barcodes {
			bc := ItemBarcode{
				ID:        uuid.NewV7().String(),
				TenantID:  actor.TenantID,
				ItemID:    item.ID,
				Barcode:   code,
				CreatedAt: now,
			}
			if err := s.repo.AddBarcode(ctx, tx, bc); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return Item{}, err
	}

	return item, nil
}

// GetItem fetches an item by ID along with its barcodes.
func (s *Service) GetItem(ctx context.Context, id string) (Item, error) {
	actor, err := requireTenant(ctx)
	if err != nil {
		return Item{}, err
	}
	if strings.TrimSpace(id) == "" {
		return Item{}, fmt.Errorf("%w: item id is required", ErrInvalidInput)
	}
	item, err := s.repo.GetItem(ctx, s.tx.DB(), actor.TenantID, id)
	if err != nil {
		return Item{}, err
	}
	barcodes, err := s.repo.ListBarcodes(ctx, s.tx.DB(), actor.TenantID, item.ID)
	if err != nil {
		return Item{}, err
	}
	item.Barcodes = barcodes
	return item, nil
}

// GetItemBySKU fetches an item by SKU along with its barcodes.
func (s *Service) GetItemBySKU(ctx context.Context, sku string) (Item, error) {
	actor, err := requireTenant(ctx)
	if err != nil {
		return Item{}, err
	}
	trimmed := strings.TrimSpace(sku)
	if trimmed == "" {
		return Item{}, fmt.Errorf("%w: sku is required", ErrInvalidInput)
	}
	item, err := s.repo.GetItemBySKU(ctx, s.tx.DB(), actor.TenantID, trimmed)
	if err != nil {
		return Item{}, err
	}
	barcodes, err := s.repo.ListBarcodes(ctx, s.tx.DB(), actor.TenantID, item.ID)
	if err != nil {
		return Item{}, err
	}
	item.Barcodes = barcodes
	return item, nil
}

// LookupBarcode parses a scanned barcode using the configured BarcodeParser
// plugin and loads the matching Item.
func (s *Service) LookupBarcode(ctx context.Context, code string) (Item, pos.ScanResult, error) {
	if _, err := requireTenant(ctx); err != nil {
		return Item{}, pos.ScanResult{}, err
	}
	scan, err := s.barcodeParser.Parse(ctx, code)
	if err != nil {
		return Item{}, pos.ScanResult{}, err
	}
	item, err := s.GetItem(ctx, scan.ItemID)
	if err != nil {
		return Item{}, pos.ScanResult{}, err
	}
	return item, scan, nil
}

// SearchItems lists catalog items matching filter for the current tenant.
func (s *Service) SearchItems(ctx context.Context, filter ListItemsFilter) ([]Item, error) {
	actor, err := requireTenant(ctx)
	if err != nil {
		return nil, err
	}
	items, err := s.repo.ListItems(ctx, s.tx.DB(), actor.TenantID, filter)
	if err != nil {
		return nil, err
	}
	for i := range items {
		barcodes, err := s.repo.ListBarcodes(ctx, s.tx.DB(), actor.TenantID, items[i].ID)
		if err != nil {
			return nil, err
		}
		items[i].Barcodes = barcodes
	}
	return items, nil
}

// UpdateItem applies partial updates to an existing catalog item.
func (s *Service) UpdateItem(ctx context.Context, id string, in UpdateItemInput) (Item, error) {
	actor, err := requireTenant(ctx)
	if err != nil {
		return Item{}, err
	}
	if strings.TrimSpace(id) == "" {
		return Item{}, fmt.Errorf("%w: item id is required", ErrInvalidInput)
	}

	var updated Item
	err = s.tx.WithTx(ctx, func(ctx context.Context, tx db.DBTX) error {
		item, err := s.repo.GetItem(ctx, tx, actor.TenantID, id)
		if err != nil {
			return err
		}

		if in.GroupID != nil {
			gid := strings.TrimSpace(*in.GroupID)
			if gid != "" {
				if _, err := s.repo.GetGroup(ctx, tx, actor.TenantID, gid); err != nil {
					return fmt.Errorf("group %s: %w", gid, err)
				}
			}
			item.GroupID = gid
		}
		if in.Name != nil {
			name := strings.TrimSpace(*in.Name)
			if name == "" {
				return fmt.Errorf("%w: name cannot be empty", ErrInvalidInput)
			}
			item.Name = name
		}
		if in.Unit != nil {
			unit := strings.TrimSpace(*in.Unit)
			if unit == "" {
				return fmt.Errorf("%w: unit cannot be empty", ErrInvalidInput)
			}
			item.Unit = unit
		}
		if in.PriceMode != nil {
			if !in.PriceMode.Valid() {
				return fmt.Errorf("%w: invalid price_mode %q", ErrInvalidInput, *in.PriceMode)
			}
			item.PriceMode = *in.PriceMode
		}
		if in.ClearBasePrice {
			item.BasePrice = nil
		} else if in.BasePrice != nil {
			item.BasePrice = cloneInt64Ptr(in.BasePrice)
		}
		if err := validatePrice(item.PriceMode, item.BasePrice); err != nil {
			return err
		}
		if in.TaxClass != nil {
			item.TaxClass = strings.TrimSpace(*in.TaxClass)
		}
		if in.Attributes != nil {
			item.Attributes = in.Attributes
		}
		if in.Tracking != nil {
			if !in.Tracking.Valid() {
				return fmt.Errorf("%w: invalid tracking %q", ErrInvalidInput, *in.Tracking)
			}
			item.Tracking = *in.Tracking
		}
		if in.Stocked != nil {
			item.Stocked = *in.Stocked
		}
		if in.Active != nil {
			item.Active = *in.Active
		}
		item.UpdatedAt = s.now().UTC()

		if err := s.repo.UpdateItem(ctx, tx, item); err != nil {
			return err
		}
		barcodes, err := s.repo.ListBarcodes(ctx, tx, actor.TenantID, item.ID)
		if err != nil {
			return err
		}
		item.Barcodes = barcodes
		updated = item
		return nil
	})
	if err != nil {
		return Item{}, err
	}
	return updated, nil
}

// AddBarcode attaches a barcode to an existing item.
func (s *Service) AddBarcode(ctx context.Context, itemID, barcode string) (ItemBarcode, error) {
	actor, err := requireTenant(ctx)
	if err != nil {
		return ItemBarcode{}, err
	}
	trimmed := strings.TrimSpace(barcode)
	if strings.TrimSpace(itemID) == "" || trimmed == "" {
		return ItemBarcode{}, fmt.Errorf("%w: item_id and barcode are required", ErrInvalidInput)
	}
	if _, err := s.repo.GetItem(ctx, s.tx.DB(), actor.TenantID, itemID); err != nil {
		return ItemBarcode{}, err
	}
	bc := ItemBarcode{
		ID:        uuid.NewV7().String(),
		TenantID:  actor.TenantID,
		ItemID:    itemID,
		Barcode:   trimmed,
		CreatedAt: s.now().UTC(),
	}
	if err := s.repo.AddBarcode(ctx, s.tx.DB(), bc); err != nil {
		return ItemBarcode{}, err
	}
	return bc, nil
}

// RemoveBarcode detaches a barcode for the current tenant.
func (s *Service) RemoveBarcode(ctx context.Context, barcode string) error {
	actor, err := requireTenant(ctx)
	if err != nil {
		return err
	}
	trimmed := strings.TrimSpace(barcode)
	if trimmed == "" {
		return fmt.Errorf("%w: barcode is required", ErrInvalidInput)
	}
	return s.repo.DeleteBarcode(ctx, s.tx.DB(), actor.TenantID, trimmed)
}

// SetStoreItem creates or updates a per-store price override and availability
// setting for an item. If in.StoreID is empty, the actor's StoreID is used.
func (s *Service) SetStoreItem(ctx context.Context, in SetStoreItemInput) (StoreItem, error) {
	actor, err := requireTenant(ctx)
	if err != nil {
		return StoreItem{}, err
	}
	storeID := strings.TrimSpace(in.StoreID)
	if storeID == "" {
		storeID = actor.StoreID
	}
	if storeID == "" || strings.TrimSpace(in.ItemID) == "" {
		return StoreItem{}, fmt.Errorf("%w: store_id and item_id are required", ErrInvalidInput)
	}
	if in.PriceOverride != nil && *in.PriceOverride < 0 {
		return StoreItem{}, fmt.Errorf("%w: price_override must be non-negative", ErrInvalidInput)
	}
	if _, err := s.repo.GetItem(ctx, s.tx.DB(), actor.TenantID, in.ItemID); err != nil {
		return StoreItem{}, err
	}

	now := s.now().UTC()
	si := StoreItem{
		TenantID:      actor.TenantID,
		StoreID:       storeID,
		ItemID:        in.ItemID,
		PriceOverride: cloneInt64Ptr(in.PriceOverride),
		Available:     in.Available,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	if err := s.repo.UpsertStoreItem(ctx, s.tx.DB(), si); err != nil {
		return StoreItem{}, err
	}
	return si, nil
}

// GetStoreItem fetches a per-store override for an item.
func (s *Service) GetStoreItem(ctx context.Context, storeID, itemID string) (StoreItem, error) {
	actor, err := requireTenant(ctx)
	if err != nil {
		return StoreItem{}, err
	}
	if strings.TrimSpace(storeID) == "" {
		storeID = actor.StoreID
	}
	if storeID == "" || strings.TrimSpace(itemID) == "" {
		return StoreItem{}, fmt.Errorf("%w: store_id and item_id are required", ErrInvalidInput)
	}
	return s.repo.GetStoreItem(ctx, s.tx.DB(), actor.TenantID, storeID, itemID)
}

// ResolvePrice resolves the unit price for itemID using the configured
// PriceResolver plugin and the actor's TenantID and StoreID.
func (s *Service) ResolvePrice(ctx context.Context, itemID string, qty pos.Quantity, overridePrice *int64) (pos.Money, error) {
	actor, err := requireTenant(ctx)
	if err != nil {
		return pos.Money{}, err
	}
	item, err := s.GetItem(ctx, itemID)
	if err != nil {
		return pos.Money{}, err
	}
	return s.priceResolver.Resolve(ctx, pos.PriceRequest{
		TenantID:      actor.TenantID,
		StoreID:       actor.StoreID,
		Item:          item.ToPOSItem(),
		Quantity:      qty,
		OverridePrice: overridePrice,
	})
}

func validatePrice(mode pos.PriceMode, basePrice *int64) error {
	if basePrice != nil && *basePrice < 0 {
		return fmt.Errorf("%w: base_price must be non-negative", ErrInvalidInput)
	}
	if mode == pos.PriceModeFixed && basePrice == nil {
		return fmt.Errorf("%w: base_price is required for fixed price_mode", ErrPriceRequired)
	}
	return nil
}

func normalizeBarcodes(codes []string) ([]string, error) {
	if len(codes) == 0 {
		return nil, nil
	}
	seen := make(map[string]struct{}, len(codes))
	out := make([]string, 0, len(codes))
	for _, raw := range codes {
		code := strings.TrimSpace(raw)
		if code == "" {
			return nil, fmt.Errorf("%w: barcode cannot be empty", ErrInvalidInput)
		}
		if _, dup := seen[code]; dup {
			return nil, fmt.Errorf("%w: %s", ErrDuplicateBarcode, code)
		}
		seen[code] = struct{}{}
		out = append(out, code)
	}
	return out, nil
}

func cloneInt64Ptr(v *int64) *int64 {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}
