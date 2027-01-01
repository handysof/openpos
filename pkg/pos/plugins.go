package pos

import "context"

// PriceRequest carries the inputs needed to resolve a unit price for an item.
type PriceRequest struct {
	TenantID      string
	StoreID       string
	Item          Item
	Quantity      Quantity
	OverridePrice *int64 // optional cashier-entered minor units for open-price items
}

// PriceResolver resolves a unit price for a catalog item.
// The default implementation resolves store overrides and base prices;
// custom plugins can compute dynamic prices (e.g. weight x daily metal rate).
type PriceResolver interface {
	Resolve(ctx context.Context, req PriceRequest) (Money, error)
}

// ScanResult is the parsed outcome of a scanned barcode.
type ScanResult struct {
	ItemID   string    `json:"item_id"`
	Barcode  string    `json:"barcode"`
	Quantity *Quantity `json:"quantity,omitempty"`
	Price    *Money    `json:"price,omitempty"`
}

// BarcodeParser turns a scanned code into an item reference and optional
// quantity or price (e.g. weight-embedded grocery barcodes).
type BarcodeParser interface {
	Parse(ctx context.Context, code string) (ScanResult, error)
}
