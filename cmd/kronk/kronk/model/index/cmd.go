package index

import (
	"errors"
	"fmt"
	"time"

	"github.com/ardanlabs/kronk/cmd/kronk/client"
	"github.com/ardanlabs/kronk/sdk/tools/models"
	"github.com/spf13/cobra"
)

var Cmd = &cobra.Command{
	Use:   "index",
	Short: "Rebuild the model index",
	Long: `Rebuild the model index for fast model access

Environment Variables (web mode - default):
      KRONK_TOKEN         (required when auth enabled)  Authentication token for the kronk server.
      KRONK_WEB_API_HOST  (default localhost:11435)  IP Address for the kronk server.

Environment Variables (--local mode):
      KRONK_BASE_PATH  Base path for kronk data (models, libraries, catalog, model_config)
      KRONK_MODELS     (default: $HOME/.kronk/models)  The path to the models directory`,
	Args: cobra.NoArgs,
	RunE: main,
}

func init() {
	Cmd.Flags().Bool("local", false, "Run without the model server")
	Cmd.Flags().Duration("timeout", time.Minute, "Maximum wait for a server rebuild (e.g. 30m)")
	Cmd.MarkFlagsMutuallyExclusive("local", "timeout")
}

func main(cmd *cobra.Command, args []string) error {
	return run(cmd)
}

func run(cmd *cobra.Command) error {
	local, _ := cmd.Flags().GetBool("local")
	if !local {
		timeout, _ := cmd.Flags().GetDuration("timeout")
		if timeout <= 0 {
			return errors.New("--timeout must be positive")
		}
		return runWeb(cmd.Context(), timeout)
	}

	mdls, err := models.NewWithPaths(client.GetBasePath(cmd))
	if err != nil {
		return fmt.Errorf("unable to create models system: %w", err)
	}

	return runLocal(cmd.Context(), mdls)
}
