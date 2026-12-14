# Chapter 7: YaRN Extended Context

## Table of Contents

- [7.1 Understanding Extended Context](#71-understanding-extended-context)
- [7.2 When to Use YaRN](#72-when-to-use-yarn)
- [7.3 Choosing a Scaling Factor](#73-choosing-a-scaling-factor)
- [7.4 Configuring YaRN](#74-configuring-yarn)
- [7.5 Native and Extended Context Variants](#75-native-and-extended-context-variants)
- [7.6 Memory and Context Budgeting](#76-memory-and-context-budgeting)
- [7.7 Validating Quality and Troubleshooting](#77-validating-quality-and-troubleshooting)

---

### 7.1 Understanding Extended Context

Increasing `context-window` gives a request more room for input and output.
It does not guarantee that the model can recall a fact near the beginning of
a long document or connect it to a fact near the end.

| Term               | Meaning                                                                                  |
| ------------------ | ---------------------------------------------------------------------------------------- |
| Native context     | The length the model supports without additional scaling.                                |
| Configured context | The token capacity Kronk makes available to each request through `context-window`.       |
| Extended context   | A length beyond the native context that a model can use with a supported scaling method. |

Models that use Rotary Position Embeddings (RoPE) rely on position information
to interpret a sequence. YaRN is a RoPE scaling method that helps supported
models interpret positions beyond their native context. **YaRN does not
increase `context-window`, and increasing `context-window` does not enable
YaRN.** Choose the capacity and scaling method together.

### 7.2 When to Use YaRN

Count the formatted prompt and the output you need. If they fit within the
native context, start with the model's defaults. If they exceed it, check
the documentation for the exact model and downloaded GGUF before choosing
a larger window.

- If the GGUF already specifies the recommended scaling, configure the
  required window and leave the scaling overrides out.
- If the provider recommends explicit YaRN settings, choose the smallest
  supported extension that covers the request and fits in memory.
- If the provider does not document a suitable extension, shorten the input
  or choose a model with a longer native context. RoPE support alone does
  not establish YaRN compatibility.

Kronk uses static YaRN. The configured scale applies even to short prompts
and can reduce their quality. If only some requests need extended context,
consider separate [model variants](#75-native-and-extended-context-variants).

### 7.3 Choosing a Scaling Factor

The [Qwen3-8B model documentation](https://huggingface.co/Qwen/Qwen3-8B#processing-long-texts)
identifies 32,768 tokens as the native context and reports validation up to
131,072 tokens with YaRN. Use 32,768 as the original context for this model,
even if its configuration lists a higher maximum length.

Kronk takes the **reciprocal** of the provider's extension factor as
`rope-freq-scale`. For a factor of 4, enter 1 ÷ 4 = `0.25`, not `4`.
Kronk does not calculate this value from `context-window`.

| Qwen3-8B context | Extension factor | `rope-freq-scale` | `yarn-orig-ctx` |
| ---------------- | ---------------- | ----------------- | --------------- |
| 32,768 tokens    | Native           | Omit              | Omit            |
| 65,536 tokens    | 2×               | `0.5`             | `32768`         |
| 131,072 tokens   | 4×               | `0.25`            | `32768`         |

For a workload that fits in 65,536 tokens, try 2× before 4×. Keep
`yarn-orig-ctx` at the original length in both cases. The arithmetic converts
a supported factor into a setting. It cannot tell you which factors work
for a different model.

### 7.4 Configuring YaRN

Run `kronk model list` and replace `owner/Qwen3-8B-GGUF` with the installed
Qwen3-8B model ID. Choose one example below for `~/.kronk/models/model_config.yaml`.
If the file already exists, update the matching entry under `models` and
preserve the other entries. Restart the server after editing the file.

For a 2× extension to 65,536 tokens:

```yaml
version: 2
models:
  owner/Qwen3-8B-GGUF:
    context-window: 65536
    rope-scaling-type: yarn
    rope-freq-scale: 0.5
    yarn-orig-ctx: 32768
```

For a 4× extension to 131,072 tokens:

```yaml
version: 2
models:
  owner/Qwen3-8B-GGUF:
    context-window: 131072
    rope-scaling-type: yarn
    rope-freq-scale: 0.25
    yarn-orig-ctx: 32768
```

#### Scaling methods and overrides

Prefer the named `rope-scaling-type` values in configuration files.
Kronk also accepts numeric aliases.

| Method           | Alias | Behavior                                                     |
| ---------------- | ----- | ------------------------------------------------------------ |
| `none` (default) | `0`   | Leave the model's scaling method unchanged.                  |
| `linear`         | `1`   | Request linear RoPE scaling when the provider recommends it. |
| `yarn`           | `2`   | Request YaRN scaling.                                        |

**`none` does not force scaling off.** It preserves the method specified by
the GGUF and does not cancel separate numeric overrides. To return to the
model's defaults, remove `rope-scaling-type` and all explicit `rope-freq-*`
and `yarn-*` settings. Restore the desired `context-window` separately.

Omitting a numeric override or setting it to YAML `null` leaves the model
or runtime default in place. An explicit number, including zero, supplies
an override. Use the advanced settings only when the provider specifies them.

| Setting                            | What it controls                                                                           |
| ---------------------------------- | ------------------------------------------------------------------------------------------ |
| `rope-freq-scale`                  | Frequency multiplier for the chosen extension factor.                                      |
| `yarn-orig-ctx`                    | Original context length in tokens, before extension.                                       |
| `rope-freq-base`                   | Model-specific base frequency for RoPE.                                                    |
| `yarn-ext-factor`                  | Balance between interpolation and extrapolation. This is not the context extension factor. |
| `yarn-attn-factor`                 | Strength of YaRN's attention adjustment.                                                   |
| `yarn-beta-fast`, `yarn-beta-slow` | Model-specific limits for YaRN's frequency adjustment.                                     |

### 7.5 Native and Extended Context Variants

If most requests are short, keep the base model at its native context and
add a `/LONG` variant for long documents. This example assumes the GGUF
uses native scaling by default.

```yaml
version: 2
models:
  owner/Qwen3-8B-GGUF:
    context-window: 32768
    nseq-max: 2

  owner/Qwen3-8B-GGUF/LONG:
    context-window: 131072
    nseq-max: 1
    rope-scaling-type: yarn
    rope-freq-scale: 0.25
    yarn-orig-ctx: 32768
```

After restarting the server, select the configuration with the request's
`model` field. Send `owner/Qwen3-8B-GGUF` for ordinary conversations or
`owner/Qwen3-8B-GGUF/LONG` for the larger window, substituting your installed
ID in both names. Kronk does not switch variants based on prompt length.

The variants share downloaded files but have independent settings. `/LONG`
does not inherit settings from the base entry. If both load at once, budget
memory for two loaded models. Do not count on reusing cached conversation
history when switching variants. See [Chapter 3](https://www.kronkai.com/manual#chapter-3-model-configuration)
for model IDs and variants.

### 7.6 Memory and Context Budgeting

#### Reserve room for the answer

For example, a request with a 65,536-token window and 60,000 tokens of
formatted input has at most 5,536 tokens left for generation.

| Part of the request                                     | Tokens |
| ------------------------------------------------------- | -----: |
| System instructions, tools, and template formatting     |  2,000 |
| Conversation history                                    |  8,000 |
| Document                                                | 50,000 |
| Remaining capacity for reasoning and the visible answer |  5,536 |

Include any media in the input budget. [Cached prompt tokens](https://www.kronkai.com/manual#chapter-5-message-caching)
still count, and reasoning tokens use part of the remaining output budget.
Raising the request's output limit cannot extend the window.

#### Budget memory for all execution slots

Each generation slot has the full per-request context limit. Aggregate
context capacity is `context-window × nseq-max` in both shared and
partitioned KV-cache modes.

| `context-window` | `nseq-max` | Aggregate token capacity |
| ---------------- | ---------- | -----------------------: |
| 32,768           | 1          |                   32,768 |
| 32,768           | 4          |                  131,072 |
| 65,536           | 2          |                  131,072 |
| 131,072          | 1          |                  131,072 |
| 131,072          | 4          |                  524,288 |

Four 32,768-token slots cannot serve one 131,072-token request. Equal
aggregate token counts also do not guarantee equal memory use. Use the
BUI's **Apps → VRAM Calculator** to estimate memory for your model, cache
types, and concurrency, then check actual use under load.

Automatic tuning preserves explicit positive `context-window` and `nseq-max`
values even when the estimate exceeds available memory. If the model does
not fit, reduce the window or slot count, or try a supported quantized KV
cache. Setting `offload-kqv: false` keeps the cache on the CPU and can free
discrete GPU memory at a performance cost. On unified-memory systems the
cache still consumes the same shared physical memory budget. See
[Chapter 3 §3.6](https://www.kronkai.com/manual#36-memory-planning-and-quantization)
and [Chapter 4](https://www.kronkai.com/manual#chapter-4-batch-processing).

### 7.7 Validating Quality and Troubleshooting

Loading the model confirms that the configuration can run. Check whether
the model can use the extra context on a task with known answers.

1. Start with a document that fits the native window. Put a distinct fact
   near the beginning, middle, and end. For example, put a project code at
   the start, the corresponding team in the middle, and its deadline at the end.
2. Ask for each fact separately, then ask which team owns the project code
   and when its work is due. Record accuracy and response times.
3. Repeat the same short test with YaRN enabled. Keep the GGUF, sampling
   settings, and cache conditions the same so you can spot regressions.
4. Add representative material until the document approaches the intended
   length, leaving room for the answer. Repeat the questions with the facts
   at different positions, including near the limits of the extended window.
5. Compare accuracy, time to first token, generation speed, and memory use
   at each supported scale. Keep the smallest extension that meets your needs.

| Symptom                                             | What to check                                                                                                               |
| --------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| The model misses facts near the beginning           | Verify `yarn-orig-ctx` and the reciprocal scale. Try a smaller supported extension or a model with a longer native context. |
| Short answers become less reliable                  | Compare the same prompts on the native variant. Static YaRN also affects short requests.                                    |
| The model fails to load after increasing the window | Check available memory, `nseq-max`, cache types, and whether both variants are loaded.                                      |
| Requests still exceed the context limit             | Check the requested variant and budget for the complete formatted input, reasoning, and answer.                             |
| The first token takes longer to arrive              | Compare prompt length, cache reuse, and waiting time under the same load.                                                   |
| `none` does not restore previous behavior           | Check GGUF scaling metadata and remove any remaining numeric overrides.                                                     |
| A configuration change has no effect                | Verify the request's full model ID, the active configuration file, and that you restarted the server.                       |

---
