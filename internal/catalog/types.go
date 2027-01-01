package catalog

import (
	"errors"
	"maps"
	"time"

	"github.com/handysof/openpos/pkg/pos"
)

var (
	ErrNotFound                 = errors.New("catalog: not found")
	ErrDuplicateSKU             = errors.New("catalog: duplicate sku")
	ErrDuplicateBarcode         = errors.New("catalog: duplicate barcode")
	ErrInvalidInput             = errors.New("catalog: invalid input")
	ErrMissingTenant            = errors.New("catalog: missing tenant in context")
	ErrPriceRequired            = errors.New("catalog: price is required")
	ErrItemUnavailable          = errors.New("catalog: item is unavailable in this store")
	ErrComputedPriceUnsupported = errors.New("catalog: computed price requires a PriceResolver plugin")
)

// ItemGroup groups variant items (e.g. size x colour, karat x weight band).
type ItemGroup struct {
	ID          string    `json:"id"`
	TenantID    string    `json:"tenant_id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Item is a generic catalog entry that can be placed on a receipt.
type Item struct {
	ID           string           `json:"id"`
	TenantID     string           `json:"tenant_id"`
	GroupID      string           `json:"group_id,omitempty"`
	SKU          string           `json:"sku"`
	Name         string           `json:"name"`
	Unit         string           `json:"unit"`
	PriceMode    pos.PriceMode    `json:"price_mode"`
	BasePrice    *int64           `json:"base_price,omitempty"`
	CurrencyCode string           `json:"currency_code"`
	TaxClass     string           `json:"tax_class,omitempty"`
	Attributes   pos.Attributes   `json:"attributes,omitempty"`
	Tracking     pos.TrackingMode `json:"tracking"`
	Stocked      bool             `json:"stocked"`
	Active       bool             `json:"active"`
	Barcodes     []string         `json:"barcodes,omitempty"`
	CreatedAt    time.Time        `json:"created_at"`
	UpdatedAt    time.Time        `json:"updated_at"`
}

// ToPOSItem converts a catalog Item into the public plugin-facing pos.Item.
func (i Item) ToPOSItem() pos.Item {
	var basePrice *int64
	if i.BasePrice != nil {
		v := *i.BasePrice
		basePrice = &v
	}
	var attrs pos.Attributes
	if i.Attributes != nil {
		attrs = make(pos.Attributes, len(i.Attributes))
		maps.Copy(attrs, i.Attributes)
	}
	return pos.Item{
		ID:           i.ID,
		TenantID:     i.TenantID,
		GroupID:      i.GroupID,
		SKU:          i.SKU,
		Name:         i.Name,
		Unit:         i.Unit,
		PriceMode:    i.PriceMode,
		BasePrice:    basePrice,
		CurrencyCode: i.CurrencyCode,
		TaxClass:     i.TaxClass,
		Attributes:   attrs,
		Tracking:     i.Tracking,
		Stocked:      i.Stocked,
		Active:       i.Active,
	}
}

// ItemBarcode links a scannable barcode string to an Item within a tenant.
type ItemBarcode struct {
	ID        string    `json:"id"`
	TenantID  string    `json:"tenant_id"`
	ItemID    string    `json:"item_id"`
	Barcode   string    `json:"barcode"`
	CreatedAt time.Time `json:"created_at"`
}

// StoreItem holds per-store price and availability overrides for an Item.
type StoreItem struct {
	TenantID      string    `json:"tenant_id"`
	StoreID       string    `json:"store_id"`
	ItemID        string    `json:"item_id"`
	PriceOverride *int64    `json:"price_override,omitempty"`
	Available     bool      `json:"available"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// CreateGroupInput holds the fields required to create an ItemGroup.
type CreateGroupInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// CreateItemInput holds the fields required to create a catalog Item.
type CreateItemInput struct {
	GroupID      string           `json:"group_id"`
	SKU          string           `json:"sku"`
	Name         string           `json:"name"`
	Unit         string           `json:"unit"`
	PriceMode    pos.PriceMode    `json:"price_mode"`
	BasePrice    *int64           `json:"base_price"`
	CurrencyCode string           `json:"currency_code"`
	TaxClass     string           `json:"tax_class"`
	Attributes   pos.Attributes   `json:"attributes"`
	Tracking     pos.TrackingMode `json:"tracking"`
	Stocked      bool             `json:"stocked"`
	Barcodes     []string         `json:"barcodes"`
}

// UpdateItemInput holds partial update fields for an existing Item.
// Nil pointer fields are left unchanged.
type UpdateItemInput struct {
	GroupID        *string           `json:"group_id"`
	Name           *string           `json:"name"`
	Unit           *string           `json:"unit"`
	PriceMode      *pos.PriceMode    `json:"price_mode"`
	BasePrice      *int64            `json:"base_price"`
	ClearBasePrice bool              `json:"clear_base_price"`
	TaxClass       *string           `json:"tax_class"`
	Attributes     pos.Attributes    `json:"attributes"`
	Tracking       *pos.TrackingMode `json:"tracking"`
	Stocked        *bool             `json:"stocked"`
	Active         *bool             `json:"active"`
}

// SetStoreItemInput configures a store-level price override or availability flag.
type SetStoreItemInput struct {
	StoreID       string `json:"store_id"`
	ItemID        string `json:"item_id"`
	PriceOverride *int64 `json:"price_override"`
	Available     bool   `json:"available"`
}

// ListItemsFilter scopes catalog item queries.
type ListItemsFilter struct {
	Query      string
	GroupID    string
	ActiveOnly bool
	Limit      int
	Offset     int
}
