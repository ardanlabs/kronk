# Chapter 17: Troubleshooting

## Table of Contents

- [17.1 Start with Diagnostics](#171-start-with-diagnostics)
- [17.2 Libraries and Devices](#172-libraries-and-devices)
- [17.3 Models, Catalog, and Storage](#173-models-catalog-and-storage)
- [17.4 Memory and Performance](#174-memory-and-performance)
- [17.5 Requests and Streaming](#175-requests-and-streaming)
- [17.6 Authentication](#176-authentication)
- [17.7 IMC](#177-imc)
- [17.8 MCP](#178-mcp)
- [17.9 Ports, Processes, and Permissions](#179-ports-processes-and-permissions)
- [17.10 Reporting a Problem](#1710-reporting-a-problem)

---

Start with the failing server. The examples use the native loopback defaults.
Substitute your server's address and ports. For protected management commands,
set `KRONK_TOKEN` to an admin token in a separate client shell. Keep that
token out of applications and problem reports.

### 17.1 Start with Diagnostics

#### Is the API reachable?

These checks need no token and do not load a model:

```shell
curl -i --max-time 5 http://127.0.0.1:11435/v1/liveness
curl -i --max-time 5 http://127.0.0.1:11435/v1/readiness
```

- **Liveness** returns `200 OK` with JSON containing `"status":"up"` and the
  build. Check that this is the version you intended to start.
- **Readiness** returns `204 No Content` with an empty body. Accept `204` in
  your health check. Neither endpoint verifies inference, memory or GPU access.
- **Connection refused or timed out:** check startup logs and
  [the listening ports](#179-ports-processes-and-permissions). If the checks
  work locally but not through a proxy, check its upstream address and route.

If both checks pass, confirm the [installed model ID](#173-models-catalog-and-storage)
and [test a request](https://www.kronkai.com/manual#27-verify-the-installation)
with that model. Keep the unauthenticated debug port private; it is not
needed for these checks.

#### Does the local installation work?

Run this under the server account with the same data root, library path and
environment. It checks the machine running the command, not a remote API.

```shell
kronk diagnose --no-bench
```

Read the hints, versions, detected devices and **ENGINE** section, not just
the exit code. Look for `loaded : true` and the expected backend. A CUDA
bundle with `backend : cpu` did not find a usable GPU. If llama.cpp is
missing or cannot load, see [§17.2](#172-libraries-and-devices).

`--no-bench` skips the benchmark. Without it, `kronk diagnose` can benchmark
an installed model. Downloads require `--install`. Add `--format json` or
`--format yaml` for a structured report.

#### Where is the error logged?

Check the terminal running `kronk server start`, or use `kronk server logs`
with the same data root for a detached server. For a container named `kronk`,
use `docker logs --tail 100 kronk`. For managed services, see
[§17.9](#179-ports-processes-and-permissions). Do not start a second server
to inspect the first one.

Match `trace_id` across JSON records for the failed request. If needed, set
`--llama-log 1` at startup for native logs and return to `0` afterward.
Avoid `--insecure-logging`: it can expose prompts, responses and detailed
configuration. See [Logging](https://www.kronkai.com/manual#156-logging).

### 17.2 Libraries and Devices

#### Unable to load library

Check the installed bundles and published combinations first:

```shell
kronk libs --local --list-installs
kronk libs --local --list-combinations
```

If the selected llama.cpp bundle is missing, stop the server, install it
under the same account and check the device list:

```shell
kronk libs --local
kronk devices
```

If another supported bundle detects the GPU, select it for **both** the
installation and the server. For example, on a supported CUDA host:

```shell
KRONK_PROCESSOR=cuda kronk libs --local
KRONK_PROCESSOR=cuda kronk diagnose --no-bench
```

These assignments affect only those commands. Set `KRONK_PROCESSOR=cuda` in
the service environment too, check for a conflicting `KRONK_LIB_PATH` or
startup flag, then restart. The diagnostic's `--processor` flag selects the
benchmark processor, not the engine check. For Bucky or Malina errors, check
the corresponding [media libraries](https://www.kronkai.com/manual#24-libraries)
instead of reinstalling llama.cpp.

#### NVIDIA is visible but llama.cpp uses the CPU

`nvidia-smi` checks the driver, not the CUDA runtime. On Linux, change to
the trusted bundle directory shown as `libPath` in the diagnostic and run:

```shell
nvidia-smi -L
ldd ./libggml-cuda.so | grep -iE 'not found|cudart|cublas'
```

Expect the GPU to be listed and runtime dependencies to resolve to files.
For missing CUDA libraries, install the runtime matching the bundle and OS.
For containers, use the matching `-cuda` image and grant GPU access with
`--runtime=nvidia --gpus all`, or with Compose use
`compose.cuda.yaml` from [8.7 Container Operations](https://www.kronkai.com/manual#87-container-operations);
the required runtime libraries are included in that image.

#### Container fails with unknown or invalid runtime name: nvidia

Docker does not know the `nvidia` runtime that `--runtime=nvidia` and
`compose.cuda.yaml` request. Install the
[NVIDIA Container Toolkit](https://docs.nvidia.com/datacenter/cloud-native/container-toolkit/latest/install-guide.html),
register the runtime, and restart Docker during a maintenance window. On a
systemd host, restarting Docker can interrupt other containers:

```shell
sudo nvidia-ctk runtime configure --runtime=docker
sudo systemctl restart docker
```

#### Permission denied on /dev/dri or /dev/kfd in a container

Check the numeric group owners of the host devices and compare them with
the groups of the running container user:

```shell
ls -ln /dev/dri/renderD*
getent group render video
docker exec kronk id
```

For ROCm also check `ls -ln /dev/kfd`. Set `KRONK_RENDER_GID` and
`KRONK_VIDEO_GID` to the corresponding host group numbers in the Compose
`.env` file. Recreate the container with the same GPU and override files
used to start it. With `docker run`, use `--group-add` for each GID. On hosts with
SELinux in enforcing mode, also check the audit log for denied device access.

#### A library update introduced crashes or bad output

Compare the diagnostic versions with the build pinned for your Kronk release.
Check `KRONK_LIB_PATH`, `KRONK_LIB_VERSION` and startup flags. `--upgrade`
and `--allow-upgrade=true` can select a newer, incompatible build. Turning
off upgrades and running `kronk libs --local` does **not** automatically
downgrade a newer installation. Stop the server, select the matching build
explicitly with `kronk libs --local --version=VERSION` (replace `VERSION`
with the release tag), align the server settings and restart. See
[Versions and upgrades](https://www.kronkai.com/manual#versions-and-upgrades).

Also check native backend environment values. Starting with b11696,
`GGML_CUDA_ENABLE_UNIFIED_MEMORY`, `GGML_CUDA_NO_PINNED`, and
`GGML_CUDA_REGISTER_HOST` require numeric nonzero values such as `1`;
`true`, `yes`, empty values, and `0` no longer activate them. Restart after
changing these settings. See
[Native backend environment settings](https://www.kronkai.com/manual#native-backend-environment-settings)
for details.

Exact embeddings, logits, and generated text can differ across native
versions, even with a fixed seed. Compare representative output quality and
numerical tolerances rather than requiring byte-for-byte equality. Crashes,
NaNs, or materially degraded results are not ordinary rounding differences;
investigate and report them with the model, backend, library versions, and
reproduction steps.

### 17.3 Models, Catalog, and Storage

#### A downloaded model is not listed

Check the running server first. Make sure `KRONK_WEB_API_HOST` points to
the same API as your application:

```shell
kronk catalog list
kronk model list
kronk model ps
```

The catalog can include models not yet downloaded. Use the **installed ID**
from `model list` in requests, not the GGUF filename. `model ps` shows loaded
models only; an empty list before the first request is normal.

If `kronk model list --local` shows a different list, check the host,
account, container volume and `KRONK_BASE_PATH`. The native default is
`~/.kronk`; the Windows service defaults to `%ProgramData%\Kronk`. A local
pull on a workstation does not install a model on a remote server.

#### A model is missing, incomplete, or corrupt

For an interrupted transfer, repeat the original pull on the server.
Substitute your source for this example:

```shell
kronk model pull unsloth/Qwen3-0.6B-Q8_0
kronk model list
```

For a stopped installation, add `--local` to both commands under the server
account. For a gated repository, confirm that the Hugging Face account has
access. Supply its read token via `KRONK_HF_TOKEN` to the **downloading
process** (the server for a remote pull, the CLI for `--local`). This is
not the Kronk API token.

An ordinary pull reuses complete files. `--update` checks for upstream
changes; it is not a forced reinstall. If files exist but the index looks
wrong, run `kronk model index` during a quiet period. This rebuilds the
index and checks files against available checksum metadata. It can read
many gigabytes. The CLI waits one minute by default. For large collections,
use `kronk model index --timeout 30m`. A timeout or Ctrl+C stops the wait;
the server may still be working. Check the server logs before retrying.
For a stopped server use `kronk model index --local` without `--timeout`.
Both modes report how many files passed, failed or lacked checksum metadata.
Failed checks cause a nonzero exit even when the index was rebuilt. Check
the server logs or local output for the affected files. Files without a
checksum remain unverified and do not cause a failure.

Only for confirmed damage, verify that you can download the exact files
again, back up any irreplaceable files and unload the idle model. Then use
`kronk model remove <id>` to **delete the installed files** and repeat the
original pull. Do not remove the catalog entry.

#### The edited catalog.yaml no longer parses

The default catalog is `<base>/catalog/catalog.yaml`. Restore valid YAML from a
backup before running catalog commands; those commands must parse the file and
cannot repair malformed YAML. Do not use `catalog remove` as a syntax-repair
tool because it also removes the selected model's downloaded files.

Catalog administration is covered in
[Chapter 8](https://www.kronkai.com/manual#86-catalog-operations).

### 17.4 Memory and Performance

#### AutoTune rejects the model before loading

Check the first `auto-tune` error in the [server logs](https://www.kronkai.com/manual#156-logging).
The next step depends on what failed:

- `no GPU available for offload`: If you expected a GPU, check the selected
  library and detected devices with `kronk diagnose --no-bench`. For CPU
  execution, [select the CPU library](https://www.kronkai.com/manual#24-libraries)
  and set `ngpu-layers: -1` for the model. Choosing a smaller model alone
  does not change its placement.
- `does not fit`: Compare the estimate with the limit in the error. The
  [AutoTune limit](https://www.kronkai.com/manual#84-model-pool-and-resource-budgets)
  can be lower than the reservation budget shown by `/v1/pool/budget`.
  Remove an unnecessary `context-window` override or
  reduce `nseq-max` first. Both options preserve cache precision. If the
  weights alone exceed VRAM, choose a smaller model or explicitly configure
  [partial offload](https://www.kronkai.com/manual#34-gpu-and-memory-placement).

Restart the server after editing `model_config.yaml` and retry the same
request. [AutoTune](https://www.kronkai.com/manual#32-automatic-tuning) keeps
explicit settings, so retrying an unchanged configuration against the same
budget will produce the same rejection.

#### HTTP 429 for insufficient memory or 503 because the pool is busy

Check loaded models and the server's memory budget. For protected management
add `-H "Authorization: Bearer $KRONK_TOKEN"` to the curl command.

```shell
kronk model ps
curl -i http://127.0.0.1:11435/v1/pool/budget
```

If the model exceeds the entire budget, retrying unchanged will not help.
Reduce the model's requirements below. If it fits but space is occupied,
wait for active requests to finish or
[unload idle models](https://www.kronkai.com/manual#84-model-pool-and-resource-budgets),
including audio or image models. Unloading clears the model's in-memory
conversation cache but keeps the files. The budget is an estimate, not a
measurement of free memory.

#### Unable to init context or unable to get memory

Check the preceding native error for unsupported settings or a failed
allocation. For memory pressure, change one model setting at a time and
reload the model before testing:

1. Reduce `context-window`.
2. Reduce `nseq-max`.
3. Try `q8_0` for `cache-type-k` and `cache-type-v` if supported. Quantized
   values require `flash-attention: auto` or `enabled`.
4. Move KV state or model layers to CPU.
5. Choose a smaller or more heavily quantized GGUF.

Use the BUI VRAM Calculator for a model-specific estimate and retain headroom.
See [Chapter 3: Memory Planning](https://www.kronkai.com/manual#36-memory-planning-and-quantization).

#### Input tokens exceed the context window

The rendered prompt is already larger than the configured context. Shorten the
conversation or system prompt, or increase `context-window` if memory permits.
Cached prefix tokens still consume context capacity.

#### The context window is full

Input plus generated tokens exhausted the context during inference. Request
fewer output tokens, shorten the input, or increase the context. YaRN may extend
supported RoPE models, but it is not a generic memory fix; follow
[Chapter 7](https://www.kronkai.com/manual#chapter-7-yarn-extended-context).

#### Slow inference or slow time to first token

Start with `kronk diagnose --no-bench` and check the backend in the server logs.
A cold request includes model loading, and a large uncached prompt includes
prefill. Partial CPU offload can reduce token throughput. Compare representative
requests after the model is warm rather than relying on the first request.

Model loading defaults to `load-mode: auto`, which uses mmap when every selected
device supports it and otherwise uses ordinary loading. Do not switch to
`direct-io` solely because a GPU is present: its performance depends on the
model's actual storage device and filesystem, and bypassing the page cache can
make repeated loads slower. `mlock` stabilizes residency after loading but does
not force mmap; use `mmap+mlock` when both behaviors are required. Both modes
require enough lockable RAM and are not general cold-start optimizations. See
[Chapter 3 §3.4](https://www.kronkai.com/manual#model-weight-loading) before
changing the mode.

Compare client time with [server metrics](https://www.kronkai.com/manual#157-diagnosing-performance-and-availability).
Low slot wait does not rule out a delay before admission. Server time to
first token covers successful chats only. Check failed requests and
cancellations too. For cache reuse, see [§17.7](#177-imc).

### 17.5 Requests and Streaming

#### Context deadline exceeded

Compare elapsed time with the client, proxy and server deadlines. Before a
response starts, the first timeout to expire determines the outcome:

- **429 admission timeout:** the per-model `admission-timeout` defaults to
  `3m`. Reduce concurrent requests and retry after the burst passes.
- **504 inference timeout:** `--inference-timeout` defaults to `60m`,
  including admission, preparation, slot waiting and generation.
- **Client disconnect or proxy timeout:** compare a direct request with
  one through the proxy. Check upload time, idle limits and buffering.

`--read-timeout` (`30s`) covers reading the request, not model execution.
`--write-timeout` defaults to `61m`. Increase
the inference deadline only for intentionally longer operations, and keep a
nonzero write timeout greater than it:

```shell
kronk server start --inference-timeout 90m --write-timeout 91m
```

Apply these flags when restarting, not by starting another instance. A
longer inference deadline does not extend the separate admission timeout.

#### A stream stops or does not parse

For `/v1/chat/completions` with `"stream": true`, add `-i -N` to your curl
request to see headers and unbuffered output. Expect `text/event-stream`
and records separated by blank lines. For example, a stream can end with:

```text
data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

data: [DONE]
```

Ignore `: keep-alive` comments sent every 15 seconds. Handle a final usage
record with empty `choices` if requested. Inspect `finish_reason` and check
for an `error` record: **even a failed stream** can return `200` and end in
`[DONE]`. If `[DONE]` is missing, check for cancellation, proxy timeouts
and write failures in logs with the same `trace_id`. Do not replay tool
actions just because a stream ended early. `/v1/messages` and `/v1/responses`
use different [stream formats](https://www.kronkai.com/manual#chapter-9-api-endpoints).

### 17.6 Authentication

#### A token works for model discovery but not for inference

In an application client shell, set `KRONK_TOKEN` to the **user token**
under test. Check discovery without loading a model:

```shell
curl -i http://127.0.0.1:11435/v1/models \
  -H "Authorization: Bearer $KRONK_TOKEN"
```

With an enforcing provider, `200 OK` confirms the token only in
`authenticated` and `full-protected` modes. Discovery is public in `open`
and `management`. Discovery never tests an inference grant. Read the status
and message from the **failing endpoint** together:

- **401 Unauthorized:** check the `Bearer ` prefix, token expiry, issuer
  and signing key. Check that the proxy forwards the authorization header.
- **403 Forbidden:** in `full-protected`, obtain the matching grant, such
  as `chat-completions` for `/v1/chat/completions`. Protected management
  commands such as `kronk model list` require an admin token instead.
- **429 Too Many Requests:** for an exhausted endpoint quota, wait for
  the next UTC reset. For admission or memory errors, reduce concurrent
  work or [check capacity](#174-memory-and-performance) instead.

If requests unexpectedly succeed without a token, check both the server
mode and any external provider's enforcement settings. See
[Chapter 12](https://www.kronkai.com/manual#chapter-12-security-and-authentication)
for least-privilege tokens, key rotation and provider errors.

### 17.7 IMC

Incremental Message Cache (IMC) is on by default for ordinary generation.
The server's cache is temporary: unloading a model or restarting the server
clears its entries.

#### Every turn rebuilds the cache

For Chat Completions, send a long conversation, wait for the answer, then
resend the full history including the answer and a follow-up. Check
`usage.prompt_tokens_details.cached_tokens` on the second turn. For streaming,
request `"stream_options": {"include_usage": true}`. A positive count shows
actual reuse. If it stays at zero:

1. Check `incremental-cache` and remove `imc_ignore: true` from the request.
2. Check the reusable part of the formatted text prompt against
   `cache-min-tokens` (default `100`). Keep earlier messages, tool definitions,
   media and template settings stable.
3. Check **IMC Sessions** in the BUI for other conversations displacing
   entries. To retain more conversations, consider `imc-session-capacity`
   if RAM permits. It defaults to the admission limit, not just `nseq-max`.
   See [Chapter 5](https://www.kronkai.com/manual#chapter-5-message-caching).

#### Server busy processing other requests, try again shortly

If the error mentions IMC, the requested cache entry may have changed or
no session was available. Let concurrent work finish, then retry a safe
request. Avoid overlapping turns for the same conversation. Increasing
`nseq-max` also increases execution capacity and can increase memory use.

#### Cache restore errors or imc extend stale

If the request failed, try the same history with `"imc_ignore": true` to
bypass reuse for one request. If only cached requests fail repeatedly,
check memory pressure and capture the error and request timing. Report
whether the failure depends on concurrent requests or media input.

### 17.8 MCP

If inference works but MCP does not, check the client's Streamable HTTP URL:
`http://localhost:9000/mcp` without a trailing slash. The API health checks
do not test MCP.

- **Connection refused:** check port `9000` and the startup logs.
  `KRONK_MCP_ENABLED=false` or a nonempty `KRONK_MCP_HOST` disables embedded
  MCP. The host setting does not proxy requests to another server.
- **Unknown tool:** list tools in a fresh session and check how the client
  prefixes the server's `web_search` tool.
- **Brave authentication failure:** set `KRONK_MCP_BRAVE_API_KEY` for embedded
  mode or `MCP_MCP_BRAVE_API_KEY` for standalone mode before startup.

Keep MCP on loopback. For `401`, stale sessions after restart
and a complete connection check, follow
[Chapter 16](https://www.kronkai.com/manual#chapter-16-mcp-service).

### 17.9 Ports, Processes, and Permissions

#### Address already in use

Default listeners are `11435` for the API, `11445` for model-server debugging,
and `9000` for embedded MCP. Standalone MCP also starts a debug listener on
`9010`. Find a conflicting process before changing ports:

```shell
lsof -nP -iTCP:11435 -sTCP:LISTEN
lsof -nP -iTCP:11445 -sTCP:LISTEN
lsof -nP -iTCP:9000 -sTCP:LISTEN
```

Check the command and PID before stopping anything. If another service needs
the port, move Kronk to a free loopback address with `--api-host` or
`--debug-host` and update clients or monitoring accordingly. Standalone
MCP uses `MCP_MCP_HOST` and `MCP_WEB_DEBUG_HOST`.

#### Stale PID or database lock

Detached mode stores `kronk.pid` and `kronk.log` under the data root. If
`kronk server stop` reports an identity mismatch or no response, check that
you used the same data root as `server start --detach`. On macOS or Linux,
inspect the recorded PID and compare the start time with the server log:

```shell
ps -p "$(cut -d ' ' -f1 "${KRONK_BASE_PATH:-$HOME/.kronk}/kronk.pid")" -o pid,user,lstart,comm
```

On Windows, check the PID and image in Task Manager's Details tab.
Never terminate a process based on a PID alone. Older PID-only files cannot
identify a launch, so the new CLI refuses to stop those servers.
Verify that no Kronk process is starting, running or shutting down with that
data root before removing only the stale PID file.

Only one process can use the rate-limit database at `<base>/badger` at
a time. On a lock error, check for an existing service or a server still
shutting down. Wait for shutdown or use separate data roots. Do not delete
the database lock file.

#### Permission denied or service fails to start

For permission errors, make the selected base path writable by the service
user. On Unix, use mode `0700` on `<base>/keys` and `0600` on private
key files. Avoid recursively making credentials readable by other users.

#### Linux user service failures

For the Linux user service, use `kronk systemd status` and
`kronk systemd logs`, not the detached-server commands. A failure to connect
to the user bus means the systemd user manager is unavailable; run as your
normal user in a systemd login session, not with `sudo`. To run at boot
without login, enable lingering as described in
[Chapter 8 §8.8](https://www.kronkai.com/manual#88-running-as-a-systemd-service).

If the service cannot execute Kronk after moving the binary, reinstall with
`kronk systemd install --force`, then restart. If GPU detection differs from
your interactive shell, check the service's `PATH`, native library paths,
device permissions, and GPU environment settings in `kronk.env` (§8.8).
After five failed starts within five minutes, fix the journal's reported
error, run `systemctl --user reset-failed kronk`, then `kronk systemd start`.

#### macOS LaunchAgent failures

For the macOS LaunchAgent, use `kronk launchd status` and
`kronk launchd logs`. A failure to find the `gui/<uid>` domain means a
macOS desktop login session is unavailable; this agent is not a headless
system service. Run as your normal user, not with `sudo`. A missing agent
after `kronk launchd stop` is expected: `stop` unloads it to prevent
`KeepAlive` from restarting it. Use `kronk launchd start` to load it again.

If launchd keeps restarting a failing process, stop the agent and inspect
`~/Library/Logs/kronk/kronk.log`. Check the recorded executable path,
port conflicts, and the plist's `EnvironmentVariables`; shell startup
files and `kronk.env` are not read. Validate manual edits with `plutil -lint`
and run `kronk launchd restart` to reload them. See
[Chapter 8 §8.9](https://www.kronkai.com/manual#89-running-as-a-launchd-agent).

#### Windows service failures

Use `kronk service status` and `kronk service logs`, not detached-server
commands. `status` is SCM state, not HTTP readiness: probe
`http://localhost:11435/v1/liveness` (or your configured address), then test
inference separately. Real Windows validation has not yet been performed;
see [how to verify the Windows 11 installation in §8.12](https://www.kronkai.com/manual#812-running-as-a-windows-service).

- **Access denied during service management:** use an elevated terminal.
  Installation sets protected data ACLs; verify the selected service account
  can read configuration, keys, libraries, and the executable and can write
  data/logs. Do not fix this by granting everyone access to credentials.
- **Logon failure:** check the `--account` identity, its password, **Log on as
  a service** right, and local/domain deny policies. Named accounts use a
  secure terminal password prompt during installation, not a password in
  arguments. Stop before replacing registration with `install --force`.
- **Missing executable or immediate exit:** verify the recorded permanent
  absolute path, port conflicts, and server configuration. After moving the
  binary, stop and reinstall with `--force` from its new administrator-controlled
  location, supplying the intended settings again. Reinstallation does not
  start the service; a running registration cannot be force-replaced.
- **No log or early startup failure:** inspect Windows Event Viewer for
  lifecycle entries and `<installed-base-path>\service.log` for appended
  stdout/stderr. `logs` discovers the installed base path, not your current
  interactive data root. The default is `%ProgramData%\Kronk`, not `~/.kronk`.
- **Works interactively but fails as a service:** check service-session GPU
  driver/library access, profile-dependent settings, proxy/network access,
  and account permissions. Shell profiles, mapped drives, per-user environment,
  and your interactive network credentials are not automatically available.
  Validate inference and downloads under the actual service account.
- **Install rejects arguments:** put non-secret server flags after `--`.
  Detached mode and secrets in arguments are rejected; keep secrets in the
  existing `<base-path>\models\model_config.yaml` with protected Windows ACLs.
- **Unsafe service data permissions:** installation checks ownership and access
  rules throughout existing data trees; it does not migrate your interactive
  profile or reset permissions. Use a new dedicated directory or ask an
  administrator to secure the tree for Administrators, SYSTEM, and the service
  account. Junctions and symbolic links are not supported. Parent directories
  must exist and remain administrator-controlled.
- **Remote clients cannot connect:** installation does not open the firewall.
  Check the configured listener and deliberate firewall rules, and configure
  authentication and network/TLS protection before enabling remote access.
- **Log keeps growing:** rotation is operator-controlled. Stop the service,
  wait for graceful HTTP and pool shutdown, archive/rename `service.log`, then
  start again. Do not remove database lock files while shutdown is in progress.

`kronk service uninstall` preserves models, libraries, keys, configuration,
and logs. Stop first; do not delete the data directory to repair a service
registration problem.

Whisper-specific failures are listed in
[Chapter 18 §18.9](https://www.kronkai.com/manual#189-troubleshooting).

### 17.10 Reporting a Problem

Include:

- `kronk diagnose --no-bench --format json` output from the affected host;
- the Kronk version and relevant JSON log records;
- operating system, architecture, GPU, and driver/runtime versions;
- model ID and non-default configuration;
- the complete error text and reproducible steps; and
- whether the failure occurs on the first request, after warmup, or only under
  concurrency.

Remove tokens, prompts, responses, filesystem secrets, and other sensitive
values before sharing diagnostic output.

For API problems include the endpoint, HTTP status, `trace_id`, expected
result and the smallest request that reproduces the issue with synthetic
data. For streaming, include the last few sanitized records and whether the
same request works without streaming or without a proxy.

---

Next: [Chapter 18: Bucky (Audio Transcription)](https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription)
