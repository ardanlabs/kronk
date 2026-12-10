# Chapter 8: Model Server

## Table of Contents

- [8.1 Server Lifecycle](#81-server-lifecycle)
- [8.2 Local and Server-Backed CLI Commands](#82-local-and-server-backed-cli-commands)
- [8.3 Essential Server Configuration](#83-essential-server-configuration)
- [8.4 Model Pool and Resource Budgets](#84-model-pool-and-resource-budgets)
- [8.5 Model Configuration Files](#85-model-configuration-files)
- [8.6 Catalog Operations](#86-catalog-operations)
- [8.7 Container Operations](#87-container-operations)
- [8.8 Running as a systemd Service](#88-running-as-a-systemd-service)
- [8.9 Running as a launchd Agent](#89-running-as-a-launchd-agent)
- [8.10 Kubernetes with Helm](#810-kubernetes-with-helm)
- [8.11 Related Administration Guides](#811-related-administration-guides)
- [8.12 Running as a Windows Service](#812-running-as-a-windows-service)

---

The Kronk model server provides OpenAI-compatible inference APIs and manages
downloaded models, native libraries, and loaded model instances. This chapter
focuses on operating that server. Installation is covered in
[Chapter 2](https://www.kronkai.com/manual#chapter-2-installation-quick-start), while model-level tuning belongs in
[Chapter 3](https://www.kronkai.com/manual#chapter-3-model-configuration).

## 8.1 Server Lifecycle

Start the server in the foreground:

```shell
kronk server start
```

The API listens on `127.0.0.1:11435` by default and is reachable only from the
local machine. To expose it on another interface, set `--api-host` explicitly,
restrict access with a firewall or private network, and configure the
authorization described in [Chapter 12](https://www.kronkai.com/manual#chapter-12-security-and-authentication).

To bind only to the local machine:

```shell
kronk server start --api-host=127.0.0.1:11435
```

Run the server in the background with:

```shell
kronk server start --detach
```

Detached mode records the process ID and redirects server output to these
paths by default:

```text
~/.kronk/kronk.pid
~/.kronk/kronk.log
```

Setting `KRONK_BASE_PATH` before starting the detached server selects that root
for both files; existing files are not moved.

Use these commands for a detached server:

```shell
kronk server logs
kronk server stop
```

`server logs` follows the detached log file, and `server stop` signals the
process recorded in the PID file. A foreground server logs to its terminal and
should be stopped with the normal terminal or service-manager signal instead.

The server handles `SIGINT` and `SIGTERM` and allows in-flight work to stop
within the configured shutdown timeout.

## 8.2 Local and Server-Backed CLI Commands

Model and catalog commands use the running server by default:

```shell
kronk catalog list
kronk model pull unsloth/Qwen3-0.6B-Q8_0
```

The client connects to `localhost:11435` unless `KRONK_WEB_API_HOST` or the
corresponding host flag selects another server.

Add `--local` to operate directly on files and libraries without contacting a
server:

```shell
kronk catalog list --local
kronk model pull unsloth/Qwen3-0.6B-Q8_0 --local
kronk libs --local
```

`kronk config` always works on local files; see
[Editing the file with kronk config](https://www.kronkai.com/manual#editing-the-file-with-kronk-config).

Local mode is useful for initial setup, offline administration, and installing
models into a stopped server's data directory. Use server-backed mode when
administering a remote host or when browser progress needs to observe the
operation.

## 8.3 Essential Server Configuration

Common settings can be supplied as flags or environment variables:

| Flag | Environment variable | Effective default | Purpose |
| ---- | -------------------- | ----------------- | ------- |
| `--api-host` | `KRONK_WEB_API_HOST` | `127.0.0.1:11435` | Main API bind address |
| `--debug-host` | `KRONK_WEB_DEBUG_HOST` | `127.0.0.1:11445` | Metrics and profiling bind address |
| `--inference-timeout` | `KRONK_WEB_INFERENCE_TIMEOUT` | `60m` | Total timeout for inference admission, preparation, slot waiting, and generation |
| `--write-timeout` | `KRONK_WEB_WRITE_TIMEOUT` | `61m` | HTTP response write timeout; `0` disables it, otherwise it must exceed the inference timeout |
| `--base-path` | `KRONK_BASE_PATH` | `~/.kronk` | Root for Kronk data |
| `--lib-path` | `KRONK_LIB_PATH` | Detected bundle under `<base>/libraries` | Exact llama.cpp library directory |
| `--lib-version` | `KRONK_LIB_VERSION` | unset | llama.cpp release, optionally pinned as `VERSION@sha256:<64-hex-digest>` |
| `--lib-verify-enabled` | `KRONK_LIB_VERIFY_ENABLED` | `true` | Verify selected llama.cpp, whisper.cpp, and stable-diffusion.cpp bundles before loading them |
| `--processor` | `KRONK_PROCESSOR` | Detected host backend | Processor bundle such as `metal`, `cuda`, `rocm`, `vulkan`, or `cpu` |
| `--arch` | `KRONK_ARCH` | Host architecture | Library-bundle architecture override |
| `--os` | `KRONK_OS` | Host operating system | Library-bundle operating-system override |
| `--bucky-lib-path` | `KRONK_BUCKY_LIB_PATH` | Detected bundle under `<base>/bucky-libraries` | Exact whisper.cpp library directory |
| `--model-config-file` | `KRONK_POOL_MODEL_CONFIG_FILE` | `<base>/models/model_config.yaml` | Per-model overrides |
| `--budget-percent` | `KRONK_POOL_BUDGET_PERCENT` | `0` (100% dedicated VRAM, 85% system RAM) | Override the model-pool memory budget |
| `--models-in-pool` | `KRONK_POOL_MODELS_IN_POOL` | `10` | Maximum loaded entries in each model pool |
| `--pool-ttl` | `KRONK_POOL_TTL` | `0m` | Idle model retention time; `0` disables idle expiration |
| `--web-admin-enabled` | `KRONK_WEB_ADMIN_ENABLED` | `true` | Serve the BUI under `/admin/` |
| `--authorization-mode` | `KRONK_AUTHORIZATION_MODE` | `open` | Select the API access policy |
| `--download-enabled` | `KRONK_DOWNLOAD_ENABLED` | `false` | Share this server's models and library bundles with other Kronk servers on the network (peer downloads) |
| `--lib-download-enabled` | `KRONK_LIB_DOWNLOAD_ENABLED` | `true` | Download or update the llama.cpp library during server startup |
| `--media-backends-enabled` | `KRONK_MEDIA_BACKENDS_ENABLED` | `true` | Download and load the Bucky and Malina native backends during server startup |
| `--allow-upgrade` | `KRONK_ALLOW_UPGRADE` | `false` | Opt in to automatic native-library upgrades |
| `--llama-log` | `KRONK_LLAMA_LOG` | `0` | Enable or disable llama.cpp logging |
| `--moxie-enabled` | `KRONK_MOXIE_ENABLED` | `false` | Enable Moxie fine-tuning storage and Temporal workers |
| `--moxie-address` | `KRONK_MOXIE_ADDRESS` | `127.0.0.1:7233` | Temporal server address |
| `--moxie-namespace` | `KRONK_MOXIE_NAMESPACE` | `default` | Temporal namespace |
| `--moxie-models` | `KRONK_MOXIE_MODELS` | unset | Comma-separated approved training model IDs |
| `--moxie-root` | `KRONK_MOXIE_ROOT` | `~/.moxie` | Moxie storage directory |
| `--moxie-database-url` | `KRONK_MOXIE_DATABASE_URL` | unset | PostgreSQL URL or `host:port[?options]`; empty uses file storage |
| `--moxie-database-password` | `KRONK_MOXIE_DATABASE_PASSWORD` | unset | Password for address shorthand; ignored with full URLs or DSNs |

Most server configuration flags map to environment variables, but names follow
the server's configuration hierarchy rather than a universal text conversion.
For example, `--budget-percent` maps to `KRONK_POOL_BUDGET_PERCENT`.
`--detach` is a CLI process-control flag and has no environment equivalent.

Run the following for the complete current list, including HTTP timeouts,
CORS, tracing, external authentication, processor selection, and library
overrides:

```shell
kronk server start --help
```

Keep tokens and passwords in protected environment or secret-manager settings,
not shared shell scripts. `--insecure-logging` can expose prompts and model
configuration and should be limited to controlled debugging.

### Moxie fine-tuning

Moxie is disabled by default. Disabled Moxie does not initialize its storage or
dataset catalog, connect to its database, or start Temporal workers. Other Kronk
inference services remain available.

To enable it with an approved training model:

```shell
kronk server start --moxie-enabled --moxie-models=ggml-org/gemma-3-1b-it-Q8_0
```

Fine-tuning requires Temporal at `--moxie-address`, an existing configured
namespace, and a nonempty approved-model list. Missing
model downloads do not block startup or empty dashboard histories; the model
must be downloaded before submitting training that uses it.

Kronk can start before PostgreSQL or Temporal is available. Enabled Moxie connects
and starts its workers on the first authorized fine-tuning API request. If this
fails, the request returns `503 Service Unavailable`; a later request tries again.
After starting the dependencies, select **Refresh** on the dashboard. Restarting
Kronk is not required. Workers do not start until fine-tuning is first used.

Once connected, Moxie retains its database pool and Temporal clients through
ordinary service outages and reconnects when the services return. Requests that
need an unavailable service can fail with `503`, or `504` if their deadline
expires. Requests have a one-minute limit, or the caller's earlier deadline.
The SQL-backed run list can still show saved observations while Temporal is
unavailable. No failed submission is automatically replayed by an HTTP request.
Other Kronk inference services remain available throughout these outages.

In the fine-tuning dashboard, **Stop** requests a resumable stop, not permanent
cancellation. **Stopping…** means the current operation is finishing and saving;
wait for **Stopped**, then select **Resume** to continue the same run with its
original dataset version and settings. Preparation keeps its saved records;
new training runs also save optimizer progress and evaluation answers. Stopped
runs release their worker and do not consume active-work time limits while idle.

During PDF extraction, Stop waits for the current batch of up to 10 pages to
finish and be saved, then stops before submitting the next batch to Docling.
Resume reuses saved batches and converts only the remaining pages. Saved batches
survive a Docling or Kronk restart when the run's storage is preserved. This does
not interrupt a conversion halfway through a batch, and conversion time is not
bounded by the page count. Word documents are converted as one operation, so Stop
waits for the whole Word conversion to finish and be saved.

An explicitly stopped run remains stopped after restarting Kronk. Preserve its
Moxie storage at the same path, PostgreSQL catalog, Temporal history, base model,
and computation backend. Missing, corrupt, or incompatible committed training
checkpoints fail rather than silently restarting optimization. Tokenization can
repeat after resuming; completed optimizer updates and saved evaluation answers
are restored. An abrupt crash can repeat computation since the last committed
checkpoint; it is not equivalent to waiting for an acknowledged Stop.

Training runs submitted before durable training checkpoints were introduced
retain their original in-memory pause behavior: keep Kronk running to resume
those runs. Previously cancelled runs remain **Cancelled**, without Resume.
**Delete** is separate and permanent: review its confirmation before removing
a stopped or finished run and its selected artifacts. Resume checkpoints remain
in the run's workspace until deletion and require additional disk space.

The equivalent `model_config.yaml` settings are all under `kms.moxie`:

```yaml
kms:
  moxie:
    enabled: true
    address: 127.0.0.1:7233
    namespace: default
    models:
      - ggml-org/gemma-3-1b-it-Q8_0
    root: ""
    database-url: ""
    database-password: ""
```

An empty `root` uses `~/.moxie`. To use PostgreSQL, provide the connection URL
through `KRONK_MOXIE_DATABASE_URL` and initialize its schema with
`make moxie-up` from the repository before using fine-tuning. Keep database
credentials out of shared command lines and configuration files.

For the local Compose services, set these variables in your project's `.env`:

```shell
export KRONK_MOXIE_DATABASE_URL='localhost:5432'
export KRONK_MOXIE_DATABASE_PASSWORD='your-postgres-password'
export KRONK_MOXIE_TEMPORAL_DATABASE_PASSWORD='your-temporal-password'
```

Docker Compose reads the same `KRONK_MOXIE_DATABASE_PASSWORD` as Kronk and uses
`KRONK_MOXIE_TEMPORAL_DATABASE_PASSWORD` for Temporal's database roles. This Temporal
password is only used by Docker Compose; Kronk connects to Temporal's API and does
not connect to its database. The API connection uses `KRONK_MOXIE_ADDRESS`
(default `127.0.0.1:7233`) and `KRONK_MOXIE_NAMESPACE` (default `default`).
For existing databases, keep the original password values; changing these variables does not reset stored
database credentials. Run `make moxie-up` to start the dependencies.

Kronk constructs the URL with user `postgres`, database `moxiedb`, and the password
from `KRONK_MOXIE_DATABASE_PASSWORD`, safely encoding special characters. This shorthand
requires a nonempty password and defaults to `sslmode=disable` for local Compose.
It also accepts PostgreSQL query options, for example
`localhost:5432?sslmode=require&connect_timeout=10`. An explicit `sslmode` overrides
the local default, and other options are passed through to PostgreSQL. Use a full
PostgreSQL URL to select a different user or database; full URLs remain unchanged
and do not use `KRONK_MOXIE_DATABASE_PASSWORD`. Restart `make kronk-server-moxie` after
changing `.env`.

There is no separate `kms.training` configuration block or training enable
switch. Move older `kms.training` settings into `kms.moxie`, and change the
environment-variable prefix from `KRONK_TRAINING_` to `KRONK_MOXIE_`.

### Runtime selection and overrides

With no processor or library-path override, server startup detects a preferred
llama.cpp backend and verifies it before native libraries are loaded. CUDA 13
requires compute capability 7.5 or newer on every visible NVIDIA GPU. Older or
hidden CUDA devices cause host detection to prefer an available ROCm or Vulkan
runtime and then CPU. If compatibility cannot be determined conclusively,
Kronk retains the preferred backend.

Kronk also probes the installed preferred accelerator bundle. It changes to a
different installed bundle only when the preferred bundle positively reports
no accelerator and a same-version alternative positively reports a device.
This probe never installs another bundle. The startup log records the preferred
and selected processors and the reason for the decision.

`--processor` and `--lib-path`, or their environment equivalents, are strict
operator choices and disable automatic fallback. A custom non-empty library
directory without `version.json` is treated as a read-only user-managed build;
Kronk does not upgrade or replace it. To use such a build, explicitly disable
automatic llama.cpp downloading and managed-bundle verification with
`--lib-download-enabled=false --lib-verify-enabled=false`. Default startup
checks otherwise fail because managed installation metadata is absent.
`--base-path` selects the root for managed libraries and other Kronk data; it
does not migrate existing data. `--lib-path` selects the llama.cpp location
specifically. Restart after changing native library selection settings.

Set `--lib-download-enabled=false` or `KRONK_LIB_DOWNLOAD_ENABLED=false` to
skip the automatic llama.cpp download at startup. Kronk still loads the library
selected by `--lib-path` or `KRONK_LIB_PATH`.

Set `--media-backends-enabled=false` or
`KRONK_MEDIA_BACKENDS_ENABLED=false` to skip automatic Bucky and Malina bundle
downloads and native backend initialization. This does not affect llama.cpp
download or initialization.

Library verification is enabled by default and applies to llama.cpp and the
enabled Bucky and Malina native backends. Kronk verifies a runtime before its
device probe or native initialization. Installation or verification failures
normally stop server startup; native initialization failures after verification
can leave the affected backend unavailable while the server continues. For
llama.cpp releases without per-file digests, Kronk logs that post-install
verification is unavailable and can continue. Set `--lib-verify-enabled=false`
or `KRONK_LIB_VERIFY_ENABLED=false` to disable verification; do this only for
libraries you independently trust.

For an externally pinned llama.cpp check, set `--lib-version` or
`KRONK_LIB_VERSION` to `VERSION@sha256:<64-hex-digest>`. The digest identifies
Yzma's release manifest, which identifies the platform archives and their
installed files. The default llama.cpp and whisper.cpp versions already include
their published manifest digests. The builders publish each manifest as a
release asset, GitHub records its SHA-256, and Kronk carries that digest as the
trust anchor. Yzma and Bucky validate the manifest and selected archive during
download; startup verification then hashes the extracted files against the
authenticated manifest. Post-install verification requires an install record
and per-file hashes in the release manifest.

Bucky performs separate whisper.cpp runtime selection. Its managed bundles
live below `<base>/bucky-libraries`, and `KRONK_BUCKY_LIB_PATH` authoritatively
selects a different bundle or user-managed build. It does not use
`--lib-path`/`KRONK_LIB_PATH`. See
[Chapter 18 §18.2](https://www.kronkai.com/manual#182-install-whisper-libraries)
for Bucky's CUDA, Vulkan, and CPU fallback rules.

## 8.4 Model Pool and Resource Budgets

Kronk keeps loaded models in memory to avoid paying model-load latency on every
request. Three settings govern retention:

- `budget-percent` controls memory admission.
- `models-in-pool` places a count limit on each backend pool.
- `pool-ttl` unloads entries that remain unused past the configured duration.
  Set it to `0` to keep loaded models resident regardless of inactivity. This
  does not prevent eviction caused by the pool-count limit, memory pressure,
  explicit unload, or server shutdown.

When `budget-percent` is omitted, zero, or negative, each dedicated GPU gets a
budget of 100% of its VRAM with no fixed reserve, and system RAM keeps its 85%
budget. Unified-memory systems such as Apple Silicon still use one host-memory
pool. On a machine with both GPU types, only dedicated GPUs get the new default.

When you set `budget-percent` to `1`–`100` through the flag, environment, or
`kms.pool.budget-percent`, each separately budgeted GPU gets that percentage
of its memory minus 256 MiB. The system RAM budget uses the configured
percentage minus five percentage points, with a floor of zero. For example,
explicitly setting `90` gives dedicated GPUs 90% minus 256 MiB and system RAM 85%.

Admission uses predicted model, KV-cache, and runtime memory. These predictions
are planning estimates, not a guarantee that every backend allocation will
succeed. Context size, cache types, sequence count, CPU offload, and model
architecture all affect the estimate.

After a model and its target, draft/MTP, and projection contexts are initialized,
Kronk checks the backend's live free-memory report before publishing the model to
the pool. CUDA and ROCm loads that no longer retain the configured headroom are
unloaded and rejected with an insufficient-memory error. Metal and Vulkan
checks are advisory: Metal reports a recommended working-set limit rather than
physical unified-memory capacity, while Vulkan drivers without the memory-budget
extension can report the entire heap as free. CPU backends do not expose a
portable live-memory value and skip this check.

On multi-GPU systems, Kronk accounts for llama.cpp's model distribution across
the selected devices. Automatic splits use available GPUs, while explicit
`devices` and `tensor-split` configuration control the proportions. Each
assigned share must fit within that GPU's individual budget; unused capacity on
another card cannot satisfy an over-budget share.

For a load that can fit the configured budget, Kronk can evict one or more idle
entries from the requesting backend's pool to satisfy its count or memory
limit. For memory pressure it prefers an entry that frees enough memory without
unloading a needlessly large model, then falls back to the coldest idle entry.
Models with active streams are not evicted. If no idle entry in that pool can
make room, the request returns server busy. A load that exceeds the entire
applicable budget is rejected without evicting existing entries; reduce its
sizing or change the budget rather than retrying unchanged.

The LLM, Bucky, and Malina pools share one byte budget, but each has its own
count limit and eviction candidates. An idle model in another backend's pool
is not automatically evicted to admit the request; explicitly unload it or
allow its TTL to expire when necessary. Bucky installation and pool behavior
are covered in [Chapter 18](https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription).

Resource usage and eviction events are available through the logging and
metrics described in [Chapter 15](https://www.kronkai.com/manual#chapter-15-observability).

## 8.5 Model Configuration Files

The server reads per-model overrides from:

```text
~/.kronk/models/model_config.yaml
```

Kronk seeds the file on first use and preserves edits across upgrades. Entries
are merged over hardware-analysis recommendations rather than replacing the
entire runtime configuration.

Version 2 makes this the single configuration file for the server and all model
backends. Version 1 files containing only `kms` and `models` remain readable.
The top-level shape is:

```yaml
version: 2
kms:
  web:
    api-host: 127.0.0.1:11435
    debug-host: 127.0.0.1:11445
    read-timeout: 30s
    write-timeout: 61m
    inference-timeout: 60m
    idle-timeout: 1m
    shutdown-timeout: 1m
    cors-allowed-origins: ["*"]
    admin:
      enabled: true
      session-duration: 12h
      password-sha-256: 18511e63760230cd17291273b607e7e13da2a2bb9a1750e0becdac08185a3c11
  auth:
    host: ""
    tls:
      enabled: false
      ca-file: ""
      server-name: ""
    local:
      issuer: kronk project
  authorization:
    mode: open # open, management, authenticated, or full-protected
  mcp:
    enabled: true
    host: ""
    auth-enabled: false
    brave-api-key: ""
  download:
    enabled: false
  tempo:
    host: localhost:4317
    service-name: kronk
    probability: 0.25
  pool:
    # budget-percent: 90  # Optional override. Omit for full dedicated VRAM.
    models-in-pool: 10
    ttl: 0m
  base-path: ""
  lib-path: ""
  bucky-lib-path: ""
  malina-lib-path: ""
  lib-version: ""
  lib-download-enabled: true
  lib-verify-enabled: true
  media-backends-enabled: true
  arch: ""
  os: ""
  processor: ""
  allow-upgrade: false
  insecure-logging: false
  hf-token: ""
  llama-log: 0
models:
  owner/model:
    context-window: 8192
    nseq-max: 2
bucky-models:
  tiny:
    nseq-max: 2
malina-models:
  sd-1.5:
    concurrency: 2
```

The built-in defaults apply when a `kms` key is omitted. Configuration
precedence is built-in defaults, then `kms` YAML, then `KRONK_*` environment
variables, then explicitly supplied `kronk server start` flags. The
`--model-config-file` flag and `KRONK_POOL_MODEL_CONFIG_FILE` environment
variable select the YAML file itself and therefore remain outside the file.
The default file location is resolved from the command-line/environment base
path before YAML is read; setting `kms.base-path` inside the file does not
select a different configuration file.
The backend sections are top-level mappings alongside `models`. Bucky keys are
the short IDs shown by `kronk bucky model list`; Malina keys are bundle IDs
shown by `kronk malina model list`. Restart the server after changing them.

Automatic tuning is enabled by default in the model server. An explicit
`context-window` or `nseq-max` in this file is treated as a fixed sizing
constraint, not a value the tuner may reduce. When KV cache types are omitted,
the server tries `f16` and then `q8_0` for that exact context and concurrency;
it never automatically quantizes below `q8_0`. See
[Chapter 3 §3.2](https://www.kronkai.com/manual#32-automatic-tuning) for the
complete selection order and recommended configuration style.

Use another file without replacing the default:

```shell
kronk server start --model-config-file=./my-model_config.yaml
```

or:

```shell
KRONK_POOL_MODEL_CONFIG_FILE=./my-model_config.yaml kronk server start
```

The file format, variants, configuration keys, and tuning workflow are
documented in [Chapter 3](https://www.kronkai.com/manual#chapter-3-model-configuration). The repository's
commented reference file is `zarf/kms/model_config.yaml`.

### Editing the file with kronk config

`kronk config` is an interactive terminal tool that writes this file. It asks
questions, shows the result, and saves it. It works on local files and does not
need a running server.

```shell
kronk config
```

Existing settings are filled in when an entry is opened, including model
variants. Settings not already in the file start on their defaults; leaving
those defaults writes nothing, so Kronk's defaults and AutoTune still apply.
Esc goes back one question. In a multi-select list, `[ ]` means unselected
and `[x]` means selected: press Space to select items, then Enter to continue.

Press `ctrl+q` or `ctrl+c` while editing to quit. When there are pending
changes, choose **Save and quit**, **Discard and quit**, or **Continue
editing** (the default). Saving still validates the answers; invalid answers
must be corrected, and memory warnings still need review. A failed save
keeps the changes open instead of quitting. With no pending changes, quitting
exits immediately.

Colors follow the terminal's background, also when it switches between light
and dark while the tool runs. When a light terminal shows faint, hard to read
text, the terminal didn't report its background (this can happen through tmux
or ssh): run `kronk config --theme light`, or `--theme dark` for the opposite
case. A fixed `--theme` doesn't follow switches.

Each question says what the setting does, gives a tip on when to change it,
and names the key it writes. In a terminal at least 120 columns wide, an
answers column on the right lists every question asked so far and the ones
still ahead, with the answer to each; defaults are marked `(default)`. At any
size, `ctrl+o` opens that list full screen. Enter on an answer opens that
question, and the questions go on from there to the review, as usual. During
the questions, the list ends with a **Review and save** button: it goes
straight to the review, and the questions not reached keep their answers (the
values in the file, or the defaults). A question that still needs an answer
opens first. Esc closes the list.

#### Start

1. **This machine or another one.** It decides the files offered next and,
   for a model, the hardware the questions and the memory check use.
2. **Config file.** For this machine, the file the server reads comes first
   (`KRONK_POOL_MODEL_CONFIG_FILE`, otherwise
   `<base-path>/models/model_config.yaml`), then `model_config*.yaml` files in
   the current directory. For another machine, the file to copy there:
   `model_config.yaml` in the current directory (new when it doesn't exist
   yet), then the other `model_config*.yaml` files there; the file this
   machine's server reads is not offered. Any other path, including a new
   file, also works.
3. **A model or the server settings.**
4. **The hardware** (models only). This machine's GPUs, GPU memory, and RAM
   are detected through llama.cpp, so its libraries must be installed. For
   another machine, enter its GPU count, GPU type, memory per GPU, and RAM;
   the libraries are not needed.

These first questions have the same answers list as the model questions:
beside them in a wide terminal, and full screen with `ctrl+o`, where Enter on
an answer goes back to that question.
5. **The model.** First the kind of model: chat, embeddings, rerank,
   decision, audio (whisper) or image, each with its number of models, or
   **All models** to search every kind. Then the models of that kind; press
   `/` to search. Installed models come first, then the catalog. A model whose
   download never finished is listed as `incomplete` and treated as a catalog
   model. A catalog chat model is configured from its GGUF header alone, which
   is fetched and cached; any catalog or incomplete model is offered for
   download after saving. When a chat model already has entries in the file,
   pick the one to change or add a variant (`model/NAME`).

A box then shows the model's architecture, the machine, and what AutoTune picks
for the model on that hardware. When AutoTune's pick may not fit the target GPU,
the box warns under it with the memory it needs; the review checks the answers
themselves.

#### Model questions

Questions that do not apply to the model or the machine are skipped. For
example, MoE questions are skipped for a dense model, and multi-GPU questions
for a machine with one GPU. `enable_thinking` and `reasoning_effort` are asked
only when the chat template the server would use reads them: the `template`
answer, a `.jinja` file in the `jinja` folder, or the GGUF's own template.
`numa` is asked when part of the model runs on the CPU, unless this machine
has a single NUMA node.

The GGUF metadata tells whether the model generates text. Embedding, rerank
and decision models don't, so they are only asked the loading, memory and
throughput settings: not sampling, thinking, the chat template, its
variables, speculation or the conversation cache.

For a model with a projector (mmproj), the inputs it takes come from the
projector's own header (`clip.has_vision_encoder`, `clip.has_audio_encoder`),
read from the local file or fetched for a catalog model. The box shows them,
the projector questions name them, and `image-token-budget` is asked only when
the projector takes images. When the header can't be read, the projector
questions are all asked.

| Group | Settings |
| ----- | -------- |
| Essentials | `context-window`, with the YaRN keys when it is longer than the training context; `nseq-max` |
| Behavior | `template`, `enable_thinking`, `reasoning_effort`, `chat-template-kwargs` |
| Sampling | `temperature`, `top_p`, `top_k`, `min_p`, `max_tokens`, `repeat_penalty`, `frequency_penalty`, `presence_penalty` |
| Memory and GPU | `cache-type-k`, `cache-type-v`, `ngpu-layers`, `offload-kqv`, `moe`, `numa`, `flash-attention`, `swa-full`, `load-mode`, `lazy-mode` |
| Multiple GPUs | `devices`, `split-mode`, `main-gpu`, `tensor-split` |
| Throughput | `queue-depth`, `admission-timeout`, `prefill-batch-size`, `prefill-batch-size-while-generating` (generation only), `kv-cache-mode`, `nthreads`, `nthreads-batch`, `incremental-cache`, `cache-min-tokens`, `imc-session-capacity` |
| Features | `speculation`, `draft-model`, `adapters`, `proj-on-cpu`, `proj-device`, `image-token-budget`, `image-batch-token-capacity`, `insecure-logging` |
| Audio (`bucky-models`) | `nseq-max`, `queue-depth`, `admission-timeout`, `nthreads` |
| Image (`malina-models`) | `concurrency`, `queue-depth`, `admission-timeout`, `cpu-threads` |

Template variables are one `name=value` per line, with YAML values. Adapters
are one per line: an ID from the `lora` folder or an absolute `.gguf` path,
with an optional `=scale`; an empty local `lora` folder does not hide this
question. Generation and batch CPU thread counts can be set independently.
The KV precision choices include `f8_e4m3` for models and backends that support
FP8. A separate draft model has its own GPU selection, primary GPU, layer
offload count, and tensor split. Image batch capacity reserves room for
complete image chunks without changing the image detail budget.

The tool does not ask for settings that a request sets better (`seed`, DRY,
XTC, `grammar`) or that AutoTune or the GGUF own (`physical-batch-size`,
`rope-freq-base`, the YaRN factors, `op-offload`, `tensor-buft-overrides`).
Add them to the file by hand when needed.

#### Server settings

Pick the sections to change: web server, auth, authorization, MCP, downloads,
tracing, model pool, or runtime. Sections with values in the file start
selected. The questions are generated from the server's configuration, so a
new `kms` key is asked without changes to the tool. `base-path` is not asked,
because the server finds this file through it.

Secrets are masked and never shown; an empty answer keeps the value in the
file. On a secret question, `ctrl+x` marks the saved value for removal;
press it again to keep the value instead. Removal takes effect only after
saving. The admin password is entered as a password and written as its SHA-256.

#### Review and save

The review shows the changes and the entry or `kms` section exactly as it will
be written. To change an answer, `ctrl+o` opens the same list; the questions
go on from the picked one, and **Review and save** in the list comes back to
the review without walking through the rest. Esc goes back to the last
question, and esc again walks back through them. For a chat model the review also:

- runs the memory check with the answers on the chosen hardware. When the
  answers do not fit, it offers the fixes that do fit, each with the memory it
  needs: a smaller context, a `q8_0` KV cache, fewer requests at the same time,
  or `q8_0` with a smaller context. Keeping the answers is also possible.
- lists combinations that Kronk refuses when it loads the model, such as a
  quantized V cache with flash attention disabled, or fewer cached
  conversations than admitted requests. Saving waits until they are changed.

Saving rewrites only that entry or the `kms` section; other entries, sections,
and comments are kept. The result is checked before it replaces the file, and
the previous file is kept as `<file>.bak`.

Restart the server to apply the changes. A file written for another machine
goes to that machine as `~/.kronk/models/model_config.yaml`, or is selected
there with `KRONK_POOL_MODEL_CONFIG_FILE`.

When the model is not installed yet, the tool then shows its pull command
(`kronk model pull --local <id>`, or the `kronk bucky` / `kronk malina`
command for audio and image models) with two buttons: **Copy command**,
and **Install now**, the default, which downloads it with progress (Esc
cancels). Esc skips both and goes to **All done!**, where Esc comes back
here while the model is still not downloaded (`q` quits). A config for
another machine only offers the copy, to run there. The configuration is saved
first, so a cancelled or failed download keeps it.

**All done!** then sums up the file, its backup, the entry written (or that
Kronk's defaults apply when there was nothing to write), where the model is
installed or the command still to run, and how the server picks up the file.
**Configure another model** starts over with the same file and machine;
**Exit configuration tool**, the default, quits, as does `q`.

## 8.6 Catalog Operations

The personal model catalog is stored at
`~/.kronk/catalog/catalog.yaml`. Kronk seeds it with a starter catalog and adds
resolved model information as models are discovered or downloaded.

Common operations are:

```shell
# List catalog entries and local validation state.
kronk catalog list

# Inspect one entry.
kronk catalog show unsloth/Qwen3-0.6B-Q8_0

# Download a model and reconcile its catalog metadata.
kronk model pull unsloth/Qwen3-0.6B-Q8_0

# Remove the catalog entry and its downloaded files.
kronk catalog remove unsloth/Qwen3-0.6B-Q8_0
```

Catalog entries identify the provider, source family, revision, files, sizes,
and detected capabilities. Chat templates come from downloaded GGUF metadata
and are not stored as catalog configuration.

Model pulls reuse complete installed files by default, without checking whether
upstream changed. This applies to CLI local and server modes, SDK downloads, and
the BUI model and catalog pull pages. Missing or incomplete files are still
downloaded.

Use `--update` to check the selected upstream files for changes and download
verified replacements:

```shell
kronk model pull --local --update unsloth/Qwen3-0.6B-Q8_0
# Ask the running model server to update its copy instead:
kronk model pull --update unsloth/Qwen3-0.6B-Q8_0
```

In the BUI, select an installed model and use **Update → Check for Updates**.
API clients opt in with `"update": true` in `POST /v1/kronk/models/pull`.
SDK callers pass `models.DownloadOptions{Update: true}` to
`DownloadWithProgress` or `DownloadDraftURLsWithProgress`.
Unchanged files are reused without downloading their bodies. Changed model
shards, projectors, and draft companions are downloaded and verified before
replacing each installed file. An update transfer or checksum failure is reported
as an error and leaves that file's previous installed copy intact; a later
explicit update retries the transfer.

A branch revision such as `main` follows updates to that branch when an update
is requested. To lock a file,
use its full HuggingFace URL with a commit ID in place of `main`, for example
`https://huggingface.co/OWNER/REPO/resolve/COMMIT_ID/model.gguf`. Pin companion
URLs separately when they must also remain fixed. Offline pulls can reuse a
complete installed copy, but cannot check whether upstream changed. Ordinary
model loading does not check for updates or replace files; unload and reload an
already loaded model to use updated files.

Catalog schema version 3.2 describes a draft companion independently of its
decoding method. A model can declare one optional `draft` with a `method` of
`mtp`, `dspark`, `dflash2`, or `conventional`:

```yaml
version: "3.2"
models:
  ggml-org/Inkling-2-Mini-Q8_0:
    provider: ggml-org
    family: Inkling-2-Mini-GGUF
    revision: main
    files:
      - Inkling-2-Mini-Q8_0.gguf
    draft:
      method: dflash2
      file: dflash2-Inkling-2-Mini-Q8_0.gguf
      original: Inkling-2-Mini-DFlash2-Draft-BF16.gguf
      url: https://huggingface.co/maternion/Inkling-2-Mini-DFlash2-GGUF/resolve/main/Inkling-2-Mini-DFlash2-Draft-BF16.gguf
    draft_checked: true
    capabilities:
      draft: dflash2
```

`file` is the installed companion filename next to the target model. `original`
is its upstream repository-relative path. An explicit `url` selects the exact
download source, including another repository or a nested folder; without it,
the source is built from the target's provider, family, revision, and
`draft.original`. The optional `size` is the companion's byte count.
`draft_checked` records whether automatic companion discovery has completed;
set it to `true` when configuring a companion explicitly.

Automatic MTP discovery skips the sidecar when the target's GGUF headers
confirm a supported embedded head. This applies to fresh model-level
HuggingFace pulls and unchecked catalog entries, including sharded targets.
An inconclusive header check retains the discovered sidecar. An explicit
catalog `draft` block takes precedence over embedded-head detection; remove
that block to stop selecting the sidecar. Existing installed files are not
deleted automatically.

For newly resolved models and unchecked catalog entries, Kronk automatically
discovers a matching `dspark-<family>` or `dflash2-<family>`
companion with a `.gguf` or `.gguf_file` extension. It searches for a
companion in the same repository directory as the target. Quantization suffixes
may differ; Q8_0 companions are preferred, with remaining ties ordered by
upstream path. The installed name is `<method>-<target-model-id>.gguf`.
DSpark and DFlash2 files are excluded from automatic target-model selection.
Existing MTP companion selection takes precedence; DSpark is preferred over
DFlash2 during uncataloged discovery. Explicit catalog draft metadata overrides
discovery. A companion in another directory
or repository requires an explicit `draft` block, as in the example above.
Entries with `draft_checked: true` are not rescanned automatically; set it to
`false` to request discovery during catalog reconciliation.

Catalog pulls download the declared companion automatically:

```shell
kronk model pull ggml-org/Inkling-2-Mini-Q8_0
```

To override the companion for a pull, supply both `--draft` and
`--draft-method`. The same flags work with `--local`:

```shell
kronk model pull ggml-org/Inkling-2-Mini-Q8_0 \
  --draft-method dflash2 \
  --draft https://huggingface.co/maternion/Inkling-2-Mini-DFlash2-GGUF/resolve/main/Inkling-2-Mini-DFlash2-Draft-BF16.gguf
```

Methods are `mtp`, `dspark`, `dflash2`, and `conventional`. Overrides are installed as
`<method>-<target-model-id>.gguf`, even when the source uses `.gguf_file`.
For catalog IDs, overriding the draft preserves the catalog projection;
`--proj` overrides that projection independently. With a direct model URL and
explicit overrides, only the supplied companions are downloaded.
The BUI's HF Pull screen provides the same draft-method and URL override;
the catalog Pull panel previews the catalog companion without needing an override.

Declaring a draft makes it available to the downloader, not automatically to
every inference method. Both shipped Inkling targets,
`ggml-org/Inkling-2-Mini-Q8_0` and `unsloth/Inkling-2-Mini-UD-Q8_K_XL`,
select the BF16 DFlash2 companion above. It installs next to each target as
`dflash2-<target-model-id>.gguf`; the installed filename does not change the
sidecar's BF16 quantization. Compatible companions activate automatically in
`auto` mode with three proposals; no explicit speculation or draft-count
configuration is required. Greedy and positive-temperature text requests support
`temperature`, `top_k`, `top_p`, and `min_p`, plus existing token suppression.
Positive-temperature verification uses rejection sampling with the companion's
sparse proposal distribution. Set `speculation: disabled` to turn off all
drafting or `speculation: dflash2` to require a compatible DFlash2 sidecar at model load.
A file-less `draft-model: {ndraft: 3}` limits proposals without selecting a
classic draft. The trained block size minus its anchor caps proposals;
a larger override cannot increase that limit. DSpark remains supported through
an explicitly selected compatible DSpark companion and `speculation: dspark`.
It cannot use a DFlash2 companion, and the reverse is also true.

Grammar, adaptive-P, DRY, repeat/frequency/presence penalties, and XTC visibly
fall back to target-only with `unsupported-sampling`; a repeat penalty of 1.0
and frequency/presence penalties of 0 leave penalties disabled. Media requests
visibly fall back with `unsupported-media`. Text IMC session and System cache
checkpoints pair the target prefix with independent companion state.
DFlash2 checkpoints are KV-only; DSpark additionally requires accepted-prefix
Markov state. Compatible cached requests can continue drafting, but missing or
incompatible companion coverage still runs target-only with
`accepted-prefix-unavailable`. Inspect draft counts and fallback reasons rather
than treating every target-cache hit as sidecar acceleration.

Sampled Metal execution and resident continuation have been observed on both
DFlash2 target pairs; full restore, recovery, multi-slot, and other-backend
qualification remains separate. Acceptance is not a speedup claim.
A request seed gives request-scoped reproducible draws, not byte-identical
output to disabled speculation or across batch shapes, context configurations,
and backends. See [Chapter 6](https://www.kronkai.com/manual#chapter-6-speculative-decoding-and-mtp)
for YAML, SDK, and request examples and the measurement and fallback contract.

A conventional draft companion does not
replace the explicit `draft-model` runtime configuration. Embedded MTP requires
no companion file and remains reported separately as `mtp_source: embedded`.

`capabilities.draft` replaces the MTP-only capability boolean. Its values are
`mtp`, `dspark`, `dflash2`, and `conventional`; omit it when no drafting capability is
declared. A companion's `draft.method` supplies this capability; embedded MTP
supplies `capabilities.draft: mtp` without a top-level `draft` block. If a model
has embedded MTP and a different companion, `capabilities.draft` reports the
companion method while `mtp_source: embedded` still describes its MTP head.
This field describes the model's declared drafting method, not whether the
current Kronk runtime implements it. The BUI displays the method and provides
separate MTP, DSpark, DFlash2, and conventional capability filters.

Unversioned catalogs and versions 0, 1, 2, 3, and 3.1 are migrated automatically
to version 3.2 on first load, without network access or re-downloading models.
Existing legacy `mtp`, `mtp_orig`, `mtp_url`, `mtp_size`, and `mtp_checked`
values become generic draft metadata with
`method: mtp`; installed filenames and other entry metadata are preserved.
`capabilities.mtp: true` becomes `capabilities.draft: mtp`; false is omitted.
Version 3 and 3.1 catalogs retain their generic companion metadata while upgrading the
capability field. The migrated file is saved with `version: "3.2"`. Catalog
versions are identifiers, not decimal numbers; quote them when writing YAML.
Migration preserves catalog entries; do not delete the catalog to upgrade it.
If validation or saving fails, loading returns an error without replacing the
original file. Keep a backup before upgrading if you need to return to an older
Kronk version; older versions cannot read version 3.2.

Source specificity controls catalog resolution:

- A canonical `provider/modelID` selects one provider explicitly.
- `provider/repo:quantization` pins the repository and selects the matching
  quantization there.
- `owner/repo/file.gguf`, or an equivalent Hugging Face `blob` or `resolve`
  URL, pins both the repository and upstream filename.
- A repository root or tree URL returns its GGUF files for explicit selection
  rather than choosing one automatically.

Exact file pins never fall back to a different repository or to another
catalog entry with the same quantization suffix. This matters when target and
MTP drafter files have similar names: companion discovery remains inside the
pinned repository, preventing a cached target, drafter, or unrelated model
from being substituted. The resulting canonical ID can still reflect Kronk's
normal on-disk rename rules, such as the `mtp-` prefix for a dedicated MTP
repository.

Use `--local` for the same operations when the server is stopped. The BUI also
provides catalog and model views when enabled; see
[Chapter 13](https://www.kronkai.com/manual#chapter-13-browser-ui-bui).

## 8.7 Container Operations

Chapter 2 covers image variants and initial container startup. For a persistent
deployment, use a versioned image tag and retain `/kronk` in a volume. This
headless example fully protects the API and exposes it only through the host
loopback interface:

```shell
docker run -d \
  --name kronk \
  --restart unless-stopped \
  -e KRONK_PROCESSOR=cpu \
  -e KRONK_AUTHORIZATION_MODE=full-protected \
  -e KRONK_WEB_ADMIN_ENABLED=false \
  -p 127.0.0.1:11435:11435 \
  -v kronk-data:/kronk \
  ghcr.io/ardanlabs/kronk:vX.Y.Z-cpu
```

Choose the processor-specific tag documented in Chapter 2. Terminate TLS at a
reverse proxy or keep the service on a trusted private network. Read
[Chapter 12](https://www.kronkai.com/manual#chapter-12-security-and-authentication) before exposing an
authenticated server remotely.

The image sets the container API listener to `0.0.0.0:11435`, peer downloads
off, and insecure logging off through environment variables. These override
the corresponding YAML settings; host exposure is controlled separately by
the published port above.

On first initialization Kronk creates an administrator token at
`/kronk/keys/master.jwt`. Capture it without printing it or enabling shell
tracing:

```shell
set +x
KRONK_TOKEN=$(docker exec kronk cat /kronk/keys/master.jwt)
```

Send `Authorization: Bearer $KRONK_TOKEN` with protected API requests. Keep the
token private and run `unset KRONK_TOKEN` when finished. This bootstrap also
works with the Compose container below; do not disable authentication to
obtain a token. See Chapter 12 for token management and scoped credentials.

Install and inspect models directly in the persistent volume without enabling
browser downloads:

```shell
docker exec kronk kronk model pull unsloth/Qwen3-0.6B-Q8_0 --local
docker exec kronk kronk catalog list --local
```

Inspect the running container with:

```shell
docker logs -f kronk
docker exec kronk kronk --version
curl http://localhost:11435/v1/liveness
```

To update a pinned image, pull the new tag and recreate the container with the
same volume and settings:

```shell
docker pull ghcr.io/ardanlabs/kronk:vX.Y.Z-cpu
docker stop kronk
docker rm kronk
# Repeat the docker run command with the new versioned tag.
```

Models, configuration, catalog state, and authentication keys remain in the
named volume. Removing `kronk-data` permanently deletes that state and is not
part of a normal image update.

**Container resource limits**

Container limits and Kronk's model budgets serve different purposes. Docker
and Kubernetes enforce CPU and host-memory limits; Kronk's `budget-percent`
controls model admission, not a hard limit on the whole server process.
Leave room for the server, native libraries, temporary allocations, and
other work beyond model weights and KV caches. A model fitting Kronk's
estimated budget does not guarantee that the container fits its RAM limit.

- CPU quotas can throttle inference and increase latency. Size thread counts
  and concurrency for the CPU capacity assigned to the container, not the
  host's total core count.
- A hard RAM limit can cause an OOM kill rather than a recoverable API error.
  Reducing context size, concurrent sequences, or resident models can lower
  memory demand. Inspect container memory usage and restarts under realistic
  load before rollout.
- CPU/RAM limits do not cap GPU VRAM. Device access such as `--gpus all` is
  not a per-container VRAM quota or an exclusive reservation. Account for
  other GPU workloads and leave VRAM headroom; do not treat `budget-percent`
  as isolation from other processes.
- With Docker Desktop, the Linux VM's CPU and memory allocation also bounds
  what containers can use. Increasing a container limit cannot increase the
  VM's available resources.

For example, add `--cpus=2 --memory=8g` to the `docker run` command to limit
it to two CPUs' worth of execution time and 8 GiB of host memory. These are
illustrative limits, not sizing recommendations for every model. For Compose,
add the equivalent settings to the same override file used for server settings:

```yaml
services:
  kronk:
    cpus: 2.0
    mem_limit: 8g
```

For Helm, set `resources.requests` and `resources.limits` in your values file.
Requests guide scheduling; limits constrain runtime use. A GPU device request
does not by itself specify a VRAM byte limit. See §8.4 for model budgets and
Chapter 3 for context and concurrency tuning.

**NVIDIA Jetson: build locally**

Jetson is not part of the published image matrix: there is no automatically
published `ghcr.io/ardanlabs/kronk:jetson` tag. The optional `runtime-jetson`
target requires a Jetson compatible with JetPack 6 / L4T r36 and NVIDIA
Container Runtime. Build natively on that device from a reviewed repository
checkout, using a local image name:

```shell
docker buildx build --load \
  --platform linux/arm64 \
  --build-arg LLAMA_PROCESSORS=cuda \
  --build-arg BUCKY_PROCESSORS=cuda \
  --target runtime-jetson \
  -t kronk-jetson:local \
  -f zarf/docker/kronk/Dockerfile .

docker run -d \
  --name kronk \
  --restart unless-stopped \
  --runtime=nvidia \
  -e NVIDIA_DRIVER_CAPABILITIES=compute,utility,graphics \
  -p 127.0.0.1:11435:11435 \
  -v kronk-data:/kronk \
  kronk-jetson:local
```

Use the authentication settings above for a protected deployment. To upgrade,
build again from the desired release checkout, then stop and remove the old
container and repeat the run command, retaining `kronk-data`. Validate inference
on the actual device; a successful build or liveness response alone does not
verify GPU inference.

**Docker Compose**

The Compose files in
[`zarf/docker/kronk`](https://github.com/ardanlabs/kronk/tree/main/zarf/docker/kronk)
use the same container name (`kronk`) as the examples above, so the `docker exec`
and `docker logs` commands work unchanged. Compose stores state in the host
directory `~/.kronk/docker/kronk`, not in the `kronk-data` named volume.
Startup prepares directory ownership and seeds an empty directory with the
image's libraries and model configuration. Existing nonempty storage is not
overwritten or migrated. To reuse named-volume data, stop the old container,
back up the volume, and copy its contents to this directory with numeric
ownership preserved before starting Compose. Start with
[2.3 Container Quick Start](https://www.kronkai.com/manual#23-container-quick-start).
All `docker compose` commands run from the directory holding the files.

Without a repository checkout, download only the Compose files. Replace `main`
with the release tag of the image you pin:

```shell
mkdir kronk && cd kronk
for f in compose.yaml compose.cuda.yaml compose.rocm.yaml compose.vulkan.yaml; do
  curl -fsSLO "https://raw.githubusercontent.com/ardanlabs/kronk/main/zarf/docker/kronk/$f"
done
```

These variables configure the Compose files. Set them in the shell or in a
`.env` file in the Compose directory:

| Variable | Default | Purpose |
| -------- | ------- | ------- |
| `KRONK_IMAGE_VERSION` | `latest` | `latest` or a release such as `vX.Y.Z`; pin a release outside local testing |
| `KRONK_BIND_ADDR` | `127.0.0.1` | Host address for ports `11435` and `11445` |
| `KRONK_DOWNLOAD_ENABLED` | `false` | Share models and library bundles with other Kronk servers (peer downloads) |
| `KRONK_RENDER_GID` / `KRONK_VIDEO_GID` | `render` / `video` | Host group IDs for GPU devices (ROCm, Vulkan) |
| `KRONK_TEMPO_HOST` | unset | OTLP endpoint, e.g. `tempo:4317` |

Only set `KRONK_BIND_ADDR=0.0.0.0` on a trusted network: port `11445` serves
pprof and metrics without authentication, and Docker's published ports are
not blocked by host firewalls such as ufw.

Do not put server settings in `.env`. Compose uses `.env` only for the
variables that the Compose files refer to, such as those in the table above. Any
other variable in `.env` never reaches the container, and Compose gives no
warning. For example, `KRONK_AUTHORIZATION_MODE=full-protected` in `.env`
leaves the server unprotected. Pass server settings, such as the
authentication settings above, through a `compose.override.yaml` next to
the Compose files:

```yaml
services:
  kronk:
    environment:
      - KRONK_AUTHORIZATION_MODE=full-protected
      - KRONK_WEB_ADMIN_ENABLED=false
```

A plain `docker compose up -d` loads `compose.override.yaml` automatically.
With `-f` or `COMPOSE_FILE`, list it last. To avoid repeating `-f`, create a
`.env` such as this one, which selects Vulkan, loads the override, and pins
the image (the separator line makes it work on Windows too):

```text
COMPOSE_PATH_SEPARATOR=:
COMPOSE_FILE=compose.vulkan.yaml:compose.override.yaml
KRONK_IMAGE_VERSION=vX.Y.Z
```

In a repository checkout, `make kronk-up KRONK_GPU=vulkan` (or `cuda`, `rocm`)
starts the same from the repository root and adds the override when it exists.

The GPU files need these host components:

| File | Host requirements |
| -------- | ----------------- |
| `compose.cuda.yaml` | NVIDIA driver and [NVIDIA Container Toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html) |
| `compose.rocm.yaml` | `linux/amd64`, ROCm-capable kernel driver, `/dev/kfd` and `/dev/dri` |
| `compose.vulkan.yaml` | Mesa Vulkan drivers, `/dev/dri` |

- Check the backend in use with
  `docker compose logs kronk | grep "installing/updating libraries"`; the
  `processor` field shows it. `compose.yaml` sets `KRONK_PROCESSOR=cpu`,
  because the image's software Vulkan driver would otherwise make detection
  pick `vulkan` without a GPU.
- NVIDIA: to use specific cards, replace `count: all` in `compose.cuda.yaml`
  with `device_ids: ["0"]` (indices or UUIDs from `nvidia-smi -L`).
- ROCm: `HIP_VISIBLE_DEVICES` and `HSA_OVERRIDE_GFX_VERSION` are passed
  through. For an unlisted GPU that is not detected, try
  `HSA_OVERRIDE_GFX_VERSION=10.3.0` (RDNA2) or `11.0.0` (RDNA3). The ROCm
  image is about 30 GB unpacked; on integrated GPUs, Vulkan is usually smaller
  and faster.
- Vulkan: `VK_LOADER_DRIVERS_SELECT` and `MESA_VK_DEVICE_SELECT` are passed
  through to pick one GPU.
- Each file is self-contained and pulls the image for its own backend
  (`-cpu`, `-cuda`, `-rocm`, `-vulkan`). To run the `all` image, change the
  image tag in the matching GPU file to `-all`.
- macOS is CPU only; Windows uses `compose.cuda.yaml` with Docker Desktop and
  WSL2. Startup errors are covered in
  [17.2 Libraries and Devices](https://www.kronkai.com/manual#172-libraries-and-devices).

To upgrade, run from the Compose directory with the same `-f` files or `.env`:

- Pinned version: change `KRONK_IMAGE_VERSION` to the new release, then run
  `docker compose up -d`. If you downloaded the Compose files for a release
  tag, download them again for the new tag first.
- `latest`: run `docker compose pull`, then `docker compose up -d`.

**Stop and uninstall without deleting data**

For a container created with `docker run`:

```shell
docker stop kronk
docker rm kronk
```

For Compose, run from its directory with the same `-f` files or `.env` used
to start it:

```shell
docker compose stop
docker compose down
```

`stop` leaves the container available to start again; `down` removes the
Compose containers and network. Both retain the bind-mounted
`~/.kronk/docker/kronk` directory, including when `down --volumes` is used.
Deleting this host directory permanently deletes models, configuration, and
keys. Back up important data before any deliberate removal. Old `kronk-data`
named volumes are also retained and must not be removed until any migration
has been verified.

The `kronk-net` network is shared with the
[observability stack](https://www.kronkai.com/manual#153-bundled-observability-stack)
and can remain after both stacks stop; remove it with
`docker network rm kronk-net`.

## 8.8 Running as a systemd Service

On Linux, `kronk systemd` installs and manages a systemd **user service**.
It runs as your normal user and uses your existing `~/.kronk` models,
libraries, and keys. It is separate from `kronk server start --detach`:
systemd owns the process, restarts it after failures, and stores its logs
in the journal. Do not use `sudo kronk systemd`.

Install Kronk in a permanent location using `go install`, Homebrew, or a
release binary, then run:

```shell
kronk systemd install
kronk systemd start
kronk systemd status
curl http://localhost:11435/v1/liveness
```

Stop any existing foreground or detached server first to avoid port and
database-lock conflicts. Use Ctrl-C for a foreground server or
`kronk server stop` for a detached server. Once systemd manages the server,
use `kronk systemd stop` and `kronk systemd logs` instead.

### Installation and Startup

The service definition is embedded in the executable; there is no separate
download or shell script. Installation records the absolute path of the
running executable and writes `~/.config/systemd/user/kronk.service`.
With `XDG_CONFIG_HOME` set, that directory replaces `~/.config` for both
the service file and the optional configuration file below. Do not install
using `go run`: its temporary executable will disappear.

Installation enables startup at login but does not start the server.
To start at boot without logging in and keep running after logout, use:

```shell
kronk systemd install --boot
```

`--boot` runs `loginctl enable-linger` for your account. It may require
authorization and affects all your user services. If already installed,
use `loginctl enable-linger` directly, or reinstall with `--force --boot`.
A machine-wide service with a dedicated system account is not installed.

### Configuration

The optional `~/.config/kronk/kronk.env` contains server environment settings
(see §8.3). Create its directory if needed and protect sensitive settings:

```shell
mkdir -p ~/.config/kronk
touch ~/.config/kronk/kronk.env
chmod 600 ~/.config/kronk/kronk.env
```

For example:

```text
KRONK_WEB_API_HOST=127.0.0.1:11435
KRONK_AUTHORIZATION_MODE=full-protected
KRONK_WEB_ADMIN_ENABLED=false
# Optional GPU settings; use values appropriate to your host:
# KRONK_PROCESSOR=rocm
# PATH=/opt/rocm/bin:/usr/local/bin:/usr/bin:/bin
# LD_LIBRARY_PATH=/opt/rocm/lib
```

This is not a shell script: use `NAME=value`, without `export`, and absolute
paths, not `~`, `$HOME`, or `$PATH` substitutions. The service does not read
your shell startup files. GPU detection tools and native libraries must be
available in its environment. Configure GPU-specific values here if a
working interactive shell depends on them.

`--base-path` or `KRONK_BASE_PATH` when installing records a custom data
directory in the unit; `KRONK_BASE_PATH` in `kronk.env` overrides that value.
Other shell settings are not copied into the unit automatically. The service
loads the existing `model_config.yaml`; settings in `kronk.env` override its
server settings. The built-in listener default is `127.0.0.1:11435`, but existing
YAML can change it. The example above explicitly selects a local, protected,
headless server. Review listener and authentication settings before starting.
The initial administrator token is at `<base-path>/keys/master.jwt`; see
[Chapter 12](https://www.kronkai.com/manual#chapter-12-security-and-authentication)
before remote exposure or enabling the BUI.

### Managing and Removing the Service

```shell
kronk systemd stop
kronk systemd start
kronk systemd restart
kronk systemd status
kronk systemd logs
kronk systemd uninstall
```

Restart after editing `kronk.env` or upgrading the binary at the same path.
If the binary moves, run `kronk systemd install --force` to update its path,
then restart. An existing unit is not overwritten without `--force`.
`status` reports systemd process state, not HTTP readiness; startup can
include library downloads. Check `/v1/liveness` before sending requests.

Use `systemctl --user edit kronk` for systemd overrides. The unit allows
150 seconds to stop. If increasing `KRONK_WEB_SHUTDOWN_TIMEOUT` above its
default of one minute, set `TimeoutStopSec` to at least twice that timeout
plus 30 seconds. The unit requires systemd 240 or newer (`Type=exec`).

Uninstall stops and disables the service, removes the unit, and reloads
systemd. It preserves models, libraries, keys, `kronk.env`, and systemd
drop-ins. It also preserves user lingering because other services may
depend on it; use `loginctl disable-linger` only if none do.

## 8.9 Running as a launchd Agent

On macOS, `kronk launchd` installs and manages a per-user **LaunchAgent**.
It runs as you, reuses your existing `~/.kronk` models, libraries, keys, and
server configuration, and starts at desktop login. It is not a system-wide
LaunchDaemon and does not run before login or continue after logout.
Run the commands as your normal user, not with `sudo`; a macOS desktop
login session must be available.

Install Kronk in a permanent location using `go install`, Homebrew, or a
release binary, then run:

```shell
kronk launchd install
kronk launchd start
kronk launchd status
curl http://localhost:11435/v1/liveness
```

Installation writes the embedded definition to
`~/Library/LaunchAgents/com.ardanlabs.kronk.plist` and enables startup at
login, without loading or starting the agent immediately. It records the
absolute path used to invoke Kronk, preserving stable symlinks such as
Homebrew's `/opt/homebrew/bin/kronk` (Apple Silicon) or
`/usr/local/bin/kronk` (Intel). Do not install using `go run`: its temporary
executable will disappear.

Stop any existing foreground server with Ctrl-C, or a detached server with
`kronk server stop`, before starting the agent. The agent runs
`kronk server start` in the foreground; launchd owns its process and logs.
Use `kronk launchd stop` and `kronk launchd logs` for that process, not the
detached-server commands.

### LaunchAgent Configuration

`--base-path` or `KRONK_BASE_PATH` at installation records a custom data
directory. Otherwise Kronk uses `~/.kronk`. Server settings in the existing
`model_config.yaml` continue to apply (see §8.5). To override settings for
the agent, edit its plist's `EnvironmentVariables` dictionary. For example,
add these entries inside that dictionary:

```xml
<key>KRONK_WEB_API_HOST</key>
<string>127.0.0.1:11435</string>
<key>KRONK_AUTHORIZATION_MODE</key>
<string>full-protected</string>
<key>KRONK_WEB_ADMIN_ENABLED</key>
<string>false</string>
```

Launchd does not source shell startup files or read the systemd
`kronk.env` file. Other shell settings are not automatically copied at
installation. Use literal values and absolute paths, not `~`, `$HOME`, or
`$PATH` substitutions. The plist includes a `PATH` covering both standard
Homebrew locations and macOS system tools. Its initial permissions are
`0600`; keep it private if adding sensitive environment values.

Validate an edited plist, then reload it:

```shell
plutil -lint ~/Library/LaunchAgents/com.ardanlabs.kronk.plist
kronk launchd restart
```

The built-in API listener default is `127.0.0.1:11435`, but existing YAML can
change it. The environment example above overrides YAML to select a local,
protected, headless server. Review the effective settings before starting;
the initial administrator token is at `<base-path>/keys/master.jwt`. See
[Chapter 12](https://www.kronkai.com/manual#chapter-12-security-and-authentication)
before remote exposure or enabling the BUI. `status` shows
launchd's agent information, not HTTP readiness; startup may include library
downloads. Check `/v1/liveness` before sending requests.

### LaunchAgent Lifecycle and Logs

```shell
kronk launchd stop
kronk launchd start
kronk launchd restart
kronk launchd status
kronk launchd logs
kronk launchd uninstall
```

`RunAtLoad` starts the server when the agent is loaded. `KeepAlive` restarts
it if the process exits, with a 10-second throttle for repeated short-lived
runs. `stop` unloads the agent so it stays stopped for the current login
session, until explicitly started again. It starts again at the next
desktop login. `restart` gracefully unloads and reloads the plist, applying
configuration changes rather than just killing the process. The plist
requests a 150-second `ExitTimeOut` for graceful HTTP shutdown and model
unload, but the effective grace period can depend on macOS. Inspect
`kronk launchd status` for the effective exit
timeout. If shutdown can exceed it, reduce `KRONK_WEB_SHUTDOWN_TIMEOUT` so
twice that timeout plus 30 seconds fits the available grace period. Merely
increasing `ExitTimeOut` does not guarantee a longer grace period.

Both standard output and standard error append to
`~/Library/Logs/kronk/kronk.log`. `logs` follows that file, including after
rotation; Ctrl-C stops following, not the server. Arrange log rotation if
running long-term, since launchd does not impose a size limit on this file.

Restart after upgrading the binary at the same path. If its location
changes, reinstall with `kronk launchd install --force`, then restart.
`--force` replaces the plist and resets manual plist edits; save those edits
first. Models, keys, server YAML configuration, and logs are preserved.
Uninstall unloads and disables the agent and removes its plist, retaining
server data and logs. Any environment settings stored only in the removed
plist are removed with it.

## 8.10 Kubernetes with Helm

The chart in `zarf/helm/kronk` runs the published image as one server with a
retained data PVC; it does not provide synchronized HA. Requirements are an
existing Kubernetes 1.27+ cluster, Helm 3, kubectl, a default StorageClass (or
configured storage), and enough node memory/disk for your models. The default
claim is `50Gi` RWO. Image and model downloads require network access.

From a repository checkout, copy the CPU example to your own values file and
install into the intended cluster:

```shell
kubectl config current-context
cp zarf/helm/kronk/examples/cpu.yaml my-kronk.yaml
helm upgrade --install kronk zarf/helm/kronk -n kronk --create-namespace \
  -f my-kronk.yaml --wait --timeout 20m
helm test kronk -n kronk
kubectl port-forward -n kronk service/kronk 11435:11435
```

Authentication is enabled and the BUI is disabled by default. Port-forwarding
provides temporary local access; keep authentication enabled and configure TLS
and access restrictions before exposing the API remotely. Optional metrics also
expose unauthenticated pprof and must remain restricted to trusted clients.

GPU deployments require compatible node drivers, device access, and runtime
configuration; selecting an image variant does not provision a GPU. CPU smoke
tests do not validate GPU inference. Uninstall retains data, but deleting its
PVC **or namespace** can destroy models and keys. Back up before maintenance.

See the [Helm chart README](https://github.com/ardanlabs/kronk/blob/main/zarf/helm/kronk/README.md)
for the complete first-request walkthrough, backend selection, configuration,
troubleshooting, upgrades, and storage/key management. Keep deployment overrides
in your own values file rather than editing the chart.

## 8.11 Related Administration Guides

Detailed administration is divided by responsibility:

- [Chapter 2](https://www.kronkai.com/manual#chapter-2-installation-quick-start) — installation, libraries, image
  variants, and data paths
- [Chapter 3](https://www.kronkai.com/manual#chapter-3-model-configuration) — per-model runtime settings
- [Chapter 12](https://www.kronkai.com/manual#chapter-12-security-and-authentication) — authentication, keys,
  tokens, and remote exposure
- [Chapter 13](https://www.kronkai.com/manual#chapter-13-browser-ui-bui) — BUI operation and browser login
- [Chapter 15](https://www.kronkai.com/manual#chapter-15-observability) — logs, health checks, metrics,
  tracing, and profiling
- [Chapter 18](https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription) — transcription libraries, models, and pool
  behavior

## 8.12 Running as a Windows Service

On Windows, `kronk service` manages a machine-wide service through the Windows
Service Control Manager (SCM). Linux `kronk systemd` and macOS `kronk launchd`
commands are unchanged. **Real Windows validation has not yet been performed**;
use the Windows 11 acceptance procedure below before relying on unattended
operation, especially GPU inference.

### Installation and Startup

Install `kronk.exe` at a permanent absolute path in an administrator-controlled
location, such as `C:\Program Files\Kronk\kronk.exe`. Do not register a
temporary `go run` executable or a binary in a directory writable by untrusted
users. Keep the executable and its parent directories protected against
replacement. The service records the executable path; moving it breaks startup.

From an elevated PowerShell with Kronk on `PATH`:

```powershell
kronk service install
kronk service start
kronk service status
curl.exe http://localhost:11435/v1/liveness
```

Stop any foreground server with Ctrl-C, or detached server with
`kronk server stop`, before starting the service to avoid port and database-lock
conflicts. Installation only registers the service; it does not start it.
The default startup type is automatic, including startup at boot without login.
Use `kronk service install --start-type manual` for explicit startup instead;
`--start-type auto` selects the default.

The service runs independently of your terminal and interactive login. Manage
it with `kronk service`, not `kronk server stop` or `kronk server logs`.

### Accounts, Data, and Configuration

The default identity is `NT AUTHORITY\LocalService`. `--account` supports
built-in service accounts and named accounts. For example:

```powershell
kronk service install --account 'NT AUTHORITY\NetworkService'
kronk service install --account 'CONTOSO\kronk-svc'
```

These are alternative installations, not commands to run in sequence. For a
named account, installation securely prompts for its password in the terminal;
do not put the password in command arguments. Ensure the account has the
Windows **Log on as a service** right and that local/domain policy does not
deny it. Use the least-privileged account that can access the required files,
devices, and network resources. Plan for account password changes and validate
startup again after updating credentials.

The data root defaults to `%ProgramData%\Kronk`. The existing global
`--base-path` flag (or `KRONK_BASE_PATH`) at installation selects another root:

```powershell
kronk --base-path 'D:\KronkData' service install --start-type auto -- --api-host=127.0.0.1:11435 --web-admin-enabled=false
```

Server flags go after `--`; install flags go before it. Detached mode
(`--detach`/`-d`) and secrets in server arguments are rejected. Arguments are
stored in the service registration and must not contain tokens, passwords, or
API keys. Store secrets in the existing server configuration file,
`<base-path>\models\model_config.yaml`, protected by Windows ACLs, instead
(see §8.5). Installation creates a new dedicated data directory with a protected,
inheritable ACL and administrator ownership. Its parent directories must already
exist and be administrator-controlled. Drive roots and reparse points (including
junctions and symbolic links) are not supported as service data locations.

Existing data trees are checked recursively, not silently migrated or
re-permissioned. Owners and access rules must be limited to Administrators,
SYSTEM, and the selected service account, which must have full control.
Installation rejects incompatible trees, including files copied with explicit
permissions for another user. Use a new directory or have an administrator
review ownership and ACLs throughout the tree. Changing service accounts may
require preparing a new directory or securing the existing tree for the new
identity first. Do not grant broad read access to keys or config.

The service does not reuse your interactive user's `~/.kronk`, shell profile,
mapped drives, or per-user environment automatically. Use absolute paths and
the same explicit base path for local model/library preparation. Review the
existing YAML before starting: it can change listeners and authentication.
Keep the API on loopback unless deliberately securing remote access. No
firewall exposure is configured automatically; remote access requires operator
firewall rules, authentication, and appropriate network/TLS protection.

GPU drivers, native libraries, profile-dependent configuration, proxy settings,
and network credentials available in an interactive session may be unavailable
in the service session. LocalService does not inherit your user's network
credentials. Verify downloads and representative inference under the actual
service account; an interactive `kronk diagnose` alone is not proof of service
GPU or network access.

### Lifecycle, Logs, and Removal

```powershell
kronk service stop
kronk service start
kronk service restart
kronk service status
kronk service logs
kronk service uninstall
```

`stop` waits for graceful HTTP shutdown and model-pool shutdown. Allow active
shutdown to finish before replacing the executable or touching data.
`status` reports SCM state, not HTTP readiness; probe `/v1/liveness` at the
configured API address and test inference separately. Startup may include
library downloads. CLI start/stop waits are bounded to five minutes; a timeout
does not kill the server or prove it stopped. Check status and logs before
retrying. Startup or shutdown that exceeds this interval may be reported as
unresponsive by Windows; native operations are not forcibly interrupted.
Windows may impose a shorter deadline during system shutdown; validate
loaded-model shutdown on the target host before relying on reboot-time cleanup.

Standard output and standard error append to `<base-path>\service.log`.
Lifecycle entries also go to the Windows Event Log. `logs` discovers the base
path from the installed service and follows `service.log`; Ctrl-C stops the
follower, not the service. Log rotation is operator-controlled: stop the
service, wait for shutdown, archive or rename `service.log`, then start again.
Protect archived logs as well; there is no automatic rotation to rely on.

Stop before upgrading the binary at the same path, then start it again.
To change the executable path, startup type, account, or installed arguments,
stop the service and reinstall with `kronk service install --force`, supplying
the intended settings again. `--force` replaces only a **stopped** service
registration; it is not a way to overwrite a running service. Installation
still does not start the replacement.

Omitting `--account` during a force update preserves the registered identity
and its stored password. Other install settings, base-path selection, and
server arguments are taken from the new invocation; supply them again rather
than assuming they are merged with the previous registration.

Uninstall removes the service registration, not user data. Stop first, then
uninstall; models, libraries, keys, configuration, and logs remain in the data
root. Back up that directory before maintenance and delete it only as a
separate, deliberate operator action.

### Windows 11 Acceptance Procedure

Run on a disposable Windows 11 host with the intended account, drivers, and
network policy. Record the Kronk version, paths, account, backend, and results;
this is a procedure to execute, not a claim of completed validation.

1. Place the binary in its permanent protected location. Install with the
   intended base path and default automatic startup. Confirm `status` is
   stopped immediately after installation and inspect the data ACLs.
2. Prepare libraries and a small model using that explicit base path and
   `--local`. Review protected YAML and secrets. Start the service, probe
   `/v1/liveness`, then run a representative inference request. Confirm the
   expected backend in logs; HTTP liveness alone does not validate GPU use.
3. Follow `kronk service logs`, generate a request, and confirm appended output
   and lifecycle entries in Event Viewer. Exit the follower with Ctrl-C and
   confirm the service remains running.
4. Exercise `restart` and `stop`, including a request in flight; verify graceful
   HTTP/pool shutdown, stopped SCM state, and released listener/database locks.
   Confirm install without `--force` refuses an existing registration and
   replacement with `--force` refuses while running. Stop, replace with
   `--force --start-type manual`, and confirm it remains stopped until started.
5. Stop and replace with `--force --start-type auto`, start, then reboot Windows.
   Verify automatic startup without an interactive login (using an authorized
   remote management session if needed), then check liveness, logs, and
   inference again. Check service-session GPU and network behavior explicitly.
6. Stop, rotate the log while stopped, start, and confirm a new log receives
   output. Record model/config/key files, stop, and uninstall. Confirm the
   service registration is gone and those files and logs remain unchanged by
   uninstall. Never delete the data root as part of this acceptance check.
