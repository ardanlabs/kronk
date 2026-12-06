package libs

import (
	"context"
	"fmt"
	"net/http"
	neturl "net/url"
	"os"
	"time"

	"github.com/ardanlabs/kronk/cmd/kronk/client"
	"github.com/ardanlabs/kronk/cmd/server/app/domain/toolapp"
	"github.com/ardanlabs/kronk/sdk/bucky"
	"github.com/ardanlabs/kronk/sdk/tools/bucky/libs"
)

// runDefaultLocal installs the whisper.cpp libraries for the current
// host using the well-known default version (or the supplied version,
// or the latest published release when upgrade is set) and then
// initializes the bucky runtime against the install path so the
// libraries can be loaded.
func runDefaultLocal(ctx context.Context, basePath string, upgrade bool, version string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()

	lib, err := libs.New(
		libs.WithBasePath(basePath),
		libs.WithLibPath(""),
		libs.WithVersion(version),
		libs.WithAllowUpgrade(upgrade),
		libs.WithDetect(ctx, bucky.FmtLogger),
	)
	if err != nil {
		return fmt.Errorf("bucky libs: new: %w", err)
	}

	if _, err := lib.Download(ctx, bucky.FmtLogger); err != nil {
		return fmt.Errorf("bucky libs: unable to install whisper.cpp: %w", err)
	}

	if err := bucky.Init(bucky.WithLibPath(lib.LibsPath())); err != nil {
		return fmt.Errorf("bucky libs: installation invalid: %w", err)
	}

	return nil
}

// runDefaultWeb installs the whisper.cpp libraries for the active
// triple by streaming progress from the model server's
// /v1/bucky/libs/pull endpoint.
func runDefaultWeb(ctx context.Context, upgrade bool, version string) error {
	url, err := client.DefaultURL("/v1/bucky/libs/pull")
	if err != nil {
		return fmt.Errorf("bucky libs: default url: %w", err)
	}

	q := neturl.Values{}
	if upgrade {
		q.Set("allow-upgrade", "true")
	}
	if version != "" {
		q.Set("version", version)
	}
	if len(q) > 0 {
		url += "?" + q.Encode()
	}

	fmt.Println("URL:", url)

	cln := client.NewSSE[toolapp.VersionResponse](
		client.FmtLogger,
		client.WithBearer(os.Getenv("KRONK_TOKEN")),
	)

	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()

	ch := make(chan toolapp.VersionResponse)
	errCh, err := cln.DoWithErrors(ctx, http.MethodPost, url, nil, ch)
	if err != nil {
		return fmt.Errorf("bucky libs: unable to install whisper.cpp: %w", err)
	}

	var status string
	for ver := range ch {
		fmt.Print(ver.Status)
		status = ver.Status
	}
	fmt.Println()

	if err := <-errCh; err != nil {
		return fmt.Errorf("bucky libs: unable to install whisper.cpp: %w", err)
	}
	if status != "downloaded" {
		return fmt.Errorf("bucky libs: install did not complete successfully: %s", status)
	}

	return nil
}
