# OpenPOS

A generic, embeddable **Point of Sale core** written in pure Go.

OpenPOS does one thing: **record sales at a counter**: build a cart, price it, tax it, take payment, print a receipt, handle returns, and close the till. It can also count what is on the shop floor, but it is not a warehouse or purchasing system, an accounting package, or an e-commerce platform. Those plug in from the outside.

It is built to fit any retail scenario, such as a jewelry shop selling by weight, a clothing store with sizes and colours, a grocery weighing produce, a hardware store selling cable by the metre, or a café. It gets there with a small, general data model and clear extension points, not with industry-specific code.

---

## Goals

| Goal | What it means |
|---|---|
| **Pure Go** | No CGO. Builds to a single static binary for any OS/arch Go supports. |
| **Pure SQL** | `database/sql` and hand-written SQL. No ORM, no query builder, no code-generated models. |
| **SQLite or Postgres** | Choose at startup. SQLite fits a single store or offline till; Postgres fits multi-register or multi-store setups. |
| **Generic** | No assumptions about what is sold, how it is measured, or how it is priced. |
| **POS only** | Sales, returns, payments, tills, receipts, and optional shop-floor stock. Nothing else. |
| **Pluggable** | Stock, pricing, tax, payment and receipt behaviour sit behind Go interfaces. |
| **Correct with money** | Integer minor units, explicit currencies, and deterministic rounding. Floats are never used. |

## Non-goals

These belong in other systems that integrate with OpenPOS:

- Warehouses, purchasing, suppliers and stock costing. OpenPOS tracks only what is on the shop floor.
- Accounting, general ledger, invoicing to businesses
- CRM, loyalty programmes, marketing
- Online storefronts and order fulfilment
- Employee scheduling and payroll

OpenPOS **emits events** and **calls interfaces** so those systems can react. It does not try to be them.

---

## Core concepts

### Catalog item

An item is anything that can go on a receipt. It is deliberately thin:

- `sku`, `name`, `barcode(s)`
- `unit` is the unit of sale: `each`, `g`, `kg`, `m`, `l`, `hour`, or anything you define
- `price_mode` is one of `fixed`, `open` (cashier enters the price), or `computed` (a pricing plugin computes it)
- `tax_class`
- `attributes` is a free-form key/value map (stored as JSON), for example `{"metal":"gold","karat":"22","weight_g":"12.450"}` or `{"size":"M","colour":"navy"}`
- `tracking` is one of `none` or `serial` (each unit is unique: a ring, a phone, a watch)
- `stocked` is whether shop-floor stock is counted for this item (off by default; leave it off for services, café drinks and open-price items)

**Variants** (size × colour, karat × weight band) are just items that share a `group_id`. The POS does not need to know what the axes mean.

### Quantities

Quantities are fixed-point decimals stored as integers with a fixed scale (thousandths by default). `1.000` is one each, `0.250` is 250 g of cheese, and `12.450` is the weight of a gold chain. This keeps weighed and measured goods exact without floats.

### Money

- All amounts are `int64` **minor units** (cents, fils, paise) plus an ISO-4217 currency code.
- Each currency has a configured number of decimals (0, 2, or 3).
- Rounding rules (half-up, half-even, cash rounding to 0.05, and so on) are explicit and set per store.

### Sale

A sale moves through a strict lifecycle:

```
draft ──► parked ──► draft
  │
  ├──► completed ──► (immutable; corrected only via a return)
  │
  └──► voided
```

- **Lines** snapshot the item's name, unit, unit price, tax and discounts *at the time of sale*. Later catalog changes never rewrite history.
- **Discounts** apply per line or to the whole cart, as a percentage or a fixed amount, with a reason code.
- **Taxes** can be inclusive or exclusive, multiple per line, and compound if needed, all driven by tax class and rate tables.
- **Tenders** allow split payments across any number of payment methods (cash, card, voucher, store credit, or a custom method), with change calculated for cash.

### Return / exchange

A return references the original sale and its lines. It cannot return more than was sold, and refunds go to the original or an allowed alternative tender. An exchange is a return plus a new sale linked together.

### Shop-floor stock

Optional, and switched on per item with `stocked`. OpenPOS knows that 10 units arrived at the front of the store, but not where they came from, what they cost, or when to reorder.

Stock is an append-only list of movements, never an editable count:

