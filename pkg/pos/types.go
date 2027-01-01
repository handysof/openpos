package pos

// QuantityScale is the fixed-point multiplier for Quantity (thousandths: 1.000 = 1000).
const QuantityScale int64 = 1000

// Quantity is a fixed-point decimal stored as integer thousandths (no floats).
type Quantity int64

// Money represents an exact monetary amount in integer minor units (e.g. cents)
// paired with an ISO-4217 currency code (no floats).
type Money struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

// PriceMode controls how a catalog item's unit price is determined.
type PriceMode string

const (
	// PriceModeFixed uses the item's stored price (or store-level override).
	PriceModeFixed PriceMode = "fixed"
	// PriceModeOpen requires the cashier to enter the unit price at sale time.
	PriceModeOpen PriceMode = "open"
	// PriceModeComputed delegates price calculation to a PriceResolver plugin.
	PriceModeComputed PriceMode = "computed"
)

// Valid reports whether m is a supported PriceMode.
func (m PriceMode) Valid() bool {
	switch m {
	case PriceModeFixed, PriceModeOpen, PriceModeComputed:
		return true
	default:
		return false
	}
}

// TrackingMode controls whether individual units of an item are tracked by serial.
type TrackingMode string

const (
	TrackingNone   TrackingMode = "none"
	TrackingSerial TrackingMode = "serial"
)

// Valid reports whether m is a supported TrackingMode.
func (m TrackingMode) Valid() bool {
	switch m {
	case TrackingNone, TrackingSerial:
		return true
	default:
		return false
	}
}

// Attributes holds free-form item metadata stored as JSON (e.g. size/colour,
// metal/karat/weight_g, modifiers) without industry-specific core columns.
type Attributes map[string]any

// Item is the public plugin-facing representation of a catalog item.
type Item struct {
	ID           string       `json:"id"`
	TenantID     string       `json:"tenant_id"`
	GroupID      string       `json:"group_id,omitempty"`
	SKU          string       `json:"sku"`
	Name         string       `json:"name"`
	Unit         string       `json:"unit"`
	PriceMode    PriceMode    `json:"price_mode"`
	BasePrice    *int64       `json:"base_price,omitempty"`
	CurrencyCode string       `json:"currency_code"`
	TaxClass     string       `json:"tax_class,omitempty"`
	Attributes   Attributes   `json:"attributes,omitempty"`
	Tracking     TrackingMode `json:"tracking"`
	Stocked      bool         `json:"stocked"`
	Active       bool         `json:"active"`
}
