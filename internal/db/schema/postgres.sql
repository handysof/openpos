-- OpenPOS Milestone 1 schema (Postgres)
-- Pre-v1.0.0: single idempotent schema file edited in place.

CREATE TABLE IF NOT EXISTS tenants (
    id         TEXT        PRIMARY KEY,
    name       TEXT        NOT NULL,
    slug       TEXT        NOT NULL UNIQUE,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);

CREATE TABLE IF NOT EXISTS currencies (
    tenant_id  TEXT        NOT NULL REFERENCES tenants(id),
    code       TEXT        NOT NULL,
    name       TEXT        NOT NULL,
    symbol     TEXT        NOT NULL DEFAULT '',
    decimals   INTEGER     NOT NULL CHECK (decimals >= 0 AND decimals <= 3),
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, code)
);

CREATE TABLE IF NOT EXISTS stores (
    id                 TEXT        PRIMARY KEY,
    tenant_id          TEXT        NOT NULL REFERENCES tenants(id),
    code               TEXT        NOT NULL,
    name               TEXT        NOT NULL,
    currency_code      TEXT        NOT NULL,
    rounding_mode      TEXT        NOT NULL DEFAULT 'half_up' CHECK (rounding_mode IN ('half_up', 'half_even', 'down', 'up')),
    cash_rounding_step BIGINT      NOT NULL DEFAULT 1 CHECK (cash_rounding_step > 0),
    active             BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at         TIMESTAMPTZ NOT NULL,
    updated_at         TIMESTAMPTZ NOT NULL,
    UNIQUE (tenant_id, code),
    FOREIGN KEY (tenant_id, currency_code) REFERENCES currencies(tenant_id, code)
);

CREATE INDEX IF NOT EXISTS idx_stores_tenant_id ON stores (tenant_id);

CREATE TABLE IF NOT EXISTS item_groups (
    id          TEXT        PRIMARY KEY,
    tenant_id   TEXT        NOT NULL REFERENCES tenants(id),
    name        TEXT        NOT NULL,
    description TEXT        NOT NULL DEFAULT '',
    created_at  TIMESTAMPTZ NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_item_groups_tenant_id ON item_groups (tenant_id);

CREATE TABLE IF NOT EXISTS items (
    id            TEXT        PRIMARY KEY,
    tenant_id     TEXT        NOT NULL REFERENCES tenants(id),
    group_id      TEXT        REFERENCES item_groups(id),
    sku           TEXT        NOT NULL,
    name          TEXT        NOT NULL,
    unit          TEXT        NOT NULL DEFAULT 'each',
    price_mode    TEXT        NOT NULL DEFAULT 'fixed' CHECK (price_mode IN ('fixed', 'open', 'computed')),
    base_price    BIGINT,
    currency_code TEXT        NOT NULL,
    tax_class     TEXT        NOT NULL DEFAULT '',
    attributes    JSONB       NOT NULL DEFAULT '{}'::jsonb,
    tracking      TEXT        NOT NULL DEFAULT 'none' CHECK (tracking IN ('none', 'serial')),
    stocked       BOOLEAN     NOT NULL DEFAULT FALSE,
    active        BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at    TIMESTAMPTZ NOT NULL,
    updated_at    TIMESTAMPTZ NOT NULL,
    UNIQUE (tenant_id, sku),
    FOREIGN KEY (tenant_id, currency_code) REFERENCES currencies(tenant_id, code)
);

CREATE INDEX IF NOT EXISTS idx_items_tenant_group ON items (tenant_id, group_id);
CREATE INDEX IF NOT EXISTS idx_items_tenant_name  ON items (tenant_id, name);

CREATE TABLE IF NOT EXISTS item_barcodes (
    id         TEXT        PRIMARY KEY,
    tenant_id  TEXT        NOT NULL REFERENCES tenants(id),
    item_id    TEXT        NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    barcode    TEXT        NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    UNIQUE (tenant_id, barcode)
);

CREATE INDEX IF NOT EXISTS idx_item_barcodes_tenant_item ON item_barcodes (tenant_id, item_id);

CREATE TABLE IF NOT EXISTS store_items (
    tenant_id      TEXT        NOT NULL REFERENCES tenants(id),
    store_id       TEXT        NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    item_id        TEXT        NOT NULL REFERENCES items(id) ON DELETE CASCADE,
    price_override BIGINT,
    available      BOOLEAN     NOT NULL DEFAULT TRUE,
    created_at     TIMESTAMPTZ NOT NULL,
    updated_at     TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, store_id, item_id)
);

CREATE INDEX IF NOT EXISTS idx_store_items_tenant_item ON store_items (tenant_id, item_id);