| Movement | Effect | Source |
|---|---|---|
| `received` | + | Staff, or an external system |
| `sold` | − | Automatic, in the same transaction as the sale |
| `returned` | + | Automatic, only if the goods are resellable |
| `removed` | − | Staff, with a reason: sent back, damaged or lost |
| `correction` | ± | Staff, after a physical count |
| `transfer_out` | − | Staff, when goods leave for another branch |
| `transfer_in` | + | Staff at the receiving branch, confirming what arrived |

On hand is the sum of the movements per item and store, and per serial for `tracking = serial`.

- **Pure POS works.** A shop that never turns on `stocked` sees no counts, warnings or prompts, and sells exactly as it would without this feature.
- **Receive at billing.** Receiving goods before they are sold is the better practice, but not a requirement. If an item is short or was never received, the cashier can add it to stock from the sale screen and carry on. This writes a normal `received` movement linked to the sale, so late receiving shows up in reports. The goods are physically there, so the movement stands even if the sale is then voided.
- **Warn, don't block.** The cashier can also skip receiving. If the count says zero but the customer is holding the item, the count is wrong. The sale goes through, the count goes negative, and the item is flagged for a recount.
- **Serials are stricter.** A serial that is already sold is blocked. An unknown serial must be received first, which can be done at billing.
- **One owner.** This is the built-in `StockProvider`. A shop with its own inventory system plugs that in instead, and it then owns the count.

### Register and shift

- A **register** is a physical or logical till.
- A **shift** (till session) opens with a float, records cash in/out (paid-ins, paid-outs, drops), and closes with a counted amount. The variance is recorded, not hidden.
- Every sale belongs to a register and a shift.

### Multiple branches

A branch is a **store**. A single shop has one store and can ignore this section.

- **Store on every record.** Sales, returns, shifts and stock movements each save their store, so history stays correct even if a register later moves to another branch.
- **Shared catalog.** All stores use one catalog. A store can override an item's price or make it unavailable.
- **Tax per store.** Tax classes are shared, but rates are set per store, since branches can be in different tax areas.
- **Staff per store.** Users are assigned to stores, with a role in each.
- **Returns at another branch.** Allowed or refused by a store setting. The refund comes from the till handling the return, and resellable goods go into that branch's stock.
- **Transfers.** Moving stock writes a `transfer_out` at the sending store and a linked `transfer_in` when the receiving store confirms what arrived. Any shortfall stays visible on the transfer. Transfer requests, approvals and delivery tracking are out of scope.
- **Stock at other branches.** Staff can look up on hand at other stores, read-only.

**Deployment.** All branches connect to one central Postgres database. This keeps everything up to date, but **a branch cannot sell while it is disconnected from that database**. Local branch databases that sync to a central one are not supported yet. UUIDv7 IDs, append-only movements and the outbox keep that option open.

### Receipt numbering

Receipt numbers are gapless and sequential per register, allocated inside the completing transaction. This is important for fiscal compliance in many countries.

### Audit

Every state change (line added, price overridden, discount applied, sale voided, drawer opened) is written to an append-only audit log with the user, register and timestamp.

---

## How it fits different businesses

| Business | How OpenPOS handles it, with no special code |
|---|---|
| **Jewelry** | `unit = g`, `price_mode = computed`. A pricing plugin computes `weight × daily metal rate + making charge + stone value` from the item's attributes. `tracking = serial` for one-off pieces. |
| **Clothing** | Variants via `group_id` with `size`/`colour` attributes. Line discounts for markdowns. Exchanges for size swaps. |
| **Grocery / deli** | `unit = kg`, quantity from a scale or a weight-embedded barcode (parsed by a barcode plugin). Cash rounding. |
| **Hardware** | `unit = m` for cable or rope. `price_mode = open` for cut-to-order items. |
| **Electronics** | `tracking = serial` for IMEI or serial capture at sale time. |
| **Café / services** | `unit = each` or `hour`. Line notes and modifiers as attributes. Parked sales as open tabs. |

When something does not fit, add a plugin rather than a column.

---

## Extension points

Every extension point is a plain Go interface with a sensible default implementation.

