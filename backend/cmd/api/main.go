// Command api runs the CityRace HTTP and WebSocket server.
//
//	api          serve (migrations are applied first)
//	api migrate  apply pending migrations and exit (the deploy release step)
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/doyley2000/cityrace/backend/internal/assets"
	"github.com/doyley2000/cityrace/backend/internal/auth"
	"github.com/doyley2000/cityrace/backend/internal/bundles"
	"github.com/doyley2000/cityrace/backend/internal/leaderboard"
	"github.com/doyley2000/cityrace/backend/internal/mapdef"
	"github.com/doyley2000/cityrace/backend/internal/maps"
	"github.com/doyley2000/cityrace/backend/internal/media"
	"github.com/doyley2000/cityrace/backend/internal/platform/config"
	"github.com/doyley2000/cityrace/backend/internal/platform/db"
	"github.com/doyley2000/cityrace/backend/internal/platform/logging"
	"github.com/doyley2000/cityrace/backend/internal/platform/s3"
	"github.com/doyley2000/cityrace/backend/internal/races"
	"github.com/doyley2000/cityrace/backend/internal/realtime"
	"github.com/doyley2000/cityrace/backend/internal/server"
	racesync "github.com/doyley2000/cityrace/backend/internal/sync"
	"github.com/doyley2000/cityrace/backend/internal/teams"
)

// version is set at build time: -ldflags "-X main.version=$(git describe)".
var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "fatal:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	log := logging.New(os.Stdout, cfg.LogLevel)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	if len(os.Args) > 1 {
		if os.Args[1] != "migrate" {
			return fmt.Errorf("unknown command %q (want no command, or migrate)", os.Args[1])
		}
		log.Info("migrations applied")
		return nil
	}

	key, ephemeral, err := auth.LoadOrGenerateKey(cfg.JWTPrivateKeyFile, cfg.Env == "local")
	if err != nil {
		return err
	}
	if ephemeral {
		log.Warn("using an ephemeral JWT key; tokens die on restart (run `make dev-keys`)")
	}
	authSvc := auth.NewService(pool, auth.NewSigner(key, cfg.JWTIssuer))

	validator, err := mapdef.New()
	if err != nil {
		return err
	}

	assetSvc := assets.NewService(pool, s3.New(cfg.S3, cfg.S3.BucketAssets))
	raceSvc, syncSvc := races.NewService(pool), racesync.NewService(pool)
	mediaSvc := media.NewService(pool, s3.New(cfg.S3, cfg.S3.BucketMedia), raceSvc)
	var webAdmin fs.FS
	if cfg.WebAdminDir != "" {
		if _, err := os.Stat(filepath.Join(cfg.WebAdminDir, "index.html")); err != nil {
			return fmt.Errorf("WEB_ADMIN_DIR: %w", err)
		}
		webAdmin = os.DirFS(cfg.WebAdminDir)
	}
	handler, err := server.New(server.Deps{
		Log: log, DB: pool, Version: version,
		Auth:           authSvc,
		Apple:          auth.NewOIDCVerifier(ctx, auth.AppleConfig(cfg.AppleAudiences)),
		Google:         auth.NewOIDCVerifier(ctx, auth.GoogleConfig(cfg.GoogleAudiences)),
		DevLogin:       cfg.DevLoginEnabled,
		RateLimits:     server.DefaultRateLimits(),
		ClientIPHeader: cfg.ClientIPHeader,
		Maps:           maps.NewService(pool, validator, assetSvc),
		Assets:         assetSvc,
		Bundles:        bundles.NewService(pool, assetSvc.Bucket()),
		Teams:          teams.NewService(pool),
		Races:          raceSvc,
		Sync:           syncSvc,
		Leaderboard:    leaderboard.NewService(pool),
		Media:          mediaSvc,
		Realtime:       realtime.NewHub(raceSvc, syncSvc),
		PublicURL:      cfg.PublicURL,
		WebAdmin:       webAdmin,
	})
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second, // sync batches from slow subway connections
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go purge(ctx, log, syncSvc, mediaSvc)

	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.Addr, "env", cfg.Env, "version", version)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

// purgeInterval is how often expired telemetry and deleted accounts' data are
// removed. Retention is counted in days (30 for a deleted account, by the
// contract), so a few hours of slack is immaterial.
const purgeInterval = 6 * time.Hour

// purge deletes telemetry past its retention, and the telemetry and race
// photos of deleted accounts, at start and then every purgeInterval, until ctx
// ends. A failed pass is logged and retried next time.
func purge(ctx context.Context, log *slog.Logger, sync *racesync.Service, photos *media.Service) {
	t := time.NewTicker(purgeInterval)
	defer t.Stop()
	for {
		if n, err := sync.Purge(ctx); err != nil {
			log.ErrorContext(ctx, "telemetry purge failed", "err", err)
		} else if n != (racesync.Purged{}) {
			log.InfoContext(ctx, "telemetry purged", "breadcrumbs", n.Breadcrumbs, "motion", n.Motion, "locations", n.Locations)
		}
		if n, err := photos.PurgeDeleted(ctx); err != nil {
			log.ErrorContext(ctx, "media purge failed", "err", err, "purged", n)
		} else if n > 0 {
			log.InfoContext(ctx, "deleted accounts' media purged", "photos", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
