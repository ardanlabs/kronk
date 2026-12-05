package libs

import (
	"context"
	"fmt"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/ardanlabs/kronk/cmd/kronk/client"
	"github.com/ardanlabs/kronk/cmd/server/app/domain/toolapp"
	"github.com/ardanlabs/kronk/sdk/bucky"
	"github.com/ardanlabs/kronk/sdk/tools/bucky/libs"
)

// installOpts captures the parsed install-related CLI flags. Exactly
// one of install/list/listCombo/remove should be true when isInstallOp
// returns true; runInstall* functions return an error otherwise.
type installOpts struct {
	basePath  string
	arch      string
	os        string
	processor string
	version   string
	install   bool
	list      bool
	listCombo bool
	remove    bool
}

// isInstallOp reports whether any install-related flag was supplied.
func (o installOpts) isInstallOp() bool {
	return o.install || o.list || o.listCombo || o.remove
}

// requireTriple validates that arch/os/processor were all supplied for
// operations that need a specific install identity.
func (o installOpts) requireTriple() error {
	if o.arch == "" || o.os == "" || o.processor == "" {
		return fmt.Errorf("--arch, --os, and --processor are all required for this operation")
	}
	return nil
}

// runInstallLocal handles every install-related subcommand against an
// in-process libs.Libs without contacting a running server.
func runInstallLocal(ctx context.Context, opts installOpts) error {
	if opts.listCombo {
		printCombinations(libs.SupportedCombinations())
		return nil
	}

	lib, err := libs.New(libs.WithBasePath(opts.basePath))
	if err != nil {
		return fmt.Errorf("bucky libs: install: %w", err)
	}

	switch {
	case opts.list:
		tags, err := lib.List()
		if err != nil {
			return fmt.Errorf("bucky libs: list installs: %w", err)
		}
		printInstallTags(lib, tags)
		return nil

	case opts.remove:
		if err := opts.requireTriple(); err != nil {
			return err
		}
		if err := lib.Remove(opts.arch, opts.os, opts.processor); err != nil {
			return fmt.Errorf("bucky libs: remove install: %w", err)
		}
		fmt.Printf("removed install arch=%s os=%s processor=%s\n", opts.arch, opts.os, opts.processor)
		return nil

	case opts.install:
		if err := opts.requireTriple(); err != nil {
			return err
		}
		if !libs.IsSupported(opts.arch, opts.os, opts.processor) {
			return fmt.Errorf("bucky libs: unsupported combination arch=%s os=%s processor=%s", opts.arch, opts.os, opts.processor)
		}

		ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
		defer cancel()

		if _, err := lib.DownloadFor(ctx, bucky.FmtLogger, opts.arch, opts.os, opts.processor, opts.version); err != nil {
			return fmt.Errorf("bucky libs: install: %w", err)
		}
		fmt.Println()

		printUseHint(lib, opts.arch, opts.os, opts.processor)
		return nil
	}

	return fmt.Errorf("bucky libs: no install operation requested")
}

// runInstallWeb handles every install-related subcommand by issuing
// requests to a running model server using the same client transport
// as the existing bucky CLI commands.
func runInstallWeb(ctx context.Context, opts installOpts) error {
	switch {
	case opts.listCombo:
		return webListCombinations()

	case opts.list:
		return webListInstalls()

	case opts.remove:
		if err := opts.requireTriple(); err != nil {
			return err
		}
		return webMutateInstall(http.MethodDelete, "/v1/bucky/libs/installs", opts)

	case opts.install:
		if err := opts.requireTriple(); err != nil {
			return err
		}
		return webPullInstall(ctx, opts)
	}

	return fmt.Errorf("bucky libs: no install operation requested")
}

func webListCombinations() error {
	var resp toolapp.CombinationsResponse
	if err := webRequest(http.MethodGet, "/v1/bucky/libs/combinations", nil, &resp); err != nil {
		return err
	}

	combos := make([]libs.Combination, len(resp.Combinations))
	for i, c := range resp.Combinations {
		combos[i] = libs.Combination{Arch: c.Arch, OS: c.OS, Processor: c.Processor}
	}
	printCombinations(combos)
	return nil
}

