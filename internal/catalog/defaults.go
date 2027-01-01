package catalog

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/handysof/openpos/pkg/pos"
)

// DefaultBarcodeParser resolves scanned codes by exact match against item_barcodes.
type DefaultBarcodeParser struct {
	tx   TxManager
	repo Repository
}

var _ pos.BarcodeParser = (*DefaultBarcodeParser)(nil)

// NewDefaultBarcodeParser returns the built-in exact-match BarcodeParser.
func NewDefaultBarcodeParser(tx TxManager, repo Repository) *DefaultBarcodeParser {
	return &DefaultBarcodeParser{tx: tx, repo: repo}
}

// Parse looks up code in item_barcodes for the tenant in ctx.
func (p *DefaultBarcodeParser) Parse(ctx context.Context, code string) (pos.ScanResult, error) {
	actor, err := requireTenant(ctx)
	if err != nil {
		return pos.ScanResult{}, err
	}
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return pos.ScanResult{}, fmt.Errorf("%w: barcode is required", ErrInvalidInput)
	}

	item, err := p.repo.GetItemByBarcode(ctx, p.tx.DB(), actor.TenantID, trimmed)
	if err != nil {
		return pos.ScanResult{}, err
	}

	return pos.ScanResult{
		ItemID:  item.ID,
		Barcode: trimmed,
	}, nil
}

// DefaultPriceResolver resolves unit prices using store overrides, item base
// prices, and open-price cashier overrides.
type DefaultPriceResolver struct {
	tx   TxManager
	repo Repository
}

var _ pos.PriceResolver = (*DefaultPriceResolver)(nil)

// NewDefaultPriceResolver returns the built-in PriceResolver.
func NewDefaultPriceResolver(tx TxManager, repo Repository) *DefaultPriceResolver {
	return &DefaultPriceResolver{tx: tx, repo: repo}
}

// Resolve determines the unit price for req.Item in req.StoreID:
//   - If a store_items row marks the item unavailable, returns ErrItemUnavailable.
//   - PriceModeFixed: store price_override -> item base_price.
//   - PriceModeOpen: requires req.OverridePrice (>= 0).
//   - PriceModeComputed: returns ErrComputedPriceUnsupported (requires a plugin).
func (r *DefaultPriceResolver) Resolve(ctx context.Context, req pos.PriceRequest) (pos.Money, error) {
	tenantID := req.TenantID
	if tenantID == "" {
		if actor, ok := pos.ActorFromContext(ctx); ok {
			tenantID = actor.TenantID
		}
	}
	if tenantID == "" {
		return pos.Money{}, ErrMissingTenant
	}

	var storeOverride *int64
	if req.StoreID != "" && r.repo != nil && r.tx != nil {
		si, err := r.repo.GetStoreItem(ctx, r.tx.DB(), tenantID, req.StoreID, req.Item.ID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return pos.Money{}, err
		}
		if err == nil {
			if !si.Available {
				return pos.Money{}, ErrItemUnavailable
			}
			storeOverride = si.PriceOverride
		}
	}

	switch req.Item.PriceMode {
	case pos.PriceModeFixed:
		if storeOverride != nil {
			return pos.Money{Amount: *storeOverride, Currency: req.Item.CurrencyCode}, nil
		}
		if req.Item.BasePrice != nil {
			return pos.Money{Amount: *req.Item.BasePrice, Currency: req.Item.CurrencyCode}, nil
		}
		return pos.Money{}, fmt.Errorf("%w: fixed-price item %s has no base price", ErrPriceRequired, req.Item.SKU)

	case pos.PriceModeOpen:
		if req.OverridePrice == nil || *req.OverridePrice < 0 {
			return pos.Money{}, fmt.Errorf("%w: open-price item %s requires a non-negative override price", ErrPriceRequired, req.Item.SKU)
		}
		return pos.Money{Amount: *req.OverridePrice, Currency: req.Item.CurrencyCode}, nil

	case pos.PriceModeComputed:
		return pos.Money{}, ErrComputedPriceUnsupported

	default:
		return pos.Money{}, fmt.Errorf("%w: unknown price_mode %q", ErrInvalidInput, req.Item.PriceMode)
	}
}
