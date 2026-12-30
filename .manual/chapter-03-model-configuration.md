# Chapter 3: Model Configuration

## Table of Contents

- [3.1 Configuration File](#31-configuration-file)
  - [3.1.1 Chat Templates Define the Model Protocol](#311-chat-templates-define-the-model-protocol)
- [3.2 Automatic Tuning](#32-automatic-tuning)
- [3.3 Core Runtime Settings](#33-core-runtime-settings)
- [3.4 GPU and Memory Placement](#34-gpu-and-memory-placement)
- [3.5 Concurrency and Batching](#35-concurrency-and-batching)
- [3.6 Memory Planning and Quantization](#36-memory-planning-and-quantization)
- [3.7 Advanced Features](#37-advanced-features)
- [3.8 Complete Example and Key Reference](#38-complete-example-and-key-reference)

---

Kronk analyzes each model and the available hardware before loading it. Most
models run well without manual tuning. Use per-model configuration when you
need a different context window, more concurrent requests, explicit device
placement, or an advanced feature such as speculative decoding.

This chapter documents model runtime configuration. Server settings such as
the listen address, authentication, and the number of models kept in the pool
are covered in [Chapter 8](https://www.kronkai.com/manual#chapter-8-model-server).

### 3.1 Configuration File

The model server reads per-model overrides from:

```text
~/.kronk/models/model_config.yaml
```

To create or change entries interactively, run `kronk config`; see
[Chapter 8 §8.5](https://www.kronkai.com/manual#85-model-configuration-files).

Kronk creates this file on first use. Version 2 stores language-model overrides
under `models`, Bucky overrides under `bucky-models`, and Malina overrides under
`malina-models`. Version 1 files containing only `kms` and `models` remain
supported. Language-model entries use the canonical ID shown by
`kronk model list` or the `/v1/models` endpoint:

```yaml
version: 2
models:
  unsloth/Qwen3-0.6B-Q8_0:
    context-window: 32768
    nseq-max: 2
    admission-timeout: 3m
    queue-depth: 2
    imc-session-capacity: 8

bucky-models:
  tiny:
    nseq-max: 2
    queue-depth: 4

malina-models:
  sd-1.5:
    concurrency: 2
    queue-depth: 2
```

Files must declare `version: 1` or `version: 2`; missing or unsupported versions
prevent server startup. Migrate legacy files with top-level model IDs into the
`models:` mapping. A bare model name under `models:` also prevents startup.
Use `provider/modelID` or `provider/modelID/variant`. Unless an example includes
`models:`, place its entries under that key. Replace placeholders such as
`some-provider/some-model` with an installed ID. Model settings use kebab-case, such as
`context-window` and `nseq-max`. Keys nested under `sampling-parameters` use the
API's snake_case names, such as `top_p`.

The server reads this file during startup. Restart the server after changing
it. To test a different file without replacing the default, run:

```shell
kronk server start --model-config-file=./my-model-config.yaml
```

You can also set `KRONK_POOL_MODEL_CONFIG_FILE` to an alternative path. See
[Chapter 8 §8.5](https://www.kronkai.com/manual#85-model-configuration-files) for
model config file management and
[Chapter 2 §2.5](https://www.kronkai.com/manual#25-models-and-data-paths) for all
data paths.

Inference requests require the canonical `provider/modelID` shown by
`/v1/models`. Bare model IDs are rejected rather than searched across a list of
providers. Bucky entries use the short ID shown by `kronk bucky model list`,
and Malina entries use the bundle ID shown by `kronk malina model list`.

#### Model variants

A suffix creates another configuration for the same downloaded model:

```yaml
models:
  unsloth/Qwen3-0.6B-Q8_0:
    context-window: 32768
    nseq-max: 4

  unsloth/Qwen3-0.6B-Q8_0/LONG:
    context-window: 65536
```

Select the variant by sending the complete name, including `/LONG`, as the API
request's `model` value. The server rejects an undefined variant. Each variant
has independent settings: `/LONG` does not inherit `nseq-max: 4` from the base
entry. Kronk chooses its concurrency separately. Both entries share files on
disk but can use separate memory and count as two loaded models.

#### Which settings take precedence?

1. The server uses the exact model or variant named in the request. Explicit
   loading settings in that entry constrain automatic tuning. Kronk supplies
   tuning recommendations or runtime defaults for omitted settings.
2. The entry's `sampling-parameters` and `chat-template-kwargs` supply defaults
   for generation requests.
3. Supported request fields override matching generation defaults for that
   request only. A chat request cannot change how the model was loaded, such
   as its context capacity, device placement, or concurrency.

Applications embedding the SDK can configure loading without the server's YAML.
A configured seed supplies a
repeatable sampling default; an explicit request seed takes precedence. Without
either, Kronk generates a random seed, which a matched IMC session can retain
across turns. A fixed seed does not guarantee identical output across different
backends or execution conditions.
Those request fields are documented in
[Chapter 10](https://www.kronkai.com/manual#chapter-10-request-parameters).

The hardware processor (such as `cpu`, `metal`, `cuda`, `rocm`, or `vulkan`)
selects a native library bundle rather than a per-model setting. Kronk normally
detects it automatically. To override detection, apply `KRONK_PROCESSOR` to both
library installation and server startup; a one-command setting does not persist.
See
[Chapter 2 §2.4](https://www.kronkai.com/manual#24-libraries).

#### 3.1.1 Chat Templates Define the Model Protocol

A chat template formats messages, roles, tools, media, and reasoning controls
in the form the model expects. With a mismatched template, a model can still
produce fluent text while ignoring instructions, misusing tools, missing images,
or handling reasoning incorrectly.

For normal server model loads, Kronk resolves the template in this order:

1. The explicit `template` path in `model_config.yaml`.
2. A matching Jinja file under the data root's `jinja` directory, first matching
   the model name including quantization, then the name without its quantization
   suffix.
3. The `tokenizer.chat_template` embedded in GGUF metadata.

Relative `template` paths resolve under the Kronk data root, not beside the
configuration file. An unreadable or empty explicit template prevents model
loading. A custom in-memory template supplied by the Playground or an embedded
application takes precedence over these file-based choices.

Prefer the model's supplied template unless you are correcting known-bad
metadata or deliberately testing a custom protocol. A template override must
remain compatible with the model and with any tool-call output parser.
Sampling controls such as `temperature`, `top_p`, penalties, and `max_tokens`
do not become prompt text; they govern token selection and stopping after the
template has rendered.

Changing the template can reduce or prevent [message cache reuse](https://www.kronkai.com/manual#chapter-5-message-caching)
even when the [request messages](https://www.kronkai.com/manual#chapter-9-api-endpoints) stay the same.

### 3.2 Automatic Tuning

The server automatically tunes generation, embedding, and reranking models
using the model's metadata and available hardware. No `auto-tune` key is
required. Tuning covers context size, concurrency, KV cache precision, GPU
placement, Flash Attention, and multi-GPU splitting.

[Speech generation models](https://www.kronkai.com/manual#119-text-to-speech)
use fixed context, batch, and cache limits while accepting supported concurrency
overrides. [Bucky](https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription)
and [Malina](https://www.kronkai.com/manual#chapter-19-malina-image-generation)
use their own settings rather than these tuning rules.

Automatic tuning does not select the model weight loading mode. The default
`auto` mode uses mmap when every selected device supports it and otherwise uses
ordinary loading. Storage, filesystem support, page-cache reuse, memory-lock
limits, and workload lifetime still determine whether an explicit mode is
appropriate.

Start without overrides and measure memory use and latency. If your workload
requires a specific context or concurrency, set only those values. Kronk
preserves explicit positive `context-window` and `nseq-max` values even if the
estimated memory requirement exceeds the budget. For example:

```yaml
ornith-ai/Ornith-1.5-35B-Q8_0/AGENT:
  context-window: 262144
  nseq-max: 2
```

Leave `cache-type-k` and `cache-type-v` out unless the workload requires a
specific cache format. In this example, Kronk sizes the exact 262144-token,
two-sequence configuration with `f16` for both caches. If it cannot fit, Kronk
rejects the load. To use `q8_0`, set each cache type you want to quantize.

#### What AutoTune chooses

AutoTune favors KV cache precision and full GPU placement over a longer
context. The server's balanced recommendation uses these rules:

| Setting | When omitted | When you set it |
| --- | --- | --- |
| `context-window` | Largest standard size that fits, up to the training context or 128K tokens, whichever is smaller | A positive value fixes the per-sequence window. |
| `nseq-max` | One sequence | A positive value fixes concurrency. |
| `cache-type-k`, `cache-type-v` | `f16` for each | `auto` means `f16`. Setting one side leaves the other unchanged. |
| `physical-batch-size` | For eligible GPU generation, try smaller batches down to 512 tokens before shortening the context | AutoTune keeps the requested size. Image and other workload requirements can raise the effective capacity. |
| `ngpu-layers` | All offloadable layers on the GPU | `0` means all, a positive count requests that many GPU layers, and `-1` selects CPU execution. |
| `moe.mode` | No automatic move of routed experts to the CPU to make the model fit | Your [expert placement](#moe-expert-placement) applies separately from layer placement. |
| `swa-full` | Compact cache for sliding-window attention | `true` requests the full cache, even under memory pressure. |

Standard context sizes are 4K, 8K, 16K, 32K, 64K and 128K tokens. If the
training context is unknown, AutoTune starts at 8K. If it is below 4K,
AutoTune uses that smaller limit. Smaller batches can slow prompt processing
but save working memory without reducing cache precision.

Kronk checks known RAM and VRAM budgets together on unified-memory systems
and separately on discrete GPUs. Full GPU offload can still require host RAM.
If analysis fails, a required GPU is unavailable or no configuration fits,
Kronk stops before loading. An estimate cannot account for unknown memory
limits or guarantee that a load will succeed.

#### How the memory budget affects your choices

- **Everything fits.** If a model trained for 32K tokens fits at 32K with
  the default settings, leave the settings out. You get one sequence, both
  caches at `f16` and all offloadable layers on the GPU.
- **A longer context would require lower precision.** If 32K fits with `f16`
  and 64K fits only with `q8_0`, AutoTune chooses 32K. Setting only
  `context-window: 65536` makes the load fail in this example. To try 64K,
  also set `cache-type-k: q8_0` and `cache-type-v: q8_0` on a supported backend.
- **The weights alone exceed VRAM.** Shortening the context cannot solve
  this. Choose a smaller model to keep full GPU offload, or explicitly accept
  slower inference with [partial offload](#model-layers). For example, on a
  discrete GPU with enough host RAM, this requests 20 GPU layers and keeps
  the remaining layers on the CPU:

```yaml
ornith-ai/Ornith-1.5-35B-Q8_0/AGENT:
  ngpu-layers: 20
```

Embedded applications must opt into automatic tuning. Explicit application
settings constrain the recommendation in the same way as server overrides.

### 3.3 Core Runtime Settings

#### Context window

`context-window` is the maximum number of tokens available to one sequence.
Input and generated tokens both consume this capacity.

```yaml
unsloth/Qwen3-0.6B-Q8_0:
  context-window: 32768
```

A larger window increases KV-cache memory and can reduce the number of parallel
sequences that fit. It also cannot create model capability that was absent
during training. If the requested window exceeds the model's native context,
the model may require RoPE scaling; see [Chapter 7](https://www.kronkai.com/manual#chapter-7-yarn-extended-context).

#### Activation precision

`activation-type` controls intermediate calculations in the target and any
draft model. The default is `f32`. To try experimental BF16 activations,
set `activation-type: bf16` under the model in `model_config.yaml` and
restart the server. In Go, use `model.WithActivationType(model.ActivationTypeBF16)`.
Rounding can change scores and generated answers, even at temperature zero.

```yaml
models:
  unsloth/Qwen3.5-0.8B-Q8_0:
    activation-type: bf16
```

The only values are `bf16` and `f32`. Neither changes the model weights or
KV cache precision. With `bf16`, llama.cpp can keep some operations in F32
or fall back to F32 for an entire context, for example with CPU layers, LoRA
adapters, the MoE expert cache or an unsupported GPU operation.

The model configuration shows the requested precision. To check what ran,
start with `kronk server start --llama-log=1`, load the model and look for
`resolve_act_type: act_type = bf16`. A line that continues with `is not used`
gives the reason for F32 fallback. Check this before comparing throughput.

#### KV cache types

The KV cache stores attention state for tokens already processed. Configure
the key and value caches independently:

```yaml
unsloth/Qwen3-0.6B-Q8_0:
  cache-type-k: q8_0
  cache-type-v: q8_0
```

Common choices are:

| Value     | Meaning                                                      |
| --------- | ------------------------------------------------------------ |
| `f16`     | Higher precision and larger cache                            |
| `f8_e4m3` | FP8 floating-point cache; requires model and backend support |
| `q8_0`    | Smaller quantized cache                                      |
| `q4_0`    | More aggressive compression                                  |

The actual memory reduction includes block and alignment overhead, so it is not
an exact ratio for every model and backend. Start with automatic tuning. If an
explicit quantized cache changes output quality, compare the same workload with
`f16` before changing unrelated settings.

Use `fp8` or `f8_e4m3` to request FP8 for either or both caches. The aliases
`f8` and `q8` select `q8_0`, a different format. FP8 uses half the storage of
`f16` for cached values without halving total model memory. Neither FP8 nor
`q8_0` guarantees better output quality. Automatic tuning never selects FP8.
FP8 does not itself require Flash Attention; it supports ordinary attention
when the selected backend supports the required operations.

Vulkan supports FP8 cache writes and Flash Attention. On compatible GPUs,
using FP8 for both K and V can enable native FP8 acceleration at some cost
to accuracy. Set `GGML_VK_DISABLE_FA_FP8=1` before startup to compare results
without native FP8 acceleration while keeping FP8 storage.

The current native libraries do not support FP8 cache writes on Metal. To
experiment on a Mac, keep the cache and attention on the CPU with
`offload-kqv: false` and `flash-attention: disabled`; expect a performance
trade-off. GPU support is backend-dependent, not implied by accepting the
configuration. Upstream rejects FP8 for MLA models and architectures including
DeepSeek 3.2/4/4.1, GLM DSA/GLM Loop/GLM5 Next, Dots3Note, Mistral Large 4, HY V4,
MiniMax M3, Qwen4 (`qwen4exp`), and DFlash. Do not select FP8 for those models.
Model-provided cache scales, when present, must be finite and nonzero.

#### KV Cache Layout

`kv-cache-mode` selects how concurrent generation slots allocate KV storage:

```yaml
unsloth/Qwen3-0.6B-Q8_0:
  context-window: 8192
  nseq-max: 4
  kv-cache-mode: shared
```

The default, `partitioned`, gives each slot a dedicated context-window-sized
partition. `shared` uses one aggregate pool. Both request total context capacity
of `context-window × nseq-max`, isolate attention between requests, and keep
Kronk's per-request context limit unchanged. Shared mode does not reserve a
physical partition for each slot.

Shared mode can improve throughput for concurrent requests but can also use
more working memory and slow down long conversations. Compare both modes
with your workload. Restart the server after changing the YAML setting.

#### File-backed KV cache

On Linux and macOS, `kv-cache-offload` can move the target model's sparse
attention keys and values into a temporary memory-mapped file. This can free
GPU memory for longer contexts. It is **off by default**. Enable it for an
individual model in `model_config.yaml`, then restart the server:

```yaml
unsloth/Qwen4-35B-A3B-UD-Q2_K_XL:
  context-window: 8192
  nseq-max: 2
  kv-cache-offload:
    enabled: true
    directory: ""
```

An empty or omitted `directory` uses `kv-cache-offload` under the Kronk base
directory, normally `~/.kronk/kv-cache-offload`. `KRONK_BASE_PATH` changes
that root. To use another drive, specify an absolute path on the server, for
example `directory: /mnt/ssd/kronk-kv`. In a container, use the mounted path
inside the container. Set `enabled: false` to ignore the directory without
removing it from the configuration.

The SDK equivalent is `model.WithKVCacheOffload(model.KVCacheOffload{Enabled: true})`.
Set `Directory` for a custom location. `model.WithBasePath` takes precedence
over `KRONK_BASE_PATH` for the default location.

The model must have eligible sparse layers. Supported GGUF architectures are
`qwen4exp`, `nemochonk`, `kimi-k31`, `deepseek32`, `glm-dsa`, `dots3note`,
`hy_v4` and `mistral-large4`. Not every checkpoint has eligible layers.
Other KV rows retain their normal placement. Indexers, recurrent state and
draft contexts do not move into the file. The setting does not change slot
isolation, the per-request context limit or IMC persistence.

Kronk creates missing directories and checks that the server can create and
remove files and has space for the estimated mapping. Loading fails if these
checks fail or the model is unsupported. Free space is **not reserved**.
Leave room for other models and disk activity: running out of space while
writing mapped pages can crash the process. Use a private, fast local volume.
The file can contain request data. It is unlinked when opened and its space
is released when the context closes. It cannot restore a conversation.

The VRAM calculator counts the mapped bytes toward host RAM because the OS
can keep those pages resident. Do not add the file size to the RAM estimate
again. On unified memory, plan for the full working set. Page faults and disk
I/O can slow generation, especially with concurrent requests. Compare the
same workload with offload disabled before increasing the context window.

#### Flash Attention

Flash Attention can reduce attention memory traffic and improve performance,
especially at longer contexts:

```yaml
unsloth/Qwen3-0.6B-Q8_0:
  flash-attention: auto
```

Valid values are `enabled`, `disabled`, and `auto`. Automatic tuning uses
`auto` when a GPU is available and disables it for CPU-only analysis. Set an
explicit value only for backend compatibility or controlled benchmarking.

Quantized value caches such as `cache-type-v: q8_0` or `q4_0` require
`flash-attention: auto` or `enabled`; combining them with `disabled` fails
configuration validation. Backend and model support must still be verified.

#### Sliding Window Attention

Kronk reads the sliding-window size from model metadata. `swa-full` controls
the cache allocation used by models with sliding window attention:

```yaml
some-provider/some-swa-model:
  swa-full: false
```

Compact SWA is the default for both the model server and SDK, with or without
AutoTune. Omitting `swa-full` or setting it to `false` uses the compact
sliding-window cache, which saves memory but limits context caching and shifting.
Set `swa-full: true` to request the full cache at a higher memory cost.
This setting changes cache allocation, not the model's attention window.
It has no effect on models without SWA metadata.

### 3.4 GPU and Memory Placement

Automatic tuning normally places model layers and operations. Use these
settings when a model does not fit or when a multi-GPU deployment needs an
explicit layout.

#### Model layers

`ngpu-layers` controls how many model layers are offloaded to the GPU:

```yaml
some-provider/some-model:
  ngpu-layers: 20
```

| Value            | Behavior                      |
| ---------------- | ----------------------------- |
| `0`              | Offload all layers to the GPU |
| `-1`             | Keep all layers on the CPU    |
| Positive integer | Offload that many layers      |

Partial offload can make a model fit in limited VRAM, but CPU-resident layers
usually reduce inference speed. On unified-memory systems, CPU and GPU do not
have separate memory pools, although placement can still affect performance.

#### MoE expert placement

For MoE models, `moe.mode` controls routed expert placement separately from
ordinary layer offload:

| Value         | Behavior                                                                                                                  |
| ------------- | ------------------------------------------------------------------------------------------------------------------------- |
| `auto`        | Experts follow normal layer placement; no extra CPU override                                                              |
| `experts_cpu` | Keep routed expert weights on the CPU while other weights follow layer placement                                          |
| `experts_gpu` | No extra CPU override; experts follow layer placement, so full GPU offload is still needed to put all experts on GPU      |
| `keep_top_n`  | Keep routed experts eligible for GPU placement in the highest-numbered N layers; force the remaining expert layers to CPU |
| `custom`      | Use explicit `tensor-buft-overrides` for placement                                                                        |

For example, on a discrete-GPU system with enough host RAM, this keeps the
non-expert model weights eligible for GPU offload while placing routed experts
in host memory:

```yaml
some-provider/large-moe-model:
  ngpu-layers: 0
  moe:
    mode: experts_cpu
```

To retain some expert layers on GPU, use `mode: keep_top_n` with
`keep-experts-top-n: 4`, adjusting the count to fit the available VRAM. Here
“top” means the highest-numbered layers, not the most frequently selected
experts. An explicit `tensor-buft-overrides` list takes precedence over
`moe.mode`. These settings redistribute weights; they do not reduce model size
or create additional capacity on unified-memory systems. Measure throughput
because CPU expert evaluation can become the bottleneck.

#### Experimental GPU expert cache

`moe.cache-size` reserves additional GPU
storage for frequently used experts whose original weights remain in host
memory. The value is bytes per native context; it is one global budget shared
across eligible GPUs, not a budget per GPU or per sequence slot. Unset or zero
leaves the llama.cpp default unchanged (currently disabled). Non-MoE models
ignore this setting.

```yaml
unsloth/Qwen3.6-35B-A3B-UD-Q4_K_M:
  moe:
    mode: experts_cpu
    cache-size: 1073741824 # 1 GiB of additional GPU expert-cache capacity
    cache-host-size: 2147483648 # Optional 2 GiB of host RAM
    cache-cpu-share: 0.25 # Compute a fraction of misses on CPU once full
```

Leave `moe.cache-host-size` unset or zero for full GPU placement. For models
larger than available RAM, a positive value adds a host cache between the GPU
cache and the memory-mapped model files. It requires a positive `moe.cache-size`.
A GPU cache miss can then reuse an expert from RAM instead of reading it from
disk. Layers with pinned experts or experts that fit entirely in the GPU cache
skip the host cache. The native runtime may allocate less than requested.

The VRAM calculator and pool count the requested host bytes once per MoE
target, across all slots and GPUs. This increases the system RAM estimate or
the unified-memory footprint without increasing per-GPU VRAM. AutoTune checks
that a configured host cache fits but never enables one automatically.

For `POST /v1/kronk/models/vram`, pass `moe_cache_host_size` in bytes with a
positive `moe_cache_size`. When the GPU cache is enabled for a local model,
omitting the host size uses the model's configured value. Pass `0` to disable
it for the estimate. The response reports reserved host bytes in
`moe_cache_host_bytes` when nonzero.

The optional `moe.cache-cpu-share` is a finite fraction from 0 to 1. Once an
active expert cache fills, this fraction of eligible cache misses is computed
on CPU instead of uploading the missed experts to GPU. Unset or zero preserves
the existing upload behavior; 1 requests CPU computation for all eligible
misses after the cache fills. It has no effect without an active MoE expert
cache. It does not reduce the cache capacity, reserved bytes, or original host
weights. Benchmark latency and peak memory for your workload; CPU execution
can change compute/scratch overhead and is not a guaranteed speedup.

The cache primarily targets small-batch generation (up to 32 tokens per
microbatch when capacity permits). Multiple GPUs are supported; tensor
parallelism (`split-mode: tensor`) is not. Native pipeline parallelism is
disabled when caching is requested. A cache too small for the selected experts
can fail context initialization. Models without eligible host-resident experts
may run without an active cache. Benchmark before assuming a speedup.

All three BUI calculators (standalone, model details, and catalog details)
expose **MoE Expert Cache (GiB)** and **MoE Cache CPU Share (0–1)** for MoE
models and export `cache-size` in bytes and `cache-cpu-share` as a fraction.
Changing CPU share does not discount the memory estimate.
The calculator and pool reserve the cache budget in addition to model
weights, KV, and compute memory. On unified-memory systems it increases the
shared physical-memory footprint; original host weights are not deducted.
Per-GPU allocation is an estimate: actual cache placement follows eligible
layers and may use free-memory proportions. Retain backend/host-metadata
headroom beyond the cache budget.

#### Model weight loading

`load-mode` controls how Kronk reads model weights. Its default is `auto`:

```yaml
some-provider/some-model:
  load-mode: auto
```

| Value        | Behavior                                                                                             |
| ------------ | ---------------------------------------------------------------------------------------------------- |
| `auto`       | Use mmap when every selected device supports it; otherwise use ordinary loading; this is the default |
| `mmap`       | Force memory-mapped model weights and use the operating system page cache                            |
| `none`       | Load weights without mmap, mlock, or direct I/O                                                      |
| `mlock`      | Load weights and request that their pages remain resident in RAM without forcing mmap                |
| `mmap+mlock` | Memory-map weights and request that their pages remain resident in RAM                               |
| `direct-io`  | Bypass the operating system page cache where the platform and filesystem support it                  |

Use `none` when mmap is unsuitable or when direct allocation is needed for a
measured NUMA placement issue. Use `mlock` only when the host has enough
physical and lockable RAM for the model plus the rest of the workload; process
resource limits may prevent all pages from being locked. Use `mmap+mlock` when
the model should be both memory mapped and kept resident. Direct I/O can avoid
page-cache pollution for some local-storage and GPU-loading workloads, but it
can also make repeated loads slower and is not supported by every filesystem.
Benchmark the actual model path before selecting it.

Kronk applies one load mode to the target model and any separate draft model.

The former `use-mmap` and `use-direct-io` keys are no longer supported. Migrate
existing configuration as follows:

| Removed configuration | Replacement            |
| --------------------- | ---------------------- |
| `use-mmap: true`      | `load-mode: mmap`      |
| `use-mmap: false`     | `load-mode: none`      |
| `use-direct-io: true` | `load-mode: direct-io` |

#### Lazy tensor reading

`lazy-mode` controls on-demand reading of tensors that llama.cpp marks eligible,
such as the per-layer token embedding tables in Qwen4Exp and Gemma4. It is not
whole-model lazy loading; models without eligible tensors are unaffected.

| Value  | Behavior                                                                                                               |
| ------ | ---------------------------------------------------------------------------------------------------------------------- |
| `auto` | Lazy-read eligible tensors larger than 4 GiB when all selected devices support mmap; this is the default               |
| `off`  | Read eligible tensors up front like ordinary weights                                                                   |
| `on`   | Request lazy reading regardless of tensor size; if platform mmap is unavailable, load fully into RAM and log a warning |

```yaml
some-provider/some-model:
  lazy-mode: on
  load-mode: none
```

The setting applies to the target and its draft model. On Metal, mmap can
bring an entire table into RAM even when logs report lazy reading. Unless the
table has its own shard, use `load-mode: none` as above. Eligible lazy tables
remain file-mapped; the other weights load normally.

Kronk estimates a smaller RAM requirement only when it expects lazy reading
to save memory. It budgets the full table with memory locking, with the Metal
case above, or when eligibility is uncertain. In `auto` mode, only CPU and
Metal currently qualify for the lower estimate. Actual RAM use can exceed
the estimate and disk reads can slow generation. Measure both with your prompts.

#### KV cache and operations

The KV cache and host tensor operations are offloaded to the GPU by default:

```yaml
some-provider/some-model:
  offload-kqv: false
  op-offload: false
```

`offload-kqv: false` keeps the KV cache on the CPU. `op-offload: false` keeps
host tensor operations on the CPU. These options can reduce discrete-GPU VRAM
pressure at a performance cost. They do not reduce total memory requirements.

`GGML_OP_OFFLOAD_MIN_BATCH` sets the minimum batch size for offloading supported
host operations on applicable GPU backends; the default is 32. It is
process-wide, not a per-model setting. Set it before server startup and restart
after changing it.

For multimodal models, `proj-on-cpu: true` keeps the media projector on the
CPU without changing placement of the language model itself. To place the
projector on a specific accelerator, set `proj-device` to a name reported by
`kronk devices` (for example, `CUDA1` or `MTL0`). Omit both settings for
automatic placement. `proj-device` cannot be combined with
`proj-on-cpu: true`.

#### Native backend environment settings

These optional llama.cpp settings are process-wide environment variables, not
per-model YAML fields. They affect the CUDA backend and applicable ROCm/HIP
paths. Leave them unset unless you need to override backend memory behavior.

| Variable                          | Effect when set to `1`                   |
| --------------------------------- | ---------------------------------------- |
| `GGML_CUDA_ENABLE_UNIFIED_MEMORY` | Enable managed/unified memory allocation |
| `GGML_CUDA_NO_PINNED`             | Disable pinned host-memory allocation    |
| `GGML_CUDA_REGISTER_HOST`         | Enable host-memory registration          |

Use `1` to activate these three settings. An empty value, `0`, `true`, or `yes`
does not activate them. For example:

```shell
GGML_CUDA_ENABLE_UNIFIED_MEMORY=1 kronk server start
```

Set these variables before backend initialization. Their values are cached
on first use, so restart the server after changing them. Do not apply this
numeric rule to every native setting: `GGML_CUDA_P2P` remains presence-based,
so even `GGML_CUDA_P2P=0` enables it; unset it to disable it.

#### Multiple GPUs

`split-mode` accepts:

| Value    | Behavior                                            |
| -------- | --------------------------------------------------- |
| `none`   | Use one GPU                                         |
| `layer`  | Distribute whole layers across GPUs                 |
| `row`    | Use legacy row-split parallelism where supported    |
| `tensor` | Use experimental tensor parallelism where supported |

The ordinary default is `layer`, which can distribute one GGUF across multiple
GPUs. With `split-mode` omitted, automatic tuning selects `tensor` only for
exactly two selected ROCm GPUs, a compatible architecture, GPU offload enabled,
and Flash Attention set to `auto` or `enabled`. Kronk excludes `glm5-next`
from this automatic choice. Tensor mode requires Flash Attention. Set
`split-mode: layer` explicitly to keep layer splitting.

For explicit placement, `devices` names the devices and `tensor-split` gives
their proportional shares:

```yaml
some-provider/some-model:
  devices: [CUDA0, CUDA1]
  split-mode: layer
  tensor-split: [0.6, 0.4]
```

The number of `tensor-split` values must match the number of devices. Omit the
split to let the backend derive it from available memory. `main-gpu` selects
the primary device when `split-mode` is `none`.

### 3.5 Concurrency and Batching

#### Active requests, admission, and cached conversations

For text generation, `nseq-max` limits how many requests can run at once.
`queue-depth` counts layers of that many requests, including those running.
The maximum admitted count is `nseq-max × queue-depth`.

```yaml
unsloth/Qwen3-0.6B-Q8_0:
  nseq-max: 4
  queue-depth: 2
  admission-timeout: 3m
  imc-session-capacity: 16
```

Here, up to four requests run at once. With all four busy, four more can
wait inside the model. A ninth waits up to three minutes for admission unless
the request ends sooner. This timeout is separate from the server's overall
inference timeout. Set `queue-depth: 1` to admit only as many requests as can
run. A value of `0` restores the default of `2`.

Each request has its own `context-window` limit. Increasing concurrency
increases total context capacity and can substantially increase memory use.
See [Chapter 4](https://www.kronkai.com/manual#chapter-4-batch-processing) for scheduling.

The example allows [Incremental Message Caching (IMC)](https://www.kronkai.com/manual#chapter-5-message-caching)
to retain state for up to 16 conversations without increasing concurrency.
Omitting `imc-session-capacity` or setting it to `0` uses the admission limit
(eight here). A positive value below that limit, such as `4`, prevents the
model from loading. IMC defaults to enabled for ordinary generation, with a
minimum of 100 tokens for a reusable prefix. Set `incremental-cache: false`
to disable it.

#### Prompt throughput and streaming pauses

Prefill is the work of processing a prompt before generating a response.
`prefill-batch-size` limits the number of prompt tokens processed at a time
(default `2048`). A larger value can speed up long prompts but use more memory
and cause longer pauses in other streams.

To experiment with shorter streaming pauses without reducing normal prefill
throughput when no peer is generating, set `prefill-batch-size-while-generating`
in the model's `model_config.yaml` entry:

```yaml
unsloth/Qwen3-0.6B-Q8_0:
  nseq-max: 2
  prefill-batch-size: 2048
  prefill-batch-size-while-generating: 512
```

This limits each ordinary text prefill or text-only IMC preparation chunk to
512 tokens while another active slot is generating. Otherwise the normal
2048-token limit applies. Queued, prefilling, finished, and cancelled peers do
not activate the smaller limit. With one slot, it has no effect. The setting
must be positive; values above `prefill-batch-size` cannot increase the normal
limit. When omitted, it follows `prefill-batch-size`, preserving existing behavior.

Smaller chunks trade prompt throughput and time to first token for more frequent
generation opportunities; they do not guarantee a particular streaming latency.
Ordinary text prompts share the limit across slots in each batch. Text-only
IMC preparation has a separate chunk limit of the same size. Neither limit
changes compute capacity, media processing, cache storage, embedding, or
reranking.

`kronk config` asks for this setting for generation models. `kronk model show` reports its
configured value. The browser playground exposes **Prefill Batch Size While Generating**;
its session configuration JSON key is `prefill_batch_size_while_generating`.

#### Embeddings and reranking

`nseq-max` limits the number of complete inputs or query-document pairs in a
batch. The batch is constrained independently by input count and by
`prefill-batch-size` combined tokens. For example, `nseq-max: 8` with
`prefill-batch-size: 2048` can evaluate eight 256-token sequences, four
512-token sequences, two 1024-token sequences, or one 2048-token sequence in a
single batch. Kronk does not multiply the token capacity by `nseq-max`;
larger aggregate batches require more compute memory. Increase
`prefill-batch-size` explicitly when the expected embedding or reranking
workload needs a larger aggregate batch.

#### Compute memory and physical batches

`physical-batch-size` controls how many tokens the model can process together
without changing the text prefill limit. For example, a physical batch of 512
can process a 2048-token prompt in smaller groups. Smaller batches can reduce
peak memory at the cost of prompt throughput.

Leave this setting unset to let Kronk choose. With GPU offload and multiple
selected GPUs, ordinary generation starts at 512, including vision models.
Inkling2 and Inkling2 Loop also prefer 512. On eligible GPU workloads, tuning
can reduce larger batches to 512 before lowering cache precision. It does not
make this reduction for embedding, reranking, decision evaluation, or active
speculative decoding.

An explicit positive value overrides tuning. You do not need to add capacity
for concurrent requests or [MTP](https://www.kronkai.com/manual#chapter-6-speculative-decoding-and-mtp).
With MTP and no explicit size, Kronk normally fits prompt and draft processing
in one batch. Image requirements can raise the effective batch size and context
limits can cap it. Compare requested and effective values in the BUI's **Slots**
view or the `batch-sizing` debug logs.

#### Image preprocessing and token budgets

Choose the setting based on the problem you see:

- If a complete image chunk does not fit, Kronk reports the required capacity.
  Set `image-batch-token-capacity` to at least that value. For example, `1120`
  allows a 1120-token image chunk while text prefill stays at `512`. This
  setting alone does not change image detail.
- If a model misses small text or fine details, increase `image-token-budget`
  on a supported projector. A positive budget also requests enough batch
  capacity for that budget. Only set a separate capacity if more room is needed.

When `image-token-budget` is omitted, the projector determines the budget.
Current defaults for common dynamic-resolution projectors are:

| Projector family               | Default maximum image tokens        | Example higher budget |
| ------------------------------ | ----------------------------------- | --------------------- |
| Gemma 4                        | 280                                 | 1120                  |
| Qwen2-VL, Qwen2.5-VL, Qwen3-VL | 2116 or the projector's lower limit | 4096                  |

```yaml
ggml-org/Qwen2.5-VL-3B-Instruct-Q8_0:
  context-window: 8192
  prefill-batch-size: 512
  image-token-budget: 4096
```

Image dimensions and resizing can make the final token count differ from the
budget. Very small budgets can prevent loading. Fixed-resolution projectors
such as Gemma 3 do not support this adjustment. Larger budgets can increase
startup memory, processing time, and prompt length. Leave context space for
the image, text, and generated response. Restart after editing the YAML.

### 3.6 Memory Planning and Quantization

Model memory is not just the GGUF file size plus a simple KV-cache formula.
Depending on the model and backend, memory use can include:

- model weights placed on each device;
- KV cache or recurrent state;
- compute and output buffers;
- multimodal projector weights and buffers;
- speculative drafter weights and state; and
- backend allocations and safety margins.

Context length, `nseq-max`, cache precision, layer placement, SWA, and model
architecture all affect the result. Use **Apps → VRAM Calculator** in the BUI
to inspect the GGUF metadata and estimate a specific configuration. Treat the
result as planning guidance and retain headroom for the backend and other
processes.

#### GLM-5.4 memory planning

GLM-5.4 (`glm-loop`) runs part of the model twice. Kronk counts the weights
once. The first pass keeps full-context keys and stores indexer keys only on
layers that own an indexer. The second pass keeps a separate sliding window
on the same device as each repeated block. `swa-full: true` expands these
windows to the full context. Leave headroom for compute buffers, which use
a generic estimate for this architecture.

Use `split-mode: layer` for multiple GPUs and the same cache type for K and V,
such as `f16`. Tensor parallelism, FP8 KV cache, embedded MTP and disk-backed
KV offload are unavailable for `glm-loop` in Kronk.

#### Independent dimensions of model design

Dense, MoE, and hybrid are not three mutually exclusive model types. Describe
a model using independent dimensions:

| Dimension            | Choices                                                                             | What it describes                                        |
| -------------------- | ----------------------------------------------------------------------------------- | -------------------------------------------------------- |
| Parameter activation | Dense or Mixture-of-Experts (MoE)                                                   | Which feed-forward weights compute for a token           |
| Sequence processing  | Attention-only, recurrent/state-space-only, or hybrid                               | How information from earlier tokens is processed         |
| Architecture         | A specific overall design identifier, such as the GGUF `general.architecture` value | The model's concrete layout, operations, and conventions |

An architecture identifier is not another activation or sequence-processing
category. It identifies the overall design; inspect that design and its metadata
to determine both dimensions rather than treating its name as a third axis of
mutually exclusive types.

The catalog's existing **Type** column reports parameter activation: Dense or
MoE. New downloads also store `architecture` (the GGUF architecture identifier)
and `sequence_processing` (Attention-only, Recurrent, Hybrid, or Unknown) in
catalog metadata, without adding list columns. Unknown means the available
metadata does not establish the sequence-processing topology. The runtime uses
independent MoE and sequence-processing properties for memory planning. A
hybrid MoE model combines MoE parameter activation with hybrid sequence
processing; neither property replaces the other.

Dense and Mixture-of-Experts (MoE) describe how each layer's feed-forward
weights are activated. A dense layer uses its complete feed-forward network for
every token. An MoE layer stores many expert feed-forward networks and uses a
learned router to select a small subset independently for each token and layer.
Plan for the storage of all experts even though only a subset runs per token.

For sequence processing, **attention-only** models use attention to access prior
tokens (full, sliding-window, or sparse attention). **Recurrent/state-space-only**
models carry information forward in recurrent state without attention layers;
they are not automatically hybrid. Here, **hybrid** means a stack combining
attention with recurrent/state-space mechanisms. Mixing full and sliding-window
attention alone remains attention-only in this classification.

For example, Qwen3.6-35B-A3B is both hybrid and MoE. Its hybrid design affects
the memory needed for conversation history, while expert placement affects
how much of the model must fit on the GPU.

![Independent model dimensions: Dense and MoE activation crossed with attention-only, recurrent/state-space-only, and hybrid sequence processing](https://raw.githubusercontent.com/ardanlabs/kronk/main/.manual/images/talk/03c-dense-moe-and-hybrid-inference.svg)

Hybrid recurrent models use both attention-cache memory and per-sequence
recurrent state. Speculative decoding can add state copies, additional context
memory, and drafter weights. Use the calculator for the intended speculative
configuration; an ordinary transformer KV-cache formula can substantially
misestimate these models.

If a configuration does not fit, consider these changes one at a time:

1. Reduce `context-window`.
2. Reduce `nseq-max`.
3. Set `cache-type-k` and `cache-type-v` to `q8_0` to compare a quantized KV cache.
4. On discrete-GPU systems with sufficient host RAM, move the KV cache, model
   layers, or MoE experts to CPU to reduce VRAM pressure.
5. Choose a smaller or more heavily quantized GGUF.

#### Weight quantization versus KV-cache quantization

The quantization in a GGUF filename describes the model's stored weights. It
is selected when downloading the model and cannot be changed in
`model_config.yaml`. Lower-bit files generally use less storage and memory,
but the quality and speed trade-offs depend on the model, quantizer, and
hardware. Parameter count alone is not enough to predict whether a model fits.

Kronk recognizes `PTQ1_0` as a ternary weight format. Memory estimates count
28 bytes per block of 128 weights for each `PTQ1_0` tensor. A GGUF can mix
formats, so this rate does not necessarily apply to every tensor in the file.

`cache-type-k` and `cache-type-v` quantize runtime attention state instead.
They do not change model weights. Evaluate weight format and KV-cache format as
separate choices.

### 3.7 Advanced Features

#### LoRA adapters

Kronk can apply one or more user-provided, llama.cpp-compatible LoRA or QLoRA
adapter GGUF files when it loads a base model. The adapter must be compatible
with that base model. An incompatible or invalid adapter prevents the model
from loading.

An `id` resolves beneath the Kronk data root's `lora` directory. Do not include
the `.gguf` extension:

```yaml
some-provider/base-model:
  adapters:
    - id: acme/support
    - id: concise
      scale: 0.5
```

With the default data root, these IDs resolve to:

```text
~/.kronk/lora/acme/support.gguf
~/.kronk/lora/concise.gguf
```

Create the directories as needed and place the files there before loading the
model. `KRONK_BASE_PATH` or `--base-path` selects the data root containing the
`lora` directory; it does not move existing adapter files.

To keep an adapter elsewhere, specify its absolute path instead:

```yaml
some-provider/base-model:
  adapters:
    - path: /opt/adapters/support.gguf
      scale: 1.0
```

Each entry must set exactly one of `id` or `path`. The file must exist, be a
regular file, and have a `.gguf` extension. The optional `scale` must be a
finite, non-negative number and defaults to `1.0`; an explicit `0` disables
that adapter's contribution while keeping the configured set unchanged.
Multiple adapters compose additively using their configured scales. Two entries
cannot resolve to the same file path, even if they specify different scales.

Adapter files and scales are fixed for the lifetime of the loaded model. After
changing the YAML, restart the server. If only the adapter file changed,
unload and reload the model.
Kronk does not download adapters, resolve them through the model catalog, or
accept per-request adapter changes.

#### Speculative decoding and MTP

Kronk supports a separate draft GGUF, Multi-Token Prediction (MTP), and matching
DFlash2 or DSpark sidecars. MTP may
be embedded in the target GGUF or supplied as a model-specific companion file
that Kronk's catalog and download flow associates with the target. A separate
classic draft must already be downloaded, must have a compatible vocabulary,
and requires `nseq-max: 1`:

```yaml
some-provider/target-model:
  nseq-max: 1
  draft-model:
    model-id: some-provider/compatible-draft-model
    ndraft: 5
```

MTP, DFlash2, and DSpark are selected automatically from the downloaded target
and its selected companion. All three request three proposals by default.
DFlash2 and DSpark cap both the default and explicit counts at the companion's
trained limit. A separate classic draft defaults to five proposals. To change
only the proposal count for an embedded or companion drafter, omit `model-id`:

```yaml
some-provider/mtp-target-model:
  draft-model:
    ndraft: 6
```

Use `speculation` to select the implementation for a model:

```yaml
some-provider/mtp-target-model:
  speculation: disabled # auto, disabled, classic, mtp, dflash2, or dspark
```

`auto` prefers a configured separate drafter, then companion MTP, embedded
MTP, and finally the selected DFlash2 or DSpark companion. If none is usable,
Kronk can run the target alone. `disabled` runs only the target and does not
load draft resources. `classic` requires `draft-model.model-id`.
`mtp` requires a supported, compatible embedded head or companion assistant and
a native library that provides MTP; explicitly requiring unavailable MTP fails
model loading instead of silently disabling it. Do not combine `mtp` with a
separate `draft-model.model-id`. Likewise, `dflash2` and `dspark` require their
respective compatible sidecars and fail model loading if unavailable; neither
can use the other's sidecar. The shipped Inkling-2 catalog entries select
DFlash2 automatically, so no explicit mode or draft-count override is needed.

Do not use model names or benchmark results as universal draft-selection rules.
Measure acceptance and throughput on the actual workload. See
[Chapter 6](https://www.kronkai.com/manual#chapter-6-speculative-decoding-and-mtp) for drafter selection,
adaptive throttling, observability, and limitations.

#### Extended context with YaRN

Do not add RoPE scaling merely because a large `context-window` fits in memory.
Scaling must match the model and its native training context. Configuration
uses `rope-scaling-type` and the `yarn-*` keys described in
[Chapter 7](https://www.kronkai.com/manual#chapter-7-yarn-extended-context).

#### Per-model sampling defaults

`sampling-parameters` supplies defaults for requests using one model:

```yaml
unsloth/Qwen3-0.6B-Q8_0:
  sampling-parameters:
    temperature: 0.7
    top_p: 0.8
    top_k: 20
```

The nested keys use snake_case. A request can override individual defaults.
For example, `temperature: 0` under `sampling-parameters` leaves the temperature
to the model metadata or Kronk's default. To request greedy generation, send
`"temperature": 0` explicitly in the chat request. A seed of `0`, by contrast,
is a valid explicit seed in either location. See
[Chapter 10](https://www.kronkai.com/manual#chapter-10-request-parameters) for behavior and the full
parameter reference.

#### Per-model chat-template defaults

`chat-template-kwargs` supplies model-specific Jinja variables independently
from sampling defaults. Request-level `chat_template_kwargs` override matching
model defaults. First-class request parameters such as `reasoning_effort`
remain top-level and are resolved separately:

```yaml
unsloth/gemma-4-26B-A4B-it-UD-Q8_K_XL:
  sampling-parameters:
    enable_thinking: true
  chat-template-kwargs:
    preserve_thinking: true
```

`enable_thinking` requests thinking for the next answer. Omit it to let the
template choose when the request does not specify a value or constrain output.
`preserve_thinking` is template-only. Requests should send it inside
`chat_template_kwargs`; it is not a sampling parameter.

Only templates that reference a key respond to it. For example, Gemma 4 uses
`preserve_thinking` to retain reasoning from earlier assistant messages that
contain tool calls. This can make rendered prompts more stable across user
turns, but it increases input-token use and does not change Gemma's separate
look-ahead behavior at some assistant/tool boundaries.

`MODEL-CONFIG` and per-request `FINAL-PARAMS` logs include the effective
template-kwarg keys. Boolean values are shown directly so settings such as
`preserve_thinking=true` can be verified; arbitrary non-boolean values are
reported as `configured` instead of being written to logs.

### 3.8 Complete Example and Key Reference

This example shows the file structure and naming conventions. It is not a
recommendation that every model needs these overrides:

```yaml
# ~/.kronk/models/model_config.yaml

version: 2
kms: {}
models:
  unsloth/Qwen3-0.6B-Q8_0:
    context-window: 32768
    nseq-max: 2
    cache-type-k: q8_0
    cache-type-v: q8_0
    flash-attention: auto
    incremental-cache: true
    sampling-parameters:
      temperature: 0.7
      top_p: 0.8

  unsloth/Qwen3-0.6B-Q8_0/LONG:
    context-window: 65536
    nseq-max: 1

  some-provider/large-model:
    context-window: 16384
    ngpu-layers: 20
    offload-kqv: false
```

#### How zero differs from omission

These rules apply to language models under `models:`. Bucky and Malina have
their own queue and concurrency settings.

| Setting                                                                                                  | Effect of an explicit zero                                |
| -------------------------------------------------------------------------------------------------------- | --------------------------------------------------------- |
| `ngpu-layers`                                                                                            | Request all layers on GPU. Use `-1` for CPU.              |
| `queue-depth`                                                                                            | Use `2`. Use `1` to admit only active capacity.           |
| `admission-timeout`                                                                                      | Use `3m` (write a zero duration as `0s`).                 |
| `imc-session-capacity`                                                                                   | Use `nseq-max × queue-depth` after defaults apply.        |
| `cache-min-tokens`                                                                                       | Use `100` when IMC is enabled.                            |
| `image-batch-token-capacity`                                                                             | Reserve no extra space for images.                        |
| `prefill-batch-size`, `prefill-batch-size-while-generating`, `physical-batch-size`, `image-token-budget` | Invalid. Omit the key for automatic behavior.             |
| `moe.cache-size`                                                                                         | Leave the GPU expert cache disabled by default.           |
| `moe.cache-host-size`                                                                                    | Leave the host expert cache disabled.                     |
| Adapter `scale`                                                                                          | Disable that adapter's contribution. Omission uses `1.0`. |

#### Model entry keys

Use the following keys under a model ID. Dotted names such as `moe.mode`
refer to nested YAML fields. Hardware-dependent defaults follow
[automatic tuning](#32-automatic-tuning).

| Key                                                                       | Values                                                                                    | Purpose                                                                                                                       |
| ------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| `context-window`                                                          | Positive token count                                                                      | Per-sequence context capacity                                                                                                 |
| `activation-type`                                                         | `f32` (default), `bf16` (experimental)                                                    | Requested intermediate precision, with F32 fallback when BF16 is unsupported                                                  |
| `cache-type-k`, `cache-type-v`                                            | `auto` (default), `f32`, `f16`, `bf16`, `f8_e4m3`, `q8_0`, `q5_0`, `q5_1`, `q4_0`, `q4_1` | Independent key and value precision, subject to model and backend support                                                     |
| `kv-cache-mode`                                                           | `partitioned` (default), `shared`                                                         | Dedicated slot partitions or shared aggregate KV capacity                                                                     |
| `kv-cache-offload.enabled`                                                | Boolean, default `false`                                                                  | Map eligible sparse KV rows to a temporary file on Linux or macOS                                                              |
| `kv-cache-offload.directory`                                              | Absolute path, default `""`                                                               | Empty uses `kv-cache-offload` under the Kronk base directory; ignored when disabled                                            |
| `flash-attention`                                                         | `enabled`, `disabled`, `auto`                                                             | Tuning selects `auto` with GPU support, `disabled` on CPU alone. Quantized V caches require `auto` or `enabled`.              |
| `nseq-max`                                                                | Positive integer, balanced default `1`                                                    | Active generation requests or embedding/reranking batch width                                                                 |
| `admission-timeout`                                                       | Non-negative duration, default `3m`                                                       | Maximum wait for admission, separate from `KRONK_WEB_INFERENCE_TIMEOUT` (default `60m`)                                       |
| `queue-depth`                                                             | Non-negative integer, default `2`                                                         | Admitted request layers: `1` allows slot occupants only; `2` adds one waiting layer                                           |
| `imc-ram-copy`                                                            | Boolean, default `true`                                                                  | Save IMC checkpoints in host RAM. Set to `false` for slot-only text reuse.                                                   |
| `imc-session-capacity`                                                    | `0` or at least `nseq-max × queue-depth`                                                  | Maximum reusable conversations; defaults to the admission limit                                                               |
| `cache-min-tokens`                                                        | Token count, default `100` with IMC                                                       | Minimum reusable prompt length                                                                                                |
| `prefill-batch-size`                                                      | Positive token count, default `2048`                                                      | Prompt tokens processed at a time, or combined embedding/reranking tokens per batch                                           |
| `prefill-batch-size-while-generating`                                     | Positive token count; follows `prefill-batch-size` when omitted                           | Text prefill/IMC preparation chunk limit while a peer generates; capped by normal prefill size; no native capacity change     |
| `physical-batch-size`                                                     | Positive token count up to `2147483647`; unset by default                                 | Requested generation compute batch size; AutoTune can choose it, and correctness constraints determine the effective capacity |
| `image-batch-token-capacity`                                              | Non-negative token count, default `0`                                                     | Image-capacity floor for native generation batches; does not change image detail                                              |
| `image-token-budget`                                                      | Positive token count up to `2147483647`; unset by default                                 | Explicit projector preprocessing budget; may reduce image detail; also contributes to native capacity                         |
| `ngpu-layers`                                                             | `-1`, `0`, or a positive count                                                            | CPU/GPU layer placement                                                                                                       |
| `nthreads`, `nthreads-batch`                                              | Integer; omitted or non-positive selects automatic sizing                                 | CPU threads for generation and batch processing, respectively                                                                 |
| `numa`                                                                    | `""` (disabled by default), `distribute`, `isolate`, `numactl`, `mirror`                  | CPU placement across NUMA nodes                                                                                               |
| `insecure-logging`                                                        | Boolean, default `false`                                                                  | Allow sensitive data such as message content in logs. Use only for debugging.                                                 |
| `moe.mode`                                                                | `auto`, `experts_cpu`, `experts_gpu`, `keep_top_n`, `custom`                              | Routed-expert placement; explicit tensor overrides take precedence                                                            |
| `moe.keep-experts-top-n`                                                  | Non-negative layer count                                                                  | Required for `keep_top_n`; highest-numbered expert layers eligible for GPU placement                                          |
| `moe.cache-size`                                                          | Non-negative byte count                                                                   | Additional experimental GPU expert-cache budget                                                                               |
| `moe.cache-host-size`                                                     | Non-negative byte count, default `0`; positive values require `moe.cache-size` > 0         | Optional host RAM for memory-mapped experts missed by the GPU cache                                                           |
| `moe.cache-cpu-share`                                                     | Finite fraction from `0` (default) to `1`                                                 | Share of eligible misses handled by CPU after the expert cache fills                                                          |
| `tensor-buft-overrides`                                                   | CPU-placement patterns                                                                    | Advanced tensor placement overriding `moe.mode`                                                                               |
| `lazy-mode`                                                               | `auto`, `off`, `on`                                                                       | On-demand reading of eligible tensors; default `auto`                                                                         |
| `load-mode`                                                               | `auto`, `mmap`, `none`, `mlock`, `mmap+mlock`, `direct-io`                                | Model weight loading strategy                                                                                                 |
| `offload-kqv`                                                             | Boolean                                                                                   | Place KV cache on GPU when true                                                                                               |
| `op-offload`                                                              | Boolean                                                                                   | Place host tensor operations on GPU when true                                                                                 |
| `proj-on-cpu`                                                             | Boolean                                                                                   | Keep multimodal projector on CPU                                                                                              |
| `proj-device`                                                             | Device name                                                                               | Place multimodal projector on a specific accelerator                                                                          |
| `devices`                                                                 | Device-name list                                                                          | Devices available to the model                                                                                                |
| `split-mode`                                                              | `none`, `layer`, `row`, `tensor`                                                          | Defaults to `layer` except for eligible two-GPU ROCm configurations                                                           |
| `main-gpu`                                                                | Device index                                                                              | Primary device in single-GPU mode                                                                                             |
| `tensor-split`                                                            | Numeric share list                                                                        | Proportional multi-GPU placement                                                                                              |
| `swa-full`                                                                | Boolean, default `false`                                                                  | Full or compact SWA cache                                                                                                     |
| `incremental-cache`                                                       | Boolean, default `true` for ordinary generation                                           | Incremental Message Cache                                                                                                     |
| `adapters`                                                                | List of `id` or absolute `path`, plus optional `scale`                                    | Fixed load-time LoRA adapters                                                                                                 |
| `draft-model`                                                             | Mapping                                                                                   | Separate drafter or MTP/DFlash2/DSpark draft-count override                                                                   |
| `speculation`                                                             | `auto`, `disabled`, `classic`, `mtp`, `dflash2`, `dspark`                                 | Select speculative-decoding implementation                                                                                    |
| `rope-scaling-type`                                                       | `none` (default), `linear`, `yarn`                                                        | Leave model scaling unchanged or select extended-context scaling                                                              |
| `rope-freq-base`, `rope-freq-scale`                                       | Numeric overrides                                                                         | RoPE frequency base and scale; omit to use model defaults                                                                     |
| `yarn-orig-ctx`                                                           | Token count                                                                               | Original context length for [YaRN](https://www.kronkai.com/manual#chapter-7-yarn-extended-context)                            |
| `yarn-attn-factor`, `yarn-ext-factor`, `yarn-beta-fast`, `yarn-beta-slow` | Numeric overrides                                                                         | Model-specific YaRN settings; see [Chapter 7](https://www.kronkai.com/manual#chapter-7-yarn-extended-context)                 |
| `sampling-parameters`                                                     | Mapping                                                                                   | Per-model generation defaults                                                                                                 |
| `chat-template-kwargs`                                                    | Mapping                                                                                   | Per-model Jinja template defaults; request values override matching keys                                                      |
| `template`                                                                | File path                                                                                 | Override the model's chat template                                                                                            |

Cache aliases: `fp32` selects `f32`, `fp16` selects `f16`, `bfloat16` selects
`bf16`, and `fp8` selects `f8_e4m3`. The names `q4`, `q5`, and `q8` select
`q4_0`, `q5_0`, and `q8_0` respectively. **`f8` also selects `q8_0`.**

Prefer the automatic values until a measured workload gives you a reason to
override them. Change one setting at a time so memory, quality, and throughput
effects remain attributable.

---
