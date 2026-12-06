// Command seed publishes the canonical seed maps (docs/seed-maps/*.json) into
// the database named by DATABASE_URL. Safe to re-run: unchanged maps are skipped,
// changed ones get a new version. Each asset's object must exist in the assets
// bucket; with -placeholders (default when APP_ENV=local) missing ones get a
// small placeholder object so the map publishes without real media.
//
//	cd backend && go run ./cmd/seed            # or: make seed
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/doyley2000/cityrace/backend/internal/assets"
	"github.com/doyley2000/cityrace/backend/internal/mapdef"
	"github.com/doyley2000/cityrace/backend/internal/maps"
	"github.com/doyley2000/cityrace/backend/internal/platform/config"
	"github.com/doyley2000/cityrace/backend/internal/platform/db"
	"github.com/doyley2000/cityrace/backend/internal/platform/s3"
)

func main() {
	dir := flag.String("dir", "../docs/seed-maps", "directory of seed map JSON files (file name = map id)")
	placeholders := flag.Bool("placeholders", os.Getenv("APP_ENV") == "" || os.Getenv("APP_ENV") == "local",
		"write placeholder objects for seed assets missing from the bucket")
	flag.Parse()
	if err := run(context.Background(), *dir, *placeholders); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, dir string, placeholders bool) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("config (see .env.example): %w", err)
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		return err
	}
	v, err := mapdef.New()
	if err != nil {
		return err
	}
	as := assets.NewService(pool, s3.New(cfg.S3, cfg.S3.BucketAssets))
	svc := maps.NewService(pool, v, as)

	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if len(files) == 0 {
		return fmt.Errorf("no seed maps in %s", dir)
	}
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f), ".json")
		doc, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		if err := adoptAssets(ctx, as, id, doc, placeholders); err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		res, err := svc.Seed(ctx, id, doc)
		var inv *maps.InvalidError
		if errors.As(err, &inv) {
			for _, is := range inv.Report.Issues {
				fmt.Fprintf(os.Stderr, "  %s %s: %s\n", id, is.Path, is.Message)
			}
		}
		if err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		fmt.Printf("%-9s %s\n", res, id)
	}
	return nil
}

// adoptAssets registers each asset's object as a verified upload.
func adoptAssets(ctx context.Context, as *assets.Service, mapID string, doc []byte, placeholders bool) error {
	var d struct {
		Assets []struct {
			ID         string `json:"id"`
			Kind       string `json:"kind"`
			MimeType   string `json:"mime_type"`
			StorageKey string `json:"storage_key"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(doc, &d); err != nil {
		return err
	}
	for _, a := range d.Assets {
		if a.StorageKey == "" {
			continue
		}
		if err := as.Adopt(ctx, mapID, a.ID, a.Kind, a.MimeType, a.StorageKey, placeholders); err != nil {
			return fmt.Errorf("asset %s: %w", a.ID, err)
		}
	}
	return nil
}
