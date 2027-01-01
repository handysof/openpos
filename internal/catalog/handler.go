package catalog

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/handysof/openpos/internal/httpx"
	"github.com/handysof/openpos/pkg/pos"
)

// Handler exposes HTTP endpoints for the product catalog domain.
type Handler struct {
	svc             *Service
	defaultCurrency string
}

// NewHandler creates a catalog HTTP handler backed by svc.
func NewHandler(svc *Service, defaultCurrency string) *Handler {
	return &Handler{
		svc:             svc,
		defaultCurrency: defaultCurrency,
	}
}

type listItemsResponse struct {
	Items []Item          `json:"items"`
	Scan  *pos.ScanResult `json:"scan,omitempty"`
}

// ListOrLookupItems handles GET /api/v1/items?query=&barcode=.
func (h *Handler) ListOrLookupItems(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	if barcode := strings.TrimSpace(q.Get("barcode")); barcode != "" {
		item, scan, err := h.svc.LookupBarcode(r.Context(), barcode)
		if err != nil {
			writeCatalogError(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, listItemsResponse{
			Items: []Item{item},
			Scan:  &scan,
		})
		return
	}

	filter := ListItemsFilter{
		Query:   q.Get("query"),
		GroupID: strings.TrimSpace(q.Get("group_id")),
	}
	if rawActive := strings.TrimSpace(q.Get("active")); rawActive != "" {
		active, err := strconv.ParseBool(rawActive)
		if err != nil {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_query", "active must be a boolean")
			return
		}
		filter.ActiveOnly = active
	}
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		limit, err := strconv.Atoi(rawLimit)
		if err != nil || limit < 0 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_query", "limit must be a non-negative integer")
			return
		}
		filter.Limit = limit
	}
	if rawOffset := strings.TrimSpace(q.Get("offset")); rawOffset != "" {
		offset, err := strconv.Atoi(rawOffset)
		if err != nil || offset < 0 {
			httpx.WriteError(w, http.StatusBadRequest, "invalid_query", "offset must be a non-negative integer")
			return
		}
		filter.Offset = offset
	}

	items, err := h.svc.SearchItems(r.Context(), filter)
	if err != nil {
		writeCatalogError(w, err)
		return
	}
	if items == nil {
		items = []Item{}
	}
	httpx.WriteJSON(w, http.StatusOK, listItemsResponse{Items: items})
}

// CreateItem handles POST /api/v1/items.
func (h *Handler) CreateItem(w http.ResponseWriter, r *http.Request) {
	var in CreateItemInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if strings.TrimSpace(in.CurrencyCode) == "" && h.defaultCurrency != "" {
		in.CurrencyCode = h.defaultCurrency
	}

	item, err := h.svc.CreateItem(r.Context(), in)
	if err != nil {
		writeCatalogError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, item)
}

// GetItem handles GET /api/v1/items/{id}.
func (h *Handler) GetItem(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	item, err := h.svc.GetItem(r.Context(), id)
	if err != nil {
		writeCatalogError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, item)
}

// UpdateItem handles PATCH /api/v1/items/{id}.
func (h *Handler) UpdateItem(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var in UpdateItemInput
	if err := httpx.DecodeJSON(w, r, &in); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}

	item, err := h.svc.UpdateItem(r.Context(), id, in)
	if err != nil {
		writeCatalogError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, item)
}

func writeCatalogError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, ErrDuplicateSKU), errors.Is(err, ErrDuplicateBarcode):
		httpx.WriteError(w, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, ErrInvalidInput), errors.Is(err, ErrPriceRequired), errors.Is(err, ErrMissingTenant):
		httpx.WriteError(w, http.StatusBadRequest, "bad_request", err.Error())
	case errors.Is(err, ErrItemUnavailable), errors.Is(err, ErrComputedPriceUnsupported):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "unprocessable_entity", err.Error())
	default:
		httpx.WriteError(w, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}
