package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/OpenNSW/core/database"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/handysof/openpos/internal/db"
	"github.com/handysof/openpos/pkg/pos"
)

// TxManager abstracts database connection access and transaction boundaries so
// services never depend directly on *sql.DB.
type TxManager interface {
	DB() db.DBTX
	WithTx(ctx context.Context, fn func(ctx context.Context, tx db.DBTX) error) error
}

type sqlTxManager struct {
	sqlDB *sql.DB
}

// NewSQLTxManager returns a TxManager backed by *sql.DB and db.WithTx.
func NewSQLTxManager(sqlDB *sql.DB) TxManager {
	return &sqlTxManager{sqlDB: sqlDB}
}

func (m *sqlTxManager) DB() db.DBTX {
	return m.sqlDB
}

func (m *sqlTxManager) WithTx(ctx context.Context, fn func(ctx context.Context, tx db.DBTX) error) error {
	return db.WithTx(ctx, m.sqlDB, func(ctx context.Context, tx *sql.Tx) error {
		return fn(ctx, tx)
	})
}

// Repository defines persistence operations for the product catalog.
// Every method accepts db.DBTX so services own transaction boundaries.
type Repository interface {
	CreateGroup(ctx context.Context, q db.DBTX, g ItemGroup) error
	GetGroup(ctx context.Context, q db.DBTX, tenantID, id string) (ItemGroup, error)
	ListGroups(ctx context.Context, q db.DBTX, tenantID string) ([]ItemGroup, error)

	CreateItem(ctx context.Context, q db.DBTX, item Item) error
	GetItem(ctx context.Context, q db.DBTX, tenantID, id string) (Item, error)
	GetItemBySKU(ctx context.Context, q db.DBTX, tenantID, sku string) (Item, error)
	ListItems(ctx context.Context, q db.DBTX, tenantID string, filter ListItemsFilter) ([]Item, error)
	UpdateItem(ctx context.Context, q db.DBTX, item Item) error

	AddBarcode(ctx context.Context, q db.DBTX, bc ItemBarcode) error
	GetItemByBarcode(ctx context.Context, q db.DBTX, tenantID, barcode string) (Item, error)
	ListBarcodes(ctx context.Context, q db.DBTX, tenantID, itemID string) ([]string, error)
	DeleteBarcode(ctx context.Context, q db.DBTX, tenantID, barcode string) error

	UpsertStoreItem(ctx context.Context, q db.DBTX, si StoreItem) error
	GetStoreItem(ctx context.Context, q db.DBTX, tenantID, storeID, itemID string) (StoreItem, error)
	DeleteStoreItem(ctx context.Context, q db.DBTX, tenantID, storeID, itemID string) error
}

// SQLRepository implements Repository using hand-written dual-dialect SQL.
type SQLRepository struct {
	driver database.Driver
}

var _ Repository = (*SQLRepository)(nil)

// NewSQLRepository creates a SQLRepository for the configured database driver.
func NewSQLRepository(driver database.Driver) *SQLRepository {
	return &SQLRepository{driver: driver}
}

func (r *SQLRepository) rebind(query string) string {
	return db.Rebind(r.driver, query)
}

func (r *SQLRepository) CreateGroup(ctx context.Context, q db.DBTX, g ItemGroup) error {
	query := r.rebind(`
		INSERT INTO item_groups (id, tenant_id, name, description, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`)
	_, err := q.ExecContext(ctx, query,
		g.ID,
		g.TenantID,
		g.Name,
		g.Description,
		formatTime(g.CreatedAt),
		formatTime(g.UpdatedAt),
	)
	if err != nil {
		return fmt.Errorf("catalog: insert item group: %w", err)
	}
	return nil
}

func (r *SQLRepository) GetGroup(ctx context.Context, q db.DBTX, tenantID, id string) (ItemGroup, error) {
	query := r.rebind(`
		SELECT id, tenant_id, name, description, created_at, updated_at
		FROM item_groups
		WHERE tenant_id = ? AND id = ?
	`)
	var g ItemGroup
	var createdAt, updatedAt dbTime
	err := q.QueryRowContext(ctx, query, tenantID, id).Scan(
		&g.ID, &g.TenantID, &g.Name, &g.Description, &createdAt, &updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ItemGroup{}, ErrNotFound
	}
	if err != nil {
		return ItemGroup{}, fmt.Errorf("catalog: get item group: %w", err)
	}
	g.CreatedAt = createdAt.Time
	g.UpdatedAt = updatedAt.Time
	return g, nil
}

