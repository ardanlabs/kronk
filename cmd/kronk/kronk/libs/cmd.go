package libs

import (
	"github.com/ardanlabs/kronk/cmd/kronk/client"
	"github.com/spf13/cobra"
)

var Cmd = &cobra.Command{
	Use:   "libs",
	Short: "Install or upgrade llama.cpp libraries",
	Long: `Install or upgrade llama.cpp libraries.

Kronk requires llama.cpp shared libraries for runtime inference. This command
downloads and installs the appropriate library version for your hardware platform.

The command auto-detects your system architecture (amd64/arm64), operating system
(linux/bookworm/trixie/darwin/windows), and processor type
(cpu/metal/cuda/rocm/vulkan).

The well-known default version is pinned to the SHA-256 of its release manifest.
The manifest authenticates the selected platform archive and is cached with the
installation so subsequent library verification can run without network access.

HARDWARE BACKENDS

  cpu   - CPU-only inference (macOS bundles require Apple Silicon)
  metal - Apple Silicon GPU acceleration (macOS)
  cuda  - NVIDIA GPU acceleration
  rocm  - AMD GPU acceleration
  vulkan - Cross-platform GPU acceleration
  openvino - Preview acceleration for Intel CPUs, GPUs, and NPUs (Linux/Windows amd64)

The b13331 OpenVINO bundles use 2026.5.1. This release requests the older
2026.5 filenames, so automatic OpenVINO downloads fail. Use the standard
CPU bundle or supply a verified OpenVINO build through KRONK_LIB_PATH.

MODES

  Web Mode (default): Installs via the running server at localhost:11435.
  Local Mode (--local): Direct download without requiring a server.

ENVIRONMENT VARIABLES (Local Mode)

  KRONK_ARCH       - Architecture: amd64, arm64
  KRONK_LIB_PATH   - Library directory path
  KRONK_OS         - Operating system: linux, bookworm, trixie, darwin, windows
  KRONK_PROCESSOR  - Hardware backend: cpu, cuda, metal, openvino, rocm, vulkan`,
	Example: `
  # Install the well-known default version of the libraries
  kronk libs --local

  # Track and install the latest published llama.cpp release
  kronk libs --local --upgrade

  # Install CUDA libraries explicitly
  KRONK_PROCESSOR=cuda kronk libs --local

  # List supported (arch, os, processor) combinations
  kronk libs --list-combinations

  # Install a Linux/CUDA bundle alongside the active install
  kronk libs --install --arch=amd64 --os=linux --processor=cuda

  # List installed library bundles
  kronk libs --list-installs

  # Remove an install
  kronk libs --remove-install --arch=amd64 --os=linux --processor=cuda

  # Switch to a previously installed bundle by setting KRONK_LIB_PATH
  export KRONK_LIB_PATH=~/.kronk/libraries/linux/amd64/cuda`,
	Args: cobra.NoArgs,
	RunE: main,
}

func init() {
	Cmd.Flags().Bool("local", false, "Run without the model server")
	Cmd.Flags().Bool("upgrade", false, "Track the latest llama.cpp release instead of the well-known default version")
	Cmd.Flags().String("version", "", "Download a specific llama.cpp version, optionally VERSION@sha256:DIGEST")

	Cmd.Flags().Bool("install", false, "Install for the supplied --arch/--os/--processor triple (lands in its own folder under the libraries root)")
	Cmd.Flags().String("arch", "", "Architecture for triple-aware install operations (amd64, arm64)")
	Cmd.Flags().String("os", "", "Operating system for triple-aware install operations (linux, bookworm, trixie, darwin, windows)")
	Cmd.Flags().String("processor", "", "Processor for triple-aware install operations (cpu, cuda, metal, openvino, rocm, vulkan)")
	Cmd.Flags().Bool("list-combinations", false, "List supported (arch, os, processor) combinations and exit")
	Cmd.Flags().Bool("list-installs", false, "List installed library bundles under the libraries root and exit")
	Cmd.Flags().Bool("remove-install", false, "Remove the install matching --arch/--os/--processor")
}

func main(cmd *cobra.Command, args []string) error {
	return run(cmd)
}

func run(cmd *cobra.Command) error {
	local, _ := cmd.Flags().GetBool("local")
	upgrade, _ := cmd.Flags().GetBool("upgrade")
	version, _ := cmd.Flags().GetString("version")

	tripleInstall, _ := cmd.Flags().GetBool("install")
	arch, _ := cmd.Flags().GetString("arch")
	opSys, _ := cmd.Flags().GetString("os")
	processor, _ := cmd.Flags().GetString("processor")
	listCombinations, _ := cmd.Flags().GetBool("list-combinations")
	listInstalls, _ := cmd.Flags().GetBool("list-installs")
	removeInstall, _ := cmd.Flags().GetBool("remove-install")

	// Honor the persistent --base-path flag (falls back to KRONK_BASE_PATH
	// env var inside GetBasePath) so local-mode installs land under the
	// requested directory instead of the user's home.
	basePath := client.GetBasePath(cmd)

	opts := installOpts{
		basePath:  basePath,
		arch:      arch,
		os:        opSys,
		processor: processor,
		version:   version,
		install:   tripleInstall,
		list:      listInstalls,
		listCombo: listCombinations,
		remove:    removeInstall,
	}

	if opts.isInstallOp() {
		if local {
			return runInstallLocal(cmd.Context(), opts)
		}
		return runInstallWeb(cmd.Context(), opts)
	}

	if local {
		return runLocal(cmd.Context(), basePath, upgrade, version)
	}
	return runWeb(cmd.Context(), upgrade, version)
}
