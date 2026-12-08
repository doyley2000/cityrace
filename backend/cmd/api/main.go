// Command api runs the CityRace HTTP (and, from B8, WebSocket) server.
package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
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
	handler, err := server.New(server.Deps{
		Log: log, DB: pool, Version: version,
		Auth:        authSvc,
		Apple:       auth.NewOIDCVerifier(ctx, auth.AppleConfig(cfg.AppleAudiences)),
		Google:      auth.NewOIDCVerifier(ctx, auth.GoogleConfig(cfg.GoogleAudiences)),
		DevLogin:    cfg.DevLoginEnabled,
		Maps:        maps.NewService(pool, validator, assetSvc),
		Assets:      assetSvc,
		Bundles:     bundles.NewService(pool, assetSvc.Bucket()),
		Teams:       teams.NewService(pool),
		Races:       raceSvc,
		Sync:        syncSvc,
		Leaderboard: leaderboard.NewService(pool),
		Media:       media.NewService(pool, s3.New(cfg.S3, cfg.S3.BucketMedia), raceSvc),
		Realtime:    realtime.NewHub(raceSvc, syncSvc),
		PublicURL:   cfg.PublicURL,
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
