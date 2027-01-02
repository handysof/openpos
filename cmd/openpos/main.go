package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	"uuid"

	"github.com/OpenNSW/core/database"

	"github.com/handysof/openpos/internal/catalog"
	"github.com/handysof/openpos/internal/db"
	"github.com/handysof/openpos/internal/httpx"
	"github.com/handysof/openpos/internal/logging"
	"github.com/handysof/openpos/internal/money"
	"github.com/handysof/openpos/pkg/pos"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		slog.Error("openpos exited with error", "error", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("openpos", flag.ContinueOnError)
	configPath := fs.String("config", "", "path to YAML configuration file (defaults to $OPENPOS_CONFIG or ./config.yaml)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, resolvedConfigPath, err := resolveAndLoadConfig(*configPath)
	if err != nil {
		return err
	}

	if _, err := logging.Configure(cfg.Logging); err != nil {
		return fmt.Errorf("configure logging: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	sqlDB, err := db.Open(ctx, cfg.Database)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = sqlDB.Close() }()

	if err := db.InitSchema(ctx, sqlDB, cfg.Database.Driver); err != nil {
		return fmt.Errorf("init schema: %w", err)
	}

	defaultActor, err := seedDefaults(ctx, sqlDB, cfg.Database.Driver, cfg.DefaultCurrency)
	if err != nil {
		return fmt.Errorf("seed defaults: %w", err)
	}

	handler := newHTTPHandler(sqlDB, cfg.Database.Driver, cfg.DefaultCurrency, defaultActor)

	srv := &http.Server{
		Addr:         cfg.Server.Addr,
		Handler:      handler,
		ReadTimeout:  cfg.Server.ReadTimeout(),
		WriteTimeout: cfg.Server.WriteTimeout(),
	}

	errCh := make(chan error, 1)
	go func() {
		configSource := resolvedConfigPath
		if configSource == "" {
			configSource = "defaults"
		}
		slog.Info("openpos HTTP server listening",
			"addr", cfg.Server.Addr,
			"config", configSource,
			"driver", cfg.Database.Driver,
			"tenant_id", defaultActor.TenantID,
			"store_id", defaultActor.StoreID,
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		slog.Info("shutting down openpos HTTP server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout())
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("graceful shutdown: %w", err)
		}
		return <-errCh
	}
}

func newHTTPHandler(sqlDB *sql.DB, driver database.Driver, defaultCurrency string, defaultActor pos.Actor) http.Handler {
	catalogRepo := catalog.NewSQLRepository(driver)
	catalogSvc := catalog.NewService(catalog.NewSQLTxManager(sqlDB), catalogRepo)
	catalogHandler := catalog.NewHandler(catalogSvc, defaultCurrency)

	mux := http.NewServeMux()

	// Health check
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := database.HealthCheck(r.Context(), sqlDB); err != nil {
			httpx.WriteError(w, http.StatusServiceUnavailable, "unhealthy", "database unavailable")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// Product catalog (M1)
	mux.HandleFunc("GET /api/v1/items", catalogHandler.ListOrLookupItems)
	mux.HandleFunc("POST /api/v1/items", catalogHandler.CreateItem)
	mux.HandleFunc("GET /api/v1/items/{id}", catalogHandler.GetItem)
	mux.HandleFunc("PATCH /api/v1/items/{id}", catalogHandler.UpdateItem)

	return httpx.ActorMiddleware(defaultActor)(mux)
}

// seedDefaults ensures at least one tenant, currency, and store exist so
// offline single-tenant mode works out of the box. It is idempotent and
// returns the default Actor (TenantID and StoreID).
func seedDefaults(ctx context.Context, sqlDB *sql.DB, driver database.Driver, defaultCurrency string) (pos.Actor, error) {
	var actor pos.Actor

	err := db.WithTx(ctx, sqlDB, func(ctx context.Context, tx *sql.Tx) error {
		var tenantID string
		err := tx.QueryRowContext(ctx, `SELECT id FROM tenants ORDER BY created_at ASC, id ASC LIMIT 1`).Scan(&tenantID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("query tenants: %w", err)
		}

		now := time.Now().UTC().Format(time.RFC3339Nano)
		if errors.Is(err, sql.ErrNoRows) {
			tenantID = uuid.NewV7().String()
			insertTenant := db.Rebind(driver, `
				INSERT INTO tenants (id, name, slug, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?)
			`)
			if _, err := tx.ExecContext(ctx, insertTenant, tenantID, "Default Shop", "default", now, now); err != nil {
				return fmt.Errorf("seed default tenant: %w", err)
			}
		}

		curDecimals := 2
		if cur, ok := money.LookupCurrency(defaultCurrency); ok {
			curDecimals = cur.Decimals
		}

		var existingCurrency string
		checkCurrency := db.Rebind(driver, `SELECT code FROM currencies WHERE tenant_id = ? AND code = ?`)
		err = tx.QueryRowContext(ctx, checkCurrency, tenantID, defaultCurrency).Scan(&existingCurrency)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("query currencies: %w", err)
		}
		if errors.Is(err, sql.ErrNoRows) {
			insertCurrency := db.Rebind(driver, `
				INSERT INTO currencies (tenant_id, code, name, symbol, decimals, created_at, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?)
			`)
			if _, err := tx.ExecContext(ctx, insertCurrency, tenantID, defaultCurrency, defaultCurrency, "", curDecimals, now, now); err != nil {
				return fmt.Errorf("seed default currency: %w", err)
			}
		}

		var storeID string
		checkStore := db.Rebind(driver, `SELECT id FROM stores WHERE tenant_id = ? ORDER BY created_at ASC, id ASC LIMIT 1`)
		err = tx.QueryRowContext(ctx, checkStore, tenantID).Scan(&storeID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("query stores: %w", err)
		}
		if errors.Is(err, sql.ErrNoRows) {
			storeID = uuid.NewV7().String()
			insertStore := db.Rebind(driver, `
				INSERT INTO stores (
					id, tenant_id, code, name, currency_code, rounding_mode,
					cash_rounding_step, active, created_at, updated_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			`)
			if _, err := tx.ExecContext(ctx, insertStore, storeID, tenantID, "MAIN", "Main Store", defaultCurrency, "half_up", 1, true, now, now); err != nil {
				return fmt.Errorf("seed default store: %w", err)
			}
		}

		actor = pos.Actor{
			TenantID: tenantID,
			StoreID:  storeID,
		}
		return nil
	})
	if err != nil {
		return pos.Actor{}, err
	}
	return actor, nil
}