```go
// Pricing: resolve a unit price for a line (default: the item's stored price).
type PriceResolver interface {
    Resolve(ctx context.Context, item Item, qty Quantity, sale *Sale) (Money, error)
}

// Tax: compute taxes for a line (default: rate tables by tax class).
type TaxCalculator interface {
    Calculate(ctx context.Context, line *Line, sale *Sale) ([]LineTax, error)
}

// Stock: availability and movements (default: built-in shop-floor stock, which ignores items
// that are not stocked). Replace it to hand the count to an external stock system.
type StockProvider interface {
    Check(ctx context.Context, itemID string, qty Quantity) (Availability, error)
    Reserve(ctx context.Context, saleID string, lines []LineRef) error
    Commit(ctx context.Context, saleID string) error   // sale completed
    Release(ctx context.Context, saleID string) error  // sale voided or parked
    Return(ctx context.Context, returnID string, lines []LineRef) error
}

// Payments: card terminals, wallets, vouchers (default: manual/cash).
type PaymentMethod interface {
    Code() string
    Authorize(ctx context.Context, req PaymentRequest) (PaymentResult, error)
    Refund(ctx context.Context, req RefundRequest) (PaymentResult, error)
}

// Barcode: turn a scanned code into an item and optional qty/price (e.g. weight-embedded codes).
type BarcodeParser interface {
    Parse(ctx context.Context, code string) (ScanResult, error)
}

// Receipt: render a completed sale (default: plain text; ESC/POS and PDF as plugins).
type ReceiptRenderer interface {
    Render(ctx context.Context, sale *Sale, w io.Writer) error
}
```

### Events (outbox)

Important state changes are written to an `outbox` table **in the same transaction** as the change itself:

- `sale.completed`, `sale.voided`
- `return.completed`
- `shift.opened`, `shift.closed`
- `cash.movement`
- `stock.movement` (built-in stock only)

A dispatcher delivers them to subscribers (webhook, message queue, or an in-process Go handler) at least once. This is how an external stock system, an accounting system or a dashboard stays in sync without OpenPOS knowing they exist.

---

## Editions: offline and online

The same core ships as two small programs built from one codebase. The core (`internal/...`) never knows which edition it runs in; only the `cmd/` wiring differs.

| | **Offline** (`cmd/openpos`) | **Online** (`cmd/openpos-cloud`) |
|---|---|---|
| Runs on | The shop's own computer | Our servers |
| Database | SQLite | Postgres |
| Tenants | One | Many, isolated by `tenant_id` |
| UI | Web UI embedded with `go:embed`, served on the LAN | Same web UI, served by us |
| Commercial model | One-time licence, optional paid updates | Subscription |
| Updates | Customer installs signed updates (internet or USB) | We deploy |
| Internet | Not required to sell | Required (for now) |

A single-register or multi-register shop can run offline: one computer runs OpenPOS and the other tills open it in a browser over the local network.

Decisions baked in from the start so the two editions stay one codebase:

- **Multi-tenant everywhere.** Every business table carries a `tenant_id`. Offline has exactly one tenant; online has many. This also lets an offline shop be migrated online later.
- **Forward-only migrations that chain.** An offline customer may upgrade from 1.0 straight to 1.7, so every migration must apply in sequence on old data. The SQLite file is backed up automatically before each upgrade.
- **Signed licences, checked offline.** A licence file carries an "updates until" date and is verified without internet. When it lapses, updates stop being offered; selling never stops.
- **Signed updates.** The binary verifies an update's signature before applying it, and can update from a USB stick for shops with no internet.

Online starts internet-required. Offline-first sync for the online edition (shops that keep selling through an outage) can be added later; the UUID keys, per-register receipt sequences and outbox are the foundation for it.

### Backups

Offline shops hold the only copy of their sales history, so backups are built in, not an afterthought. They are **opt-in and shop-controlled**: the shop chooses a destination and holds the keys.

| Destination | Notes |
|---|---|
| Google Drive | The shop connects *their own* Google account via OAuth; OpenPOS stores only the refresh token, locally. |
| USB / external disk | For shops with no internet or no cloud account. |
| Local folder | A NAS or a synced folder the shop already runs. |

- **Scheduled and on-demand.** A backup runs on a schedule (for example nightly) and before every upgrade. The shop can also trigger one.
- **The shop owns the data.** Backups go to the shop's own Drive, not ours. We never receive a copy, and the product does not phone home with shop or customer data.
- **Encrypted and verified.** Each backup is encrypted with a key the shop controls, and restores are test-verified so a backup is known to be recoverable.
- **Restore.** A shop can restore onto a new machine from any destination after re-entering their key.

> Privacy is a feature here, not a constraint. "Runs offline, your data stays with you" only holds if nothing silently copies that data elsewhere, so OpenPOS never does. The online edition may use **aggregated, anonymised** data for analytics, but only with the shop's consent stated in its terms, and never raw customer records.

---

## Database

### Selecting a backend