func (r *SQLRepository) ListGroups(ctx context.Context, q db.DBTX, tenantID string) ([]ItemGroup, error) {
	query := r.rebind(`
		SELECT id, tenant_id, name, description, created_at, updated_at
		FROM item_groups
		WHERE tenant_id = ?
		ORDER BY name ASC, id ASC
	`)
	rows, err := q.QueryContext(ctx, query, tenantID)
	if err != nil {
		return nil, fmt.Errorf("catalog: list item groups: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var groups []ItemGroup
	for rows.Next() {
		var g ItemGroup
		var createdAt, updatedAt dbTime
		if err := rows.Scan(&g.ID, &g.TenantID, &g.Name, &g.Description, &createdAt, &updatedAt); err != nil {
			return nil, fmt.Errorf("catalog: scan item group: %w", err)
		}
		g.CreatedAt = createdAt.Time
		g.UpdatedAt = updatedAt.Time
		groups = append(groups, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: iterate item groups: %w", err)
	}
	return groups, nil
}

func (r *SQLRepository) CreateItem(ctx context.Context, q db.DBTX, item Item) error {
	attrsJSON, err := marshalAttributes(item.Attributes)
	if err != nil {
		return err
	}

	query := r.rebind(`
		INSERT INTO items (
			id, tenant_id, group_id, sku, name, unit, price_mode, base_price,
			currency_code, tax_class, attributes, tracking, stocked, active,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	_, err = q.ExecContext(ctx, query,
		item.ID,
		item.TenantID,
		nullString(item.GroupID),
		item.SKU,
		item.Name,
		item.Unit,
		string(item.PriceMode),
		nullInt64(item.BasePrice),
		item.CurrencyCode,
		item.TaxClass,
		attrsJSON,
		string(item.Tracking),
		item.Stocked,
		item.Active,
		formatTime(item.CreatedAt),
		formatTime(item.UpdatedAt),
	)
	if err != nil {
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: %s", ErrDuplicateSKU, item.SKU)
		}
		return fmt.Errorf("catalog: insert item: %w", err)
	}
	return nil
}

const itemSelectCols = `
	id, tenant_id, group_id, sku, name, unit, price_mode, base_price,
	currency_code, tax_class, attributes, tracking, stocked, active,
	created_at, updated_at
`

func (r *SQLRepository) GetItem(ctx context.Context, q db.DBTX, tenantID, id string) (Item, error) {
	query := r.rebind(`SELECT ` + itemSelectCols + ` FROM items WHERE tenant_id = ? AND id = ?`)
	return scanItemRow(q.QueryRowContext(ctx, query, tenantID, id))
}

func (r *SQLRepository) GetItemBySKU(ctx context.Context, q db.DBTX, tenantID, sku string) (Item, error) {
	query := r.rebind(`SELECT ` + itemSelectCols + ` FROM items WHERE tenant_id = ? AND sku = ?`)
	return scanItemRow(q.QueryRowContext(ctx, query, tenantID, sku))
}

func (r *SQLRepository) ListItems(ctx context.Context, q db.DBTX, tenantID string, filter ListItemsFilter) ([]Item, error) {
	var where []string
	var args []any

	where = append(where, "tenant_id = ?")
	args = append(args, tenantID)

	if filter.GroupID != "" {
		where = append(where, "group_id = ?")
		args = append(args, filter.GroupID)
	}
	if filter.ActiveOnly {
		where = append(where, "active = ?")
		args = append(args, true)
	}
	if term := strings.TrimSpace(filter.Query); term != "" {
		pattern := "%" + strings.ToLower(term) + "%"
		where = append(where, "(LOWER(name) LIKE ? OR LOWER(sku) LIKE ?)")
		args = append(args, pattern, pattern)
	}

	var b strings.Builder
	b.WriteString("SELECT ")
	b.WriteString(itemSelectCols)
	b.WriteString(" FROM items WHERE ")
	b.WriteString(strings.Join(where, " AND "))
	b.WriteString(" ORDER BY name ASC, id ASC")

	if filter.Limit > 0 {
		b.WriteString(" LIMIT ?")
		args = append(args, filter.Limit)
	}
	if filter.Offset > 0 {
		if filter.Limit <= 0 {
			b.WriteString(" LIMIT -1")
			if r.driver == database.Postgres {
				// Postgres does not accept LIMIT -1; omit LIMIT and apply OFFSET directly.
				s := strings.TrimSuffix(b.String(), " LIMIT -1")
				b.Reset()
				b.WriteString(s)
			}
		}
		b.WriteString(" OFFSET ?")
		args = append(args, filter.Offset)
	}

	rows, err := q.QueryContext(ctx, r.rebind(b.String()), args...)
	if err != nil {
		return nil, fmt.Errorf("catalog: list items: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var items []Item
	for rows.Next() {
		item, err := scanItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: iterate items: %w", err)
	}
	return items, nil
}

func (r *SQLRepository) UpdateItem(ctx context.Context, q db.DBTX, item Item) error {
	attrsJSON, err := marshalAttributes(item.Attributes)
	if err != nil {
		return err
	}

	query := r.rebind(`
		UPDATE items
		SET group_id = ?, name = ?, unit = ?, price_mode = ?, base_price = ?,
		    tax_class = ?, attributes = ?, tracking = ?, stocked = ?, active = ?,
		    updated_at = ?
		WHERE tenant_id = ? AND id = ?
	`)
	res, err := q.ExecContext(ctx, query,
		nullString(item.GroupID),
		item.Name,
		item.Unit,
		string(item.PriceMode),
		nullInt64(item.BasePrice),
		item.TaxClass,
		attrsJSON,
		string(item.Tracking),
		item.Stocked,
		item.Active,
		formatTime(item.UpdatedAt),
		item.TenantID,
		item.ID,
	)
	if err != nil {
		return fmt.Errorf("catalog: update item: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("catalog: update item rows affected: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *SQLRepository) AddBarcode(ctx context.Context, q db.DBTX, bc ItemBarcode) error {
	query := r.rebind(`
		INSERT INTO item_barcodes (id, tenant_id, item_id, barcode, created_at)
		VALUES (?, ?, ?, ?, ?)
	`)
	_, err := q.ExecContext(ctx, query,
		bc.ID,
		bc.TenantID,
		bc.ItemID,
		bc.Barcode,
		formatTime(bc.CreatedAt),
	)
	if err != nil {
		if isUniqueViolation(err) {
			return fmt.Errorf("%w: %s", ErrDuplicateBarcode, bc.Barcode)
		}
		return fmt.Errorf("catalog: insert barcode: %w", err)
	}
	return nil
}

func (r *SQLRepository) GetItemByBarcode(ctx context.Context, q db.DBTX, tenantID, barcode string) (Item, error) {
	query := r.rebind(`
		SELECT i.id, i.tenant_id, i.group_id, i.sku, i.name, i.unit, i.price_mode,
		       i.base_price, i.currency_code, i.tax_class, i.attributes, i.tracking,
		       i.stocked, i.active, i.created_at, i.updated_at
		FROM items i
		INNER JOIN item_barcodes b
			ON b.tenant_id = i.tenant_id AND b.item_id = i.id
		WHERE b.tenant_id = ? AND b.barcode = ?
	`)
	return scanItemRow(q.QueryRowContext(ctx, query, tenantID, barcode))
}

func (r *SQLRepository) ListBarcodes(ctx context.Context, q db.DBTX, tenantID, itemID string) ([]string, error) {
	query := r.rebind(`
		SELECT barcode
		FROM item_barcodes
		WHERE tenant_id = ? AND item_id = ?
		ORDER BY barcode ASC
	`)
	rows, err := q.QueryContext(ctx, query, tenantID, itemID)
	if err != nil {
		return nil, fmt.Errorf("catalog: list barcodes: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var barcodes []string
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, fmt.Errorf("catalog: scan barcode: %w", err)
		}
		barcodes = append(barcodes, code)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: iterate barcodes: %w", err)
	}
	return barcodes, nil
}

func (r *SQLRepository) DeleteBarcode(ctx context.Context, q db.DBTX, tenantID, barcode string) error {
	query := r.rebind(`DELETE FROM item_barcodes WHERE tenant_id = ? AND barcode = ?`)
	res, err := q.ExecContext(ctx, query, tenantID, barcode)
	if err != nil {
		return fmt.Errorf("catalog: delete barcode: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("catalog: delete barcode rows affected: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (r *SQLRepository) UpsertStoreItem(ctx context.Context, q db.DBTX, si StoreItem) error {
	query := r.rebind(`
		INSERT INTO store_items (
			tenant_id, store_id, item_id, price_override, available, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (tenant_id, store_id, item_id) DO UPDATE SET
			price_override = excluded.price_override,
			available      = excluded.available,
			updated_at     = excluded.updated_at
	`)
	_, err := q.ExecContext(ctx, query,
		si.TenantID,
		si.StoreID,
		si.ItemID,
		nullInt64(si.PriceOverride),
		si.Available,
		formatTime(si.CreatedAt),
		formatTime(si.UpdatedAt),
	)
	if err != nil {
		return fmt.Errorf("catalog: upsert store item: %w", err)
	}
	return nil
}

func (r *SQLRepository) GetStoreItem(ctx context.Context, q db.DBTX, tenantID, storeID, itemID string) (StoreItem, error) {
	query := r.rebind(`
		SELECT tenant_id, store_id, item_id, price_override, available, created_at, updated_at
		FROM store_items
		WHERE tenant_id = ? AND store_id = ? AND item_id = ?
	`)
	var si StoreItem
	var priceOverride sql.NullInt64
	var createdAt, updatedAt dbTime
	err := q.QueryRowContext(ctx, query, tenantID, storeID, itemID).Scan(
		&si.TenantID,
		&si.StoreID,
		&si.ItemID,
		&priceOverride,
		&si.Available,
		&createdAt,
		&updatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return StoreItem{}, ErrNotFound
	}
	if err != nil {
		return StoreItem{}, fmt.Errorf("catalog: get store item: %w", err)
	}
	if priceOverride.Valid {
		v := priceOverride.Int64
		si.PriceOverride = &v
	}
	si.CreatedAt = createdAt.Time
	si.UpdatedAt = updatedAt.Time
	return si, nil
}

func (r *SQLRepository) DeleteStoreItem(ctx context.Context, q db.DBTX, tenantID, storeID, itemID string) error {
	query := r.rebind(`DELETE FROM store_items WHERE tenant_id = ? AND store_id = ? AND item_id = ?`)
	res, err := q.ExecContext(ctx, query, tenantID, storeID, itemID)
	if err != nil {
		return fmt.Errorf("catalog: delete store item: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("catalog: delete store item rows affected: %w", err)
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanItemRow(row *sql.Row) (Item, error) {
	item, err := scanItem(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Item{}, ErrNotFound
	}
	return item, err
}

func scanItem(sc rowScanner) (Item, error) {
	var item Item
	var groupID sql.NullString
	var priceMode string
	var basePrice sql.NullInt64
	var attrsRaw []byte
	var tracking string
	var createdAt, updatedAt dbTime

	err := sc.Scan(
		&item.ID,
		&item.TenantID,
		&groupID,
		&item.SKU,
		&item.Name,
		&item.Unit,
		&priceMode,
		&basePrice,
		&item.CurrencyCode,
		&item.TaxClass,
		&attrsRaw,
		&tracking,
		&item.Stocked,
		&item.Active,
		&createdAt,
		&updatedAt,
	)
	if err != nil {
		return Item{}, err
	}

	item.GroupID = groupID.String
	item.PriceMode = pos.PriceMode(priceMode)
	if basePrice.Valid {
		v := basePrice.Int64
		item.BasePrice = &v
	}
	item.Tracking = pos.TrackingMode(tracking)
	item.CreatedAt = createdAt.Time
	item.UpdatedAt = updatedAt.Time

	if len(attrsRaw) > 0 {
		var attrs pos.Attributes
		if err := json.Unmarshal(attrsRaw, &attrs); err != nil {
			return Item{}, fmt.Errorf("catalog: unmarshal item attributes: %w", err)
		}
		if len(attrs) > 0 {
			item.Attributes = attrs
		}
	}

	return item, nil
}

func marshalAttributes(attrs pos.Attributes) (string, error) {
	if len(attrs) == 0 {
		return "{}", nil
	}
	raw, err := json.Marshal(attrs)
	if err != nil {
		return "", fmt.Errorf("catalog: marshal item attributes: %w", err)
	}
	return string(raw), nil
}

func nullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

func nullInt64(v *int64) sql.NullInt64 {
	if v == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *v, Valid: true}
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

// dbTime scans timestamps uniformly from Postgres (time.Time) and SQLite (TEXT).
type dbTime struct {
	Time time.Time
}

func (t *dbTime) Scan(src any) error {
	switch v := src.(type) {
	case time.Time:
		t.Time = v.UTC()
		return nil
	case string:
		parsed, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			return fmt.Errorf("catalog: parse timestamp %q: %w", v, err)
		}
		t.Time = parsed.UTC()
		return nil
	case []byte:
		parsed, err := time.Parse(time.RFC3339Nano, string(v))
		if err != nil {
			return fmt.Errorf("catalog: parse timestamp %q: %w", string(v), err)
		}
		t.Time = parsed.UTC()
		return nil
	default:
		return fmt.Errorf("catalog: unsupported timestamp type %T", src)
	}
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed")
}
