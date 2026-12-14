// Package index provides the index command code.
package index

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/ardanlabs/kronk/cmd/kronk/client"
	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/tools/models"
)

func runWeb(ctx context.Context, timeout time.Duration) error {
	url, err := client.DefaultURL("/v1/kronk/models/index")
	if err != nil {
		return fmt.Errorf("default-url: %w", err)
	}

	fmt.Println("URL:", url)

	cln := client.New(
		client.FmtLogger,
		client.WithBearer(os.Getenv("KRONK_TOKEN")),
	)

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if err := cln.Do(ctx, http.MethodPost, url, nil, nil); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("build-index: timed out waiting for the server (use --timeout to wait longer): %w", err)
		}
		return fmt.Errorf("build-index: %w", err)
	}

	fmt.Println("Index rebuilt successfully")

	return nil
}

func runLocal(models *models.Models) error {
	fmt.Println("Model Path:", models.Path())

	if err := models.BuildIndex(kronk.FmtLogger, true); err != nil {
		return fmt.Errorf("build-index: %w", err)
	}

	if err := models.ReconcileCatalog(context.Background(), kronk.FmtLogger); err != nil {
		return fmt.Errorf("reconcile-catalog: %w", err)
	}

	fmt.Println("Index rebuilt successfully")

	return nil
}
