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
- [8.11 Diagnosing Server and Resource Problems](#811-diagnosing-server-and-resource-problems)
- [8.12 Running as a Windows Service](#812-running-as-a-windows-service)
- [8.13 Related Administration Guides](#813-related-administration-guides)

---

The Kronk server provides OpenAI-compatible inference APIs and manages
downloaded models, native libraries, and loaded model instances. Start with
[Chapter 2](https://www.kronkai.com/manual#chapter-2-installation-quick-start)
for installation. This chapter covers running the server, controlling access,
and managing models on disk and in memory.

### 8.1 Server Lifecycle

Start the server in the foreground to see startup messages in your terminal:

```shell
kronk server start
```

These are the built-in defaults for a native installation. Configuration
files, environment variables, and container deployments can change them.

| Service                              | Default address                 | Default access                        |
| ------------------------------------ | ------------------------------- | ------------------------------------- |
| Inference and management API         | `127.0.0.1:11435`               | Open to local clients without a token |
| Browser UI (BUI)                     | `http://127.0.0.1:11435/admin/` | Enabled on the API listener           |
| Debug server, metrics, and profiling | `127.0.0.1:11445`               | Unauthenticated                       |
| Embedded MCP                         | `localhost:9000`                | Enabled without bearer authentication |
| Peer downloads                       | API listener                    | Disabled                              |

**API authorization does not protect the debug or MCP listeners.** Keep
debug access private. Disable MCP if unused or require an admin token with
`--mcp-auth-enabled`. Before binding the API to another interface, restrict
network access, configure TLS at a reverse proxy, and replace the built-in
browser password or disable the BUI. Set `--authorization-mode=full-protected`
to protect inference and management. `management` mode leaves inference
public. See [Chapter 12](https://www.kronkai.com/manual#chapter-12-security-and-authentication)
and [Chapter 16](https://www.kronkai.com/manual#chapter-16-mcp-service).

#### Start and stop a detached server

```shell
kronk server start --detach
```

The command can return while startup is still in progress. The default
process ID file is `~/.kronk/kronk.pid` and the log is `~/.kronk/kronk.log`.
Use the same `--base-path` or `KRONK_BASE_PATH` for starting, following logs,
and stopping. Changing the root does not move existing files.

```shell
kronk server logs
```

Press Ctrl+C to stop following the log. To request shutdown of the detached server:

```shell
kronk server stop
```

Kronk records the PID and a unique launch ID in `kronk.pid`. The stop command
waits up to three seconds for that instance to acknowledge shutdown. Success
means shutdown has started, not that the server has finished unloading models.
The command never signals a process by PID. If the file contains only a PID,
the identity is invalid, or the instance does not respond, the command reports
an error and leaves the file in place. Keep the data root private and writable
by the account running both commands.

For a foreground server, use Ctrl+C. For a managed service, use its service
manager. Kronk handles `SIGINT` and `SIGTERM` and allows time for in-flight
requests and model unloading. Stopping the server clears loaded models and
in-memory conversation caches but preserves downloads, configuration, and keys.

#### Verify the server

Run these checks from another terminal. For protected management commands,
set `KRONK_TOKEN` to an admin token as described in
[Chapter 12 §12.2](https://www.kronkai.com/manual#122-initial-credentials).

```shell
curl -i http://localhost:11435/v1/liveness
curl -i http://localhost:11435/v1/readiness
kronk model list
kronk model ps
```

Liveness returns build and host information. Readiness returns
`204 No Content` when the HTTP service is running. Both routes remain public.
`model list` shows installed models; `model ps` shows loaded models. An
empty list of loaded models is normal before the first inference request.

Neither health check tests a model, GPU, or inference library. A server can
respond while a backend is unavailable. Send a representative request using
[Chapter 2 §2.7](https://www.kronkai.com/manual#27-verify-the-installation)
and check the logs for the selected device. The first request can take longer
because Kronk loads the requested model on demand.

### 8.2 Local and Server-Backed CLI Commands

Model and catalog commands normally operate on the running server. For
example, these commands use `http://localhost:11435` by default:

```shell
kronk catalog list
kronk model pull unsloth/Qwen3-0.6B-Q8_0
```

Set `KRONK_WEB_API_HOST` for the client to administer a different server.
The client accepts a URL or a bare `host:port` (HTTP). For example, with an
admin token already in `KRONK_TOKEN` and a TLS proxy in front of Kronk:

```shell
KRONK_WEB_API_HOST=https://kronk.example.com kronk model ps
```

On the server, the same variable specifies a **bind address** such as
`127.0.0.1:11435`. Do not use a client URL as the server's bind address.

Where supported, `--local` works directly on the machine running the CLI.
Use it to prepare a stopped server's data directory. It bypasses the server,
but a download can still need network access.

```shell
kronk catalog list --local
kronk model pull unsloth/Qwen3-0.6B-Q8_0 --local
kronk libs --local
```

Use the server's data root and account when preparing its files. A local
pull on your laptop does not install a model on a remote server.
`kronk model ps` requires a running server. [Kronk config](#editing-the-file-with-kronk-config)
always edits local files, even when preparing a configuration for another host.

### 8.3 Essential Server Configuration

For settings supplied in more than one place, the highest-priority value wins:

```diagram
Lowest    Built-in defaults
                 │
                 ▼
          model_config.yaml → kms
                 │
                 ▼
          KRONK_* environment variables
                 │
                 ▼
Highest   Explicit kronk server start flags
```

For example, if `kms.pool.models-in-pool` is `4`, this command sets the
effective limit to eight models per pool. The flag overrides the environment
value of six, which would otherwise override the file.

```shell
KRONK_POOL_MODELS_IN_POOL=6 kronk server start --models-in-pool=8
```

The tables below show effective defaults before overrides. Run
`kronk server start --help` for the full flag list. `--detach` controls
the CLI process and has no environment equivalent.

#### Network and timeouts

| Flag                     | Environment variable             | Default           | Purpose                                                      |
| ------------------------ | -------------------------------- | ----------------- | ------------------------------------------------------------ |
| `--api-host`             | `KRONK_WEB_API_HOST`             | `127.0.0.1:11435` | API and BUI listener                                         |
| `--debug-host`           | `KRONK_WEB_DEBUG_HOST`           | `127.0.0.1:11445` | Metrics and profiling listener                               |
| `--read-timeout`         | `KRONK_WEB_READ_TIMEOUT`         | `30s`             | Read an HTTP request                                         |
| `--inference-timeout`    | `KRONK_WEB_INFERENCE_TIMEOUT`    | `60m`             | Entire inference request, including admission and slot waits |
| `--write-timeout`        | `KRONK_WEB_WRITE_TIMEOUT`        | `61m`             | Write an HTTP response                                       |
| `--idle-timeout`         | `KRONK_WEB_IDLE_TIMEOUT`         | `1m`              | Wait for another request on an idle connection               |
| `--shutdown-timeout`     | `KRONK_WEB_SHUTDOWN_TIMEOUT`     | `1m`              | Allow work to finish at shutdown                             |
| `--cors-allowed-origins` | `KRONK_WEB_CORS_ALLOWED_ORIGINS` | `*`               | Allowed browser origins                                      |

The server refuses to start unless the inference timeout is positive and
the write timeout is either `0` (disabled) or longer than the inference
timeout. For example, raising inference to `90m` also requires adjusting the
default write timeout. `--idle-timeout` does not control model retention.

#### Authorization and browser administration

| Flag                           | Environment variable               | Default                  | Purpose                                                                  |
| ------------------------------ | ---------------------------------- | ------------------------ | ------------------------------------------------------------------------ |
| `--authorization-mode`         | `KRONK_AUTHORIZATION_MODE`         | `open`                   | API access: `open`, `management`, `authenticated`, or `full-protected`   |
| `--web-admin-enabled`          | `KRONK_WEB_ADMIN_ENABLED`          | `true`                   | Serve the BUI under `/admin/`                                            |
| `--web-admin-password-sha-256` | `KRONK_WEB_ADMIN_PASSWORD_SHA_256` | Built-in password digest | Set a private browser password using its 64-character SHA-256 hex digest |
| `--web-admin-session-duration` | `KRONK_WEB_ADMIN_SESSION_DURATION` | `12h`                    | Browser login lifetime, at least `1s`                                    |
| `--auth-host`                  | `KRONK_AUTH_HOST`                  | Unset                    | Use an external authentication service instead of local authentication   |

With protected management and an external auth host, disable the BUI:
browser password login requires local authentication. Keep secrets out of
command arguments and shared scripts. See [Chapter 12](https://www.kronkai.com/manual#chapter-12-security-and-authentication)
for authorization modes, credentials, and external authentication.

#### Data and model pools

| Flag                  | Environment variable           | Default                           | Purpose                                            |
| --------------------- | ------------------------------ | --------------------------------- | -------------------------------------------------- |
| `--base-path`         | `KRONK_BASE_PATH`              | `~/.kronk`                        | Data root                                          |
| `--model-config-file` | `KRONK_POOL_MODEL_CONFIG_FILE` | `<base>/models/model_config.yaml` | Server and model settings                          |
| `--models-in-pool`    | `KRONK_POOL_MODELS_IN_POOL`    | `10`                              | Maximum loaded entries per backend pool            |
| `--pool-ttl`          | `KRONK_POOL_TTL`               | `0m`                              | Idle model lifetime; zero disables idle expiration |
| `--budget-percent`    | `KRONK_POOL_BUDGET_PERCENT`    | `0`                               | Use default memory budgets unless overridden       |

#### Native libraries and runtime selection

| Flag                       | Environment variable           | Default                                | Purpose                                                                                   |
| -------------------------- | ------------------------------ | -------------------------------------- | ----------------------------------------------------------------------------------------- |
| `--processor`              | `KRONK_PROCESSOR`              | Detected                               | Select a processor bundle such as `metal`, `cuda`, `rocm`, `vulkan`, `openvino`, or `cpu` |
| `--arch`                   | `KRONK_ARCH`                   | Host architecture                      | Override bundle architecture                                                              |
| `--os`                     | `KRONK_OS`                     | Host OS                                | Override bundle operating system                                                          |
| `--lib-path`               | `KRONK_LIB_PATH`               | Bundle under `<base>/libraries`        | Exact llama.cpp directory                                                                 |
| `--bucky-lib-path`         | `KRONK_BUCKY_LIB_PATH`         | Bundle under `<base>/bucky-libraries`  | Exact whisper.cpp directory                                                               |
| `--malina-lib-path`        | `KRONK_MALINA_LIB_PATH`        | Bundle under `<base>/malina-libraries` | Exact stable-diffusion.cpp directory                                                      |
| `--lib-version`            | `KRONK_LIB_VERSION`            | Unset                                  | Select a llama.cpp release, optionally pinned as `VERSION@sha256:<64-hex-digest>`         |
| `--lib-download-enabled`   | `KRONK_LIB_DOWNLOAD_ENABLED`   | `true`                                 | Install llama.cpp libraries at startup when needed                                        |
| `--media-backends-enabled` | `KRONK_MEDIA_BACKENDS_ENABLED` | `true`                                 | Install and initialize Bucky and Malina where supported                                   |
| `--lib-verify-enabled`     | `KRONK_LIB_VERIFY_ENABLED`     | `true`                                 | Verify managed bundles for all enabled backends                                           |
| `--allow-upgrade`          | `KRONK_ALLOW_UPGRADE`          | `false`                                | Allow automatic native-library upgrades                                                   |

With automatic selection, Kronk can switch to another installed, same-version
bundle when the preferred one finds no accelerator. Check the selected
processor in the startup logs. An explicit `--processor` or `--lib-path`
disables automatic llama.cpp fallback. Bucky and Malina have separate paths.

Disabling llama.cpp downloads still requires an installed library and leaves
verification enabled. Disabling media backends skips their installation and
initialization without disabling llama.cpp. With verification enabled,
installation or verification errors normally stop startup. Older llama.cpp
releases without per-file digests can produce a warning instead. A later
initialization failure can leave the HTTP service running without that backend.

For a trusted user-managed llama.cpp build without `version.json`, set
`--lib-path` and both `--lib-download-enabled=false` and
`--lib-verify-enabled=false`. **This also disables verification for enabled
media backends.** Restart after changing library settings. See
[Chapter 2 §2.4](https://www.kronkai.com/manual#24-libraries) for installation,
verification, and platform requirements.

#### MCP and downloads

| Flag                 | Environment variable     | Default | Purpose                                                            |
| -------------------- | ------------------------ | ------- | ------------------------------------------------------------------ |
| `--mcp-enabled`      | `KRONK_MCP_ENABLED`      | `true`  | Start embedded MCP when no external host is set                    |
| `--mcp-auth-enabled` | `KRONK_MCP_AUTH_ENABLED` | `false` | Require an admin bearer token for embedded MCP                     |
| `--mcp-host`         | `KRONK_MCP_HOST`         | Unset   | A nonempty value disables embedded MCP; Kronk does not proxy to it |
| `--download-enabled` | `KRONK_DOWNLOAD_ENABLED` | `false` | Share model and library files with peer Kronk servers              |
| `--hf-token`         | `KRONK_HF_TOKEN`         | Unset   | Authenticate downloads from gated Hugging Face repositories        |

Leave peer downloads disabled unless other trusted servers need to fetch
artifacts from this server. You can still pull models from Hugging Face.

#### Logging and tracing

| Flag                   | Environment variable       | Default          | Purpose                                                                                              |
| ---------------------- | -------------------------- | ---------------- | ---------------------------------------------------------------------------------------------------- |
| `--llama-log`          | `KRONK_LLAMA_LOG`          | `0`              | Set to `1` for llama.cpp logs                                                                        |
| `--insecure-logging`   | `KRONK_INSECURE_LOGGING`   | `false`          | Include sensitive details such as prompts and model configuration; use only for controlled debugging |
| `--tempo-host`         | `KRONK_TEMPO_HOST`         | `localhost:4317` | Trace destination                                                                                    |
| `--tempo-service-name` | `KRONK_TEMPO_SERVICE_NAME` | `kronk`          | Service name in traces                                                                               |
| `--tempo-probability`  | `KRONK_TEMPO_PROBABILITY`  | `0.25`           | Fraction of requests sampled for tracing                                                             |

#### Moxie fine-tuning

| Flag | Environment variable | Default | Purpose |
| ---- | -------------------- | ------- | ------- |
| `--moxie-enabled` | `KRONK_MOXIE_ENABLED` | `false` | Enable Moxie fine-tuning storage and Temporal workers |
| `--moxie-address` | `KRONK_MOXIE_ADDRESS` | `127.0.0.1:7233` | Temporal server address |
| `--moxie-namespace` | `KRONK_MOXIE_NAMESPACE` | `default` | Temporal namespace |
| `--moxie-models` | `KRONK_MOXIE_MODELS` | unset | Comma-separated approved training model IDs |
| `--moxie-root` | `KRONK_MOXIE_ROOT` | `~/.moxie` | Moxie storage directory |
| `--moxie-database-url` | `KRONK_MOXIE_DATABASE_URL` | unset | PostgreSQL URL or `host:port[?options]`; empty uses file storage |
| `--moxie-database-password` | `KRONK_MOXIE_DATABASE_PASSWORD` | unset | Password for address shorthand; ignored with full URLs or DSNs |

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

### 8.4 Model Pool and Resource Budgets

The catalog records where to get a model. Downloading installs its files on
disk. Loading makes the model available in memory. An active model is serving
requests; an idle model can stay loaded to speed up the next request.

```diagram
 Catalog entry ── pull ──▶ Downloaded files
                                │
                          First request
                                ▼
                         Loaded and active ◀──┐
                                │             │
                         Work completes   New request
                                ▼             │
                         Loaded and idle ─────┘
                                │
                     Expiration, eviction, or unload
                                ▼
                     Files remain on disk
```

#### Inspect and unload models

List loaded models and check memory reservations before increasing limits.
For protected management, set `KRONK_TOKEN` for the CLI and add
`-H "Authorization: Bearer $KRONK_TOKEN"` to each curl command below.

```shell
kronk model ps
curl -sS http://localhost:11435/v1/pool/budget
```

To free memory without deleting files, use the exact loaded ID, including
any variant suffix. For example:

```shell
curl -sS -X POST http://localhost:11435/v1/kronk/models/unload \
  -H 'Content-Type: application/json' \
  -d '{"id":"unsloth/Qwen3-0.6B-Q8_0"}'
```

A successful response reports `status: unloaded`. Kronk refuses to unload
a language, audio, or image model while it is processing requests. Unloading
clears the model's built-in conversation cache but keeps its catalog entry
and downloaded files. The next request can load it again.

#### Retention and eviction

The language, Bucky, and Malina pools share a memory budget. Each has its
own `models-in-pool` count limit. `pool-ttl` sets how long an idle model
can stay loaded. With the default `0`, inactivity alone does not unload it.
Count limits, memory pressure, manual unloads, and shutdown still apply.

When a model can fit the budget but needs room, Kronk can evict idle models
from the requesting pool. Active models stay loaded. An idle Bucky model
can occupy memory needed by a language model without being evicted for it.
Unload the idle model or wait for its TTL if one is configured.

If no idle entries can free enough capacity, the server can report that it
is busy. A model that exceeds its entire budget is rejected without evicting
other models. Retrying that configuration unchanged will not make it fit.

#### Memory budgets

`budget-percent` controls how much memory Kronk can reserve for loaded
models. It is not a hard limit on process memory. **Explicitly setting `100`
differs from leaving the setting at its default.**

| `budget-percent`           | Each dedicated GPU | System RAM |
| -------------------------- | ------------------ | ---------- |
| Omitted, zero, or negative | 100% of VRAM       | 85%        |
| `80`                       | 80% minus 256 MiB  | 75%        |
| `90`                       | 90% minus 256 MiB  | 85%        |
| `100`                      | 100% minus 256 MiB | 95%        |

Explicit percentages from 1 through 100 reserve 256 MiB per separately
budgeted GPU and subtract five percentage points from the RAM percentage,
with a floor of zero. Values above 100 are invalid. Unified-memory systems
such as Apple Silicon share host memory. On multi-GPU systems each device's
assigned share must fit its own budget. Free space on another GPU cannot
cover an oversized share.

Estimates include model weights, context, and runtime memory. Actual
allocations can differ. A CUDA or ROCm load can still fail if it leaves too
little free memory. On Metal and Vulkan, live memory checks are advisory.
See [Chapter 3 §3.6](https://www.kronkai.com/manual#36-memory-planning-and-quantization)
for sizing and [§8.11](#811-diagnosing-server-and-resource-problems) for errors.

### 8.5 Model Configuration Files

Kronk creates the default `~/.kronk/models/model_config.yaml` on first use
and preserves edits across upgrades. Use version 2 for server settings under
`kms` and model overrides under `models`, `bucky-models`, and `malina-models`.
Version 1 files containing only `kms` and `models` remain supported.

For example, this local, headless server requires API authorization, disables
embedded MCP, and expires idle models after 30 minutes. Use your own installed
model IDs. Omit sections you do not need.

```yaml
version: 2
kms:
  web:
    api-host: 127.0.0.1:11435
    debug-host: 127.0.0.1:11445
    admin:
      enabled: false
  authorization:
    mode: full-protected
  mcp:
    enabled: false
  pool:
    models-in-pool: 4
    ttl: 30m
models:
  unsloth/Qwen3-0.6B-Q8_0:
    context-window: 32768
    nseq-max: 2
bucky-models:
  tiny:
    nseq-max: 2
malina-models:
  sd-1.5:
    concurrency: 2
```

Use `kronk model list` for language model IDs, `kronk bucky model list` for
short audio IDs, and `kronk malina model list` for image bundle IDs.
In this example, both sequences must fit at 32768 tokens each. If the
estimate exceeds the budget, the server rejects the model load before
inference. It does not shorten the requested window, drop a sequence,
quantize the caches or move layers to the CPU. Omit `context-window` to let
[AutoTune](https://www.kronkai.com/manual#32-automatic-tuning) choose a window
while keeping `nseq-max: 2`.

To use a different file, choose one of these equivalent commands:

```shell
kronk server start --model-config-file=./my-model_config.yaml
```

```shell
KRONK_POOL_MODEL_CONFIG_FILE=./my-model_config.yaml kronk server start
```

Kronk selects the file **before** reading `kms`. Without an explicit file,
`--base-path` or `KRONK_BASE_PATH` determines the default location. Setting
`kms.base-path` inside the file changes the data root but cannot select a
different configuration file. Restart after editing. Check environment and
flag overrides if changes do not take effect.

#### Editing the file with kronk config

Run `kronk config` in a terminal. It does not require a running server.
Use `kronk config --theme light` or `--theme dark` if the terminal's
automatic colors are hard to read.

1. Choose this machine or another machine. For this machine, the tool
   offers the server's file first, using `KRONK_POOL_MODEL_CONFIG_FILE` or
   the default path. For another machine, it starts with `model_config.yaml`
   in the current directory. You can select other `model_config*.yaml` files
   or enter a new path.
2. Choose server settings or a model. For a local model configuration,
   install the llama.cpp libraries first so Kronk can detect hardware. For
   another machine, enter its GPU count, type, memory per GPU, and RAM.
3. For a model, choose its task or **All models**. Installed models appear
   first. You can also configure a catalog model or an incomplete download.
   Catalog lookups may need network access. Choose an existing entry or add
   a variant for the same model.
4. Answer the applicable questions. Existing answers start with the saved
   values. Leaving an unset setting at its default normally leaves it out of
   the file so runtime defaults and automatic tuning still apply.
5. Choose **Review and save**. Check the changes and memory estimate. You
   can accept a memory warning or choose a suggested adjustment. Correct
   invalid combinations before saving.

| Key              | Action                                                                    |
| ---------------- | ------------------------------------------------------------------------- |
| Enter            | Accept an answer or open a selection                                      |
| Space            | Toggle a multi-select item                                                |
| Esc              | Return to the previous question or close a list                           |
| `/`              | Search the model list                                                     |
| Ctrl+O           | Open the answer list, jump to a question, or go to review                 |
| Ctrl+X           | Mark a saved secret for removal or undo that choice on a secret question  |
| Ctrl+Q or Ctrl+C | Quit, with options to save, discard, or continue when changes are pending |

For server settings, select the sections to edit. An empty secret answer
keeps the existing value. The tool masks secrets and saves the browser
password as a SHA-256 digest. Set the data root outside the tool.

Model questions depend on the task and hardware. For example, a dense
model skips MoE settings. Conventional quantized value caches such as
`q8_0` require Flash Attention on or automatic; FP8 has separate backend
requirements. Add advanced overrides such as `physical-batch-size` by hand
when needed. See the commented reference in `zarf/kms/model_config.yaml`.

Saving updates the selected entry or `kms` section, preserves other entries
and comments, and keeps the previous file as `<file>.bak`. Protect the backup
like the original. For a missing local model, choose **Install now** or
**Copy command**. Cancelling a download leaves the saved configuration intact.
For a remote machine, copy the file and run the suggested pull command there.
Restart the intended server to apply the changes.

### 8.6 Catalog Operations

Kronk seeds a personal catalog at `~/.kronk/catalog/catalog.yaml` and adds
model information as you discover or download models. Entries describe
the provider, repository, revision, files, sizes, and capabilities. Chat
templates come from the model or its configuration, not the catalog.

| Task                                      | Command                                      |
| ----------------------------------------- | -------------------------------------------- |
| List catalog entries and validation state | `kronk catalog list`                         |
| Inspect an entry                          | `kronk catalog show unsloth/Qwen3-0.6B-Q8_0` |
| Download missing or incomplete files      | `kronk model pull unsloth/Qwen3-0.6B-Q8_0`   |
| List installed models                     | `kronk model list`                           |
| List loaded models on the server          | `kronk model ps`                             |

#### Choose a source

| Source                                                           | What it selects                             |
| ---------------------------------------------------------------- | ------------------------------------------- |
| `provider/modelID`                                               | A canonical model ID from that provider     |
| `provider/repo:quantization`                                     | A matching quantization in that repository  |
| `owner/repo/file.gguf` or a Hugging Face `blob` or `resolve` URL | The specified repository and file           |
| Repository root or tree URL                                      | A list of GGUF files for explicit selection |

An exact file selection never substitutes a same-quantization file from a
different repository. The installed model ID can differ from the upstream
filename. Use `kronk model list` to find the ID for requests.

#### Update installed files

Ordinary pulls reuse complete installed files without checking for upstream
changes. Use `--update` to check the selected files. Choose the command for
the machine that holds the model:

```shell
# Update the local installation.
kronk model pull --local --update unsloth/Qwen3-0.6B-Q8_0

# Alternatively, update the running server's copy.
kronk model pull --update unsloth/Qwen3-0.6B-Q8_0
```

In the BUI, select an installed model and choose **Update → Check for Updates**.
API clients send `"update": true` to `POST /v1/kronk/models/pull`. Unchanged
files need no new transfer. Kronk verifies each changed shard, projector,
or companion before replacing that file. A transfer or checksum failure
leaves the previous copy of that file intact. Retry with `--update`.

An update follows a branch such as `main`. To pin a file, use a commit ID
in its URL: `https://huggingface.co/OWNER/REPO/resolve/COMMIT_ID/model.gguf`.
Pin companion URLs separately. An offline pull can reuse complete files but
cannot check upstream. **Unload and reload a running model to use updated
files.** Loading alone does not check upstream for changes.

#### Select a draft companion

Catalog version `"3.2"` supports one optional `draft` per model. For example,
this excerpt shows the DFlash2 selection for an Inkling target:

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

`file` names the installed companion beside the target. `original` is its
upstream path relative to the repository. Without a `url`, Kronk uses the
target's repository and revision. Use `url` for a different source. Optional
`size` gives the byte count. Set `draft_checked: true` for an explicit choice.

For new or unchecked entries, Kronk prefers a matching MTP companion, then
DFlash2, then DSpark. A confirmed supported embedded MTP head can avoid an
automatic MTP download. An explicit companion takes precedence. For DFlash2
and DSpark, automatic discovery looks beside the target for matching
`dflash2-` or `dspark-` files ending in `.gguf` or `.gguf_file`. For Muse
Glimmer 1.5 30B, Kronk also recognizes `dflash-` files beside the target or
in its `dflash/` subdirectory. Quantizations can differ; Kronk prefers Q8_0
within each method. Use an explicit source for another
directory or repository. To request a rescan during catalog reconciliation,
remove any explicit `draft` block and set `draft_checked: false`. This does
not delete installed files.

Pulling a catalog ID includes its declared companion. To override it for a
pull, supply **both** `--draft-method` and `--draft`. This example explicitly
selects the same BF16 file as the catalog:

```shell
kronk model pull ggml-org/Inkling-2-Mini-Q8_0 \
  --draft-method dflash2 \
  --draft https://huggingface.co/maternion/Inkling-2-Mini-DFlash2-GGUF/resolve/main/Inkling-2-Mini-DFlash2-Draft-BF16.gguf
```

Methods are `mtp`, `dflash2`, `dspark`, and `conventional`. Overrides install
as `<method>-<target-model-id>.gguf`. With a catalog ID, a draft override
preserves the catalog projector unless you also set `--proj`. With a direct
model URL and explicit overrides, only the supplied companions download.
The same flags work with `--local`. The BUI offers the overrides under
**HF Pull** and previews the catalog selection under **Catalog Pull**.

`capabilities.draft` describes the declared method, not whether drafting ran.
An embedded head can report `mtp_source: embedded` without a companion file.
If a different companion is present, `capabilities.draft` reports its method.
A conventional companion still requires explicit `draft-model` configuration.
See [Chapter 6](https://www.kronkai.com/manual#chapter-6-speculative-decoding-and-mtp)
for compatibility, configuration, and measuring actual drafting.

#### Upgrade a catalog

Kronk migrates unversioned catalogs and versions 0, 1, 2, 3, and 3.1 to
`"3.2"` on first load without network access or new model downloads. Quote
catalog versions in YAML. Migration preserves existing entries and filenames,
converts legacy MTP fields to `draft` metadata, and replaces the MTP-only
capability with `capabilities.draft`. Validation or save failures leave the
original file intact. Back up the catalog before upgrading if you might need
an older Kronk release that cannot read version 3.2.

#### Remove files or catalog entries

**Both commands below delete files.** To free memory only, use
[§8.4](#84-model-pool-and-resource-budgets) instead. Check the ID and whether
you are managing the server or the local store before confirming removal.

| Command                     | What it removes                                                             |
| --------------------------- | --------------------------------------------------------------------------- |
| `kronk model remove <id>`   | Installed model files, leaving the catalog entry available for a later pull |
| `kronk catalog remove <id>` | Catalog entry, cached GGUF header data, and downloaded files                |

### 8.7 Container Operations

#### Choose a deployment

| Deployment        | Best suited for                             | Process management |
| ----------------- | ------------------------------------------- | ------------------ |
| Foreground        | Interactive use and troubleshooting         | Terminal           |
| Detached          | Background use without installing a service | `kronk server`     |
| Docker or Compose | Persistent container deployments            | Docker             |
| systemd           | Linux login or boot                         | `kronk systemd`    |
| launchd           | macOS desktop login                         | `kronk launchd`    |
| Helm              | A single server on Kubernetes               | Helm and kubectl   |
| Windows service   | Unattended Windows operation                | `kronk service`    |

#### Run a persistent container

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

For this CPU container, set `ngpu-layers: -1` for each language model under
`models:` in `/kronk/models/model_config.yaml` and run `docker restart kronk`.
See [Chapter 2](https://www.kronkai.com/manual#24-libraries) for a CPU example.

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

| Variable                               | Default            | Purpose                                                                     |
| -------------------------------------- | ------------------ | --------------------------------------------------------------------------- |
| `KRONK_IMAGE_VERSION`                  | `latest`           | `latest` or a release such as `vX.Y.Z`; pin a release outside local testing |
| `KRONK_BIND_ADDR`                      | `127.0.0.1`        | Host address for ports `11435` and `11445`                                  |
| `KRONK_DOWNLOAD_ENABLED`               | `false`            | Share models and library bundles with other Kronk servers (peer downloads)  |
| `KRONK_RENDER_GID` / `KRONK_VIDEO_GID` | `render` / `video` | Host group IDs for GPU devices (ROCm, Vulkan)                               |
| `KRONK_TEMPO_HOST`                     | unset              | OTLP endpoint, e.g. `tempo:4317`                                            |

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

| File                  | Host requirements                                                                                                                         |
| --------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| `compose.cuda.yaml`   | NVIDIA driver and [NVIDIA Container Toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html) |
| `compose.rocm.yaml`   | `linux/amd64`, ROCm-capable kernel driver, `/dev/kfd` and `/dev/dri`                                                                      |
| `compose.vulkan.yaml` | Mesa Vulkan drivers, `/dev/dri`                                                                                                           |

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
- Linux containers on macOS use the CPU. Run Kronk natively for Metal.
  On Windows, use `compose.cuda.yaml` for NVIDIA GPUs with Docker Desktop and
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

### 8.8 Running as a systemd Service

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

#### Installation and Startup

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

#### Configuration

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

#### Managing and Removing the Service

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

### 8.9 Running as a launchd Agent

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

#### LaunchAgent Configuration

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

#### LaunchAgent Lifecycle and Logs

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

### 8.10 Kubernetes with Helm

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

The chart defaults to `authenticated` mode with the BUI disabled. Port-forwarding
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

### 8.11 Diagnosing Server and Resource Problems

Check the error message as well as the status code. These examples apply
before a response starts. Once streaming begins, check the stream and server
logs for errors because the HTTP status can no longer change.

| Symptom                                           | What to check or do                                                                                                                                          |
| ------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Detached start returns but the API is unreachable | Follow `kronk server logs` with the same data root. Check for a port conflict, invalid timeouts, or library errors. Retry readiness while startup continues. |
| Readiness succeeds but inference fails            | Check the installed ID with `kronk model list` and the backend and device in the startup logs. Test the affected model directly.                             |
| Configuration changes have no effect              | Check the service account, selected file, environment, and startup flags. Restart the correct instance.                                                      |
| Updated model still behaves as before             | Unload the idle model and issue a new request to load the updated files.                                                                                     |
| `429` for insufficient memory                     | Compare the model estimate with `/v1/pool/budget`. Reduce context or concurrency, or choose a smaller model if it cannot fit alone.                          |
| `429` while waiting for admission                 | Reduce concurrent requests and retry after current work finishes.                                                                                            |
| `503` because the pool cannot free space          | Wait for active work to finish. Check `kronk model ps` for idle models in other pools that you can unload.                                                   |
| `504` inference deadline exceeded                 | Include queue time and model loading when sizing the deadline. Adjust the write timeout too, as described in [§8.3](#83-essential-server-configuration).     |
| `400` when unloading an active model              | Wait for its requests to finish before unloading.                                                                                                            |
| `404` when unloading a model                      | Check the loaded ID and variant with `kronk model ps`. The model may already have expired.                                                                   |

### 8.12 Running as a Windows Service

On Windows, `kronk service` manages a machine-wide service through the Windows
Service Control Manager (SCM). **Real Windows validation has not yet been performed**;
verify the installation on Windows 11 before relying on unattended
operation, especially GPU inference.

#### Installation and Startup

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

#### Accounts, Data, and Configuration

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

#### Lifecycle, Logs, and Removal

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

#### Verify the installation on Windows 11

1. Confirm that installation leaves the service stopped. Check that the
   service account can access the data root and that other users cannot read
   its secrets.
2. Start the service. Check `kronk service status`, `/v1/readiness`, and a
   representative inference request. Confirm the device in `kronk service logs`.
   A GPU available to an interactive user may be unavailable to the service.
3. Check lifecycle messages in Event Viewer. Stop and restart the service,
   then confirm that requests succeed again.
4. For automatic startup, reboot and verify readiness and inference before
   anyone signs in. Check access to any required network resources.

### 8.13 Related Administration Guides

- [Chapter 2](https://www.kronkai.com/manual#chapter-2-installation-quick-start) covers installation, libraries, image variants, and data paths.
- [Chapter 3](https://www.kronkai.com/manual#chapter-3-model-configuration) covers model settings and memory planning.
- [Chapter 12](https://www.kronkai.com/manual#chapter-12-security-and-authentication) covers credentials, authorization, and remote access.
- [Chapter 13](https://www.kronkai.com/manual#chapter-13-browser-ui-bui) covers browser login and administration.
- [Chapter 15](https://www.kronkai.com/manual#chapter-15-observability) covers logs, metrics, tracing, and profiling.
- [Chapter 16](https://www.kronkai.com/manual#chapter-16-mcp-service) covers MCP access and search configuration.
- [Chapter 18](https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription) covers audio transcription.
- [Chapter 19](https://www.kronkai.com/manual#chapter-19-malina-image-generation) covers image generation.
