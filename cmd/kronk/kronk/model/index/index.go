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

	var summary *models.IndexSummary
	if err := cln.Do(ctx, http.MethodPost, url, nil, &summary); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("build-index: timed out waiting for the server (use --timeout to wait longer): %w", err)
		}
		return fmt.Errorf("build-index: %w", err)
	}

	if summary == nil {
		fmt.Println("Index rebuilt; server did not report checksum results")
		return nil
	}
	return report(*summary)
}

func runLocal(ctx context.Context, mdls *models.Models) error {
	fmt.Println("Model Path:", mdls.Path())

	summary, err := mdls.RebuildIndex(ctx, kronk.FmtLogger)
	if err != nil {
		return err
	}
	return report(summary)
}

func report(summary models.IndexSummary) error {
	fmt.Printf("Index rebuilt: %d verified, %d failed, %d without checksum metadata\n", summary.Verified, summary.Failed, summary.Unverified)
	if summary.Failed > 0 {
		return errors.New("model integrity checks failed")
	}
	return nil
}
