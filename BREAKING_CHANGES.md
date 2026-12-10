# Breaking Changes by Version

## Index

- [v1.33.5](#v1335)
  - [Thinking Defaults](#v1335-thinking-defaults)
  - [Embedding Vectors and Sequence Requests](#v1335-embedding-vectors-and-sequence-requests)
  - [AutoTune Placement and Precision](#v1335-autotune-placement-and-precision)
  - [Zero RAM Budgets](#v1335-zero-ram-budgets)
  - [Automatic Drafter Selection](#v1335-automatic-drafter-selection)
  - [IMC Cache Hit Logs](#v1335-imc-cache-hit-logs)
  - [Chat Integer Parameters](#v1335-chat-integer-parameters)
  - [Decision Request Errors](#v1335-decision-request-errors)
  - [Model Eviction Before Admission](#v1335-model-eviction-before-admission)
  - [Interrupted Model Shutdown](#v1335-interrupted-model-shutdown)
  - [Model Index Results](#v1335-model-index-results)
  - [MCP File Editing Removed](#v1335-mcp-file-editing-removed)
  - [Detached Server Identity](#v1335-detached-server-identity)
  - [DeepSeek V4.1 Prefill Numerics](#v1335-deepseek-v41-prefill-numerics)
  - [OpenVINO Defaults and Compiled Cache](#v1335-openvino-defaults-and-compiled-cache)
  - [Remote GPU RPC Protocol](#v1335-remote-gpu-rpc-protocol)
  - [Intel Mac Library Downloads](#v1335-intel-mac-library-downloads)
  - [Malina Model Bundles](#v1335-malina-model-bundles)
  - [Malina Upscaler Unload](#v1335-malina-upscaler-unload)
  - [Tool Choice and Responses Output](#v1335-tool-choice-and-responses-output)
  - [Prompt and Sampling Controls](#v1335-prompt-and-sampling-controls)
  - [Inference Limits and Stream Completion](#v1335-inference-limits-and-stream-completion)
- [v1.33.4](#v1334)
  - [Moxie Compose Password Settings](#v1334-moxie-compose-password-settings)
  - [IMC Rollback Forks](#v1334-imc-rollback-forks)
  - [Dedicated GPU Memory Budget](#v1334-dedicated-gpu-memory-budget)
  - [Image Preprocessing Defaults](#v1334-image-preprocessing-defaults)
  - [Malina Progress Callbacks](#v1334-malina-progress-callbacks)
  - [OpenVINO Configuration and Compiled Cache](#v1334-openvino-configuration-and-compiled-cache)
  - [Remote GPU RPC Protocol](#v1334-remote-gpu-rpc-protocol)
  - [Companion Drafter Configuration](#v1334-companion-drafter-configuration)
  - [Generic Draft Pull Options](#v1334-generic-draft-pull-options)
  - [Catalog Draft Schema](#v1334-catalog-draft-schema)
  - [Reranking Compatibility and Scores](#v1334-reranking-compatibility-and-scores)
- [v1.33.3](#v1333)
  - [Malina Data and Workflow APIs](#v1333-malina-data-and-workflow-apis)
  - [Custom Grammar Token Rules](#v1333-custom-grammar-token-rules)
  - [SWA Cache Default and MTP Physical Batches](#v1333-swa-cache-default-and-mtp-physical-batches)
  - [Multi-GPU AutoTune Batch Default](#v1333-multi-gpu-autotune-batch-default)
  - [Inference Metrics](#v1333-inference-metrics)
  - [Speech Request Comparability](#v1333-speech-request-comparability)
  - [Docker Runtime Storage](#v1333-docker-runtime-storage)
  - [Development PostgreSQL 18](#v1333-development-postgresql-18)
  - [Speech Response Numeric Types](#v1333-speech-response-numeric-types)
  - [Moxie Startup Opt-In](#v1333-moxie-startup-opt-in)
  - [Internal Parser Packages](#v1333-internal-parser-packages)
  - [Shared ffmpeg Package](#v1333-shared-ffmpeg-package)
- [v1.33.2](#v1332)
  - [Responses Reasoning Output](#v1332-responses-reasoning-output)
  - [Structured-Output Schema Validation](#v1332-structured-output-schema-validation)
  - [Browser Admin Session Lifetime](#v1332-browser-admin-session-lifetime)
  - [Internal RAM IMC Storage](#unreleased-internal-ram-imc-storage)
  - [Speculative Rollback Diagnostics](#unreleased-speculative-rollback-diagnostics)
  - [Malina Linux Runtime Minimum](#v1332-malina-linux-runtime-minimum)
  - [Malina ControlNet Parameter ABI](#v1332-malina-controlnet-parameter-abi)
  - [Temporary Speech Bindings](#v1332-temporary-speech-bindings)
- [v1.33.1](#v1331)
  - [Bucky Segment Text Confidence](#v1331-bucky-segment-text-confidence)
  - [Malina Generation Result ABI](#v1331-malina-generation-result-abi)
- [v1.33.0](#v1330)
  - [Model Profile Classification](#v1330-model-profile-classification)
  - [Bucky Flash Attention Configuration](#v1330-bucky-flash-attention-configuration)
  - [Malina Native ABI Upgrade](#v1330-malina-native-abi-upgrade)
  - [Projected Embedding Output Correction](#v1330-projected-embedding-output-correction)
- [v1.32.8](#v1328)
  - [Authorization Configuration Changes](#v1328-authorization-configuration-changes)
  - [Operation Offload Configuration Changes](#v1328-operation-offload-configuration-changes)
  - [Split Mode Changes](#v1328-split-mode-changes)
  - [Legacy Migration Changes](#v1328-legacy-migration-changes)
  - [Media Backend Startup Changes](#v1328-media-backend-startup-changes)
  - [Bucky Library Selection Changes](#v1328-bucky-library-selection-changes)
  - [Streaming Error Response Changes](#v1328-streaming-error-response-changes)
  - [Go SDK Changes](#v1328-go-sdk-changes)
- [v1.32.4](#v1324)
  - [IMC Session Capacity Changes](#v1324-imc-session-capacity-changes)
  - [IMC Session Store Interface Changes](#v1324-imc-session-store-interface-changes)
  - [Docker Observability Changes](#v1324-docker-observability-changes)
- [v1.31.6](#v1316)
  - [Go Toolchain Changes](#v1316-go-toolchain-changes)
- [v1.31.4](#v1314)
  - [Model Identifier Changes](#v1314-model-identifier-changes)
- [v1.31.2](#v1312)
  - [Model Batch Configuration Changes](#v1312-model-batch-configuration-changes)
- [v1.30.5](#v1305)
  - [Pool TTL Changes](#v1305-pool-ttl-changes)
- [v1.30.4](#v1304)
  - [Go SDK Streaming Changes](#v1304-go-sdk-streaming-changes)
  - [Request Validation Changes](#v1304-request-validation-changes)
  - [Tool Parsing Changes](#v1304-tool-parsing-changes)
  - [Log Probability Changes](#v1304-log-probability-changes)
- [v1.30.3](#v1303)
  - [Auth Changes](#v1303-auth-changes)
  - [Tool Calling Changes](#v1303-tool-calling-changes)
  - [Usage Changes](#v1303-usage-changes)
  - [Network Binding Changes](#v1303-network-binding-changes)
  - [HTTP Error Response Changes](#v1303-http-error-response-changes)
  - [Session Storage Changes](#v1303-session-storage-changes)
  - [Go SDK Changes](#v1303-go-sdk-changes)

## v1.33.5

### v1.33.5: Thinking Defaults

Kronk no longer supplies `enable_thinking: true` when neither the request nor
the model config sets it. The chat template now chooses. This turns thinking
off by default for the catalog's Gemma 4 and Qwen3.5-0.8B templates.

To keep the previous behavior, set `enable_thinking: true` under
`sampling-parameters` in your existing `model_config.yaml` or send
`"enable_thinking": true` in the request. SDK callers can set `Params.Thinking`
to `model.ThinkingEnabled` instead of `model.DefEnableThinking`, which is now
empty. Grammar and schema constraints still disable thinking unless the request
or merged template arguments explicitly set `enable_thinking`.

### v1.33.5: Embedding Vectors and Sequence Requests

Embedding tokenization now includes the vocabulary's required end token even
when it has no beginning token. This changes vectors and token counts for
models such as Qwen3-Embedding. Truncation also preserves required boundary
tokens. Inputs at the old limit may need shortening or `truncate: true`.

**Migration:** Re-embed affected documents with the same model and settings
used for queries. Build a separate index and switch queries and index together.
Remove any manually appended end token used to compensate for the old behavior.
Models without sequence pooling now fail at load time instead of failing on
the first embedding request. Use a GGUF converted for sentence embeddings.

For embeddings and reranking, omit `dimensions` or `top_n` to request the
default. If provided, each must be a positive integer. Invalid inputs, including
oversized inputs without truncation, now return HTTP 400 instead of 500.
SDK callers can match `model.ErrInvalidRequest` with `errors.Is`.

### v1.33.5: AutoTune Placement and Precision

KMS and SDK loads with AutoTune enabled now require full GPU offload by
default. AutoTune keeps each unspecified KV cache at `f16`. It may choose a
smaller context than before. If analysis fails or no configuration fits your
constraints, the load returns an error before opening the model for inference.

To keep a quantized cache, set `cache-type-k: q8_0` and `cache-type-v: q8_0`.
For CPU-only execution, set `ngpu-layers: -1`. For partial offload, specify
the number of GPU layers. SDK callers can use `model.WithCacheTypeK`,
`model.WithCacheTypeV`, and `model.WithNGpuLayers`.

### v1.33.5: Zero RAM Budgets

When Kronk knows the system RAM size, `budget-percent` values from 1 through 5
now reject any load that needs RAM, including CPU-only loads. Kronk subtracts
five percentage points for headroom. Previously, the pool treated the resulting
zero budget as unlimited. If the RAM size is unknown, the pool still applies
no RAM limit.

Choose a percentage above 5 that fits your workload after headroom, or set
`--budget-percent=0` to restore the defaults (85% of RAM and 100% of dedicated
VRAM). The equivalent settings are `KRONK_POOL_BUDGET_PERCENT`,
`kms.pool.budget-percent`, and the SDK's `BudgetPercent`.

### v1.33.5: Automatic Drafter Selection

With `speculation: auto`, Kronk now prefers companion or embedded MTP over
DFlash2 and DSpark. A configured classic draft still takes priority. When
both companions match and the catalog has not selected one, automatic
discovery now prefers DFlash2 over DSpark. To keep using a specific installed
companion, set `speculation: dflash2` or `speculation: dspark` on the model.

### v1.33.5: IMC Cache Hit Logs

The `batch-engine` log field `imc_cache_hit` now includes resident sequence
reuse. If your dashboard counts snapshot restores, filter `slot-finished`
events by `imc_reuse_source` equal to `checkpoint` or `system` instead.

### v1.33.5: Chat Integer Parameters

Chat requests now reject fractional, non-finite, and overflowing values for
`max_tokens`, `max_completion_tokens`, `top_logprobs`, `top_k`, `repeat_last_n`,
`dry_allowed_length`, `dry_penalty_last_n`, and `xtc_min_keep`. The SDK returns
`model.ErrInvalidRequest` and the server returns HTTP 400. Send a whole number
within the range named in the error. For example, send `max_tokens: 1` instead
of relying on Kronk to truncate `1.9`. Whole values such as `"1.0"` and `1e3`
still work.

Kronk limits `repeat_last_n` and `dry_penalty_last_n` to the model's context
window. Use `-1` for the full context or `0` to disable the window.

### v1.33.5: Decision Request Errors

Clef requests above 255 total scores and requests exceeding the available
labels on Lev, Nimble, or SystemOne OpenJEV now return HTTP 400
(`invalid_argument`) instead of HTTP 500. Handle `model.ErrDecisionRequest`
in the Go SDK. Reduce the option count or split Clef questions across requests
instead of retrying the same request.

### v1.33.5: Model Eviction Before Admission

If the pool evicts a model before it admits a request, the server now returns
HTTP 503 instead of HTTP 500. Handle 503 as temporary unavailability. Admission
timeouts still return HTTP 429. In Go, check `errors.Is(err, kronk.ErrModelUnavailable)`
and acquire a fresh handle from the pool before retrying.

### v1.33.5: Interrupted Model Shutdown

Decision models now honor the unload deadline while waiting for evaluation
to finish. If that wait times out, retry `Unload` with a fresh context. The
model rejects new requests while cleanup is pending.

For callers using `model.Model` directly, a concurrent `Unload` now returns
an error instead of reporting success before cleanup finishes. Serialize
unload calls and wait for the first call to return before retrying.

### v1.33.5: Model Index Results

`POST /v1/kronk/models/index` now returns HTTP 200 with `verified`, `failed`
and `unverified` file counts instead of HTTP 204. Update clients to accept
200 and check `failed`. Scripts using `kronk model index` must handle a
nonzero exit when a rebuild completes with failed checks.

### v1.33.5: MCP File Editing Removed

The embedded and standalone MCP services no longer provide `fuzzy_edit`.
Remove it from client tool lists and use your editor's native file tools.
Reconnect to refresh discovery. `web_search` is unchanged.

### v1.33.5: Detached Server Identity

`kronk server stop` refuses legacy PID-only files because the PID may have
been reused. Before upgrading, verify that the recorded PID still belongs
to your detached Kronk server and stop it with the previous CLI. After
upgrading, run `kronk server start --detach` with the same data root.
Scripts that inspect `kronk.pid` must read the PID from the first field;
the second field is a unique launch ID. Use `kronk server stop` rather
than signaling the PID directly.

### v1.33.5: DeepSeek V4.1 Prefill Numerics

The pinned llama.cpp b13331 changes DeepSeek V4.1 prompt processing. The
same prompt can produce different logits and generated text after the upgrade,
and changing batch boundaries can change results even with a fixed seed or
greedy sampling. Tokens processed in earlier batches remain visible where
the new prefill path masks older tokens in the current batch.

Rebaseline DeepSeek V4.1 output checks after upgrading. Keep `nbatch`,
`nubatch`, `prefill-batch-size`, and `prefill-batch-size-while-generating`
fixed when comparing runs, and compare isolated and concurrent requests:
available batch space and active generation can change prompt chunking.
Fixed settings alone do not guarantee identical batching under concurrency.

DeepSeek V4.1 workspace estimates now include additional prefill mask and
row-copy buffers without assuming pruning saves memory. Estimates and pool
reservations can increase; recheck available memory and configured model
concurrency. Persistent KV/compressor-state sizing is unchanged. This upgrade
does not enable DeepSeek V4.1 DSpark support in Kronk.

### v1.33.5: OpenVINO Defaults and Compiled Cache

Before starting OpenVINO, unset `GGML_OPENVINO_REQUANT_KQUANT` if its value
is `q4_sym128` or `q4_sym128_all`. Both now abort startup. Remove
`GGML_OPENVINO_DISABLE_FUSED_RECURRENCE` because OpenVINO ignores it.

The b13695 OpenVINO backend uses compiled-model cache revision 29. Rebuild
caches from 1.33.4 and earlier 1.33.5 release candidates in a new
`GGML_OPENVINO_COMPILED_MODEL_CACHE_DIR`. Set
`GGML_OPENVINO_COMPILED_MODEL_CACHE_ONLY=0` on CPU or GPU, or
`GGML_OPENVINO_SELF_CONTAINED_MMAP=0` on NPU, for the rebuild. Keep the old
directory for rollback.

On Windows, compile-memory spilling is no longer ignored. Eligible CPU/GPU
paths with `GGML_OPENVINO_MEMORY_OPTIMIZE=1` can now write spill files by
default. Set `GGML_OPENVINO_COMPILE_MEM_SPILL=0` before startup to retain
RAM-only loading and compilation.

NPU Q8_0 weights now retain channel-wise INT8 precision when
`GGML_OPENVINO_NPU_REQUANT_POLICY` is unset, and small classifier heads use
F16. Memory use and numerical results can change. To retain the previous
4-bit policy for eligible weights, explicitly set
`GGML_OPENVINO_NPU_REQUANT_POLICY=group-128`; small classifier heads still
use F16. Restart and revalidate the intended Intel workload. See
[Chapter 2](.manual/chapter-02-installation.md#reusing-compiled-models-after-an-upgrade)
for migration steps.

### v1.33.5: Remote GPU RPC Protocol

llama.cpp b13695 uses RPC protocol 12.0.0 and cannot connect to protocol 11
servers. Upgrade every remote RPC server to b13695 alongside the local runtime.
This change does not affect Kronk's HTTP API or local inference.

### v1.33.5: Intel Mac Library Downloads

`kronk libs` no longer offers a prebuilt `darwin/amd64/cpu` bundle because
llama.cpp stopped publishing Intel Mac binaries. Use the CLI with a remote
Kronk server or supply a compatible local build using the
[library path instructions](.manual/chapter-02-installation.md#selecting-a-library-bundle).
Apple Silicon CPU and Metal bundles remain available.

### v1.33.5: Malina Model Bundles

`flux2-klein-4b` (`BundleFlux2Klein4B`) now requires `flux2-vae.safetensors`
instead of the old gated `ae.safetensors`. Run
`kronk malina model pull --local flux2-klein-4b` to refresh the bundle.
Do not rename the old VAE.

Kronk no longer indexes `flux2-klein-9b` or `qwen-image-2.1`. The corresponding
Go names `BundleFlux2Klein9B` and `BundleQwenImage21` are gone. Existing files
remain on disk.

Update scripts, requests and model configuration to use a supported bundle.
For example, pull `flux2-klein-base-4b` (`BundleFlux2KleinBase4B`) for
undistilled generation at 20 steps and CFG 4, or `mage-flow-edit-turbo`
(`BundleMageFlowEditTurbo`) for reference editing. These require different
weights. Do not rename the old directories.

### v1.33.5: Malina Upscaler Unload

`Upscaler.Unload()` no longer waits for the upscaler or other Malina native
operations to finish. This applies to all callers, including unrelated goroutines.
If `errors.Is(err, malina.ErrUpscalerBusy)`, keep the handle and retry after
the work finishes. Never wait or retry inside a progress callback, even when
the upscaler is idle and a separate model is generating.

### v1.33.5: Tool Choice and Responses Output

Chat and Responses now fail generation when the model violates a required or
named `tool_choice`. Use `"auto"` if a text-only answer is acceptable. A token
limit or request stop sequence can still end generation without a call.

Responses rejects tool history with missing or blank string IDs or function
names. Send `call_id` on calls and results, and send `arguments` as a JSON
object encoded in a string, including `"{}"` for no arguments.

Read `output` by item type rather than position. Empty output is `[]` instead
of `null` or a placeholder message. Reasoning and message items follow the
order in which their text first appears.

### v1.33.5: Prompt and Sampling Controls

Send finite sampling values, a string for an active `grammar`, and exactly
`1` if supplying `n`. Tokenization requires JSON booleans for `apply_template`
and, when templating is enabled, `add_generation_prompt`. Requests that relied
on invalid values being ignored or rounded now receive HTTP 400.

Templated token counts now include Chat's model defaults. Set
`add_generation_prompt` explicitly to override the configured assistant prefix.
Custom media templates must render each attachment exactly once.

On Responses, `max_output_tokens` now wins over `max_completion_tokens` as
well as `max_tokens`. Send only `max_output_tokens` to avoid ambiguity. Put
`input_text` and `input_image` parts inside message `content` when sending
conversation history. Mixed top-level input no longer drops items silently.

`repeat_last_n: -1` now applies penalties across the context. Use `0` to
disable the window. Adaptive-P now makes the final token selection when
enabled. Set `adaptive_p_target` to `0` to use the ordinary sampler. Regenerate
seeded baselines that used either setting.

### v1.33.5: Inference Limits and Stream Completion

Send one JSON object per request. Remove trailing data and send exact positive
integers for `dimensions` and `top_n`. Chat, Responses, Messages and Decision
JSON bodies are limited to 64 MiB; embeddings, reranking, tokenization and
image generation to 8 MiB. Flatten Decision requests deeper than 128 levels.

Split embedding and reranking batches above 2,048 items. Embedding results
also have a limit of 4,194,304 vector values per request. These batch limits
apply to both HTTP and the SDK.

Split audio above 26,214,400 decoded 16 kHz samples across returned channels.
Resize extreme-aspect-ratio image inputs locally if resizing would exceed
256 MiB of temporary storage. Include all multipart overhead and trailing
bytes when checking the 26 MiB request limit for audio and image uploads.

Use JSON booleans for `stream` and `stream_options.include_usage`. Accepted
boolean strings now select the same output as their boolean equivalents.
Handle JSON errors before the first image event, including admission timeouts
(HTTP 429). Treat an interrupted stream as a failure. Responses SDK HTTP
callers now receive a committed error on premature EOF or forwarding failure;
check the returned status separately for a delivered `response.failed` event.

## v1.33.4

### v1.33.4: Moxie Compose Password Settings

The local Docker Compose stack now reads `KRONK_MOXIE_DATABASE_PASSWORD` instead
of `MOXIE_POSTGRES_PASSWORD`, and `KRONK_MOXIE_TEMPORAL_DATABASE_PASSWORD` instead of
`TEMPORAL_DB_PASSWORD`. Rename these settings in your `.env` or exported environment,
preserving their existing values. Remove any assignment that aliases
`KRONK_MOXIE_DATABASE_PASSWORD` to the old variable. Kronk and Docker Compose now
share one Moxie database password setting. These renames do not change database
passwords or require deleting stored data.

### v1.33.4: Malina Progress Callbacks

`malina.WithProgress` and the global `/v1/images/events` stream now report
sampling only, including video and DGL sampling. They no longer report model
loading. `seconds_per_step` measures the completed native step rather than a
running average. Use the request-local `GenerateParams.Progress`,
`DetailParams.Progress`, or `VideoParams.Progress` callback, or streaming POST
image requests, for loading-stage and generation work counts.

Passing nil to `WithProgress` no longer restores native terminal progress.
Use an application callback to render sampling progress; `DiscardProgress`
and nil both disable the global handler. Request-local callbacks remain
independent of that setting. See [Malina progress](.manual/chapter-19-malina.md#197-progress-and-administration).

### v1.33.4: IMC Rollback Forks

With IMC enabled and speculation disabled, supported Qwen hybrid and Gemma4 text models can
reuse an earlier checkpoint after the latest complete prompt diverges. Requests
served this way are now read-only forks automatically, even when `imc_readonly`
is omitted or false. They no longer allocate or replace a working session or
save their changed conversation to IMC storage. Exact and append matches keep
their existing behavior.

Applications that relied on divergent requests creating durable IMC branches
must retain those fork histories themselves; rollback reuse has no force-write
override. Set `imc_readonly: true` explicitly for subagents that must also avoid
writes on cache misses. See [Rollback forks](.manual/chapter-05-message-caching.md#523-rollback-forks)
for checkpoint coverage and memory limits.

### v1.33.4: Dedicated GPU Memory Budget

When `budget-percent` is omitted, zero, or negative, dedicated GPUs use 100% of
VRAM for the model-pool budget with no fixed reserve. Set `--budget-percent=90`,
`KRONK_POOL_BUDGET_PERCENT=90`, or `kms.pool.budget-percent: 90` to keep the
previous default of 90% minus 256 MiB per card. System RAM, unified memory,
and explicit settings from `1` to `100` keep their existing behavior. SDK pool
callers can set `BudgetPercent: 90` to retain the previous default.

### v1.33.4: Image Preprocessing Defaults

When moving from llama.cpp b12972 to b13098, leaving `image-token-budget`
unset can reduce image resolution and detail. Gemma 4 now defaults to a
280-token preprocessing maximum instead of 1120. Qwen2-VL, Qwen2.5-VL and
Qwen3-VL default to at most 2116 tokens instead of the previous 4096-token
fallback or projector-configured maximum; a lower projector limit is retained.
Other dynamic-resolution projectors also receive native default caps.

To request the earlier budgets, set `image-token-budget: 1120` for Gemma 4 or
`image-token-budget: 4096` for Qwen-VL in the model's configuration and reload
it. Go SDK callers can use `model.WithImageTokenBudget` with the same values.
For projectors with a different earlier maximum, choose the supported budget
needed by your workload explicitly. Larger budgets can increase startup memory,
encoding time and prompt token use. Increasing only
`image-batch-token-capacity` does not change preprocessing or restore detail.
See [image preprocessing configuration](.manual/chapter-03-model-configuration.md#image-preprocessing-and-token-budgets)
for an example and capacity constraints.

### v1.33.4: OpenVINO Configuration and Compiled Cache

When moving from the b12728 OpenVINO bundle to b12898, remove
`GGML_OPENVINO_NPU_PARALLEL_COMPILE`, `GGML_OPENVINO_SELF_CONTAINED_BLOB`,
`GGML_OPENVINO_NPU_SHARED_BANK`, and `GGML_OPENVINO_NPU_WEIGHTLESS_BANK` from
process environments. They are no longer recognized. NPU weightless caching is
automatic when `GGML_OPENVINO_COMPILED_MODEL_CACHE_DIR` is set.

`GGML_OPENVINO_KV_SLICE` accepts integer `0` (disabled), `1` (the default
1024-token base window), or a positive multiple of 256. Values such as `2` or
`-1`, previously interpreted as boolean toggles, now stop backend initialization.
Use `1` or `0` for toggles and a positive multiple of 256 for a custom window.
Textual booleans such as `true` and `false` remain invalid.

Compiled-model cache identities change. Before enabling import-only
`GGML_OPENVINO_SELF_CONTAINED_MMAP=1`, rebuild the required variants with the
same setting at `0`. Keep model, context size, and compilation settings aligned
between cache-building and import-only runs. This does not require clearing
Kronk's IMC.

Eligible nonrecurrent shared-KV models now use KV-only prefill by default on the
OpenVINO static path. Set `GGML_OPENVINO_KV_ONLY_PREFILL=0` before startup to
disable it. Restart Kronk after environment changes and revalidate the serving
workloads on the target Intel system. See the
[current cache rebuild example](.manual/chapter-02-installation.md#reusing-compiled-models-after-an-upgrade).

With b12972 and OpenVINO 2026.5, GPU 4-D KV binding is enabled automatically.
On Linux GPUs, eligible mmap-backed host weights are released by default and
may be restored from the original GGUF during later compilation or host reads.
Keep loaded GGUF files available and unchanged until unload, or set
`GGML_OPENVINO_RELEASE_WEIGHTS=0` before startup to retain host weights.
Compiled-cache identities change again; rebuild the required variants before
import-only starts. `GGML_OPENVINO_DISABLE_FUSED_RECURRENCE=1` now disables
OpenVINO replay translation and requires another eligible backend for replay
operations. See [current memory requirements](.manual/chapter-02-installation.md#memory-and-disk-space).

With b13098, `GGML_OPENVINO_SPILL_DIR` and `GGML_OPENVINO_ROPE_F32_ANGLE` are
removed and ignored with a warning. Replace the former with
`GGML_OPENVINO_COMPILE_MEM_SPILL=1` plus `GGML_OPENVINO_COMPILE_MEM_SPILL_DIR`;
replace `GGML_OPENVINO_ROPE_F32_ANGLE=1` with
`GGML_OPENVINO_ROPE_SINCOS=device_f32`. On eligible Linux CPU/GPU paths,
`GGML_OPENVINO_MEMORY_OPTIMIZE=1` now enables disk spilling by default. Set
`GGML_OPENVINO_COMPILE_MEM_SPILL=0` to opt out of those disk writes.
NPU host embedding gather now defaults on, and the default RoPE mode can use
host-generated sin/cos tables on NPU. Set `GGML_OPENVINO_NPU_HOST_GATHER=0` and
`GGML_OPENVINO_ROPE_SINCOS=device` to request the previous paths without f32
angles. Compiled-cache revision 14 requires rebuilding variants before
import-only starts. See [current OpenVINO requirements](.manual/chapter-02-installation.md#openvino-preview-bundles)
for settings, disk requirements and cache migration.

### v1.33.4: Remote GPU RPC Protocol

The b12972 llama.cpp runtime uses RPC protocol 11.0.0 instead of 10.0.2.
If you use remote GPUs through llama.cpp RPC, upgrade the remote RPC servers
alongside Kronk's local native runtime; protocol-10 servers fail the connection
handshake. Use the same llama.cpp build on both ends to keep them compatible.
This does not change Kronk's HTTP API or inference on local CPUs/GPUs.

### v1.33.4: Companion Drafter Configuration

`model.Config.MTPDrafterFile` is replaced by `model.Config.DrafterFile`, and
`model.WithMTPDrafterFile(path)` is replaced by `model.WithDrafterFile(path)`.
Rename these in SDK callers; there are no compatibility aliases. The single
field holds the selected companion GGUF, whose metadata identifies its drafting
algorithm. Use `SpeculationMTP` or `SpeculationDSpark` to require a particular
algorithm, or `SpeculationDisabled` to disable drafting. Conventional
separate-model configuration remains in `DraftModelConfig`.

DSpark now defaults to 3 proposals, matching llama-server, rather than the
companion's trained maximum (7 for the qualified Inkling pair). Set
`draft-model.ndraft: 7` to retain the previous proposal ceiling. Omitted and
zero counts use 3, capped by the trained limit. Count-only overrides no longer
bypass physical-batch tuning: Inkling retains its preferred batch size of 512.
Set `physical-batch-size: 2048` explicitly to retain the larger physical batch.

### v1.33.4: Generic Draft Pull Options

`kronk model pull --mtp-draft URL` is replaced by
`--draft URL --draft-method mtp`. The other supported draft methods are
`dspark` and `conventional`.
The pull HTTP request replaces `mtp_url` with
`"draft": {"method": "mtp", "url": "..."}`. Download metadata reports
`draft.method` and `draft.url`, and the completion response uses `draft_file`
instead of `mtp_file`. Update custom clients accordingly.

SDK callers of `DownloadURLs` or `DownloadURLsWithProgress` must use
`DownloadDraftURLsWithProgress` with a `CatalogDraft` value. Pass an empty
`CatalogDraft` when no companion is requested and a nil callback when no
progress reporting is needed.

### v1.33.4: Catalog Draft Schema

The model catalog now uses schema version 3.2. MTP-specific companion fields
(`mtp`, `mtp_orig`, `mtp_url`, `mtp_size`, and `mtp_checked`) are replaced by
`draft` metadata (`method`, `file`, `original`, `url`, and `size`) and
`draft_checked`. Unversioned catalogs and versions 0, 1, 2, 3, and 3.1 are migrated
automatically on first load, preserving local filenames, explicit source URLs,
and existing model metadata; no model re-download is required.

The catalog's `capabilities.mtp` boolean is replaced by the optional
`capabilities.draft` method (`mtp`, `dspark`, or `conventional`). An omitted
value means no declared drafting capability. Existing true values migrate to
`draft: mtp`, including embedded MTP with no companion; false values are
omitted. HTTP responses retain `capabilities.mtp` as a compatibility view and
also expose the generic drafting capability.

Version 3.2 catalogs cannot be read by older releases, so back up
`~/.kronk/catalog/catalog.yaml` before upgrading if a rollback is needed.
Catalog-producing tools must emit `version: "3.2"` and the generic draft fields.
`models.Catalog.Version` is now a string rather than an integer; schema versions
are identifiers, not decimal numbers.

Go callers of `models.CatalogEntry` and `models.Resolution` must use the new
generic draft fields instead of the removed MTP artifact fields. Existing
MTP download APIs and MTP-specific HTTP compatibility fields remain available.

Automatic MTP companion discovery now skips the sidecar when GGUF headers
confirm a supported embedded head. To continue downloading a companion in
that case, declare it explicitly in the catalog's `draft` block or use the
`--draft` and `--draft-method mtp` pull override. Existing catalog companion
selections and installed files are preserved.

### v1.33.4: Reranking Compatibility and Scores

Reranker loading now rejects GGUFs without a supported relevance-scoring head,
even when their names contain `rerank`. Use a GGUF converted for reranking;
the `mradermacher/Qwen3-Reranker-4B-GGUF/Qwen3-Reranker-4B.Q8_0.gguf` file
does not supply the required output and no longer loads as a reranker.

Qwen3 rerankers now use their embedded rerank prompt and return their `yes`
probability without applying another sigmoid. BGE-style rerankers now receive
query-document separator and boundary tokens. These corrections change scores
and can change document ordering. Re-evaluate application score thresholds with
the chosen model rather than carrying forward thresholds from earlier versions.

Oversized query-document pairs now return an error instead of being silently
truncated. Shorten or split documents, or increase the context and batch token
limits within the model's supported capacity. The limit includes the query,
model prompt, and special tokens, not only the document text.

## v1.33.3

### v1.33.3: Custom Grammar Token Rules

Custom GBNF grammars now treat tokens explicitly named in token rules as opaque
to character rules throughout the grammar. A wildcard such as `.*` or a
character class no longer consumes those tokens. Token rules also cannot match
after a character rule has consumed part of the same tokenizer token.

If a grammar mixes token terminals with character rules, add explicit token
alternatives wherever named tokens must remain accepted instead of relying on
wildcards or character classes to consume them. Character-only grammars,
including Kronk's generated JSON-schema grammars, do not need this migration.

### v1.33.3: Malina Data and Workflow APIs

Malina data records now use value semantics. In Kronk's SDK, assign
`GenerateParams.Canny` a `model.CannyParams` value, not a pointer. The zero value
disables Canny; `model.NewCannyParams()` enables it for a control image.
`GeneratedVideo.Audio` is `model.Audio`, not `*model.Audio`; replace nil checks
with `len(result.Audio.Data) != 0`. Copying a result struct shares its slice
storage rather than deep-copying its pixels or samples.

`GenerationInfo` now contains executed DGL source instead of
`sdcpp.generation/v1` JSON. Stop JSON-decoding it directly. If needed, call
Malina's `sd.GenerationMetadata(source)` for best-effort inferred image metadata;
video and upscale programs may return `{}`. `Seed` still records the requested
seed, not the resolved random seed. Do not execute untrusted DGL.

`DetailParams.ExtraArgs` is removed. Start with `model.NewDetailParams()` and
set typed fields: `InpaintWidth`, `InpaintHeight`, `Strength`, `Confidence`,
`InputSize`, `TopK`, `Padding`, and `MaskBlur`. ADetailer requires an SD 1.5
checkpoint and detector; inpaint dimensions must be divisible by 64.
AnimateDiff uses an explicit SD 1.5 workflow, requires dimensions divisible by
64, and rejects image/audio conditioning. Request progress and context
cancellation remain supported.
Bundled DGL workflows defer weight loading and model validation until execution;
construction no longer guarantees that their model files are loadable.
`ModelInfo.ModelVersion` is empty for these workflows.

`GenerateParams.ImagePreprocessRules`, `VideoParams.ImagePreprocessRules`, and
`Config.PhotoMakerPath` are removed. Preprocess inputs explicitly before
submitting them; PhotoMaker requires a custom workflow and is not exposed by
Kronk's SDK. See Chapter 19 for defaults and supported workflows.

### v1.33.3: SWA Cache Default and MTP Physical Batches

Models with sliding window attention now use compact SWA when `swa-full` is
omitted, instead of inheriting the native library's default. This applies to
the model server and SDK, with or without AutoTune. Compact SWA reduces memory
use but limits context caching and shifting.

Set `swa-full: true` in the model's configuration to retain full-cache behavior.
SDK callers can set `model.Config.PtrSWAFull` to `new(true)`. Explicit settings
are preserved. The legacy native-SWA-default arguments on model configuration
resolution methods are ignored; use the model's explicit SWA setting instead.

With active MTP, an explicit `physical-batch-size` is no longer expanded to the
logical batch size. The per-slot generation reserve remains in the logical
batch; the physical setting is the total compute capacity, subject to image
floors and logical/native limits. To retain the previous single-physical-batch
behavior, omit the physical setting or request the full logical capacity.

### v1.33.3: Multi-GPU AutoTune Batch Default

AutoTune now defaults the requested physical batch to 512 for non-speculative
generation using multiple selected GPUs, including vision models, tensor
splitting, partial GPU offload, and CPU-resident KV caches. These configurations
previously started from the architecture preference or runtime default and can
now have different memory use, cache precision, and prefill throughput.

Set `physical-batch-size` explicitly to retain a previous capacity, for example
`physical-batch-size: 2048`. Explicit settings remain authoritative; image floors
and logical/native capacity still determine the effective batch. Evaluation,
active MTP/separate-draft execution, and CPU-only configurations retain their
existing starting policies.

### v1.33.3: Inference Metrics

Inference metrics switch to GenAI names in this release with no dual-emission
window. Update external dashboards, alerts, and recording rules before upgrading.
The bundled Grafana dashboard is migrated.

| Removed metric                          | Replacement                                                                                                                                                                                              |
| --------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `model_request_ttft_seconds`            | `gen_ai_server_time_to_first_token_seconds`                                                                                                                                                              |
| `chat_request_duration_seconds`         | `gen_ai_server_request_duration_seconds{gen_ai_operation_name="chat"}`                                                                                                                                   |
| `inference_request_duration_seconds`    | `gen_ai_server_request_duration_seconds` filtered by `gen_ai_operation_name="embeddings"` or `"rerank"`                                                                                                  |
| `usage_tokens_total{kind="prompt"}`     | `gen_ai_client_inference_usage_input_tokens_total`                                                                                                                                                       |
| `usage_tokens_total{kind="reasoning"}`  | `gen_ai_client_inference_usage_reasoning_output_tokens_total`                                                                                                                                            |
| `usage_tokens_total{kind="completion"}` | `gen_ai_client_inference_usage_output_tokens_total` minus `gen_ai_client_inference_usage_reasoning_output_tokens_total` after aggregating both to the same labels; an absent reasoning series means zero |
| `usage_tokens_per_second`               | `gen_ai_server_time_per_output_token_seconds`, measuring seconds/token rather than tokens/second                                                                                                         |

Histogram `_bucket`, `_sum`, and `_count` series use the new family names.
For these new metrics, replace `model_id` with `gen_ai_request_model` and
`operation="embedding"` with `gen_ai_operation_name="embeddings"`. Token kind
is now expressed by separate counter names rather than a `kind` label. Duration
also has `error_type` (empty on success) and `runtime`; preserve or aggregate
these dimensions intentionally in queries. Engine, pool, queue, and IMC metrics
retain their existing names and labels.

Output tokens include reasoning; reasoning is a subset, not an additional
contribution. Total usage is input plus output, not the sum of all three
counters. Aggregate input modality is `unknown`, output modality is `text`,
and reasoning has no modality label. The client-prefixed token names are a
deliberate local/server adaptation, also used for embedding and reranking input,
not full client-convention conformance. Chat usage remains success-only.

TTFT now includes only successful requests and is published at completion,
using the original time of the first sampled token. Requests that later fail or
are cancelled no longer contribute to this histogram. TPOT includes successful
requests with at least two output tokens. The reciprocal of mean TPOT is the
harmonic mean of per-request decode TPS, not the previous arithmetic average;
TPS percentiles cannot be preserved by merely renaming the histogram. The
dashboard labels this statistic explicitly and places TPOT P99 on a separate
seconds/token axis.

Go callers of `metrics.ObserveChatRequestDuration` must supply its new second
argument, the error class: `ObserveChatRequestDuration(modelID, "", duration)`
for success, or a low-cardinality error class for failure. SDK/model-server
inference paths supply this automatically. See Chapter 15 for the pinned
convention revision, measurement populations, and query examples.

### v1.33.3: Speech Request Comparability

`model.SpeechRequest` adds `Language` and `Reference`. Replace positional
literals such as `model.SpeechRequest{text, voice}` with named fields:
`model.SpeechRequest{Input: text, Voice: voice}`.

`Reference.Audio` is a `[]byte`, so the request no longer supports `==`,
map keys, or generic constraints that require `comparable`, even when the
recording is nil. Compare `Input`, `Voice`, `Language`, and `Reference.Text`
directly and use `bytes.Equal` for `Reference.Audio`. For maps and generic
code, use a separate comparable key that includes the recording identity
when it affects the result.

### v1.33.3: Docker Runtime Storage

The supporting-service and Kronk Compose stacks now bind runtime data beneath
`$HOME/.kronk/docker/`, one directory per service. Configuration, dashboards, and
SQL migrations remain read-only mounts from the checkout. `HOME` must be set.
Startup creates the data directories and sets their container-user ownership.
Fresh Kronk storage is seeded with the image's libraries and model configuration;
nonempty Kronk storage is not overwritten. Existing storage is not migrated.

Before starting the updated stacks, stop the old containers and back up their
data. Copy existing data to these destinations, preserving numeric ownership:

| Old storage | New directory under `~/.kronk/docker/` |
| --- | --- |
| `zarf/docker/openwebui/` | `openwebui/` |
| `zarf/docker/docling/` | `docling/` |
| `docker_alloy-data` named volume | `alloy/` |
| `kronk-data` named volume | `kronk/` |
| `docker_moxie-postgres-data` named volume | `postgres/` (requires the PostgreSQL migration below) |

Volume names can have a different project prefix; inspect the old containers'
mounts with `docker inspect <container>` before copying. Do not copy PostgreSQL
16 files directly into the PostgreSQL 18 directory. The `temporal-bootstrap/`
handoff is regenerated from the database; it does not need migration.

Grafana, Prometheus, Loki, and Tempo now persist their runtime data as well. To
retain existing history, export/copy it from the old containers before removing
them. Loki's old `/tmp/loki`, `/tmp/tsdb-index`, `/tmp/tsdb-cache`, `/tmp/chunks`,
and `/tmp/compactor` paths now live beneath `/loki` in its container. Retain the
old storage until the replacement services and their data have been verified.
The standalone `docker run -v kronk-data:/kronk` examples still use a named
volume and no longer share storage with Compose automatically.

### v1.33.3: Development PostgreSQL 18

The development Compose stack now uses `postgres:18` instead of `postgres:16`
for the shared Moxie and Temporal database. The host directory
`~/.kronk/docker/postgres` is mounted at `/var/lib/postgresql`; PostgreSQL 18
stores its cluster in `18/docker` beneath that mount instead of the old
`/var/lib/postgresql/data` location.

Existing PostgreSQL 16 volumes cannot be opened by PostgreSQL 18. Before switching
an existing stack, stop applications that write to either database and back up
the running PostgreSQL 16 cluster, including roles and both databases:

```shell
docker exec moxie-postgres pg_dumpall -U postgres > moxie-postgres-16.sql
```

Protect this backup: it includes database contents and role password hashes.
Use a [PostgreSQL major-version migration](https://www.postgresql.org/docs/18/upgrading.html)
(`pg_upgrade` or dump/restore into a fresh PostgreSQL 18 cluster). Preserve the old
volume until the restored `moxiedb` and `temporal` databases have been verified.
Restore before running `make tuning-up`, which initializes empty databases.
Do not delete the old volume or use `docker compose down -v` as an upgrade step.
Normal startup does not migrate PostgreSQL data or upgrade Temporal schemas.

### v1.33.3: Speech Response Numeric Types

`model.SpeechResponse.SampleRate` changes from `int32` to `int`, and `Samples`
changes from `int64` to `int`. Use `int` variables when constructing or consuming
responses, or explicitly convert at boundaries that require fixed-width values.
`SampleRate` is samples per second per channel; `Samples` counts samples per
channel, excluding the WAV header. Duration and generated audio are unchanged.
Response literals should use named fields; the new `Stereo bool` field is false
for existing mono speech models.

### v1.33.3: Moxie Startup Opt-In

Moxie fine-tuning services now default to disabled. Set `KRONK_MOXIE_ENABLED=true`
or `kms.moxie.enabled: true` in `model_config.yaml` to enable them.

All fine-tuning settings now belong to `kms.moxie`. Move `enabled`, `address`,
`namespace`, and `models` from `kms.training` into `kms.moxie`, alongside `root`
and `database-url`. Rename `KRONK_TRAINING_*` environment variables to
`KRONK_MOXIE_*`. There is no separate training enable switch.

When disabled, Kronk does not initialize Moxie storage or dataset catalogs,
connect to its database, or start Temporal workers. Enabling Moxie starts its
storage and workers together and requires a Temporal address, namespace, and
approved model IDs. Model weights need not already be downloaded at startup.

### v1.33.3: Internal Parser Packages

The `sdk/kronk/parsers/*` and `sdk/kronk/jsonrepair` import paths are removed.
Built-in parsing and JSON repair are now internal model implementation details
and cannot be imported by applications. Remove explicit registrations of built-in
parsers; both `model.NewModel` and the higher-level Kronk API select built-ins
automatically. Applications using JSON repair directly must supply their own repair
implementation or dependency.

Custom parsers remain supported through the existing `model.Parser` contract and
`model.RegisterParser`. Register custom factories before loading any models; they
are tried in registration order before the built-ins. Parser precedence among
built-ins, tool-call wire formats, and reasoning output are unchanged.

### v1.33.3: Shared ffmpeg Package

The ffmpeg helper package moved from
`github.com/ardanlabs/kronk/sdk/bucky/ffmpeg` to
`github.com/ardanlabs/kronk/sdk/tools/ffmpeg` so Bucky decoding and speech
encoding share the same utility. Update Go imports to the new path, including
references to `FFmpeg` and `ErrNotInstalled`. Existing decoding methods and
HTTP error behavior are unchanged; the old import path is no longer provided.

## v1.33.2

### v1.33.2: Responses Reasoning Output

Generated reasoning is now returned in `/v1/responses` output items with
`type: "reasoning"` and `summary` text parts. The top-level `reasoning.summary`
field holds the requested configuration mode, or null, rather than generated
text. Clients reading generated text from that field must read reasoning output
items instead. Clients must select message items by type rather than assuming
the first output item is a message.

Streaming reasoning deltas now have item/index identity and a complete
output-item and summary-part lifecycle. Consumers that exhaustively handle
event names must accept the corresponding added/done events. The existing
`response.reasoning_summary_text.delta` event remains available.

### v1.33.2: Structured-Output Schema Validation

Unsupported JSON Schema assertions now fail with an invalid-request error
instead of silently producing a less-constrained grammar. This affects all
JSON Schema inputs, including chat completions and Responses. Examples include
composition (`allOf`, `anyOf`, `oneOf`), references, numeric bounds, string length,
array length/uniqueness, and unknown keywords. Malformed schemas are also rejected.

Clients relying on ignored constraints must remove them, use the supported
subset documented in Chapter 10 §10.6, or provide custom GBNF through `grammar`.
No migration is required for valid schemas within the supported subset.

### v1.33.2: Browser Admin Session Lifetime

Browser admin logins now default to a 12-hour lifetime instead of one hour.
This extends the validity of both the admin JWT and its HttpOnly cookie,
reducing authentication interruptions during long-running BUI test sweeps.
Operators who rely on the previous one-hour security boundary must explicitly
set the lifetime to `1h` using one of these options:

- `kms.web.admin.session-duration` in `model_config.yaml`;
- `KRONK_WEB_ADMIN_SESSION_DURATION`; or
- `kronk server start --web-admin-session-duration 1h`.

CLI flags override environment variables, which override the YAML setting.
Durations use Go duration syntax and must be at least one second; zero does
not disable expiration. The lifetime is absolute from login and is not renewed
by activity. Changes apply to new logins, not existing sessions. CLI bearer
tokens and inference request timeouts are unaffected.

This change does not persist unfinished test runs across page refreshes or
session expiry and does not add background execution or reattachment.

### v1.33.2: Internal RAM IMC Storage

IMC checkpoints now always use Kronk's internal RAM storage. Replacing that
storage with a custom backend is no longer supported. This supersedes the
custom session-store guidance in the v1.32.4 and v1.30.3 entries below.

The following APIs and configuration fields were removed:

- `model.Config.SessionStoreFactory` and `model.WithSessionStoreFactory`
- `kvstorage.Factory`, `kvstorage.Kind`, `kvstorage.RAM`, `kvstorage.Parse`,
  and `kvstorage.MustParse`
- `ram.NewFactory`
- `models.ModelConfig.SessionStoreKind` and the `session-store-kind` YAML key

The `sdk/kronk/kvstorage` and `sdk/kronk/kvstorage/ram` packages, including
`kvstorage.Store`, `ram.Store`, and `ram.New`, were removed. Their checkpoint
buffers are now private to the model package.

Remove factory injection from SDK model configuration and remove
`session-store-kind` from YAML configuration. No replacement setting is needed;
Kronk manages the RAM buffers automatically. The `examples/session-store`
example and its make target were also removed. Historical links to that example
below refer to earlier releases, not the current source tree.

Public SDK chat and pool APIs are unchanged. This change does not add durable
session storage or recovery after restart.

### v1.33.2: Speculative Rollback Diagnostics

`BatchEngineSnapshot` and `BatchSlotSnapshot` now expose
`SpeculativeRollbacks map[string]uint64`. Engine counts accumulate since model
load; slot counts belong to the active request and reset when it finishes.
The keys are `attention-suffix`, `recurrent-native`, and
`recurrent-snapshot-replay`. Only successful target recovery is counted;
rejected draft tokens alone do not count as recovery.

Rollback verification no longer depends on per-round `target-rollback` logs.
The existing `slot-finished` log includes the request's totals in
`draft_target_rollbacks` when a drafter is configured. HTTP response shapes
are unchanged.

### v1.33.2: Malina Linux Runtime Minimum

Malina v1.2.0 selects stable-diffusion.cpp `master-1052-f5df5f8`. Its published
Linux amd64 CPU and Vulkan bundles require glibc 2.43 or newer (Ubuntu 26.04),
replacing the previous Ubuntu 24.04 builds. CPU fallback does not support an
older glibc. The ROCm archive remains an Ubuntu 24.04 build with separate
runtime dependencies. This is an operating-system runtime requirement change,
not a change to Malina's Go generation API or the public native C ABI.

Run `kronk malina libs --local` to replace an older managed bundle and restart
the process. Owners of user-managed builds must supply libraries built for
their host. Standard Docker images and Linux CI runner images now use Ubuntu
26.04. CUDA images install CUDA 13.3 user-space libraries from NVIDIA's Ubuntu
26.04 repository; ROCm images use AMD's Ubuntu 26.04 repository. The optional
Jetson image retains its JetPack-compatible L4T base.

### v1.33.2: Malina ControlNet Parameter ABI

Malina v1.2.1 requires stable-diffusion.cpp `master-1088-32d516c` with manifest
SHA-256 `5f91839d47bc65edda35fafb9e6943db249c69c1d91f42f68d007c1eaa96770c`.
The native image-generation parameter structure grew from 552 to 560 bytes.
Old bindings with the new runtime can corrupt memory. New bindings with an
old runtime can load but are not a supported pair.

Upgrade Kronk and run `kronk malina libs --local`, then restart the process;
replacing files does not replace an already-loaded library. Managed installs
recorded for the previous pin are replaced. User-managed paths are read-only:
rebuild or replace them using the pinned revision before restarting. The Linux
runtime minimum described above still applies.

### v1.33.2: Temporary Speech Bindings

The temporary `model.MTMDHelperGenAudio*` and `model.MTMDGenAudio*` bindings
have been removed in favor of `github.com/hybridgroup/yzma/pkg/mtmd`.
Kronk's `Speech`, `SpeechRequest`, and `SpeechResponse` APIs are unchanged.

Low-level callers must use yzma's `mtmd.HelperGenAudio*` and
`mtmd.GenAudio*` APIs, including `mtmd.HelperGenAudioOutTypeWAV` for WAV
output. `HelperGenAudioSetInput` takes a pointer to the input; use its
`SetPrompt` method to populate text. `HelperGenAudioStepPrompt` returns
`(remaining, error)`, `HelperGenAudioStepGen` takes and returns hidden-state
slices, and `HelperGenAudioGetOutput` returns a struct with `Data`,
`SampleRate`, and `NSamples`. `GenAudioGetVoice` returns a zero handle
without an error for an unknown voice; callers must check both.

## v1.33.1

### v1.33.1: Bucky Segment Text Confidence

`sdk/bucky/model.Segment` adds `TextConfidence float32`, the arithmetic mean
of decoded text-token probabilities, excluding timestamp and control tokens.
The score ranges from 0 to 1 (higher means greater decoder confidence) and is
0 when there are no text tokens. Batch results, segment callbacks, diarized
segments, and streaming partial/final segments use the same calculation.

Existing field access and keyed struct literals continue to compile. Unkeyed
`Segment` literals must be converted to keyed literals or updated for the new
field. Whole-struct equality comparisons now include `TextConfidence`.
Direct JSON serialization of `Segment` adds a `TextConfidence` property;
update strict consumers and exact-output expectations accordingly. Kronk's
HTTP transcription response format is unchanged.

No confidence filtering is applied, and existing text and no-speech scores
are unchanged. Callers choose their own threshold and build filtered text
from accepted segments. Text confidence is not a calibrated probability that
speech occurred or that the words are correct; hallucinations can score highly.

### v1.33.1: Malina Generation Result ABI

Malina v1.1.9 requires stable-diffusion.cpp `master-1017-be48649`, replacing
v1.1.8's `master-975-95b3090`. Image, video, ADetailer, and upscaler generation
now use native result objects with new function signatures and matching
destructors. Video generation parameters also have a new layout. Neither
version's bindings can safely use the other version's native runtime.

Upgrade the bindings and native libraries together. Default library downloads
replace mismatched Kronk-managed installations with the exact compatible pin.
User-managed library paths must be rebuilt or replaced by their owners.

`model.GeneratedImage` and `model.GeneratedVideo` add `GenerationInfo string`
with the native JSON record. Their `Seed` fields still report the requested
seed; the resolved native seed is recorded in `GenerationInfo`. Keyed struct
literals continue to compile; unkeyed literals need updating. Direct JSON
serialization includes the new field. Image metadata is not embedded in PNG
output. `Upscaler.UpscaleWithInfo` exposes upscale pixels and metadata through
`model.UpscaledImage`; the existing pixel-only `Upscale` signature is unchanged.
Kronk's HTTP image response format is unchanged.

## v1.33.0

### v1.33.0: Model Profile Classification

`sdk/kronk/modelprofile.Profile.Class`, the `Class` type, its Dense/MoE/Hybrid
members, and `ParseClass`/`MustParseClass` are removed. SDK callers using these
symbols must use the independent facts instead:

- `Profile.MoE.IsMoE` for feed-forward expert routing.
- `Profile.MemorySemantics` for attention versus recurrent state management.
- `Profile.SequenceProcessing` for attention-only, recurrent, or hybrid topology.
- `Profile.Architecture` for the specific GGUF architecture identifier.

`sdk/kronk/model.ModelInfo.Type` keeps its field name, but is now a string
describing Dense/MoE parameter activation only. The old `ModelType` type, its
Dense/MoE/Hybrid members, and `ParseModelType`/`MustParseModelType` are removed.
Loaded models report three independent string fields on `ModelInfo`:

- `Type`: `Dense` or `MoE` parameter activation.
- `SequenceProcessing`: `Attention-only`, `Recurrent`, `Hybrid`, or `Unknown`.
- `Architecture`: the GGUF architecture identifier, such as `qwen35moe`.

Code that reads or prints `ModelInfo().Type` can keep that field access. Code
using the old enum members or methods must switch to string values. Direct
JSON/YAML serialization changes `Type` from a number to a string and adds
`SequenceProcessing` and `Architecture`. The playground session's `effective_config`
replaces `model_type` with `parameter_activation`, `sequence_processing`, and
`architecture`. A hybrid MoE model now reports both facts instead of losing its
expert-routing classification behind the Hybrid label.

`DetectModelTypeFromFiles` is removed. For metadata-only inspection, parse the
GGUF header with `gguf.ParseMetadata`, then call `modelprofile.Resolve`; use
`Profile.ParameterActivation()`, `SequenceProcessing`, and `Architecture` for
reporting. Use `ModelInfo()` for the properties of an already loaded model.
The catalog helper `models.ArchitectureClass` is also removed; use
`modelprofile.Resolve(metadata).ParameterActivation()` instead.

Runtime recurrent-memory handling remains independent of expert routing. No
catalog migration is required and no catalog list columns are added. Bucky's
Whisper-specific model types are unaffected.

### v1.33.0: Bucky Flash Attention Configuration

`sdk/bucky/model.Config.FlashAttn` changes from `bool` to `*bool` so an
unset value can preserve whisper.cpp's native default. `nil` leaves that
default unchanged; a pointer to `false` disables flash attention, and a
pointer to `true` enables it.

The `model.WithFlashAttn(bool)` option is unchanged. For direct configuration
struct literals, replace `FlashAttn: false` with `FlashAttn: new(false)` and
`FlashAttn: true` with `FlashAttn: new(true)`. Omit the field to use the native
default. Loaded model configurations report the resolved, non-nil value;
dereference it when reading the effective setting.

### v1.33.0: Malina Native ABI Upgrade

Malina v1.1.7 requires stable-diffusion.cpp `master-969-8c442fb`, replacing
v1.1.5's `master-929-3f8527a`. The native context layout and component-conversion
signature changed. Neither pairing may be mixed with the other release's
bindings. Default library downloads replace mismatched managed installations;
custom user-managed library paths must be rebuilt or replaced before use.

Flash attention and direct convolution now use automatic per-module policies.
Legacy false attention flags no longer guarantee disabled execution; use
`model.WithFlashAttentionMode("off")` to force flash attention off. The SDK
also exposes `WithConvDirectMode` and `WithBatchedCFG`. Batched CFG defaults to
enabled when using `NewConfig`, but Malina disables it on Metal for correctness.
Native policy and tiling changes can change output pixels for the same seed.

### v1.33.0: Projected Embedding Output Correction

The embeddings API and Go SDK now read vectors using the model's native output
embedding width instead of its hidden width. Some embedding models, including
Qwen3-based models with an output projection, legitimately have different
widths; this is a model property, not a user configuration error. The correction
applies to both multi-sequence batching and the context-pool fallback. It does
not change MTMD image/audio input processing.

For affected models, the default vector length and normalized values can change
for the same input and model. The `dimensions` parameter is now bounded by the
actual output width; requests exceeding it are rejected. Reading beyond a
smaller native output previously accessed memory outside the vector, so there
is no legacy mode to preserve that unsafe behavior.

Before mixing new query vectors with stored embeddings from an affected model,
regenerate the stored embeddings and rebuild the vector index, updating its
dimension if necessary. Keep old and corrected vectors in separate indexes
during migration. Previously returned reduced vectors whose requested dimension
fits within both widths use the same prefix and normalization; this correction
alone does not change those values.

Models whose hidden and output widths are equal are unaffected by this
correction. This is not a guarantee of numerically identical embeddings across
llama.cpp versions or inference backends.

## v1.32.8

### v1.32.8: Authorization Configuration Changes

The legacy authorization settings and their CLI flags were removed. Configure
the API access policy with `authorization.mode`, which defaults to `open`:

| Removed YAML               | Removed environment variable    | Removed CLI flag       | Replacement mode |
| -------------------------- | ------------------------------- | ---------------------- | ---------------- |
| `auth.local.enabled: true` | `KRONK_AUTH_LOCAL_ENABLED=true` | `--auth-enabled`       | `full-protected` |
| `auth.admin-enabled: true` | `KRONK_AUTH_ADMIN_ENABLED=true` | `--admin-auth-enabled` | `management`     |

For example, replace a legacy fully protected configuration with:

```yaml
version: 1
kms:
  authorization:
    mode: full-protected
```

Or set `KRONK_AUTHORIZATION_MODE=full-protected` or pass
`--authorization-mode=full-protected`. The other supported modes are `open`,
`management`, and `authenticated`. Remove the legacy YAML keys and environment
variables from deployment configuration. They no longer protect any routes,
and the removed CLI flags are rejected. Upgrading without selecting a
replacement mode can therefore expose endpoints that were previously
protected.

### v1.32.8: Operation Offload Configuration Changes

The per-model `op-offload-min-batch` setting was removed. llama.cpp's GPU
backends read this setting once during initialization, so it cannot be changed
independently for each model.

Remove `op-offload-min-batch` from model entries in
`~/.kronk/models/model_config.yaml`. To retain the setting, export the
process-wide llama.cpp environment variable before Kronk starts:

```shell
export GGML_OP_OFFLOAD_MIN_BATCH=32
kronk server start
```

Applications embedding the Go SDK must set `GGML_OP_OFFLOAD_MIN_BATCH` before
calling `kronk.Init`. The following Go APIs were also removed:

- `model.Config.PtrOpOffloadMinBatch`
- `model.Config.OpOffloadMinBatch()`
- `model.WithOpOffloadMinBatch(...)`
- `models.ModelConfig.PtrOpOffloadMinBatch`

The Playground request field `op_offload_min_batch` was also removed. A stale
YAML or Playground field may be ignored rather than rejected, but it no longer
changes runtime behavior.

### v1.32.8: Split Mode Changes

The `tensor`, `tensor-parallel`, and `expert-parallel` split-mode values now
select the new tensor-parallel implementation. They previously selected legacy
row-split mode. Existing configurations that need to preserve the old behavior
must use:

```yaml
split-mode: row
```

The numeric value `2` continues to mean row mode. Tensor mode uses numeric
value `3`, is experimental, requires Flash Attention, and is supported only by
compatible model architectures and backends.

### v1.32.8: Legacy Migration Changes

Kronk no longer automatically moves these legacy files to their canonical
locations:

| Legacy location              | Canonical location                  |
| ---------------------------- | ----------------------------------- |
| `~/.kronk/model_config.yaml` | `~/.kronk/models/model_config.yaml` |
| `~/.kronk/catalog.yaml`      | `~/.kronk/catalog/catalog.yaml`     |

Move either file before upgrading. Otherwise Kronk leaves the legacy file in
place and creates an embedded default at the canonical location, so existing
model overrides or catalog customizations are not loaded.

Version 0 model configuration files are also no longer rewritten
automatically. Convert a root-level model map such as:

```yaml
owner/model:
  context-window: 4096
```

to the version 1 document format:

```yaml
version: 1
models:
  owner/model:
    context-window: 4096
```

Finally, native llama.cpp libraries stored directly in the libraries root are
no longer moved automatically into the platform layout
`<libraries>/<os>/<arch>/<processor>/`. Move an old installation into its
platform directory, install a current bundle, or point `KRONK_LIB_PATH` (or
`--lib-path`) directly at the existing library directory.

### v1.32.8: Media Backend Startup Changes

Server startup now downloads, verifies, and initializes both Bucky and Malina
native backends by default. This adds a stable-diffusion.cpp download and can
prevent startup when the network, filesystem, or verification step fails.

Deployments that do not use audio transcription or image generation can
preserve a language-model-only startup with:

```shell
export KRONK_MEDIA_BACKENDS_ENABLED=false
```

The equivalent CLI setting is `--media-backends-enabled=false` and the YAML
setting is `media-backends-enabled: false`.

### v1.32.8: Bucky Library Selection Changes

Bucky now uses v1.1.4 with the authenticated whisper.cpp v1.9.5 bundle. The
default downloader replaces managed bundles that do not match this pin,
including numerically newer bundles. Offline startup requires an installation
matching the requested pin and platform. Use `--version` or `--upgrade` only
when deliberately selecting a different native release.

Linux automatic CUDA selection prefers the new CUDA 13 bundle when driver,
visible-GPU, and runtime-library checks pass. Linux CUDA 12 and CUDA 13 both
require the matching runtime and cuBLAS libraries in the loader cache or
`LD_LIBRARY_PATH`; the Whisper bundles do not include them. A host previously
selected as CUDA based only on its driver may now fall back to Vulkan or CPU
until those libraries are installed. `cuda` remains the CUDA 12 download alias;
`cuda13` is Linux-only. Use `KRONK_BUCKY_LIB_PATH` to pin Bucky independently
of llama.cpp and restart after changing native libraries.

### v1.32.8: Streaming Error Response Changes

Chat Completions streams now include top-level `usage` in an error event and
send a final `data: [DONE]` frame after that event. Streaming clients must not
assume that the error event is the last frame or reject the additional field.

Responses API streaming error events now include `message`, use the current
`sequence_number` instead of always using zero, and may include `code` and
`param`. Clients with strict event schemas must accept these fields and must
not assume a fixed error sequence number.

### v1.32.8: Go SDK Changes

The following exported pool metric functions now require a backend label as
their first argument:

```go
metrics.SetPoolItemsInPool(backend, count)
metrics.SetPoolMaxItemsInPool(backend, count)
metrics.SetPoolInflightLoads(backend, count)
```

Use a stable label such as `kronk`, `bucky`, or `malina`.

`models.UpgradeModelConfig` was removed. Convert version 0 files to the version
1 format shown above before calling `models.LoadModelConfig`.

`libs.VerifyReport` changed from an alias of `download.VerifyReport` to a
distinct type. Code that assigned or passed these types interchangeably must
copy the compatible fields explicitly. Code that only consumes the value
returned by `(*libs.Libs).Verify` does not need to change.

## v1.32.4

### v1.32.4: IMC Session Capacity Changes

The default Incremental Message Cache (IMC) session capacity now matches the
generation admission capacity:

```text
# Before
max(nseq-max, 1) × max(3, queue-depth)

# After
max(nseq-max, 1) × queue-depth
```

With `nseq-max: 2` and the default `queue-depth: 2`, Kronk now retains four
working IMC sessions and four System cache entries instead of six of each.
This does not reduce execution concurrency or request admission capacity, but a
workload with more than four active conversation branches may evict reusable
state sooner and perform additional prompt prefill.

Set `imc-session-capacity` explicitly when the desired warm conversation
working set is larger than the new default. For example, use
`imc-session-capacity: 6` to preserve the previous default for two slots and a
queue depth of two. An explicit value must be at least
`nseq-max × queue-depth`.

### v1.32.4: IMC Session Store Interface Changes

The `kvstorage.Store` and `kvstorage.Factory` contracts now accept operation
contexts and return storage failures:

```go
type Store interface {
	Len() int
	Cap() int
	Bytes(context.Context) ([]byte, error)
	Prepare(context.Context, int) ([]byte, error)
	Commit(context.Context, int) error
	Reset(context.Context) error
	Close() error
}

type Factory func(context.Context) (Store, error)
```

Custom stores supplied through `model.WithSessionStoreFactory` must update
their method and factory signatures. `Prepare` must return a slice whose length
exactly matches the requested size. It starts an uncommitted replacement, so
`Len` must return zero until `Commit` succeeds. `Commit` must reject lengths
outside the prepared slice, and a commit error after `Prepare` must leave `Len`
at zero.

Slices returned by `Bytes` and `Prepare` are borrowed. Callers must treat
`Bytes` as read-only and must not retain either result across the next
`Prepare`, `Commit`, `Reset`, or `Close`. Implementations may reuse their
storage. Kronk serializes access to each individual store, but separate stores
returned by one factory may be used concurrently; shared factory resources must
therefore be concurrency-safe. `Len` and `Cap` must remain cheap metadata
operations without storage I/O.

Kronk now handles working-session factory, read, reset, prepare, and commit
errors instead of assuming those operations succeed. Target restore and reset
failures fail the affected request; snapshot write failures leave the session
unpublished or invalidated. Draft/MTP storage errors that do not invalidate the
target snapshot safely disable draft reuse for that request. See
[`examples/session-store`](examples/session-store) for an updated file-backed
implementation.

### v1.32.4: Docker Observability Changes

The bundled Docker Compose observability stack now uses Grafana Alloy instead
of Promtail to collect container logs for Loki. Custom commands, Compose
overrides, automation, or monitoring that refer to the `promtail` service or
container must use `alloy` instead. The configuration directory changed from
`zarf/docker/promtail` to `zarf/docker/alloy`.

The Compose volume `promtail-positions` was replaced by `alloy-data`. Existing
Promtail position data is not migrated or reused. The standard `make
grafana-up` and `make grafana-down` commands already use Alloy and require no
manual changes.

## v1.31.6

### v1.31.6: Go Toolchain Changes

Kronk now requires Go 1.27 or later. Go SDK consumers and users installing
Kronk with `go install` must upgrade their Go toolchain before updating to this
release. Consumers that need to remain on Go 1.26 must use Kronk v1.31.5 or
earlier.

Go 1.27 changes the implementation beneath the existing `encoding/json`
package to use JSON v2 internally while preserving the v1 API and semantics.
Kronk continues to import `encoding/json`; consumers do not need to change
their JSON imports. Exact JSON error text can differ, and unmarshalling is
generally faster. Go 1.27 temporarily supports building with
`GOEXPERIMENT=nojsonv2` to diagnose compatibility problems with the new
implementation.

Kronk now uses Go 1.27's standard-library `uuid` package instead of
`github.com/google/uuid` for its internal identifiers. This does not change
the textual UUID format exposed by Kronk APIs.

Go 1.27 requires macOS 13 Ventura or later. Kronk release binaries built with
Go 1.27 no longer support older macOS releases. The Nix flake also no longer
supports `x86_64-darwin`, which Nixpkgs 26.11 has dropped. The macOS `amd64`
release archive remains available for Intel Macs running macOS 13 or later.

## v1.31.4

### v1.31.4: Model Identifier Changes

Kronk model identifiers now use the canonical `provider/modelID` form on all
public model-facing APIs. Bare model IDs are rejected instead of being searched
across a provider list:

```text
# Before
Qwen3-8B-Q8_0

# After
Qwen/Qwen3-8B-Q8_0
```

Update the `model` field sent to Chat Completions, Responses, Messages,
Embeddings, Reranking, Tokenize, and other inference endpoints. Also update
model IDs supplied to model-management APIs and CLI commands. Discovery
responses such as `GET /v1/models`, and inference responses that carry a model
field, now report the canonical ID and should be treated as the source of truth.

Keys in `~/.kronk/models/model_config.yaml` must also be canonical. A legacy
bare key prevents the server pool from initializing:

```yaml
version: 1
models:
  # Before
  Qwen3-8B-Q8_0:
    context-window: 131072

  # After
  Qwen/Qwen3-8B-Q8_0:
    context-window: 131072
```

Named configurations now append the profile after the canonical base ID. For
example, replace `Qwen3-8B-Q8_0/AGENT` with:

```yaml
models:
  Qwen/Qwen3-8B-Q8_0/AGENT:
    context-window: 131072
```

Clients select that configuration by sending the complete
`Qwen/Qwen3-8B-Q8_0/AGENT` value. The profile changes runtime settings but
continues to use the files installed for `Qwen/Qwen3-8B-Q8_0`.

Model pull and catalog resolution no longer walk a configured provider list
for a bare ID. Use the canonical ID shown by `kronk catalog list --local`, or
continue using an accepted explicit source such as a Hugging Face URL or
`owner/repository/file.gguf`.

## v1.31.2

### v1.31.2: Model Batch Configuration Changes

The separate user-configurable `nbatch` and `nubatch` settings were replaced
by one prompt-processing setting:

```yaml
# Before
nbatch: 8192
nubatch: 2048

# After
prefill-batch-size: 2048
```

`prefill-batch-size` defaults to 2048 and limits how many prompt tokens the
current prefill owner contributes to one decode iteration. Kronk now derives
llama.cpp's internal logical `NBatch` and physical `NUBatch` capacities from
that value, the slot count, and the generation mode. Non-MTP reserves one
generation row per slot. MTP reserves `1 + ndraft` rows per slot and uses one
physical batch for the complete prefill-plus-generation tray.

Direct Go SDK consumers must replace these removed APIs:

| Removed                   | Replacement                                                                               |
| ------------------------- | ----------------------------------------------------------------------------------------- |
| `model.Config.PtrNBatch`  | `model.Config.PtrPrefillBatchSize`                                                        |
| `model.Config.PtrNUBatch` | `model.Config.PtrPrefillBatchSize`                                                        |
| `model.Config.NBatch()`   | `model.Config.PrefillBatchSize()` for configuration; `EffectiveNBatch()` for diagnostics  |
| `model.Config.NUBatch()`  | `model.Config.PrefillBatchSize()` for configuration; `EffectiveNUBatch()` for diagnostics |
| `model.WithNBatch(...)`   | `model.WithPrefillBatchSize(...)`                                                         |
| `model.WithNUBatch(...)`  | `model.WithPrefillBatchSize(...)`                                                         |

The Playground request field changed from `nbatch` and `nubatch` to
`prefill_batch_size`. The BUI playground and configuration sweeps now expose
only **Prefill Batch Size**. Effective `NBatch / NUBatch` values remain visible
as read-only runtime diagnostics on the Slots screen.

When migrating an old configuration with different values, use the old
`nubatch` value as the initial `prefill-batch-size`, then benchmark the workload.
A larger value can finish long-prompt prefill in fewer decode calls, but each
call takes longer before already-generating slots can run again and requires a
larger compute buffer.

## v1.30.5

### v1.30.5: Pool TTL Changes

A pool TTL of zero now disables idle model expiration. Previously, the Kronk
and Bucky Go SDK pools silently replaced zero or negative TTL values with a
five-minute default. Negative TTL values now return a configuration error.

Direct SDK consumers that relied on a zero-valued `pool.Config.TTL`,
`kronk/pool.Config.TTL`, or `bucky/pool.Config.TTL` selecting the old default
must now set a positive duration explicitly. The server default remains 20
minutes when `KRONK_POOL_TTL` and `--pool-ttl` are omitted; set either one to
`0` to disable idle expiration.

Disabling idle expiration does not pin a model. Loaded models can still be
evicted to satisfy the pool-count limit or memory budget, and explicit unload,
server shutdown, and process termination continue to remove them.

## v1.30.4

### v1.30.4: Go SDK Streaming Changes

The low-level `model.(*Model).ChatStreaming` method now returns a startup error
in addition to the response channel:

```go
// Before
ch := mdl.ChatStreaming(ctx, request)

// After
ch, err := mdl.ChatStreaming(ctx, request)
if err != nil {
	// The request failed validation before streaming started.
}
```

Existing callers that assign one result, range directly over the method call,
use its method expression, or implement an interface containing the old
signature will no longer compile.

Request validation now runs before the response channel is created. Validation
failures are returned directly as `nil, err`; they are no longer delivered as
an error `model.ChatResponse` on the channel. Errors that happen after startup
continue to be reported through the stream.

The higher-level `kronk.(*Kronk).ChatStreaming` and
`kronk.(*Kronk).ResponseStreaming` signatures did not change because they
already returned `(channel, error)`. Callers of those methods should continue
checking the returned error before reading the channel.

Streaming responses now report `delta.role: "assistant"` once, in an initial
empty-content delta. Subsequent text and tool-call deltas omit `role`.
Previously, each text or tool-call delta repeated the assistant role. Consumers
must retain the role from the initial delta and must not discard later deltas
merely because their `ResponseMessage.Role` or JSON `delta.role` is empty.

### v1.30.4: Request Validation Changes

Invalid model request parameters now consistently wrap
`model.ErrInvalidRequest`. This includes parameter parsing, invalid sampling
seeds, unsupported response formats or grammars, and invalid tokenize input.
Direct SDK consumers should classify these errors with:

```go
if errors.Is(err, model.ErrInvalidRequest) {
	// Correct the request rather than retrying it unchanged.
}
```

This changes observable error strings and changes `errors.Is` from false to
true for affected errors. Integrations that map `ErrInvalidRequest` to a
protocol status now classify these failures as client errors; the Kronk HTTP
server returns HTTP 400 for them instead of treating them as internal model
errors.

The Chat Completions `n` parameter now supports only the value `1`. Omitted or
null `n` remains valid. Requests that previously supplied zero, a negative or
fractional value, a string value, or a numeric value greater than one now fail
with `model.ErrInvalidRequest`. Kronk does not generate multiple choices in one
request; clients must submit separate requests when multiple samples are
needed.

### v1.30.4: Tool Parsing Changes

Tool-call parsing is now strict and atomic in these exported parser packages:

- `sdk/kronk/parsers/deepseek`
- `sdk/kronk/parsers/gemma`
- `sdk/kronk/parsers/glm`
- `sdk/kronk/parsers/gpt`
- `sdk/kronk/parsers/kimi`
- `sdk/kronk/parsers/lfm`
- `sdk/kronk/parsers/llama`
- `sdk/kronk/parsers/mistral`
- `sdk/kronk/parsers/qwen`
- `sdk/kronk/parsers/toolcall`

Malformed or mixed output that was previously repaired, partially accepted, or
reduced to its valid calls is now rejected as one failed
`model.ResponseToolCall`. The failed result has `Status == 2`, retains the
original model output in `Raw`, and describes the parse failure in `Error`.
Newly rejected forms include duplicate JSON keys or XML parameters, junk around
or between calls, malformed siblings after a valid call, missing wrappers or
delimiters, non-object arguments, and structural JSON repairs.

Consumers must check every returned tool call's `Status` before execution and
must not execute a valid-looking subset when the parser reports an atomic
failure. Applications that intentionally accept nonstandard model output must
normalize and validate it outside these parsers.

The state machines returned by the `mistral` and `toolcall` parsers no longer
implement `model.ToolCallDeltaStreamer`. Dynamic assertions to that optional
interface now return false, and those parser families no longer emit
provisional tool-call identity/name deltas while arguments are still being
generated. Streaming consumers must wait for the completed tool-call delta and
the terminal `finish_reason: "tool_calls"` before execution.

When generation reaches the token limit with incomplete or invalid tool-call
syntax, Kronk now preserves the raw truncated text as assistant content and
removes failed tool-call entries. Previously that output could remain on the
tool channel or be represented as failed `tool_calls`. Streaming and
non-streaming consumers must therefore allow a length-limited response to
contain ordinary assistant content that resembles an unfinished tool call.

Parser end-of-generation and flush handling is also lossless and may expose
malformed trailing output that older parsers silently discarded. This is part
of the strict atomic behavior above; callers should treat the parser's failed
result as authoritative rather than attempting to execute an earlier call from
the same model output.

### v1.30.4: Log Probability Changes

When `logprobs` is enabled, `choices[].logprobs.content` no longer includes an
entry for the terminal vocabulary end-of-generation token. The terminal token
does not produce response content, so each log-probability entry now aligns
with an emitted output token.

Consumers that expected one extra terminal entry or compared the logprobs
array length with raw generated-token accounting must remove that assumption.
This does not change sampling and does not affect requests with
`logprobs: false`.

## v1.30.3

### v1.30.3: Auth Changes

Kronk now uses one setting to describe API access:

```shell
KRONK_AUTHORIZATION_MODE=<mode>
```

#### Choose the intended mode

| Mode             | `/v1/models` discovery | Inference                              | Management APIs |
| ---------------- | ---------------------- | -------------------------------------- | --------------- |
| `open`           | Public                 | Public                                 | Public          |
| `management`     | Public                 | Public                                 | Admin JWT       |
| `authenticated`  | Valid JWT              | Valid JWT; endpoint grant not required | Admin JWT       |
| `full-protected` | Valid JWT              | JWT with matching endpoint grant       | Admin JWT       |

Health endpoints remain public in every mode.

Management APIs include native Kronk model inventory and integrity routes:

```text
GET /v1/kronk/models
GET /v1/kronk/models/integrity
GET /v1/kronk/models/integrity/{model}
```

They also include catalog, device, diagnostic, pool, playground, security, model-management, and library-management routes.

#### Recommended mapping from the old settings

| Previous embedded-auth configuration                               | New mode         |
| ------------------------------------------------------------------ | ---------------- |
| `KRONK_AUTH_LOCAL_ENABLED=false`, `KRONK_AUTH_ADMIN_ENABLED=false` | `open`           |
| `KRONK_AUTH_LOCAL_ENABLED=false`, `KRONK_AUTH_ADMIN_ENABLED=true`  | `management`     |
| `KRONK_AUTH_LOCAL_ENABLED=true`                                    | `full-protected` |

`authenticated` is new. Use it when every API client should present a JWT, but inference tokens should not require individual endpoint grants.

For production installations already using endpoint-specific token grants and rate limits, use:

```shell
KRONK_AUTHORIZATION_MODE=full-protected
```

#### Remove the legacy settings

Once the deployed Kronk version supports authorization modes, remove these from Kronk’s configuration:

```shell
KRONK_AUTH_LOCAL_ENABLED
KRONK_AUTH_ADMIN_ENABLED
```

An explicit `KRONK_AUTHORIZATION_MODE` overrides them, so leaving them temporarily will not change behavior. Removing them is still recommended to avoid configuration ambiguity.

Keep these settings as appropriate:

```shell
KRONK_WEB_ADMIN_ENABLED
KRONK_AUTH_HOST
KRONK_AUTH_LOCAL_ISSUER
KRONK_AUTH_TLS_ENABLED
KRONK_AUTH_TLS_CA_FILE
KRONK_AUTH_TLS_SERVER_NAME
```

`KRONK_WEB_ADMIN_ENABLED` controls whether the BUI is served. It does not select API permissions.

#### Embedded authentication

When `KRONK_AUTH_HOST` is empty, Kronk runs the embedded authentication service. The selected authorization mode automatically configures it; do not set `KRONK_AUTH_LOCAL_ENABLED`.

Example:

```shell
KRONK_AUTHORIZATION_MODE=full-protected
KRONK_WEB_ADMIN_ENABLED=true
```

For protected BUI login, retain the configured admin password digest:

```shell
KRONK_WEB_ADMIN_PASSWORD_SHA_256=<sha256>
```

#### External authentication

When using a standalone auth service:

```shell
KRONK_AUTHORIZATION_MODE=full-protected
KRONK_AUTH_HOST=auth.example.internal:6000
```

The standalone auth service must actually enforce authentication:

```shell
AUTH_AUTH_ENABLED=true
```

This is important. `KRONK_AUTHORIZATION_MODE` tells the Kronk server which routes must call authentication, but the external auth service determines whether those authentication requests are enforced.

Keep the standalone service’s issuer and existing key storage stable so previously issued JWTs remain valid:

```shell
AUTH_AUTH_ISSUER="kronk project"
```

Enable TLS when the auth service crosses an untrusted network.

##### External auth and the BUI

Protected BUI password login currently uses Kronk’s embedded security store. Therefore, when using an external auth host with `management`, `authenticated`, or `full-protected`, disable the BUI:

```shell
KRONK_WEB_ADMIN_ENABLED=false
```

API clients can continue using bearer JWTs issued by the external auth service.

#### Suggested production configuration

For scoped inference tokens:

```shell
KRONK_AUTHORIZATION_MODE=full-protected
```

This provides:

- Public liveness and readiness checks.
- JWT-protected model discovery.
- Endpoint-grant enforcement for inference.
- Admin-only native model, integrity, catalog, tool, and security APIs.

For clients that cannot manage endpoint grants but can send a JWT:

```shell
KRONK_AUTHORIZATION_MODE=authenticated
```

#### Post-deployment checks

Assuming:

```shell
export KRONK_URL=http://localhost:11435
export USER_TOKEN=<non-admin-jwt>
export ADMIN_TOKEN=<admin-jwt>
```

Health should remain public:

```shell
curl -i "$KRONK_URL/v1/liveness"
```

Under `authenticated` or `full-protected`, model discovery without a token should fail:

```shell
curl -i "$KRONK_URL/v1/models"
```

Model discovery with any valid JWT should work:

```shell
curl -i \
  -H "Authorization: Bearer $USER_TOKEN" \
  "$KRONK_URL/v1/models"
```

Management should reject a non-admin JWT:

```shell
curl -i \
  -H "Authorization: Bearer $USER_TOKEN" \
  "$KRONK_URL/v1/kronk/models/integrity"
```

Management should accept an admin JWT:

```shell
curl -i \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  "$KRONK_URL/v1/kronk/models/integrity"
```

Under `full-protected`, inference should accept the user token only when it contains the matching endpoint grant, such as `chat-completions`, `responses`, `messages`, `embeddings`, `rerank`, `tokenize`, or `transcriptions`.

### v1.30.3: Tool Calling Changes

Tool selection is now validated and normalized according to the OpenAI Chat
Completions and Responses API shapes. Requests that previously relied on a bare
function name or an unsupported `tool_choice` value must be updated.

SDK users should use [`examples/chat/main.go`](examples/chat/main.go) as the
migration reference. Its `streamModelTurn`, `appendToolCalls`, and `callTools`
functions demonstrate streaming tool-call deltas, preserving the assistant
tool-call message, executing tools, and appending matching tool results before
the next model turn.

Chat Completions accepts these string values:

```json
"tool_choice": "none"
"tool_choice": "auto"
"tool_choice": "required"
```

To force a specific Chat Completions function, replace the old bare function
name:

```json
"tool_choice": "get_weather"
```

with the OpenAI function object:

```json
"tool_choice": {
  "type": "function",
  "function": {
    "name": "get_weather"
  }
}
```

The Responses API uses its flat forced-function form instead:

```json
"tool_choice": {
  "type": "function",
  "name": "get_weather"
}
```

The selected function must exist in the request's `tools` array. The
`required` mode requires at least one function tool. Invalid modes, malformed
function objects, and forced functions that were not declared now return a
request validation error instead of being handled on a best-effort basis.

`tool_choice: "none"` now withholds tools from prompt rendering and suppresses
structured tool-call output. Forced selection limits prompt rendering to the
selected function. Actual selection still depends on the model and chat
template honoring the requested mode.

#### Streaming tool calls

Streaming clients must aggregate `tool_calls` deltas rather than expecting the
terminal chunk to contain the completed call:

1. Kronk emits an activity delta once the function name is known.
2. Kronk emits completed arguments in a nonterminal tool-call delta.
3. Kronk emits an empty terminal delta with
   `finish_reason: "tool_calls"`.

Consumers should merge calls by their tool-call `index` and preserve the
reported `id`. Execute a function only after its arguments form valid JSON and
the stream reports the terminal `tool_calls` finish reason.

Tool-call arguments remain JSON encoded inside the `function.arguments`
string. Decode that string before invoking the function. After execution,
append both the assistant message containing `tool_calls` and a `role: "tool"`
message with the matching `tool_call_id` to the next request.

Additional SDK and wire changes:

- Completed, non-streaming `tool_calls` no longer include `index`. Use array
  order for completed calls and use `index` only to merge streaming deltas.
- A nil `ToolCallArguments` value now marshals as the JSON string `"{}"`
  instead of an empty string.
- `ResponseResponse.ToolChoice` changed from `string` to `any`. SDK consumers
  must type-switch between the string modes and the forced-function object.

### v1.30.3: Usage Changes

Streaming usage is now opt-in. Previously, streaming responses included usage
by default. Clients that need final token accounting must now request it:

SDK users should follow the streaming loop in
[`examples/chat/main.go`](examples/chat/main.go). The example requests usage,
checks for an empty `Choices` slice before indexing it, captures the separate
usage response, and passes the resulting `*model.Usage` to `printUsage`.

```json
{
  "stream": true,
  "stream_options": {
    "include_usage": true
  }
}
```

When `include_usage` is false or omitted, streaming chunks omit usage. When it
is true:

- normal completion chunks contain `"usage": null`;
- the terminal choice is followed by one additional usage chunk;
- that usage chunk has an empty `choices` array and the final usage totals;
- the usage chunk is emitted before the SSE `[DONE]` marker.

This affects both HTTP streaming and SDK consumers of `ChatStreaming`. Code
that currently indexes `Choices[0]` for every streamed response must first
check `len(Choices)`. A response with no choices and non-nil `Usage` is the
final usage event.

Non-streaming Chat Completions continue to include usage in the final response.
Responses API streams likewise omit final usage unless
`stream_options.include_usage` is true.

Token accounting now follows the generated-token total more closely:

- `completion_tokens` includes reasoning tokens, control tokens, and buffered
  tool-call syntax even when those bytes are not exposed as assistant text;
- `completion_tokens_details.reasoning_tokens` reports the reasoning subset;
- `total_tokens` is `prompt_tokens + completion_tokens`;
- Responses API `output_tokens` follows the same generated-output accounting.

Consumers using these values for billing, quotas, or historical comparisons
should expect totals to change for reasoning and tool-calling requests.

The Go SDK `model.Usage` shape also changed:

| Removed field           | Replacement                                     |
| ----------------------- | ----------------------------------------------- |
| `Usage.OutputTokens`    | `Usage.CompletionTokens`                        |
| `Usage.ReasoningTokens` | `Usage.CompletionTokensDetails.ReasoningTokens` |

The corresponding top-level JSON properties `output_tokens` and
`reasoning_tokens` were removed from Chat Completions usage. Reasoning usage is
now reported at `completion_tokens_details.reasoning_tokens`. If an application
needs the visible, non-reasoning completion count, calculate
`CompletionTokens - CompletionTokensDetails.ReasoningTokens`, recognizing that
the completion total can also contain generated control and tool-call syntax.

The nonstandard `return_prompt` request parameter and the Go SDK
`ChatResponse.Prompt` field were removed. Applications that need to retain a
rendered or source prompt must record it before submitting the request. The
exported `ChatResponseErr` helper also removed its `prompt` argument.

### v1.30.3: Network Binding Changes

The default server bind addresses changed from all network interfaces to
loopback:

| Listener                      | Previous default | New default       |
| ----------------------------- | ---------------- | ----------------- |
| Main API and BUI              | `0.0.0.0:11435`  | `127.0.0.1:11435` |
| Debug, metrics, and profiling | `0.0.0.0:11445`  | `127.0.0.1:11445` |

Local clients continue to work. LAN clients, containers, Kubernetes services,
and remote monitoring systems will no longer reach a default configuration.
Publishing a container port is not sufficient when Kronk is listening only on
the container's loopback interface.

Explicitly restore external listeners where required:

```shell
KRONK_WEB_API_HOST=0.0.0.0:11435
KRONK_WEB_DEBUG_HOST=0.0.0.0:11445
```

Expose the debug listener only on trusted networks. It includes operational
metrics and profiling endpoints.

### v1.30.3: HTTP Error Response Changes

Application errors now use an OpenAI-style nested envelope. Clients that
decode error bodies must update from:

```json
{
  "code": "invalid_argument",
  "message": "..."
}
```

to:

```json
{
  "error": {
    "message": "...",
    "type": "invalid_request_error",
    "code": "invalid_argument"
  }
}
```

This applies to validation, authentication, authorization, not-found,
capacity, rate-limit, and other application errors. The HTTP status remains
the primary success/failure signal.

If Chat Completions fails after SSE headers are committed, the stream now
contains an `{"error": {...}}` event. Streaming clients must recognize this
error object independently of normal events containing `choices`; they should
no longer expect every streaming failure to arrive as a choice with
`finish_reason: "error"`.

### v1.30.3: Session Storage Changes

The built-in disk-backed IMC session store was removed. The server no longer
supports this model configuration:

```yaml
session-store-kind: disk
session-store-dir: /var/lib/kronk
```

Remove `session-store-dir` and use the default RAM store or set:

```yaml
session-store-kind: ram
```

For direct SDK use, these APIs were removed:

- `model.Config.SessionStoreKind`
- `model.Config.SessionStoreDir`
- `model.SessionStoreKindRAM`
- `model.SessionStoreKindDisk`
- `sdk/kronk/kvstorage/disk`

Custom storage is now injected with `model.WithSessionStoreFactory`. Implement
`kvstorage.Store` and return an independent store from each factory call. See
[`examples/session-store/main.go`](examples/session-store/main.go) for the SDK
pattern.

Old disk session files were temporary process-owned KV snapshots rather than
durable resumable conversations. No data conversion is required; stale
`kronk-sess-*.kv` files can be removed after the old server is stopped.

### v1.30.3: Go SDK Changes

#### VRAM AutoFit

`vram.AutoFit` now returns a fourth value reporting whether a verified fitting
placement was found:

```go
gpuLayers, expertLayers, result, fits := vram.AutoFit(input, constraints)
if !fits {
    // No placement was verified against the supplied capacity.
}
```

Existing three-result assignments will no longer compile. Explicit CPU-only
placement now uses `gpuLayers == -1`; zero is not the CPU-only sentinel.

#### MoE mode

`model.MoEMode` changed from an open string type to a registered enum value.
Predefined values retain the same serialized strings, but callers can no
longer convert arbitrary strings directly:

```go
mode, err := model.ParseMoEMode(value)
// Or use model.MoEModeExpertsCPU and the other predefined values.
```

Replace custom `const` declarations with package values or parsed values.
Existing valid YAML strings remain unchanged; unknown values are now rejected
during decoding.

#### Model information

The heuristic `IsGPTModel` field was removed from both
`model.ModelInfo` and `models.ModelInfo`. The native
`GET /v1/kronk/models/{model}` response also no longer contains `is_gpt`.
Consumers should use actual model capabilities instead of inferring behavior
from `gpt` appearing in a model filename.

#### Model integrity API

`model.CheckModel` and `model.RemoveVerifiedSentinel` were removed. Filesystem,
digest-sidecar, and verification-record ownership now belongs to
`sdk/tools/models`. Most applications should use that package's model
management and integrity APIs.

Low-level callers can use `model.VerifyArtifact`, but must provide the parsed
`ArtifactDigest` and prior `ArtifactVerification` and must persist returned
verification state themselves.

#### Configured sampling seeds

When a request omits `seed`, Kronk now honors a seed configured in
`model.Config.DefaultParams` or `sampling-parameters.seed`. Previously that
configured default was discarded and the request used random sampler state.

To retain random sampling, leave the configured seed unset. An explicit
request seed continues to override the configured default.
