// Package libs provides the "bucky libs" sub-command code.
package libs

import (
	"github.com/ardanlabs/kronk/cmd/kronk/client"
	"github.com/spf13/cobra"
)

// Cmd is the cobra command for "kronk bucky libs". It manages the
// whisper.cpp shared libraries that the whisper runtime loads at
// startup.
var Cmd = &cobra.Command{
	Use:   "libs",
	Short: "Install or upgrade whisper.cpp libraries",
	Long: `Install or upgrade whisper.cpp libraries.

Kronk's whisper backend (bucky) requires whisper.cpp shared libraries
for runtime inference. This command downloads and installs the
appropriate library bundle for your hardware platform under the bucky
libraries root (default: ~/.kronk/bucky-libraries/).

MODES

  Web Mode (default): Installs through the model server at
    /v1/bucky/libs/pull.
  Local Mode (--local): Direct download without requiring a server.

The command auto-detects your system architecture (amd64/arm64),
operating system (linux/darwin/windows), and processor type
(cpu/metal/cuda/cuda12/cuda13/vulkan). Automatic Linux CUDA selection
prefers CUDA 13 when the driver, visible GPUs, and runtime libraries support
it; otherwise it uses compatible CUDA 12, Vulkan, or CPU.

HARDWARE BACKENDS

  cpu    - CPU-only inference (works on all systems)
  metal  - Apple Silicon GPU acceleration (macOS, universal slice)
  cuda   - NVIDIA CUDA 12 GPU acceleration (Linux, Windows; legacy alias)
  cuda12 - NVIDIA CUDA 12 GPU acceleration (Linux, Windows)
  cuda13 - NVIDIA CUDA 13 GPU acceleration (Linux only)
  vulkan - Cross-platform GPU acceleration (Linux)

ENVIRONMENT VARIABLES

  KRONK_ARCH             - Architecture: amd64, arm64
  KRONK_BUCKY_LIB_PATH   - Whisper library directory path
  KRONK_OS               - Operating system: linux, darwin, windows
  KRONK_PROCESSOR        - Hardware backend: cpu, cuda, cuda12, cuda13, metal, vulkan`,
	Example: `
  # Install the default whisper.cpp libraries for the current host.
  kronk bucky libs

  # Track and install the latest published whisper.cpp release.
  kronk bucky libs --local --upgrade

  # Install a specific whisper.cpp version.
  kronk bucky libs --version=v1.7.0

  # List supported (arch, os, processor) combinations.
  kronk bucky libs --list-combinations

  # Install a Linux/CUDA bundle alongside the active install.
  kronk bucky libs --install --arch=amd64 --os=linux --processor=cuda

  # Install the Linux CUDA 13 bundle (requires CUDA 13 runtime and cuBLAS).
  kronk bucky libs --install --arch=amd64 --os=linux --processor=cuda13

  # List installed library bundles.
  kronk bucky libs --list-installs

  # Remove an install.
  kronk bucky libs --remove-install --arch=amd64 --os=linux --processor=cuda

  # Switch to a previously installed bundle by setting KRONK_BUCKY_LIB_PATH.
  export KRONK_BUCKY_LIB_PATH=~/.kronk/bucky-libraries/linux/amd64/cuda`,
	Args: cobra.NoArgs,
	RunE: main,
}

func init() {
	Cmd.Flags().Bool("local", false, "Run without the model server")
	Cmd.Flags().Bool("upgrade", false, "Track the latest whisper.cpp release instead of the well-known default version")
	Cmd.Flags().String("version", "", "Download a specific whisper.cpp version instead of the default")

	Cmd.Flags().Bool("install", false, "Install for the supplied --arch/--os/--processor triple (lands in its own folder under the libraries root)")
	Cmd.Flags().String("arch", "", "Architecture for triple-aware install operations (amd64, arm64)")
	Cmd.Flags().String("os", "", "Operating system for triple-aware install operations (linux, darwin, windows)")
	Cmd.Flags().String("processor", "", "Processor for triple-aware install operations (cpu, cuda, cuda12, cuda13, metal, vulkan)")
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
		return runDefaultLocal(cmd.Context(), basePath, upgrade, version)
	}
	return runDefaultWeb(cmd.Context(), upgrade, version)
}
