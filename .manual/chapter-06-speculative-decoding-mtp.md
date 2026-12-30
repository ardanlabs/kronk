# Chapter 6: Speculative Decoding and MTP

## Table of Contents

- [6.1 Understanding Speculative Decoding](#61-understanding-speculative-decoding)
- [6.2 Choosing a Speculation Method](#62-choosing-a-speculation-method)
- [6.3 Automatic Selection and Model Compatibility](#63-automatic-selection-and-model-compatibility)
- [6.4 Configuring Speculative Decoding](#64-configuring-speculative-decoding)
- [6.5 Draft Size and Performance Trade-offs](#65-draft-size-and-performance-trade-offs)
- [6.6 Sampling, Media, and Message Caching](#66-sampling-media-and-message-caching)
- [6.7 Measuring Performance](#67-measuring-performance)
- [6.8 Limitations and Troubleshooting](#68-limitations-and-troubleshooting)

---

### 6.1 Understanding Speculative Decoding

Speculative decoding can speed up generation by letting a **drafter** suggest
several tokens at a time. The **target** is the model you asked to generate
the response. It decides which suggestions to accept. Your application still
sends its usual chat or Responses request to the target.

For example, suppose the prompt ends with “The capital of France is”.
The drafter suggests four more words, and the target agrees with the first
three. The example uses words for clarity. A word can span several tokens.

```diagram
Drafter suggests     Paris    and    it    has
                       │       │      │      │
Target accepts         ✓       ✓      ✓      ✗
                                             │
Target supplies                             is

Response so far      The capital of France is Paris and it is
```

The target can reject the first suggestion or accept several in a row.
If it accepts them all, it can supply another token. Stop conditions and
output limits still apply, even partway through a group of suggestions.

Drafting costs time and memory. It helps when the work saved by accepting
suggestions outweighs the cost of making and checking them. Start with
`auto`, then compare it with `disabled` on your own workload before deciding
whether to keep it enabled.

### 6.2 Choosing a Speculation Method

Kronk supports four methods. A **companion** is an additional file designed
for a particular target. Multi-Token Prediction (MTP) can use either a
prediction head included in the target GGUF or a matching companion.

| Method  | What you need                                | Concurrent requests | Media drafting       | Default `ndraft` |
| ------- | -------------------------------------------- | ------------------- | -------------------- | ---------------- |
| Classic | A separate, tokenizer-compatible draft model | One slot            | No                   | 5                |
| MTP     | A supported embedded head or MTP companion   | Multiple slots      | On compatible models | 3                |
| DFlash2 | A matching DFlash2 companion                 | Multiple slots      | No                   | 3                |
| DSpark  | A matching DSpark companion                  | Multiple slots      | No                   | 3                |

If your catalog entry already provides a compatible drafter, try it first.
For a workload that includes images or audio, MTP is the only method that
can also draft on media requests. DFlash2 and DSpark support text requests
on compatible targets, but their companions are not interchangeable.

Consider classic drafting when the target has no suitable built-in or
companion option and you can dedicate the model to one execution slot.
Choose a draft that costs substantially less to run than the target.
Both models must use the same tokenizer and token IDs. Kronk rejects
different vocabulary sizes, but equal sizes or similar model names alone
do not establish compatibility.

All four methods require additional resources. A classic draft loads another
model and its context. Even an embedded MTP head needs memory and compute.
If concurrent throughput matters, compare the number of requests completed
per minute as well as the speed of a single response.

### 6.3 Automatic Selection and Model Compatibility

The model-level `speculation` setting controls which method Kronk selects
when it loads the target. Only one drafter can be active for a loaded model.

| `speculation`    | Behavior at model load                                                                                                                                        |
| ---------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `auto` (default) | Prefer a configured classic draft, then companion MTP, embedded MTP, and finally the selected DFlash2 or DSpark companion. Otherwise run the target alone. |
| `disabled`       | Run the target alone, even when draft files remain installed.                                                                                                 |
| `classic`        | Require a separate draft specified by `draft-model.model-id` and `nseq-max: 1`.                                                                               |
| `mtp`            | Require a compatible MTP companion or embedded head.                                                                                                          |
| `dflash2`        | Require a compatible DFlash2 companion.                                                                                                                       |
| `dspark`         | Require a compatible DSpark companion.                                                                                                                        |

When both DFlash2 and DSpark match and the catalog has not selected one,
Kronk prefers DFlash2. Set `speculation: dspark` to use an installed DSpark
companion instead.

**Requiring a method makes a missing or incompatible drafter a model-load
error.** Do not supply a classic `draft-model.model-id` when requiring MTP,
DFlash2, or DSpark. Automatic selection can skip an unsupported method, but
errors loading an already selected drafter can still prevent the model from
loading. A successful load does not guarantee drafting on every request.

#### MTP compatibility

Check the exact downloaded GGUF and the installed llama.cpp library. Some
files retain MTP metadata even though the publisher removed the prediction
weights. Neither an MTP filename nor a larger `ndraft` supplies missing
weights. If the library lacks MTP support, `auto` can run the target alone;
`speculation: mtp` fails to load it.

`ndraft` limits proposed tokens per round. Supported Qwen, NemoChonk, and Nemotron
models reuse one MTP block for every proposal, so `ndraft: 3` does not
require three blocks. A Gemma4 assistant runs all its layers for each proposal.

| Target                                     | What to look for                                                                                                    |
| ------------------------------------------ | ------------------------------------------------------------------------------------------------------------------- |
| Qwen3.5 and Qwen3.6                        | A GGUF that retains the supported embedded MTP head.                                                                |
| Qwen3.8-27B                                | A compatible companion, available under `MTP/` in supported repositories.                                           |
| Qwen3.8 Flash Next (`qwen4exp`)            | An embedded head or self-contained MTP companion. Companions that depend on shared target tensors are incompatible. |
| Gemma4                                     | The matching model-specific MTP assistant.                                                                          |
| NVIDIA Nemotron 3 Super (`nemotron_h_moe`) | Embedded MTP. Separate Nemotron MTPv2 companions and Nemotron Puzzle MTP are unsupported.                           |
| NemoChonk Nano (`nemochonk`)               | Separate MTP companion only. For Nano 95B A7B Preview MXFP4, use `mtp-NemoChonk-Nano-95B-A7B-Preview-MXFP4.gguf`. |
| GLM5 Next                                  | Runs target-only in `auto` without another drafter. Requiring `mtp` fails.                                          |

On a fresh Hugging Face pull, Kronk can discover an MTP companion at the
repository root or under `MTP/`. If it confirms a supported embedded head,
it skips the automatically discovered MTP companion. An explicit catalog
selection or pull override still requests the companion. This does not
remove existing downloads. When both are available at load time, `auto`
prefers the selected compatible companion over the embedded head.

#### DFlash2 compatibility

Use a DFlash2 companion trained for the exact target model and version.
Kronk accepts text generation models that expose the layer inputs the
companion needs. The embedding widths and token IDs must match. A file
named `dflash-` can also be an older DFlash variant, which is incompatible.

For example, `unsloth/Muse-Glimmer-1.5-30B-Q8_0` pairs with
`dflash/dflash-Muse-Glimmer-1.5-30B-Q8_0.gguf` in the same repository.
Use `speculation: dflash2` to require the companion at load time. With
`auto`, Kronk can skip an incompatible companion and run the target alone.

#### Inkling-2-Mini companions

The shipped catalog selects the BF16 DFlash2 companion from
`maternion/Inkling-2-Mini-DFlash2-GGUF` for both `ggml-org/Inkling-2-Mini-Q8_0`
and `unsloth/Inkling-2-Mini-UD-Q8_K_XL`. The installed companion filename
follows the target name, but the companion remains BF16 for both targets.
Both combinations have been exercised on Metal. Do not assume the same
results on other backends or with other DFlash-family files.

DSpark has been validated on CPU and Metal with `Inkling-2-Mini-Q8_0.gguf`
from `ggml-org/Inkling-2-Mini-GGUF` and `dspark-Inkling-2-Mini-Q8_0.gguf`.
That pairing does not establish compatibility with other quantizations,
CUDA, or Vulkan. Select the DSpark companion explicitly instead of relying
on the catalog's DFlash2 selection.

For DFlash2 and DSpark, `device_rows[true]` at load time means the companion
reads features directly from the target's backend. If it needs a different layer order or
cannot read that buffer, Kronk copies features through host memory instead.
`device_rows[false]` still allows drafting. To compare the two paths, start
the server with `LLAMA_DFLASH_DEV=0` to force host copies. Unset it and
restart the server to restore automatic selection.

DFlash2 and DSpark each need their own KV cache. With the default `ndraft: 3`,
DFlash2 reserves up to four output rows per slot: the current token and three
proposals. DSpark uses the companion's trained block size instead. The logical
batch size limits the total number of output rows.

Lowering `ndraft` can reduce DFlash2's memory estimate for logits and proposal
selection. Small microbatches that fit a trained block per slot still need
space for every row after rounding up to equal slot sizes. Attention and
feature buffers still scale with the microbatch. Kronk counts target feature
storage once on unified memory and keeps an allowance for host fallback.

### 6.4 Configuring Speculative Decoding

Set `speculation` and `draft-model` under the **target model ID** in
`~/.kronk/models/model_config.yaml`. Replace placeholder IDs with installed
IDs from `kronk model list`. Each YAML example below is a separate
configuration. If you already have a file, edit the matching entry under
`models` and restart the server. These settings do not belong in a chat
request. See [Chapter 3](https://www.kronkai.com/manual#chapter-3-model-configuration)
for the complete file format.

#### Use automatic selection or require MTP

For a supported embedded head or catalog-provided companion, start without
a `speculation` or `draft-model` setting. To keep automatic selection but
raise the proposal limit to six, supply only `ndraft`:

```yaml
version: 2
models:
  some-provider/target-model:
    draft-model:
      ndraft: 6
```

This changes the ceiling for MTP, DFlash2, or DSpark, whichever Kronk
selects. It has no effect if the target runs alone. To require MTP and use
its default proposal count instead:

```yaml
version: 2
models:
  some-provider/target-model:
    speculation: mtp
```

#### Select a classic draft

Download both models first. Adding `model-id` selects a classic draft in
`auto` mode. It also limits the target to one slot. The following example
makes that choice explicit:

```yaml
version: 2
models:
  some-provider/target-model:
    speculation: classic
    nseq-max: 1
    draft-model:
      model-id: some-provider/compatible-draft-model
      ndraft: 5
```

#### Download and require DFlash2

With the server stopped, pull the catalog target, its projector, and the
matching DFlash2 companion into the local model store:

```shell
kronk model pull ggml-org/Inkling-2-Mini-Q8_0 --local
```

Omit `--local` to pull through a running server. The catalog installs
`Inkling-2-Mini-DFlash2-Draft-BF16.gguf` as `dflash2-Inkling-2-Mini-Q8_0.gguf`.
The default `auto` setting uses the compatible companion with up to three
proposals. To require DFlash2 and request up to five:

```yaml
version: 2
models:
  ggml-org/Inkling-2-Mini-Q8_0:
    speculation: dflash2
    draft-model:
      ndraft: 5
```

#### Select DSpark instead

Changing `speculation` alone cannot turn a DFlash2 file into a DSpark
companion. To select DSpark at download time, supply both the companion
method and its URL:

```shell
kronk model pull ggml-org/Inkling-2-Mini-Q8_0 --local \
  --draft-method dspark \
  --draft https://huggingface.co/unsloth/Inkling-2-Mini-GGUF/resolve/main/dspark-Inkling-2-Mini-Q8_0.gguf
```

Require the matching method in the target entry:

```yaml
version: 2
models:
  ggml-org/Inkling-2-Mini-Q8_0:
    speculation: dspark
```

See [Chapter 8 §8.6](https://www.kronkai.com/manual#86-catalog-operations)
for catalog selection and companion overrides.

#### Run the target alone

Keep the same downloaded files and set `speculation: disabled` for a
baseline. Preserve any unrelated model settings in your existing entry.

```yaml
version: 2
models:
  ggml-org/Inkling-2-Mini-Q8_0:
    speculation: disabled
```

### 6.5 Draft Size and Performance Trade-offs

`ndraft` sets the maximum number of suggestions the drafter can make at a
time. A larger value can help when the target frequently accepts several
suggestions in a row. It can also waste work and increase memory use when
the target often rejects the first few suggestions.

| `ndraft`       | Classic separate model | MTP, DFlash2, or DSpark count-only override    |
| -------------- | ---------------------- | ---------------------------------------------- |
| Omitted or `0` | 5                      | 3                                              |
| Positive       | Requested ceiling      | Requested ceiling, subject to companion limits |
| Negative       | Uses the default of 5  | Rejected when drafting is enabled              |

**Use `speculation: disabled` to turn drafting off.** A zero count selects
the default. DFlash2 and DSpark also cap the count at the companion's
trained limit. For example, requesting ten proposals from a companion
trained for seven still allows at most seven. Remaining context, output
limits, and batch capacity can reduce the actual count further.

Classic drafting adapts within a request. When acceptance drops, Kronk can
reduce the count or temporarily stop drafting. It periodically tries again
and starts each new request with independent acceptance history. MTP,
DFlash2, and DSpark do not automatically tune the ceiling based on acceptance.

Try different values on representative tasks. A count that works well for
source code may perform poorly for prose or structured output. Keep the
change only if the workload gets faster within your memory budget.

### 6.6 Sampling, Media, and Message Caching

Classic, DFlash2, and DSpark requests run target-only when they use grammar
constraints, Adaptive-P, DRY, XTC, nonzero frequency or presence penalties,
or a `repeat_penalty` other than `1.0`. Check the model's sampling defaults
as well as the request. DFlash2 and DSpark support greedy text
(`temperature: 0`) and positive temperatures with `top_k`, `top_p`,
`min_p`, and token suppression.

MTP does not have those same sampling restrictions. At positive temperatures,
the target still uses the request's sampling settings, but MTP does not
guarantee the same output distribution as target-only sampling. A fixed
`seed` does not guarantee identical output across speculation methods,
batch sizes, or backends. See [Chapter 10](https://www.kronkai.com/manual#chapter-10-request-parameters)
for sampling and repeatability.

Classic, DFlash2, and DSpark do not draft on media requests, even when the
target supports images or the media was cached. Compatible MTP models can
draft on media requests. If MTP cannot continue with the supplied media,
the target can still generate the response. See
[Chapter 11](https://www.kronkai.com/manual#chapter-11-multimodal-models).

**Prompt reuse and drafting are independent benefits.** A follow-up can
reuse conversation history and continue drafting, or reuse the prompt
while generating the answer with the target alone. Check `cached_tokens`
under `usage.prompt_tokens_details` for prompt reuse and `usage.draft_tokens`
for drafting. See [Chapter 5](https://www.kronkai.com/manual#chapter-5-message-caching)
for cache controls and read-only branches.

### 6.7 Measuring Performance

With the server running, send this text request using the same Inkling
target for both the baseline and the enabled method. Add
`-H "Authorization: Bearer $KRONK_TOKEN"` if inference requires authentication.

```shell
curl -sS http://localhost:11435/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "ggml-org/Inkling-2-Mini-Q8_0",
    "messages": [{"role": "user", "content": "Explain why the sky is blue and how sunsets change its color."}],
    "temperature": 0.7,
    "top_k": 20,
    "top_p": 0.95,
    "min_p": 0.0,
    "repeat_penalty": 1.0,
    "frequency_penalty": 0.0,
    "presence_penalty": 0.0,
    "imc_ignore": true,
    "seed": 42,
    "max_tokens": 256,
    "stream": false
  }'
```

Chat Completions and SDK chat report draft statistics in `usage`. For
streaming Chat Completions, set `stream_options.include_usage` to `true`.
The Responses API does not include these draft statistics. Here is an
illustrative excerpt, not a measured result from the command above:

```json
{
  "usage": {
    "completion_tokens": 200,
    "draft_tokens": 150,
    "draft_accepted_tokens": 120,
    "draft_acceptance_rate": 0.8,
    "draft_coverage": 0.9,
    "tokens_per_second": 85.2,
    "time_to_first_token_ms": 340
  }
}
```

**Acceptance** measures how often the target accepted a suggestion: 120 of
150 proposals, or 80%. **Coverage** measures how much output came from
rounds that used drafting: 180 of 200 output positions, or 90%. Coverage
includes tokens the target supplied during those rounds. High acceptance
with low coverage means drafting affected little of the answer.

For requests with DFlash2 draft tokens, the `slot-finished` log reports
`dflash2_rounds` and cumulative generation times, excluding prompt prefill.
`dflash2_proposal` excludes the time spent choosing tokens (`dflash2_selector`).
`dflash2_verify`, `dflash2_injection`, and `dflash2_rollback` measure checking
proposals, updating the companion with accepted rows, and rolling back the
target. Both `dflash2_target_decode` and `dflash2_injection` include time
spent on shared batches. Adding them across slots can count the same work twice.

When several slots contribute accepted rows, `dflash2_batched_injections`
counts the shared injections that included this request, and
`dflash2_batched_injection_rows` counts its rows, including the current token.
Sum `dflash2_injection_decodes_saved` across requests to count avoided
submissions. For example, four slots sharing one injection save three submissions.

Zero-valued draft fields can be absent. A positive `draft_tokens` count
shows that drafting ran, but only a comparison can show whether it helped.

1. Run with `speculation: disabled`. Warm the loaded model before timing it.
2. Repeat a representative mix of prompts at the expected concurrency.
   Record generation speed, first-token and total latency, throughput, and memory.
3. Enable the method, restart the server, warm the model again, and repeat
   with the same hardware, target, context window, slot count, and sampling settings.
4. Use `imc_ignore: true` in both runs to isolate generation. If users depend
   on cached conversations, also compare equivalent multi-turn requests with
   normal caching enabled.

For example, these **illustrative numbers** show why response length matters:

| Measurement         | Disabled    | Enabled       |
| ------------------- | ----------- | ------------- |
| Generation speed    | 70 tokens/s | 85.2 tokens/s |
| Time to first token | 300 ms      | 340 ms        |
| Draft acceptance    | N/A         | 80%           |
| Draft coverage      | N/A         | 90%           |

Generation is about 22% faster, but the first token arrives 40 ms later.
A long answer can benefit while a short reply may finish sooner with
drafting disabled. Compare total response time for the tasks users run.

### 6.8 Limitations and Troubleshooting

Check startup logs to see which method loaded. Then inspect each request's
draft counts and `usage.draft_disable_reason` when present. A reason can
describe the first problem encountered even if several restrictions apply.

| Symptom or reason                          | What to check                                                                                                                                                                      |
| ------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Required method fails to load              | Verify the exact target, companion, installed libraries, and method. Remove conflicting classic `model-id` settings.                                                               |
| Classic draft rejected with multiple slots | Set `nseq-max: 1` or choose a compatible multi-slot method.                                                                                                                        |
| No draft tokens                            | Check whether `auto` found a drafter, whether the response was very short, and whether sampling or media prevented drafting. Classic can skip drafting without an explicit reason. |
| `unsupported-sampling`                     | Check the effective sampling settings against the DFlash2 and DSpark restrictions in §6.6.                                                                                         |
| `unsupported-media`                        | DFlash2 or DSpark received media. Try a text-only request.                                                                                                                         |
| `imc-hit`                                  | MTP could not resume from the cached history. The target can still reuse the prompt.                                                                                               |
| `accepted-prefix-unavailable`              | DFlash2 or DSpark could not continue from the available history. Compare with an uncached request.                                                                                 |
| `sync-error`                               | MTP could not continue reliably. Check the completion logs for the affected request.                                                                                               |
| High acceptance but little speedup         | Check coverage, try a smaller `ndraft`, and compare throughput with the target alone.                                                                                              |
| Fast generation but slow responses         | Compare prompt length, cache reuse, and waiting time using [Chapter 4](https://www.kronkai.com/manual#chapter-4-batch-processing).                                                 |
| Memory pressure after enabling drafting    | Compare memory with `disabled`, reduce the proposal ceiling, or choose a smaller compatible drafter.                                                                               |

When only the drafter becomes unavailable, Kronk can continue with the
target alone for that request. If the target itself cannot safely resume,
Kronk fails the request. See [Chapter 15](https://www.kronkai.com/manual#chapter-15-observability)
for logging and metrics configuration.

---