```bash
# SQLite (default): a single file, zero setup
OPENPOS_DB_DRIVER=sqlite
OPENPOS_DB_DSN="file:openpos.db?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"

# Postgres
OPENPOS_DB_DRIVER=postgres
OPENPOS_DB_DSN="postgres://pos:secret@localhost:5432/openpos?sslmode=disable"
```

| Backend | Driver | CGO |
|---|---|---|
| SQLite | [`modernc.org/sqlite`](https://pkg.go.dev/modernc.org/sqlite) | No |
| Postgres | [`github.com/jackc/pgx/v5/stdlib`](https://pkg.go.dev/github.com/jackc/pgx/v5/stdlib) | No |

Both drivers are used through the standard `database/sql` package.

### SQL rules

1. **Hand-written SQL only.** Queries live in `.sql` files embedded with `//go:embed`, or as constants next to the repository code that uses them.
2. **Portable by default.** Write the common subset of SQLite and Postgres SQL. Where the two differ (upserts, `RETURNING`, JSON operators, date functions), keep one query per dialect side by side. Do not paper over the differences with abstractions.
3. **Placeholders** are written as `?` and rebound to `$1, $2, ...` for Postgres by a tiny helper.
4. **Portable types:**
   - IDs: `TEXT` holding UUIDv7 (sortable, generated in Go)
   - Money and quantities: `INTEGER` / `BIGINT`
   - Timestamps: UTC, stored as `TEXT` (RFC 3339) in SQLite and `TIMESTAMPTZ` in Postgres
   - Attributes: `TEXT` holding JSON in SQLite and `JSONB` in Postgres
5. **Explicit transactions.** Completing a sale (lines, taxes, tenders, receipt number, audit, outbox) happens in one transaction or not at all.
6. **Migrations** are numbered, forward-only `.sql` files per dialect, applied at startup and tracked in a `schema_migrations` table:

```
migrations/
  sqlite/
    0001_init.sql
    0002_...
  postgres/
    0001_init.sql
    0002_...
```

### Core tables (outline)

```
stores, registers, users, store_users
currencies, tax_classes, tax_rates
items, item_barcodes, item_groups, store_items
payment_methods
shifts, cash_movements
stock_movements, stock_transfers
sales, sale_lines, sale_line_taxes, sale_discounts, sale_tenders
returns, return_lines, return_tenders
receipt_sequences
audit_log
outbox
schema_migrations
```

---

## Project layout

```
openpos/
├── cmd/
│   ├── openpos/            # offline edition: one shop, SQLite, licence, updater
│   └── openpos-cloud/      # online edition: many tenants, Postgres, subscriptions
├── internal/
│   ├── config/             # env/flag parsing
│   ├── license/            # signed offline licence check (offline edition)
│   ├── backup/             # scheduled backups: Google Drive, USB, folder
│   ├── db/                 # open, dialect, rebind, tx helpers, migrator
│   │   └── migrations/     # sqlite/ and postgres/ .sql files (embedded)
│   ├── money/              # Money, Currency, rounding
│   ├── quantity/           # fixed-point Quantity
│   ├── catalog/            # items, barcodes, groups (repo + service)
│   ├── tax/                # tax classes, rates, default calculator
│   ├── sale/               # cart, lifecycle, completion
│   ├── payment/            # tenders, payment method registry
│   ├── returns/            # returns and exchanges
│   ├── stock/              # shop-floor stock movements, default StockProvider
│   ├── shift/              # registers, shifts, cash movements
│   ├── receipt/            # numbering, default renderer
│   ├── audit/              # append-only audit log
│   ├── outbox/             # event writing and dispatch
│   └── httpapi/            # JSON API over net/http
├── pkg/
│   └── pos/                # public interfaces for plugins (PriceResolver, StockProvider, ...)
├── go.mod
└── README.md
```

Conventions:

- Each domain package has a `Repository` (SQL), a `Service` (rules), and types. Services depend on interfaces, not on `*sql.DB`.
- Repositories accept a small `DBTX` interface (satisfied by both `*sql.DB` and `*sql.Tx`) so services control transaction boundaries.
- Dependencies are the standard library plus the two database drivers. Everything else needs a good reason.

---

## API

OpenPOS ships a JSON HTTP API built on `net/http` (Go 1.22+ pattern routing). Any front end can drive it: a web till, a desktop app, a mobile app, or a kiosk.

```
POST   /api/v1/shifts                      open a shift
POST   /api/v1/shifts/{id}/close           close and count
POST   /api/v1/shifts/{id}/cash-movements  paid-in / paid-out / drop

POST   /api/v1/sales                       start a draft sale
POST   /api/v1/sales/{id}/lines            add line (by item id, sku or barcode)
PATCH  /api/v1/sales/{id}/lines/{lineId}   change qty / price override / discount
DELETE /api/v1/sales/{id}/lines/{lineId}
POST   /api/v1/sales/{id}/discounts        cart-level discount
POST   /api/v1/sales/{id}/park
POST   /api/v1/sales/{id}/resume
POST   /api/v1/sales/{id}/tenders          add payment
POST   /api/v1/sales/{id}/complete
POST   /api/v1/sales/{id}/void
GET    /api/v1/sales/{id}/receipt

POST   /api/v1/returns                     return against a sale

POST   /api/v1/stock/movements             receive / remove / correct (optional sale id when receiving at billing)
GET    /api/v1/stock?item=&store=          on hand (all stores if store is omitted)
POST   /api/v1/stock/transfers             send stock to another store
POST   /api/v1/stock/transfers/{id}/receive  confirm what arrived

GET    /api/v1/items?query=&barcode=
POST   /api/v1/items
```

The same services can be used directly as a Go library, without HTTP, by importing the packages and wiring your own transport.

---

## Getting started

> OpenPOS is in early design. The commands below describe the intended workflow.

```bash
# Requirements: Go 1.27+

git clone <repo-url> openpos && cd openpos

# Run with SQLite (creates ./openpos.db and applies migrations)
go run ./cmd/openpos

# Run with Postgres
OPENPOS_DB_DRIVER=postgres \
OPENPOS_DB_DSN="postgres://pos:secret@localhost:5432/openpos?sslmode=disable" \
go run ./cmd/openpos

# Tests: SQLite always; Postgres when OPENPOS_TEST_PG_DSN is set
go test ./...
```

### Configuration

| Variable | Default | Description |
|---|---|---|
| `OPENPOS_DB_DRIVER` | `sqlite` | `sqlite` or `postgres` |
| `OPENPOS_DB_DSN` | `file:openpos.db` | Driver-specific connection string |
| `OPENPOS_HTTP_ADDR` | `:8080` | API listen address |
| `OPENPOS_DEFAULT_CURRENCY` | `USD` | ISO-4217 code for new stores |
| `OPENPOS_LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` |
| `OPENPOS_LICENSE_FILE` | `./openpos.license` | Offline edition: signed licence file |
| `OPENPOS_BACKUP_DEST` | _(off)_ | `gdrive`, `usb`, `folder`, or empty to disable |
| `OPENPOS_BACKUP_SCHEDULE` | `0 2 * * *` | Cron expression for scheduled backups |

---

## Design principles

1. **History is immutable.** Completed sales are never edited. Corrections are new records (returns, voids) that point at the original.
2. **Snapshot, don't reference.** A receipt must reproduce exactly years later, whatever happened to the catalog or tax rates.
3. **Integers for money and quantity.** Every rounding step is explicit and tested.
4. **One transaction per business action.** Completing, voiding and returning are each atomic.
5. **Same behaviour on both databases.** The full test suite runs against SQLite and Postgres.
6. **Generic core, specific plugins.** If a feature mentions a particular industry, it belongs in a plugin.

---

## Roadmap

- [ ] Money, quantity and rounding packages
- [ ] DB layer: dialects, rebind, migrator, SQLite and Postgres initial schemas
- [ ] Catalog: items, barcodes, groups, attributes
- [ ] Tax classes and the default calculator (inclusive and exclusive)
- [ ] Sale lifecycle: draft, park, complete, void
- [ ] Tenders and split payments, cash change and cash rounding
- [ ] Registers, shifts, cash movements, close-out report
- [ ] Gapless receipt numbering and a plain-text receipt
- [ ] Returns and exchanges
- [ ] Shop-floor stock: movements, on hand, serial checks, receive at billing
- [ ] Multiple branches: store overrides, staff per store, cross-branch returns, transfers
- [ ] Audit log
- [ ] Outbox and event dispatcher (webhook and in-process)
- [ ] HTTP JSON API
- [ ] Example plugins: jewelry metal-rate pricing, weight-embedded barcodes, ESC/POS printer
- [ ] Offline edition: signed licence, signed self-update (internet and USB)
- [ ] Scheduled, encrypted, shop-controlled backups (Google Drive, USB, folder) with verified restore
- [ ] Multi-tenant Postgres online edition with subscriptions
- [ ] Reference `StockProvider` adapter for an external stock service

---

## License

TBD
