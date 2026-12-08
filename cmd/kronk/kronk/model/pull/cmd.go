package pull

import (
	"fmt"

	"github.com/ardanlabs/kronk/cmd/kronk/client"
	"github.com/ardanlabs/kronk/sdk/tools/models"
	"github.com/spf13/cobra"
)

var Cmd = &cobra.Command{
	Use:   "pull <SOURCE>",
	Short: "Pull a model from the web",
	Long: `Pull a model from the web.

The source may be:
  - A canonical id: unsloth/Qwen3-0.6B-Q8_0
  - A full HuggingFace URL: https://huggingface.co/org/repo/resolve/main/model.gguf
  - A short form: org/repo/model.gguf
  - A shorthand: owner/repo:Q4_K_M (auto-resolves files via HuggingFace API)
  - With hf.co prefix: hf.co/owner/repo:Q4_K_M
  - With revision: owner/repo:Q4_K_M@revision

By default the projection file (when applicable) is located automatically.
Canonical ids consult ~/.kronk/catalog/catalog.yaml first, then query the specified
provider and persist the resolution. Multi-file (split) models are downloaded
in full when the resolver expands them. Successful pulls update the catalog so
the next request becomes a cache hit.

Complete installed files are reused by default. Use --update to check upstream
for changed model files and companions and download verified replacements.

Use --proj <URL> to pin a projection file. Use --draft <URL> with
--draft-method <mtp|dspark|dflash2|conventional> to pin a draft companion.
Companions are installed as <method>-<target-model-id>.gguf. Companion download
support does not establish compatibility: inference requires a qualified matching
target and companion. Compatible companions activate in speculation auto mode;
use speculation disabled for target-only execution.
Companion URLs must be fully qualified HuggingFace URLs:
  - With an id source the resolver is consulted to expand split shards.
    Any companion you pin replaces the resolver's choice; any companion
    you do not pin is still auto-resolved (the draft companion is always
    fetched when the catalog knows about it).
  - With a URL source the model file at that URL is paired directly
    with the supplied companion URLs — no resolver lookup.

Environment Variables (web mode - default):
      KRONK_TOKEN         (required when auth enabled)  Authentication token for the kronk server.
      KRONK_WEB_API_HOST  (default localhost:11435)  IP Address for the kronk server.

Environment Variables (--local mode):
      KRONK_BASE_PATH  Base path for kronk data (models, libraries, catalog, model_config)
      KRONK_MODELS     (default: $HOME/.kronk/models)  The path to the models directory`,
	Args: cobra.ExactArgs(1),
	RunE: run,
}

func init() {
	Cmd.Flags().Bool("local", false, "Run without the model server")
	Cmd.Flags().Bool("update", false, "Check upstream and download changed model files and companions")
	Cmd.Flags().String("proj", "", "Fully qualified projection (mmproj) URL to pin")
	Cmd.Flags().String("draft", "", "Fully qualified draft companion URL to pin (requires --draft-method)")
	Cmd.Flags().String("draft-method", "", "Draft companion method: mtp, dspark, dflash2, or conventional (requires --draft)")
}

func run(cmd *cobra.Command, args []string) error {
	local, _ := cmd.Flags().GetBool("local")
	update, _ := cmd.Flags().GetBool("update")
	projURL, _ := cmd.Flags().GetString("proj")
	draftURL, _ := cmd.Flags().GetString("draft")
	draftMethod, _ := cmd.Flags().GetString("draft-method")
	if (draftURL == "") != (draftMethod == "") {
		return fmt.Errorf("--draft and --draft-method must be supplied together")
	}
	method, err := models.ParseDraftMethod(draftMethod)
	if err != nil {
		return fmt.Errorf("--draft-method: %w", err)
	}
	draft := models.CatalogDraft{Method: method, URL: draftURL}
	ctx := cmd.Context()

	if !local {
		return runWeb(ctx, args[0], projURL, draft, update)
	}

	basePath := client.GetBasePath(cmd)

	mdls, err := models.NewWithPaths(basePath)
	if err != nil {
		return fmt.Errorf("unable to create models system: %w", err)
	}

	return runLocal(ctx, mdls, args[0], projURL, draft, update)
}
