# Chapter 2: Installation & Quick Start

## Table of Contents

- [2.1 Native Quick Start](#21-native-quick-start)
- [2.2 Choose an Installation Method](#22-choose-an-installation-method)
- [2.3 Container Quick Start](#23-container-quick-start)
- [2.4 Libraries](#24-libraries)
- [2.5 Models and Data Paths](#25-models-and-data-paths)
- [2.6 Running the Server](#26-running-the-server)
- [2.7 Verify the Installation](#27-verify-the-installation)
- [2.8 Security and Next Steps](#28-security-and-next-steps)
- [2.9 CLI Reference and Shell Completion](#29-cli-reference-and-shell-completion)

---

### 2.1 Native Quick Start

This path installs Kronk on the host, downloads a starter model, and starts the
model server. The first run requires an internet connection for native
libraries and model files. These examples assume the default server settings;
an existing installation keeps its saved configuration.

**1. Install the CLI with Homebrew (macOS or Linux)**

```shell
brew install ardanlabs/kronk/kronk
```

The fully qualified formula name adds the tap and trusts only the Kronk formula.
Do not run `brew trust ardanlabs/kronk` unless you intend to trust every current
and future formula, cask, and external command published by the tap.

Other installation methods are listed in [Section 2.2](#22-choose-an-installation-method).

**2. Install the native inference libraries**

```shell
kronk libs --local
```

`--local` runs this operation on the current machine without a server. Library,
model, and catalog commands that support this flag otherwise use a running
server by default.

Kronk selects a library bundle for your operating system, architecture, and
detected hardware. If GPU detection is inconclusive or a library fails to load,
Kronk may not switch to CPU. See [Section 2.4](#24-libraries) to select CPU explicitly.

**3. Download a starter model**

```shell
kronk model pull mradermacher/Qwopus3.5-4B-Coder.Q8_0 --local
```

This coding model requires about 5.3 GB of disk space, including its multimodal
projection. On memory-constrained or CPU-only systems, start with the smaller
`unsloth/Qwen3-0.6B-Q8_0` instead, using that ID in both the pull command and
the API examples below. Disk size is not the model's runtime memory requirement.
For CPU-only inference, [configure CPU placement](#24-libraries) for that
model before starting the server. A smaller model still defaults to GPU placement.

**4. Start the server in the background**

```shell
kronk server start --api-host=127.0.0.1:11435 -d
```

The explicit host keeps this unauthenticated quick-start server reachable only
from the local machine. The API listens on `http://localhost:11435`. The
Browser UI (BUI) is enabled by default at `http://localhost:11435/admin/`.

The command can return while Kronk is still starting. Check the API before
opening the BUI:

```shell
curl --fail --show-error http://127.0.0.1:11435/v1/liveness
```

Wait for a response containing `"status":"up"`. If the connection fails,
retry after a few seconds. If it keeps failing, check
[the server logs](#26-running-the-server).

**5. Try the model**

Open `http://localhost:11435/admin/`, select **Apps → Chat**, and choose the
downloaded model. The first request takes longer because Kronk must load the
model into memory.

You can also call the API directly:

```shell
curl http://localhost:11435/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "mradermacher/Qwopus3.5-4B-Coder.Q8_0",
    "messages": [{"role": "user", "content": "Write a Go function that reverses a string."}],
    "max_tokens": 256
  }'
```

Stop the background server with:

```shell
kronk server stop
```

### 2.2 Choose an Installation Method

The CLI can run before you install inference libraries or download a model.
To generate a response, Kronk needs compatible libraries, the model files on
disk, and enough memory to load the model. The server normally installs missing
libraries at startup and loads a requested model on first use.

| Method            | Platforms                                                   | Prerequisite                                          |
| ----------------- | ----------------------------------------------------------- | ----------------------------------------------------- |
| Homebrew          | macOS and Linux                                             | Homebrew                                              |
| DEB / RPM package | Linux amd64 and arm64                                       | apt or dnf; systemd for the optional user service     |
| Release archive   | Supported release platforms                                 | None beyond the host OS                               |
| `go install`      | Platforms supported by the Go toolchain and Kronk libraries | Go 1.27.0 or later for this release                   |
| Container         | Any host supported by the selected Linux image              | Docker or another OCI runtime                         |
| Kubernetes / Helm | Linux nodes supported by the selected image                 | Helm, kubectl, a cluster, and a suitable StorageClass |

Regardless of installation method, model downloads require enough disk space,
and inference requires enough RAM or VRAM for the selected model and
configuration. Quantization, context size, KV cache type, and concurrency all
affect memory use; parameter count alone is not a reliable requirement. See
[Chapter 3: Model Configuration](https://www.kronkai.com/manual#chapter-3-model-configuration).

#### Homebrew

```shell
brew install ardanlabs/kronk/kronk
```

Homebrew automatically adds the tap and records trust for this formula. This is
narrower than `brew trust ardanlabs/kronk`, which trusts every current and future
item in the tap.

Upgrade an existing installation with:

```shell
brew upgrade ardanlabs/kronk/kronk
```

#### Linux DEB / RPM Packages

Download the `.deb` or `.rpm` for your architecture from the
[Kronk releases page](https://github.com/ardanlabs/kronk/releases).
DEB filenames use `amd64` or `arm64`; RPM filenames use `x86_64` or `aarch64`.
Install the downloaded file with your distribution's package manager, replacing
`<file>` with its filename:

```shell
# Debian / Ubuntu
sudo apt install ./<file>.deb

# Fedora / RHEL-compatible distributions
sudo dnf install ./<file>.rpm
```

Packages install `/usr/bin/kronk` and declare host runtime dependencies. Native
inference libraries are downloaded separately by `kronk libs --local` or during
normal server startup; the first download requires internet access. GPU drivers
and backend-specific runtimes must already be installed on the host. `ffmpeg` is
a recommended dependency for audio formats that need transcoding; its availability
depends on your distribution's enabled repositories. There is no Kronk apt or yum
repository, so download each new release package explicitly.

Package installation does not create an account, register a service, or start the
server. To opt into the existing systemd **user service**, run as your normal
user, **without sudo**:

```shell
kronk systemd install --boot
kronk systemd start
curl --fail http://127.0.0.1:11435/v1/liveness
```

`--boot` enables user lingering so the service starts before login and continues
after logout; this may require authorization. Installation requires an available
systemd user manager. Omit `--boot` for startup at login only. Stop any manually
started Kronk server before starting the service. No system-wide `kronk.service`
is installed; `sudo systemctl enable --now kronk` is not this installation method.

The service reuses your models, libraries, and keys under `~/.kronk` by default,
and reads optional settings from `~/.config/kronk/kronk.env`. Existing base-path
and XDG overrides still apply. See [Chapter 8 §8.8](https://www.kronkai.com/manual#88-running-as-a-systemd-service)
for configuration and security settings before exposing the server remotely.

To upgrade, install the newer package with the same apt or dnf command, then run
`kronk systemd restart` as each user running the service. The stable executable
path means re-registering the service is not required. Packages do not restart
user services automatically or replace user configuration.

Before removing the package, each user who installed a service should run:

```shell
kronk systemd uninstall
```

Then remove the binary with `sudo apt remove kronk` or `sudo dnf remove kronk`.
Models, libraries, keys, user configuration, and lingering are preserved. Package
removal does not stop or unregister user services on users' behalf.

#### Release archive

Download the archive for your operating system and architecture from the
[Kronk releases page](https://github.com/ardanlabs/kronk/releases), extract the
`kronk` executable, and place it on your `PATH`.

#### Go toolchain

```shell
go install github.com/ardanlabs/kronk/cmd/kronk@latest
```

Ensure the Go binary directory (normally `$(go env GOPATH)/bin`) is on your
`PATH`.

#### Confirm the CLI is installed

```shell
kronk --version
kronk --help
```

Use `kronk <command> --help` for the current command and flag reference rather
than relying on copied CLI output.

### 2.3 Container Quick Start

Release images are published to GHCR and Docker Hub. Each image contains the
Kronk executable, BUI, ffmpeg, and native llama.cpp and whisper.cpp libraries.
Linux amd64 images also include stable-diffusion.cpp libraries for Malina;
arm64 images do not. The tag identifies the llama.cpp backend, not a guarantee
that every inference engine uses that backend: ROCm images use Vulkan for
transcription, and CUDA images provide Vulkan or CPU for image generation.

| Tag                      | Intended hardware                              | Published platforms          |
| ------------------------ | ---------------------------------------------- | ---------------------------- |
| `latest` or `latest-cpu` | CPU inference                                  | `linux/amd64`, `linux/arm64` |
| `latest-cuda`            | NVIDIA GPU                                     | `linux/amd64`, `linux/arm64` |
| `latest-vulkan`          | AMD, NVIDIA, or Intel through Vulkan           | `linux/amd64`, `linux/arm64` |
| `latest-all`             | CPU, CUDA and Vulkan                           | `linux/amd64`, `linux/arm64` |

ROCm builds are paused because llama.cpp b13753 lacks an Ubuntu ROCm bundle.
The `latest-rocm` tag may still point to an older release. Use `latest-vulkan`
for AMD GPUs until ROCm builds resume.

Versioned tags use the form `vX.Y.Z-<variant>`. Pin a versioned tag for a
reproducible deployment; `latest-*` tags move when a release is published.

**Local CPU container**

This command binds the service only to the local machine and persists all
state in a named volume:

```shell
docker run -d \
  --name kronk \
  --restart unless-stopped \
  -e KRONK_PROCESSOR=cpu \
  -p 127.0.0.1:11435:11435 \
  -v kronk-data:/kronk \
  ghcr.io/ardanlabs/kronk:latest
```

Open `http://localhost:11435/admin/` and download a model from the catalog.
Set `ngpu-layers: -1` for that model in `/kronk/models/model_config.yaml`
as shown in [Section 2.4](#24-libraries). Run `docker restart kronk`, then
use **Apps → Chat** to test it.

**NVIDIA container**

Install the
[NVIDIA Container Toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html),
then add GPU access and use the CUDA image:

```shell
docker run -d \
  --name kronk \
  --restart unless-stopped \
  --runtime=nvidia --gpus all \
  -p 127.0.0.1:11435:11435 \
  -v kronk-data:/kronk \
  ghcr.io/ardanlabs/kronk:latest-cuda
```

**AMD ROCm container (older Linux amd64 images only)**

The host needs a ROCm-compatible GPU and kernel driver, with `/dev/kfd` and
`/dev/dri` available. Pass the host's numeric device-group IDs so the
container's non-root user can access the GPU:

```shell
docker run -d \
  --name kronk \
  --restart unless-stopped \
  --device=/dev/kfd --device=/dev/dri \
  --group-add "$(getent group video | cut -d: -f3)" \
  --group-add "$(getent group render | cut -d: -f3)" \
  --security-opt seccomp=unconfined \
  -p 127.0.0.1:11435:11435 \
  -v kronk-data:/kronk \
  ghcr.io/ardanlabs/kronk:latest-rocm
```

This ROCm example disables Docker's default seccomp filter; apply your
deployment's security policy before using it on shared infrastructure.

**Vulkan container (AMD or Intel on Linux)**

Use a compatible host kernel driver and expose the GPU render devices:

```shell
docker run -d \
  --name kronk \
  --restart unless-stopped \
  --device=/dev/dri \
  --group-add "$(getent group video | cut -d: -f3)" \
  --group-add "$(getent group render | cut -d: -f3)" \
  -p 127.0.0.1:11435:11435 \
  -v kronk-data:/kronk \
  ghcr.io/ardanlabs/kronk:latest-vulkan
```

For both examples, check `getent group video` and `getent group render`
first. If your distribution uses different device groups, substitute the
numeric GIDs that own the GPU devices on your host. These examples expose
all devices under `/dev/dri`; expose individual render nodes instead when
you need to restrict device access.

**Vulkan container (NVIDIA on Linux)**

Use the NVIDIA Container Toolkit and request graphics capabilities in
addition to compute and utility access:

```shell
docker run -d \
  --name kronk \
  --restart unless-stopped \
  --runtime=nvidia --gpus all \
  -e NVIDIA_DRIVER_CAPABILITIES=compute,utility,graphics \
  -p 127.0.0.1:11435:11435 \
  -v kronk-data:/kronk \
  ghcr.io/ardanlabs/kronk:latest-vulkan
```

Run only one of these examples at a time: they reuse the same container
name and port. Stop and remove an existing container before switching
backends; keep `kronk-data`. For production authentication, resource limits,
and a local Jetson build, see
[8.7 Container Operations](https://www.kronkai.com/manual#87-container-operations).

**Docker Compose**

The repository includes Compose files in
[`zarf/docker/kronk`](https://github.com/ardanlabs/kronk/tree/main/zarf/docker/kronk)
that store state in `~/.kronk/docker/kronk` on the host. The default file selects CPU inference
and publishes the API (`11435`) and debug server (`11445`, including metrics
and profiling) on localhost. Remove a `kronk` container started with
`docker run` first; its models are kept in the old named volume. Copy its data
to `~/.kronk/docker/kronk` before starting Compose if you want to reuse it;
Compose does not migrate existing data automatically:

```shell
docker rm -f kronk
git clone --depth 1 https://github.com/ardanlabs/kronk.git
cd kronk/zarf/docker/kronk
docker compose up -d
```

Each backend has its own self-contained file. For a GPU, use the matching
one instead of `compose.yaml`:

```shell
docker compose -f compose.cuda.yaml up -d     # NVIDIA, needs the NVIDIA Container Toolkit
docker compose -f compose.rocm.yaml up -d     # AMD with ROCm, needs /dev/kfd and /dev/dri
docker compose -f compose.vulkan.yaml up -d   # AMD or Intel with Vulkan, needs /dev/dri
```

To use the `latest-all` image, set the GPU file's image to
`ghcr.io/ardanlabs/kronk:latest-all` and keep its device access settings.
The GPU Compose files leave processor selection automatic. To require a
specific llama.cpp backend, add `KRONK_PROCESSOR=cuda`, `KRONK_PROCESSOR=rocm`,
or `KRONK_PROCESSOR=vulkan` to the service's `environment` list.

Settings, server options such as authentication, GPU details, and upgrades are
covered in [8.7 Container Operations](https://www.kronkai.com/manual#87-container-operations).

The container runs as UID/GID `10001`. A named volume needs no preparation. If
you use a host directory such as `/srv/kronk`, make it writable by that user
before starting the container:

```shell
sudo mkdir -p /srv/kronk
sudo chown -R 10001:10001 /srv/kronk
```

For pinned releases, updates, and remote operation,
see [Chapter 8: Model Server](https://www.kronkai.com/manual#87-container-operations).

**Kubernetes with Helm**

From a repository checkout, with your intended Kubernetes context selected:

```shell
helm upgrade --install kronk zarf/helm/kronk -n kronk --create-namespace \
  -f zarf/helm/kronk/examples/cpu.yaml --wait --timeout 20m
```

This installs one StatefulSet replica, a retained `50Gi` RWO data claim, and
the small `unsloth/Qwen3-0.6B-Q8_0` starter model. A default StorageClass is
required unless you select another class or an existing claim. Unlike the
local container quick start, the chart defaults to authenticated access and
disables the BUI. See [8.10 Kubernetes with Helm](https://www.kronkai.com/manual#810-kubernetes-with-helm)
for installation and essential operating warnings, and the
[chart README](https://github.com/ardanlabs/kronk/blob/main/zarf/helm/kronk/README.md)
for configuration, the first chat request, and troubleshooting. Installation is
from the local chart only. GPU examples require validation on real nodes with
compatible drivers and runtimes.

### 2.4 Libraries

Kronk needs a native llama.cpp library bundle before it can run GGUF models.
By default, the server checks the selected bundle during startup and installs
it when needed. To install it explicitly before starting the server, run:

```shell
kronk libs --local
```

The server also installs and initializes Bucky and Malina libraries by default
where supported. For a server that does not need transcription or image
generation, `--media-backends-enabled=false` skips those backend downloads and
initialization. This does not disable vision or audio input supported by a
llama.cpp model.

#### Selecting a library bundle

The default location is:

```text
~/.kronk/libraries/<os>/<arch>/<processor>/
```

Examples include `darwin/arm64/metal` and `linux/amd64/cuda`. You can install
several bundles side by side. Installing one does not make it the default.

The llama.cpp b13753 release has no Linux ROCm bundle. For AMD GPUs on Linux
amd64, set `KRONK_PROCESSOR=vulkan` for installation and startup or use the
`latest-vulkan` container. Windows amd64 still has a ROCm bundle.

On macOS, llama.cpp b13753 provides CPU and Metal bundles for Apple Silicon
only. On an Intel Mac, use the CLI with a remote Kronk server or supply a
compatible local build as described below.

Automatic selection favors a supported accelerator. CUDA 13 requires compute
capability 7.5 or newer on every visible NVIDIA GPU. If any GPU is too old or
`CUDA_VISIBLE_DEVICES` hides them all, Kronk prefers a supported ROCm or Vulkan
runtime and otherwise selects CPU. If detection is inconclusive, Kronk retains
CUDA.

If the preferred accelerator bundle reports no device, the server can switch
to another installed bundle of the same llama.cpp version that reports a
working accelerator. It does not download alternatives or guarantee CPU
fallback. Check the startup logs for the preferred and selected processors
and the reason for the selection.

`KRONK_ARCH` and `KRONK_OS` select the bundle's target architecture and
operating system. Set `KRONK_PROCESSOR` when automatic backend selection is
not appropriate, such as deliberately running CPU inference on a GPU host.
An explicit processor or library path disables the server's automatic runtime
substitution; setting only the architecture or operating system does not.

List the supported and installed bundles without a running server:

```shell
kronk libs --local --list-combinations
kronk libs --local --list-installs
```

For CPU-only inference, select both the library and the model placement.
`KRONK_PROCESSOR=cpu` selects the CPU library. It does not change the default
GPU placement for language models. Set `ngpu-layers: -1` for each model you
want to run on the CPU in `~/.kronk/models/model_config.yaml`.

For example, use this minimal file for the smaller quick-start model. If you
already have a file, merge the setting into its existing `models:` section:

```yaml
version: 2
models:
  unsloth/Qwen3-0.6B-Q8_0:
    ngpu-layers: -1
```

For a local install, select the CPU library for both commands. Setting the
variable for one command does not persist it:

```shell
KRONK_PROCESSOR=cpu kronk libs --local
KRONK_PROCESSOR=cpu kronk server start --api-host=127.0.0.1:11435
```

Use `KRONK_LIB_PATH` or `--lib-path` to select a specific llama.cpp library
directory. Restart the server after changing the processor or library path.

Kronk treats a non-empty directory without `version.json` as a read-only,
user-managed build. Default startup checks fail because the installation
metadata is missing. For a trusted build you have verified yourself, start
the server with both automatic downloads and managed verification disabled:

```shell
kronk server start --lib-path=/path/to/llama-libraries \
  --lib-download-enabled=false --lib-verify-enabled=false
```

**Disabling verification also affects Bucky and Malina.** You are responsible
for verifying the libraries and replacing your custom build with a compatible
version when you upgrade Kronk.

Linux CUDA bundles depend on CUDA runtime libraries supplied by the host. A
working `nvidia-smi` confirms the driver but not necessarily the CUDA runtime.
If the CUDA backend does not load, inspect `libggml-cuda.so` with `ldd` and
install the runtime packages appropriate for the CUDA version used by the
current bundle. The CUDA container image already includes its matching runtime.

#### Versions and upgrades

On a fresh installation, the normal command installs the llama.cpp build
pinned for the installed Kronk release and verifies the download against its
pinned release manifest. A newer installed build is retained rather than
automatically downgraded; use `--version` to select a particular release.
Once verification metadata is cached, subsequent verification can run offline.
Older installations without that metadata need an online verification first.

Prefer the pinned build. `--upgrade` opts into the latest published llama.cpp
build, which may be incompatible with the installed Kronk release:

```shell
kronk libs --local --upgrade
```

Use `kronk libs --help` for explicit version selection, cross-platform bundle
installation, and removal. The compatibility matrix is kept in the repository
[README](https://github.com/ardanlabs/kronk#project-status). Native backend
environment settings and their restart requirements are covered in
[Chapter 3](https://www.kronkai.com/manual#native-backend-environment-settings).

The 1.33.6 release candidate pins llama.cpp b13753. The b13695 bundle from
Kronk 1.33.5 is incompatible with these bindings and can crash during model
loading. Stop the server, install the matching bundle with the new CLI while
online, then restart the server:

```shell
kronk libs --local \
  --version=b13753@sha256:5a3c2cb1976e8eaf74b970054c8dced6de88241a9e07d2b9d14fbebec4cf18a9
```

Remove any conflicting `KRONK_LIB_VERSION` or automatic upgrade setting before
restarting. For other Kronk releases, use their matching native version.

##### Remote GPUs with RPC

If you use remote GPUs through llama.cpp RPC, upgrade the remote RPC servers
alongside Kronk's native runtime. b13753 uses RPC protocol 12 and cannot connect
to protocol 11 servers. Use b13753 on both ends. This does not change Kronk's
HTTP API or affect inference using only local CPUs/GPUs.

Check that your local bundle includes the RPC backend and the remote host has
the RPC server. Availability varies by build. On Linux, check dependencies with
`ldd /path/to/libggml-rpc.so`. On Debian/Ubuntu, install `libgomp1` for OpenMP.
RDMA builds also require `libibverbs1`, `librdmacm1`, and compatible hardware,
drivers, and networking. TCP-only builds do not need the RDMA packages.

#### OpenVINO preview bundles

OpenVINO targets Intel CPUs, GPUs, and NPUs on Linux amd64 and Windows amd64.
For AMD GPUs use ROCm or Vulkan. For NVIDIA GPUs use CUDA.

Linux hosts need the OpenMP runtime (`libgomp1` on Debian/Ubuntu). Windows
hosts need the Microsoft Visual C++ 2015–2022 x64 Redistributable. The bundles
include the OpenVINO 2026.5.1 runtime. Install Intel GPU or NPU drivers separately and
give the account running Kronk access to the device.

Kronk never selects OpenVINO automatically. Set these environment variables
before starting Kronk and restart after changing them:

- `KRONK_PROCESSOR=openvino` selects the OpenVINO llama.cpp bundle.
- `GGML_OPENVINO_DEVICE=CPU|GPU|GPU.<index>|NPU` selects the device used by
  OpenVINO. The default is `CPU`. Requesting an unavailable device
  reports an error listing the available devices. OpenVINO does not silently
  switch to CPU.

To install the pinned bundle and start Kronk on an Intel GPU on Linux:

```shell
export KRONK_PROCESSOR=openvino
kronk libs --local
GGML_OPENVINO_DEVICE=GPU kronk server start
```

On Windows (PowerShell):

```powershell
$env:KRONK_PROCESSOR = "openvino"
kronk libs --local
$env:GGML_OPENVINO_DEVICE = "GPU"
kronk server start
```

Check the startup logs, then send a [chat request](#27-verify-the-installation)
with the model and settings you plan to use. The first request can take longer
while OpenVINO compiles the model. Listing a device alone does not establish
that a particular model runs on it. Compare performance with `KRONK_PROCESSOR=cpu`
before choosing OpenVINO for CPU inference.

##### Memory and disk space

Keep loaded GGUF files available and unchanged until you unload the model.
On Linux and Windows GPUs, OpenVINO can release host memory and later read
the files again.
Set `GGML_OPENVINO_RELEASE_WEIGHTS=0` to retain those weights in RAM.

On Linux and Windows, `GGML_OPENVINO_MEMORY_OPTIMIZE=1` can use temporary disk
space during CPU or GPU model loading and compilation. Allow more free space
than the model size on a writable disk. Use `GGML_OPENVINO_COMPILE_MEM_SPILL_DIR`
to choose the directory or `GGML_OPENVINO_COMPILE_MEM_SPILL=0` to avoid these
writes at the cost of potentially higher RAM use. Windows does not support
the fractional RAM limit available on Linux 5.4 and newer.

##### Reusing compiled models after an upgrade

Before starting b13753, unset `GGML_OPENVINO_REQUANT_KQUANT` if you set it
to `q4_sym128` or `q4_sym128_all`. Either value now aborts startup. Remove
`GGML_OPENVINO_DISABLE_FUSED_RECURRENCE` as well. OpenVINO now ignores it.

Set `GGML_OPENVINO_COMPILED_MODEL_CACHE_DIR` to reuse compiled models across
starts. `GGML_OPENVINO_CACHE_DIR` controls a separate plugin cache. Neither
cache stores conversation history or requires clearing Kronk's IMC.

The b13753 runtime uses compiled-model cache revision 29. Rebuild older
caches in a new, dedicated directory and keep the old one for rollback.
On CPU or GPU, set `GGML_OPENVINO_COMPILED_MODEL_CACHE_ONLY=0` until you
have run each workload once. On an Intel NPU running Linux, stop the server
and run:

```shell
KRONK_PROCESSOR=openvino \
GGML_OPENVINO_DEVICE=NPU \
GGML_OPENVINO_COMPILED_MODEL_CACHE_DIR="$HOME/.cache/kronk/openvino-b13753" \
GGML_OPENVINO_SELF_CONTAINED_MMAP=0 \
kronk server start
```

Run each intended workload once. Keep the same model, device, context size,
cache directory, and compilation settings on later starts. On NPU, you can
then set `GGML_OPENVINO_SELF_CONTAINED_MMAP=1` to reduce peak RAM use. With
the compiled-model cache enabled, this setting fails if a required model is
missing from the cache. Set it back to `0` to rebuild.

For other device-specific settings and restrictions, see the
[OpenVINO guide for b13753](https://github.com/ggml-org/llama.cpp/blob/b13753/docs/backend/OPENVINO.md).

#### Bucky and Malina libraries

Speech-to-text and image generation use separate bundles. To install them
explicitly without a running server:

```shell
kronk bucky libs --local
kronk malina libs --local
```

Platform and backend support differ from llama.cpp. See
[Chapter 18: Bucky](https://www.kronkai.com/manual#182-install-whisper-libraries)
and [Chapter 19: Malina](https://www.kronkai.com/manual#192-install-stable-diffusion-libraries)
for supported bundles, models, and configuration.

### 2.5 Models and Data Paths

List the starter catalog and download a model directly on the host:

```shell
kronk catalog list --local
kronk model pull unsloth/Qwen3-0.6B-Q8_0 --local
```

Model sources may be canonical `provider/model` IDs, Hugging Face URLs, or
repository-and-quantization shorthands. Run
`kronk model pull --help` for all accepted forms. To pin both the repository
and file, use `owner/repo/file.gguf` or a Hugging Face `blob` or `resolve` URL.
Kronk then resolves that exact file only within that repository.

The default data layout is:

```text
~/.kronk/
├── catalog/
│   └── catalog.yaml
├── libraries/
│   └── <os>/<arch>/<processor>/
├── lora/
│   └── [<organization>/]<adapter>.gguf
├── models/
│   ├── model_config.yaml
│   └── <provider>/<family>/<model files>
├── bucky-libraries/
├── bucky-models/
├── malina-libraries/
├── malina-models/
└── keys/
```

Set `KRONK_BASE_PATH` or the global `--base-path` flag to select a different
data root. This does not move existing files; migrate them separately when
reusing an installation. Use the same root for local management commands and
the server. Official containers set it to `/kronk`.

The Windows service instead defaults to `%ProgramData%\Kronk`, not your
interactive user's `~/.kronk`. Select a custom service data root with the
existing global `--base-path` or `KRONK_BASE_PATH` at installation. Use that
same root explicitly when preparing models and libraries with `--local`.

The `lora` directory holds optional, user-provided LoRA adapter GGUF files.
Kronk does not download these files. See
[Chapter 3 §3.7](https://www.kronkai.com/manual#lora-adapters) for placement
and configuration.

`models/model_config.yaml` contains server settings and overrides for language,
Bucky, and Malina models, including language-model variants. Kronk creates it
when absent and preserves existing edits. Restart the server after changing it.
Do not copy configuration values based only on model size; use
[Chapter 3](https://www.kronkai.com/manual#chapter-3-model-configuration) for context, cache, GPU, and
sampling settings. To write it interactively, run `kronk config`; see
[Chapter 8 §8.5](https://www.kronkai.com/manual#85-model-configuration-files).

### 2.6 Running the Server

Start in the foreground:

```shell
kronk server start --api-host=127.0.0.1:11435
```

Stop a foreground server with Ctrl-C. To run in the background instead:

```shell
kronk server start --api-host=127.0.0.1:11435 -d
```

The background process writes logs to `~/.kronk/kronk.log` by default.
To see the last ten lines and follow new output, run:

```shell
kronk server logs
```

Press Ctrl-C to stop following the logs. The server keeps running. To stop
the background server, run:

```shell
kronk server stop
```

If you selected another data root, use the same `--base-path` or
`KRONK_BASE_PATH` for logs and stop commands. A background launch can return
while startup is still in progress; follow the logs and verify the API before
sending inference requests.

The server defaults to `127.0.0.1:11435` for local-only access. The API and BUI
share port `11435`; the BUI is enabled by default and is served under
`/admin/`. Disable it for a headless server with:

```shell
kronk server start \
  --api-host=127.0.0.1:11435 \
  --web-admin-enabled=false
```

Peer downloads are separately controlled by `KRONK_DOWNLOAD_ENABLED`, which
defaults to `false`. It shares this server's models and library bundles with
other Kronk servers on the network.

See [Chapter 8](https://www.kronkai.com/manual#chapter-8-model-server) for server flags, model pooling,
runtime paths, and deployment operations.

#### Run as a Linux Service (systemd)

With Kronk installed in a permanent location, run these as your normal user:

```shell
kronk systemd install
kronk systemd start
kronk systemd status
```

The user service uses your existing `~/.kronk` by default and
enables startup at login. Use `kronk systemd install --boot` instead to
enable startup before login and operation after logout (may require
authorization). Stop any manually started server before starting the service.
Use `kronk systemd stop` and `kronk systemd logs` for this process, not the
detached-server commands. See [Chapter 8 §8.8](https://www.kronkai.com/manual#88-running-as-a-systemd-service)
for configuration, upgrades, and removal.

#### Run as a macOS Agent (launchd)

With Kronk installed in a permanent location, run these as your normal user:

```shell
kronk launchd install
kronk launchd start
kronk launchd status
```

The LaunchAgent uses your existing `~/.kronk` by default and enables startup
at desktop login. Stop any manually started server before starting the
agent. Use `kronk launchd stop` and `kronk launchd logs` to manage it.
This is a per-user agent, not a system-wide service or a before-login boot
service. See [Chapter 8 §8.9](https://www.kronkai.com/manual#89-running-as-a-launchd-agent)
for configuration, upgrades, logs, and removal.

#### Run as a Windows Service

Place `kronk.exe` at a permanent absolute path in an administrator-controlled
directory, such as `C:\Program Files\Kronk`. In an elevated PowerShell with
that directory on `PATH`, stop any manually started server, then run:

```powershell
kronk service install
kronk service start
kronk service status
curl.exe http://localhost:11435/v1/liveness
```

Installation registers automatic startup without starting the server. The
default account is `NT AUTHORITY\LocalService`, with data under
`%ProgramData%\Kronk`; it does not reuse your interactive profile's data.
Use `kronk service stop` and `kronk service logs`, not detached-server
commands. `status` reports Windows Service Control Manager state, not HTTP
readiness. The service workflow is unverified on Windows. Before relying on it,
follow the Windows 11 acceptance procedure in
[Chapter 8 §8.12](https://www.kronkai.com/manual#812-running-as-a-windows-service).

### 2.7 Verify the Installation

For a native installation, check the CLI and local bundles first. For a
container or remote server, skip to the HTTP checks and use the server's URL.

```shell
kronk --version
kronk libs --local --list-installs
```

The first command prints the installed Kronk version. The second lists managed
bundles on this machine. An installed bundle does not guarantee that the server
can load it or use the intended accelerator.

If authentication is enabled, add `-H "Authorization: Bearer $KRONK_TOKEN"`
to protected requests. Health endpoints remain public.

Check server liveness:

```shell
curl --fail http://localhost:11435/v1/liveness
```

A healthy server returns HTTP 200 with `"status":"up"`. This confirms the API
is responding. Next, check which models the server recognizes:

```shell
curl --fail http://localhost:11435/v1/models
```

Look for the downloaded model's `id` in the `data` array. If it is missing,
check that the download finished and that the server and local commands use
the same [data root](#25-models-and-data-paths).

Test the starter model from Section 2.1, or substitute another downloaded
chat model's ID:

```shell
curl http://localhost:11435/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "mradermacher/Qwopus3.5-4B-Coder.Q8_0",
    "messages": [{"role": "user", "content": "Hello!"}],
    "max_tokens": 100
  }'
```

A successful response contains a `choices` array with an assistant message.
This confirms that the server can load the selected model and generate a
response. The wording varies by model and sampling settings.

### 2.8 Security and Next Steps

The native server defaults to open API access. Do not publish port `11435`
to an untrusted network until authentication and TLS termination are configured.
The BUI, management endpoints, and inference endpoints have separate security
controls; see [Chapter 12: Security & Authentication](https://www.kronkai.com/manual#chapter-12-security-and-authentication)
before operating a shared or internet-reachable server.

Continue with:

- [Chapter 3: Model Configuration](https://www.kronkai.com/manual#chapter-3-model-configuration) for
  memory, context, GPU, cache, and sampling settings.
- [Chapter 8: Model Server](https://www.kronkai.com/manual#chapter-8-model-server) for server operation
  and deployment.
- [Chapter 12: Security & Authentication](https://www.kronkai.com/manual#chapter-12-security-and-authentication)
  before exposing the service.
- [Chapter 14: Client Integration](https://www.kronkai.com/manual#chapter-14-client-integration) to connect
  an editor or coding agent.
- [Chapter 18: Bucky](https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription) for speech-to-text.
- [Chapter 19: Malina](https://www.kronkai.com/manual#chapter-19-malina-image-generation) for image generation.

### 2.9 CLI Reference and Shell Completion

The BUI's **Docs → CLI** reference and `kronk --help` list commands, flags,
declared defaults, and examples. Use this manual for workflows, environment
settings, and service configuration. Defaults shown in help are not necessarily
the effective server settings: saved configuration and environment variables
can supply values for flags you do not set. Chapter 8 describes server defaults
and configuration precedence.

Shell completion is available for Bash, Fish, PowerShell, and Zsh. For the
current session:

```shell
# Bash
source <(kronk completion bash)

# Fish
kronk completion fish | source

# PowerShell
kronk completion powershell | Out-String | Invoke-Expression

# Zsh (initialize compinit first if your shell has not already done so)
autoload -Uz compinit && compinit
source <(kronk completion zsh)
```

For future sessions, save Fish output to `~/.config/fish/completions/kronk.fish`,
or add the PowerShell command to your profile. Save Bash output to your installed
bash-completion directory (`/etc/bash_completion.d/kronk` on many Linux systems,
or `$(brew --prefix)/etc/bash_completion.d/kronk` with Homebrew). For Zsh, save the
output as `_kronk` in a directory on `$fpath`, then initialize completion in your
shell startup file. Create the destination directory if needed and use a location
your account can write to. `kronk completion <shell> --help` describes shell-specific
options such as omitting descriptions.

---
