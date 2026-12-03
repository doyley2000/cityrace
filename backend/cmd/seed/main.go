// Command seed publishes the canonical seed maps (docs/seed-maps/*.json) into
// the database named by DATABASE_URL. Safe to re-run: unchanged maps are skipped,
// changed ones get a new version.
//
//	cd backend && go run ./cmd/seed            # or: make seed
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/doyley2000/cityrace/backend/internal/mapdef"
	"github.com/doyley2000/cityrace/backend/internal/maps"
	"github.com/doyley2000/cityrace/backend/internal/platform/db"
)

func main() {
	dir := flag.String("dir", "../docs/seed-maps", "directory of seed map JSON files (file name = map id)")
	flag.Parse()
	if err := run(context.Background(), *dir); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, dir string) error {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is not set (see .env.example)")
	}
	pool, err := db.Open(ctx, url)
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
	svc := maps.NewService(pool, v)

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