func webListInstalls() error {
	var resp toolapp.BundleListResponse
	if err := webRequest(http.MethodGet, "/v1/bucky/libs/installs", nil, &resp); err != nil {
		return err
	}

	tags := make([]libs.VersionTag, len(resp.Bundles))
	for i, v := range resp.Bundles {
		tags[i] = libs.VersionTag{
			Version:   v.Version,
			Arch:      v.Arch,
			OS:        v.OS,
			Processor: v.Processor,
		}
	}
	printInstallTags(nil, tags)
	return nil
}

func webMutateInstall(method string, path string, opts installOpts) error {
	q := neturl.Values{}
	q.Set("arch", opts.arch)
	q.Set("os", opts.os)
	q.Set("processor", opts.processor)

	var resp toolapp.BundleActionResponse
	if err := webRequest(method, path, q, &resp); err != nil {
		return err
	}

	fmt.Printf("%s install arch=%s os=%s processor=%s\n", resp.Status, resp.Arch, resp.OS, resp.Processor)
	return nil
}

func webPullInstall(ctx context.Context, opts installOpts) error {
	q := neturl.Values{}
	q.Set("arch", opts.arch)
	q.Set("os", opts.os)
	q.Set("processor", opts.processor)
	if opts.version != "" {
		q.Set("version", opts.version)
	}

	url, err := client.DefaultURL("/v1/bucky/libs/pull")
	if err != nil {
		return fmt.Errorf("bucky libs: default url: %w", err)
	}
	url += "?" + q.Encode()

	cln := client.NewSSE[toolapp.VersionResponse](
		client.FmtLogger,
		client.WithBearer(os.Getenv("KRONK_TOKEN")),
	)

	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()

	ch := make(chan toolapp.VersionResponse)
	errCh, err := cln.DoWithErrors(ctx, http.MethodPost, url, nil, ch)
	if err != nil {
		return fmt.Errorf("bucky libs: install: %w", err)
	}

	var status string
	for ver := range ch {
		fmt.Print(ver.Status)
		status = ver.Status
	}
	fmt.Println()
	if err := <-errCh; err != nil {
		return fmt.Errorf("bucky libs: install: %w", err)
	}
	if status != "downloaded" {
		return fmt.Errorf("bucky libs: install did not complete successfully: %s", status)
	}
	return nil
}

func webRequest(method string, path string, query neturl.Values, response any) error {
	url, err := client.DefaultURL(path)
	if err != nil {
		return fmt.Errorf("bucky libs: default url: %w", err)
	}
	if len(query) > 0 {
		url += "?" + query.Encode()
	}

	cln := client.New(
		client.NoopLogger,
		client.WithBearer(os.Getenv("KRONK_TOKEN")),
	)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	if err := cln.Do(ctx, method, url, nil, response); err != nil {
		return fmt.Errorf("bucky libs: request: %w", err)
	}

	return nil
}

func printCombinations(combos []libs.Combination) {
	if len(combos) == 0 {
		fmt.Println("no combinations available")
		return
	}
	fmt.Printf("%-10s %-10s %-10s\n", "OS", "ARCH", "PROCESSOR")
	for _, c := range combos {
		fmt.Printf("%-10s %-10s %-10s\n", c.OS, c.Arch, c.Processor)
	}
}

// printInstallTags prints the installed bundles. When lib is non-nil
// the active install (matching lib.LibsPath) is annotated with
// "(active)".
func printInstallTags(lib *libs.Libs, tags []libs.VersionTag) {
	if len(tags) == 0 {
		fmt.Println("no installs found")
		return
	}

	var activeTriple [3]string
	if lib != nil {
		activeTriple = [3]string{lib.OS(), lib.Arch(), lib.Processor()}
	}

	fmt.Printf("%-10s %-10s %-10s %-10s %s\n", "OS", "ARCH", "PROCESSOR", "VERSION", "")
	for _, t := range tags {
		flag := ""
		if lib != nil && [3]string{t.OS, t.Arch, t.Processor} == activeTriple {
			flag = "(active)"
		}
		fmt.Printf("%-10s %-10s %-10s %-10s %s\n", t.OS, t.Arch, t.Processor, t.Version, flag)
	}
}

// printUseHint prints the environment variable a user must export to
// load the install for the supplied triple as the active runtime
// libraries.
func printUseHint(lib *libs.Libs, arch string, opSys string, processor string) {
	path := filepath.Join(lib.Root(), opSys, arch, processor)
	fmt.Println("To use this install at runtime, set:")
	fmt.Printf("  export KRONK_BUCKY_LIB_PATH=%s\n", path)
}
