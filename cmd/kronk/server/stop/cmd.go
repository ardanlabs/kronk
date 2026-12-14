package stop

import (
	"github.com/spf13/cobra"
)

var Cmd = &cobra.Command{
	Use:   "stop",
	Short: "Stop the Kronk model server",
	Long:  `Request shutdown from the specific server started with --detach. For an OS-managed service, use "kronk systemd stop" on Linux, "kronk launchd stop" on macOS, or "kronk service stop" on Windows.`,
	Args:  cobra.NoArgs,
	RunE:  main,
}

func main(cmd *cobra.Command, args []string) error {
	return run(cmd)
}

func run(cmd *cobra.Command) error {
	return runLocal(cmd)
}
