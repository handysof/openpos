# AGENTS.md

Guidelines for AI coding agents and contributors working on **OpenPOS**.

## Project Overview

OpenPOS is a generic, embeddable **Point of Sale core** written in pure Go (`github.com/handysof/openpos`, Go 1.27+).
It records sales at a counter (cart, pricing, taxes, tenders, receipts, returns, shifts, optional shop-floor stock) and nothing else.
Warehouses, purchasing, accounting, CRM, and e-commerce live outside OpenPOS and integrate via `pkg/pos` interfaces and events.

- **Generic core, specific plugins.** Never add industry-specific columns or branches to the core. Put industry behaviour behind `pkg/pos` interfaces.

## Non-Negotiable Technical Rules

1. **Pure Go (`CGO_ENABLED=0`).** Single static binary for any OS/arch Go supports. Never introduce CGO dependencies.
2. **Pure SQL (`database/sql`).** Hand-written SQL only. No ORMs, no query builders, no code-generated models.
3. **Zero floats for money or quantities.**
   - Money is `int64` minor units + ISO-4217 currency code + explicit rounding.
   - Quantities are fixed-point `int64` (thousandths by default).
4. **Stdlib UUIDv7.** Use Go 1.27's standard library `uuid` package (`uuid.NewV7()`, `uuid.Parse()`) for all entity IDs. Do not add third-party UUID packages or custom generators.
5. **Standard shared modules:**
   - **Database:** `github.com/OpenNSW/core/database` (wrapping `modernc.org/sqlite` and `github.com/jackc/pgx/v5/stdlib`).
   - **Configuration:** `github.com/OpenNSW/core/configyaml` (`LoadAndExpand` with `{{env:...}}` / `{{file:...}}` secret expansion).
   - Keep external dependencies minimal beyond the standard library and these packages.
6. **Multi-tenant from day one.** Every business table carries `tenant_id`. Offline mode runs against a single default tenant so the core never branches on edition.
7. **Immutable history & snapshots.** Completed sales are never edited (corrections are returns/voids). Sale lines snapshot item name, unit, price, tax, and discounts at sale time.

## Architecture & Package Conventions

- **Vertical slices with domain-colocated handlers.** Each domain package (`internal/catalog`, `internal/tax`, `internal/sale`, `internal/shift`, etc.) owns its types, `repository.go`, `service.go`, `handler.go`, and tests.
- **Explicit route registration.** Mount all HTTP endpoints explicitly in `cmd/openpos/main.go` on `http.ServeMux` (Go 1.22+ pattern routing) so every route is visible in one place. Shared JSON/error/context utilities live in `internal/httpx` with zero domain logic.
- **Transactions & repositories.**
  - Services depend on interfaces, never `*sql.DB`.
  - Repositories accept a small `DBTX` interface (satisfied by `*sql.DB` and `*sql.Tx`).
  - Services own transaction boundaries via `db.WithTx`. One transaction per business action (completing, voiding, returning).
  - Thread actor context (`TenantID`, `StoreID`, `RegisterID`, `UserID`) through service calls.
- **Dual-dialect SQL.**
  - Write portable SQL by default with `?` placeholders, rebound to `$1, $2, ...` for Postgres via `db.Rebind`. Where dialects differ, keep side-by-side dialect queries rather than hiding differences behind abstractions.
  - **Pre-v1.0.0 schema rule:** Maintain a single idempotent schema file per dialect (`internal/db/schema/sqlite.sql` and `internal/db/schema/postgres.sql`) edited in place. Forward-only numbered migrations will be introduced at v1.0.0.

## Testing & Verification

Before opening or updating a PR:

- Run `go test ./...` (runs against SQLite by default; also runs against Postgres when `OPENPOS_TEST_PG_DSN` is set).
- Run `CGO_ENABLED=0 go build ./...` to verify pure-Go static compilation.
- Write dual-dialect repository tests using `internal/db/dbtest` for all SQL changes.
- Write table-driven unit tests for money, quantity, tax, and state-transition edge cases.

## GitHub Issues & Pull Requests

- **Small, vertical PRs.** Prefer focused PRs (~200–500 LOC) tied to a single issue.
- **Branch naming:** Use `<type>/<issue_no>-<short-slug>` (e.g., `feat/1-money-quantity`, `fix/12-cash-rounding`, `refactor/18-tax-calc`, `chore/7-agents-md`, `docs/20-readme`).
- **PR titles (Conventional Commits):** PRs are squash-merged into `main` and drive conventional-commit-based releases. Always use a Conventional Commit PR title: `<type>(<optional-scope>): <description>` (e.g., `feat(catalog): add item repository and service`, `fix(money): handle negative half-up rounding`, `chore: add GitHub templates`; append `!` for breaking changes).
- **Creating issues:** Always follow the matching template in `.github/ISSUE_TEMPLATE/`:
  - Bug → `.github/ISSUE_TEMPLATE/bug_report.yml` (`[Bug]: ` prefix, `bug` label)
  - Feature / task → `.github/ISSUE_TEMPLATE/feature_request.yml` (`[Feat]: ` prefix, `enhancement` label)
  - Improvement / refactor → `.github/ISSUE_TEMPLATE/improvement.yml` (`[Improvement]: ` prefix, `enhancement` label)
  - Include all required fields from the chosen template in the issue body.
- **Opening PRs:** Always follow `.github/pull_request_template.md`:
  - Fill out **Summary**, link the issue with `Closes #<number>`, list **Changes**, complete the **Verification** checklist accurately, and add **Notes for Reviewers** when helpful.
