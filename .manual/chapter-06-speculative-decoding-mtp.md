# Chapter 6: Speculative Decoding and MTP

## Table of Contents

- [6.1 What Speculative Decoding Does](#61-what-speculative-decoding-does)
- [6.2 Drafter Sources and Selection](#62-drafter-sources-and-selection)
- [6.3 Choosing a Drafter](#63-choosing-a-drafter)
- [6.4 Draft Size and Classic Adaptive Throttling](#64-draft-size-and-classic-adaptive-throttling)
- [6.5 Configuration](#65-configuration)
- [6.6 Measuring the Result](#66-measuring-the-result)
- [6.7 Limitations and Fallbacks](#67-limitations-and-fallbacks)

---

### 6.1 What Speculative Decoding Does

Speculative decoding uses a faster drafter to propose several continuation
tokens. The target model verifies those proposals together. Accepted proposals
reduce the number of target-model passes needed to produce the response;
rejected proposals are discarded and the target remains authoritative.

This optimization does not change the chat, Responses, or SDK request shapes.
It can improve generation throughput when the drafter is inexpensive and its
proposals agree frequently with the target. It can also reduce performance when
draft work is expensive or acceptance is poor. Always measure with the model,
sampling settings, hardware, and prompts used in production.

Kronk supports classic speculative decoding with a separate draft model,
Multi-Token Prediction (MTP), DSpark, and DFlash2. MTP uses a prediction head
designed for the target rather than a general-purpose smaller language model.
DSpark and DFlash2 use matching companions to propose blocks of tokens from
the target's accepted text prefix. They are different drafting algorithms and
require their respective compatible sidecars; the files are not interchangeable.

The target accepts a verified prefix of the proposals and supplies a replacement
or bonus token. Rejected proposals do not become authoritative output.

![Speculative decoding proposal, target verification, acceptance, and state synchronization](https://raw.githubusercontent.com/ardanlabs/kronk/main/.manual/images/chapter-06/speculative-decoding.svg)

Classic speculative sampling uses the target and draft distributions to decide
acceptance and replacement. DSpark and DFlash2 use target token-match verification for
greedy text and rejection sampling with its sparse proposal distribution at
positive temperature. Kronk's MTP path uses exact token-match verification
against the target sampler. All four paths keep the target authoritative and emit
an accepted prefix of zero to `ndraft` candidates followed by a target-derived
replacement or bonus token.

When a request supplies `seed`, Kronk derives request-local random streams for
the target sampler, classic draft sampler, and speculative acceptance and
replacement decisions. This prevents concurrent requests from consuming one
another's random stream. DSpark and DFlash2 also use request-scoped draws for proposals
and verification. A seed does not promise byte-identical output to disabled
speculation or across batching configurations and backends. Even independent
target-only greedy runs can make different close token decisions with different
context configurations or batch shapes. See [Chapter 10](https://www.kronkai.com/manual#chapter-10-request-parameters)
for the repeatability contract and its environment constraints.

### 6.2 Drafter Sources and Selection

Kronk can load a drafter from six sources:

| Source | How it is supplied | Slots |
| ------ | ------------------ | ----- |
| **Classic separate draft** | A `draft-model` configuration names another compatible GGUF. | Requires `nseq-max: 1` |
| **DSpark companion** | A qualified, matching DSpark sidecar is downloaded with the target. | Supports multiple slots |
| **DFlash2 companion** | A matching DFlash2 selector sidecar is downloaded with the target. | Supports multiple slots |
| **Shared-KV companion MTP assistant** | A model-specific assistant GGUF, currently used by Gemma4 models, is discovered with the downloaded target. | Supports multiple slots |
| **Own-KV companion MTP head** | A supported MTP GGUF under the repository's `MTP/` folder, currently used by Qwen3.8-27B, is downloaded with the target. | Supports multiple slots |
| **Embedded MTP head** | The target GGUF contains supported head weights, including Qwen3.5, Qwen3.6, Qwen3.8 Flash Next (`qwen4exp`), and NVIDIA Nemotron 3 Super models. | Supports multiple slots |

Only one drafter can be active. A `draft-model` block containing a
`model-id` explicitly selects the classic separate draft and takes precedence
over companion and embedded forms in `auto`. Without one, Kronk uses the
compatible companion selected for the target (DSpark, DFlash2, or MTP), then checks the
target for an embedded MTP head. If no source is
available, the model runs normally without speculation.

A `draft-model` block containing only `ndraft` is different: it changes the MTP,
DSpark, or DFlash2 draft ceiling and does not select a classic draft or disable drafting.

The model-level `speculation` setting selects the implementation. `auto` keeps
the normal priority order, `disabled` runs target-only, `classic` requires a
separate draft model, and `mtp` requires a compatible companion or embedded
head. `dspark` and `dflash2` require their respective compatible sidecars; a
missing or incompatible sidecar fails model loading rather than silently
selecting another method.
`disabled` turns off all drafting, including classic, MTP, DSpark, and DFlash2, even
when companion files remain installed. Explicit selection makes it possible
to benchmark the same target with drafting enabled and disabled without
changing downloaded model files. Requiring a method does not override its
per-request safety fallbacks.

Embedded MTP requires a supported head in the downloaded GGUF files.
Qwen3.5-family files that retain MTP metadata after the head weights were
stripped are not treated as MTP-capable. Changing `ndraft` cannot add missing
head weights. Recognized metadata alone does not establish runtime support:
GLM5 Next currently runs target-only in `auto` and fails loading with
`speculation: mtp`.

MTP also requires support from the loaded llama.cpp library. In `auto` mode,
an unavailable MTP API, unsupported recognized runtime, or incompatible embedded
head width leaves the model running target-only. With `speculation: mtp`, these
conditions fail model loading instead. Explicit MTP also fails when no compatible
source is found or a classic separate draft is configured. Automatic selection
does not suppress errors while loading an otherwise selected drafter.

### 6.3 Choosing a Drafter

#### 6.3.1 Classic separate draft

Use a classic separate draft when the target has no supported MTP source or
when you have already measured a compatible draft that performs well for your
workload.

The draft must use the same tokenizer and token IDs as the target. Kronk checks
that their vocabulary sizes match, but equal sizes alone cannot prove complete
tokenizer compatibility. Select models documented as compatible and test them
together. Similar names, parameter counts, or model families are not sufficient
evidence by themselves.

A separate draft has additional model and KV-cache memory costs. It also limits
the target entry to one execution slot. It is therefore a poor fit when:

- The target is already fast enough that drafting overhead dominates
- The workload needs `nseq-max` greater than 1
- No demonstrably tokenizer-compatible draft is available
- Measured throughput or latency is worse with drafting enabled

Do not select a draft using a universal model-pair or quantization rule.
Acceptance and cost can change substantially with sampling parameters and task
type.

#### 6.3.2 MTP

MTP is normally the simpler choice when the downloaded model provides a
supported embedded or companion head. It is architecture-matched to its target,
supports multiple execution slots, and does not require a `model-id` in the
`draft-model` configuration.

An embedded head requires no companion file. A companion MTP head is an
additional model-specific file, but Kronk's catalog and download flow can
discover and associate files at the repository root or under `MTP/` with the
target automatically. A version 3.2 catalog entry uses `draft.method: mtp` and
can provide `draft.url` when a compatible companion is hosted in another
repository. Version 2, 3, and 3.1 entries are migrated automatically. A companion MTP head
is not configured as a classic `draft-model`.

For fresh HuggingFace model pulls, automatic MTP companion discovery first
checks the target's GGUF headers for a supported embedded head, including
later shards. When confirmed, the companion is not downloaded. NextN metadata
alone is insufficient: the head's projection tensor must also be present.
If inspection fails or no supported embedded head is found, the discovered
companion remains selected. An explicit catalog `draft` block or pull override
still selects the companion even when the target embeds a head. Existing
catalog companion selections and installed companion files are not removed.

Qwen3.8 Flash Next's `qwen4exp` MTP runtime supports embedded heads and
self-contained companion GGUFs through the own-KV runtime. Existing
shared-tensor sidecars are not compatible; the companion must contain its own
token embeddings and output tensors.

In `auto` mode Kronk loads a compatible Qwen4Exp companion when one is
available, otherwise it uses a compatible embedded head. The `disabled`
speculation mode continues to run the target without MTP.

NVIDIA Nemotron 3 Super uses the embedded own-KV MTP runtime for the
`nemotron_h_moe` architecture. Separate Nemotron MTPv2 companion files and Nemotron Puzzle MTP are
not supported; configure `speculation: disabled` to benchmark target-only
generation with the same embedded model.

MTP availability is a property of the downloaded files and the loaded
llama.cpp library. Naming a model “MTP” or adding an `ndraft` override cannot
create an MTP head that is not present.

#### 6.3.3 DSpark

The previously qualified pair is the `ggml-org/Inkling-2-Mini-GGUF` target
`Inkling-2-Mini-Q8_0.gguf` and matching
`dspark-Inkling-2-Mini-Q8_0.gguf` companion. The shipped Inkling catalog now
selects DFlash2 instead. To use DSpark, explicitly select a compatible DSpark
companion through the catalog or pull override described in
[Chapter 8 §8.6](https://www.kronkai.com/manual#86-catalog-operations).
Similar filenames or a
`capabilities.draft: dspark` declaration alone do not establish compatibility.

DSpark supports greedy text (`temperature: 0`) and positive-temperature text
with `temperature`, `top_k`, `top_p`, and `min_p`, together with existing token
suppression. At positive temperature, verification uses the target distribution
and the companion's sparse proposal distribution for acceptance and rejection
replacement; it is not MTP's exact-token-match approximation. Unsupported
samplers and media requests run target-only with a visible fallback reason.

Existing DSpark execution qualification covers this known pair on CPU and Metal only.
It does not establish support for other targets, companions, quantizations,
CUDA, or Vulkan. No speedup is claimed: accepted proposals still have drafting
and verification costs. Measure end-to-end results on your workload.

#### 6.3.4 DFlash2

The shipped catalog pairs `ggml-org/Inkling-2-Mini-Q8_0` and
`unsloth/Inkling-2-Mini-UD-Q8_K_XL` with
`maternion/Inkling-2-Mini-DFlash2-GGUF`'s
`Inkling-2-Mini-DFlash2-Draft-BF16.gguf`, derived from Inco AI's DFlash2
weights. The companion remains BF16 regardless of the target's quantization
or its target-derived installed filename. Its URL tracks the upstream `main`
revision, not a pinned commit.

DFlash2 supports greedy text and positive-temperature text with `temperature`,
`top_k`, `top_p`, and `min_p`, plus existing token suppression. At positive
temperature, acceptance and replacement use the target distribution and the
sidecar's conditional sparse proposal distribution. Unsupported sampling
controls or media run target-only with a visible reason. Only a matching
Inkling2 target/companion pair is supported; a DFlash-family name alone does
not establish compatibility.

Manual Metal runs have demonstrated sampled drafting, accepted proposals,
tool-call completions, and resident multi-turn continuation on both catalog
targets. These observations are not a complete qualification of checkpoint
restoration, cancellation recovery, multi-slot isolation, or other backends.
Configured CI coverage is not evidence of a passing native run. Measure
throughput against a comparable target-only workload before claiming a speedup.

### 6.4 Draft Size and Classic Adaptive Throttling

`ndraft` is the maximum number of candidates the drafter attempts in one
round. Larger values can save more target passes when acceptance remains high,
but they also increase wasted draft and verification work when proposals are
rejected.

Defaults are:

- **Classic separate draft:** 5
- **MTP:** 3
- **DSpark:** 3, capped at the companion's trained proposal limit
- **DFlash2:** 3, capped at the companion's trained proposal limit

For DSpark and DFlash2, an omitted or zero `ndraft` uses 3. A
positive value caps proposals at the smaller of that value and the trained
limit; asking for 10 does not turn the seven-proposal sidecar into a
ten-proposal sidecar. A negative value is rejected. Context, output, and batch
capacity can reduce the actual number proposed in a round. `ndraft: 0` does
not disable drafting; use `speculation: disabled` for target-only execution.
The previously qualified Inkling DSpark companion supports up to 7 proposals (trained block size
8, including one anchor). A count-only `draft-model` override does not change
Inkling's preferred physical batch size of 512; an explicit
`physical-batch-size` or image-capacity floor still takes precedence.

For MTP, one **round** is a complete
speculative cycle: MTP proposes up to `ndraft` candidates, the target verifies
them together, and Kronk emits the accepted prefix followed by one
target-selected replacement or bonus token. A round therefore emits between 1
and `ndraft + 1` tokens; a round is not the same as a token.

MTP always uses its configured `ndraft` as the per-round maximum. Kronk does
not evaluate acceptance to try lower values, run calibration rounds, or select
a different value at runtime. An omitted or zero value uses the MTP default of
3; an explicit positive value remains the ceiling for the loaded model. A round
can propose fewer candidates near context or output limits or when drafting
reaches an end condition.

Prompt type, sampling settings, and output structure can change MTP acceptance
and the amount of useful work produced by each round. Coding, summarization,
prose, and structured output can therefore perform differently at the same
`ndraft`. If a workload performs better with another value, benchmark that
representative workload and configure the value explicitly. Compare end-to-end
throughput and latency rather than selecting a value from acceptance rate alone.

Classic separate-draft speculation does adapt its draft size directly from its
acceptance EMA:

| Acceptance EMA | Next draft size |
| -------------- | --------------- |
| Below 0.30 | Usually 0 |
| 0.30 to below 0.50 | At most 1 |
| 0.50 to below 0.70 | At most 2 |
| 0.70 to below 0.85 | At most 3 |
| 0.85 or higher | Configured ceiling |

When the EMA is below 0.30, Kronk normally bypasses speculation. It performs a
one-token recovery probe every 32 fully throttled rounds so a slot can detect
that its workload has become predictable again.

Classic acceptance EMA also belongs to the execution slot and resets at the
start of each request, so acceptance history from an unrelated request does not
affect the next one.

### 6.5 Configuration

Configuration belongs under the target model ID in
`~/.kronk/models/model_config.yaml`.

#### 6.5.1 Classic separate draft

```yaml
version: 1
models:
  some-provider/target-model:
    nseq-max: 1
    draft-model:
      model-id: some-provider/compatible-draft-model
      ndraft: 5
```

The target and draft must already be downloaded. Kronk resolves the configured
draft model ID to its local files. A classic draft with `nseq-max` greater than
1 is rejected during configuration validation.

#### 6.5.2 MTP default

No model configuration is required. Downloading a supported target and its
catalog-provided companion files is sufficient for automatic detection.

#### 6.5.3 MTP draft-count override

To change the MTP draft ceiling, set `ndraft` without a `model-id`:

```yaml
version: 1
models:
  some-provider/mtp-target-model:
    draft-model:
      ndraft: 6
```

This form supports multiple slots. A value of 0 or an omitted value uses the
MTP default of 3; a negative value is rejected. If neither a compatible
companion nor an embedded MTP head is available, the override has no effect.

See [Chapter 3](https://www.kronkai.com/manual#chapter-3-model-configuration) for the complete model
configuration format.

#### 6.5.4 DFlash2: download, require, limit, or disable

With the server stopped, download the catalog's exact target and declared
companions into Kronk's normal model store:

```shell
kronk model pull ggml-org/Inkling-2-Mini-Q8_0 --local
```

Omit `--local` to pull through a running server. The target is from
`ggml-org/Inkling-2-Mini-GGUF`; the catalog selects
`Inkling-2-Mini-DFlash2-Draft-BF16.gguf` from
`maternion/Inkling-2-Mini-DFlash2-GGUF` and installs it as
`dflash2-Inkling-2-Mini-Q8_0.gguf`. To use the Unsloth target, pull
`unsloth/Inkling-2-Mini-UD-Q8_K_XL` instead; its companion is installed as
`dflash2-Inkling-2-Mini-UD-Q8_K_XL.gguf` in that target's directory.
The catalog also downloads the declared projector; its presence does not make
DFlash2 media generation supported.
See [Chapter 8 §8.6](https://www.kronkai.com/manual#86-catalog-operations) for
explicit companion URL overrides.

The compatible companion activates with the default `speculation: auto`.
It defaults to three proposals without a `draft-model` block. To require
DFlash2 and explicitly request five proposals, use:

```yaml
version: 1
models:
  ggml-org/Inkling-2-Mini-Q8_0:
    speculation: dflash2
    draft-model:
      ndraft: 5
```

There is deliberately no `model-id` under `draft-model`: that would select a
classic separate draft, not this sidecar. Change `speculation` to `auto` to
allow automatic selection, or to `disabled` to turn off all drafting while
keeping the same downloaded files. For a target-only control:

```yaml
version: 1
models:
  ggml-org/Inkling-2-Mini-Q8_0:
    speculation: disabled
```

Restart the server after changing the model configuration so the comparison
uses a newly loaded model.

The SDK uses one `DrafterFile` / `WithDrafterFile` companion path for
DSpark, DFlash2, or MTP, not a separate algorithm-specific file option. With the default model store,
the equivalent configuration is:

```go
// Import os, path/filepath, and github.com/ardanlabs/kronk/sdk/kronk/model.
// home is the user's home directory (obtained with os.UserHomeDir).
dir := filepath.Join(home, ".kronk", "models", "ggml-org", "Inkling-2-Mini-GGUF")
cfg := model.NewConfig(
    model.WithModelFiles([]string{filepath.Join(dir, "Inkling-2-Mini-Q8_0.gguf")}),
    model.WithDrafterFile(filepath.Join(dir, "dflash2-Inkling-2-Mini-Q8_0.gguf")),
    model.WithSpeculationMode(model.SpeculationDFlash2),
    model.WithDraftModel(&model.DraftModelConfig{NDraft: 3}),
)
```

Pass `model.WithConfig(cfg)` to `kronk.New` using the normal SDK initialization
and lifecycle described in [Chapter 2](https://www.kronkai.com/manual#chapter-2-installation-quick-start).
Use `model.SpeculationAuto` for automatic selection or
`model.SpeculationDisabled` for the target-only control. Leave
`DraftModelConfig.ModelFiles` empty for a proposal-count override; omit
`WithDraftModel` to use the trained seven-proposal limit. Adjust `dir` if using
a custom base path.

With the server running, send a positive-temperature text request:

```shell
curl -sS http://localhost:11435/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "ggml-org/Inkling-2-Mini-Q8_0",
    "messages": [{"role": "user", "content": "Explain why the sky is blue in two sentences."}],
    "temperature": 0.7,
    "top_k": 20,
    "top_p": 0.95,
    "min_p": 0.0,
    "repeat_penalty": 1.0,
    "frequency_penalty": 0.0,
    "presence_penalty": 0.0,
    "seed": 42,
    "max_tokens": 128,
    "stream": false
  }'
```

Add `-H "Authorization: Bearer $KRONK_TOKEN"` if inference authentication is
enabled. Change `temperature` to `0` for greedy verification. The speculation
method and proposal ceiling are model-load settings, not request fields.
Inspect response usage and completion logs for actual drafting and fallback
reasons rather than assuming the selected mode ran for the entire request.

### 6.6 Measuring the Result

Do not use acceptance rate alone to decide whether speculation helps. Review
acceptance, coverage, throughput, latency, and resource use together.

The response `usage` object can include:

| Field | Meaning |
| ----- | ------- |
| `draft_tokens` | Candidate tokens proposed during the request |
| `draft_accepted_tokens` | Proposed tokens accepted by the target |
| `draft_acceptance_rate` | Accepted candidates divided by proposed candidates |
| `draft_coverage` | Fraction of output positions produced through speculative rounds |
| `draft_disable_reason` | Why drafting fell back to target-only execution during the request |

These fields use `omitempty`; zero-valued fields may be absent from JSON. A
high acceptance rate with low coverage can mean speculation ran for only a
small part of the response. Conversely, a moderate acceptance rate can still
help when drafting is much cheaper than target decoding. Compare end-to-end
latency or tokens per second against the same workload with no drafter.

Final `chat-completion` and batch-engine completion logs use
`draft_acceptance_rate`. Both report draft-token counts, accepted-token counts,
and draft coverage when a drafter is loaded, including zero counts when
speculation did not run. Common MTP disable reasons include:

- `imc-hit` — target cache state was restored without compatible draft state
- `sync-error` — draft state could not be synchronized after target decoding,
  including media prefill or verification

DSpark fallback reasons include `unsupported-sampling` for unsupported sampling
controls and `unsupported-media` for media requests. `accepted-prefix-unavailable` means
the complete compatible sidecar prefix state is unavailable, including after
target-prefix cache reuse without a complete sidecar/Markov restore. In that
case target-only generation is intentional, not cached DSpark acceleration.
DFlash2 reports the same unsupported-sampling/media reasons. It also uses
`accepted-prefix-unavailable` when compatible accepted-prefix coverage cannot
be restored or synchronized. DFlash2's companion checkpoints are KV-only;
unlike DSpark, they do not require a Markov-state vector.
Zero or omitted draft counts must not be presented as evidence of acceleration.
When several fallback conditions apply, the reported reason can reflect the
first condition encountered rather than every incompatible feature.

Startup events under `draft-model`, `draft-model-mtp`,
`draft-model-mtp-separate`, `draft-model-mtp-shared`, `draft-model-dspark`, `draft-model-dflash2`, and
`speculation` show which source loaded or why drafting was skipped. See
[Chapter 15](https://www.kronkai.com/manual#chapter-15-observability) for logging and metrics configuration.

### 6.7 Limitations and Fallbacks

- **Classic separate drafts require one slot.** Set `nseq-max: 1` on the
  target entry.
- **Some sampling controls bypass classic speculation.** Requests using grammar,
  adaptive-p, DRY, frequency/presence penalties, a nondefault repeat penalty,
  or XTC run target-only. This restriction also applies to DSpark and DFlash2, with the
  visible reason `unsupported-sampling`; it does not apply to MTP.
- **Tokenizer compatibility remains the user's responsibility.** Kronk rejects
  unequal vocabulary sizes, but that check cannot establish identical token
  mappings or templates.
- **MTP at nonzero temperature is an approximation.** MTP proposals are greedy,
  while target verification uses the request's sampler and accepts exact token
  matches. Sampling parameters still shape output, but this does not provide
  strict speculative-sampling distribution equivalence.
- **MTP can fall back per request.** A synchronization or compatible-state
  problem disables MTP for the affected request while target-only generation
  continues. It does not make an incorrect draft token authoritative. A target
  rollback or restore failure is different: Kronk fails the affected request
  rather than continuing from ambiguous recurrent state.
- **IMC may restore target state without draft state.** Target-prefix reuse
  remains valid. Shared-target-KV MTP resumes from the restored target state.
  Own-KV MTP resumes only when Kronk can restore compatible draft state;
  if that state is absent or invalid, the request runs
  target-only rather than drafting from inconsistent state. Text System cache
  entries retain this paired state when it is valid. See
  [Chapter 5](https://www.kronkai.com/manual#chapter-5-message-caching).
- **DSpark resumes from paired IMC checkpoints.** Text session and System
  cache checkpoints retain the independent sidecar KV and the accepted-prefix
  Markov state alongside the target prefix. Exact repeats, appended turns, and
  compatible System-prefix reuse can continue drafting, including when a session
  moves to another execution slot. Restoring KV alone is not sufficient. Missing
  or incompatible companion state still runs target-only with
  `accepted-prefix-unavailable`; target cache reuse alone is not evidence that
  DSpark ran. Check `draft_tokens` and the fallback reason on each response.
- **DFlash2 supports paired checkpoints and resident continuation.** Compatible
  text prefixes can retain or restore independent companion KV alongside the
  target prefix. No auxiliary Markov vector is required. Missing or incompatible
  accepted-prefix state uses target-only generation rather than stale proposals.
  Native restore/recovery and cross-slot qualification remain separate from
  the demonstrated resident multi-turn runs.
- **DSpark and DFlash2 are text-only.** Media input, including cached media prefixes,
  visibly falls back to target-only execution. The target's image capability
  does not extend either sidecar's supported inputs.
- **MTP supports media input, including M-RoPE images.** Compatible draft state
  can also be retained for IMC reuse. Incompatible draft input widths or failed synchronization fall back to
  target-only execution for that request. Classic separate drafts still cannot
  reconstruct media prefixes. See
  [Chapter 11](https://www.kronkai.com/manual#chapter-11-multimodal-models).
- **Drafting consumes resources.** A classic draft loads another model and KV
  cache. MTP heads and companion assistants also require compute and memory.
  DSpark and DFlash2 also load a companion and retain accepted-prefix state.
  Hybrid recurrent targets retain current state plus rollback copies sized by
  the MTP draft ceiling. Automatic detection does not guarantee a performance
  improvement.

Implementation details for drafting, verification, state synchronization, and
hybrid-model rollback belong in
[Chapter 20](https://www.kronkai.com/manual#2066-speculative-decoding-and-mtp).
