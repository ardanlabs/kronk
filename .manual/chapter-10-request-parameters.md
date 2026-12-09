# Chapter 10: Request Parameters

## Table of Contents

- [10.1 Scope and Defaults](#101-scope-and-defaults)
- [10.2 Core Sampling](#102-core-sampling)
- [10.3 Repetition Control](#103-repetition-control)
- [10.4 Advanced Sampling](#104-advanced-sampling)
- [10.5 Generation and Reasoning](#105-generation-and-reasoning)
- [10.6 Structured Output](#106-structured-output)
- [10.7 Token Log Probabilities](#107-token-log-probabilities)
- [10.8 Cache Control](#108-cache-control)

---

This chapter covers generation parameters used by Chat Completions and the Go
SDK. Other API formats expose compatible subsets or translate their own field
names into these parameters. See [Chapter 9](https://www.kronkai.com/manual#chapter-9-api-endpoints) for
endpoint-specific request formats and streaming behavior.

## 10.1 Scope and Defaults

The defaults below are Kronk's baseline values. When present, a model's GGUF
sampling recommendations take precedence over those baselines. A model
configuration can provide different sampling defaults, and a request can
override them. The precedence order is request, model configuration, GGUF
recommendation, then Kronk baseline. See
[Chapter 3 §3.7](https://www.kronkai.com/manual#37-advanced-features)
for per-model `sampling-parameters`.

This precedence has zero-value exceptions. Some zero-valued model configuration
fields are treated as unset and fall back to GGUF recommendations or Kronk
baselines. Explicit request zeros work for controls such as `temperature`,
`top_k`, and `min_p`, but `dry_multiplier: 0` and `xtc_probability: 0` currently
fall back to the resolved model default rather than disabling an enabled sampler.

GGUF recommendations are used when present for `temperature`, `top_k`,
`top_p`, `min_p`, `repeat_last_n`, `xtc_probability`, and `xtc_threshold`.
Malformed or absent metadata falls back to Kronk's baseline. Model
configuration and explicit request values take precedence subject to the
zero-value exceptions above.

JSON requests use `number`, `integer`, `boolean`, and `string` values. The Go
SDK accepts the corresponding Go values in `model.D`.

Avoid changing several samplers at once. Start with the model's defaults,
change one parameter, and evaluate the result against representative prompts.
Parameters that improve creative prose can reduce the reliability of JSON and
tool calls.

## 10.2 Core Sampling

These parameters control how Kronk selects the next token:

| JSON key      | Type      | Baseline | Behavior |
| ------------- | --------- | -------- | -------- |
| `temperature` | number    | `1.0`    | Rescales token probabilities. Higher values generally increase variation. |
| `top_k`       | integer   | `20`     | Keeps only the K most probable candidates. |
| `top_p`       | number    | `0.95`   | Keeps the smallest candidate set whose cumulative probability reaches P. |
| `min_p`       | number    | `0.0`    | Removes candidates below `min_p × probability_of_most_likely_token`; `0` disables it. |
| `seed`        | integer   | random    | Initializes sampling randomness; values from `0` through `4294967295` request repeatable sampling. |

Explicit request values override model-specific sampling defaults, including
`top_p: 1`, which disables nucleus filtering. When `temperature`, `top_k`, or
`top_p` is omitted, Kronk uses the configured value, GGUF recommendation, or
baseline default in that order. Set `temperature: 0` explicitly to request
greedy generation. Set `top_k: 0` to disable top-k filtering.

When `seed` is omitted, Kronk uses the model's configured `sampling-parameters.seed`
default, or generates a random master seed when no default is configured. A matched
Incremental Message Cache session retains that master seed across conversation turns.
Resetting or reassigning the session clears it so the next conversation receives a new
random seed. Requests without a matched session continue to receive a new random seed.
An explicit request seed, including `seed: 0`, overrides the configured or retained seed
and becomes the session's retained seed. Seeded requests do not consume one
another's sampling randomness.
Repeatability requires the same Kronk and native-library builds, model files,
request, sampling settings, backend and devices, speculative mode, and
equivalent batching conditions. It is not guaranteed across software versions,
backends, quantizations, sampler changes, or different batching schedules.

## 10.3 Repetition Control

Kronk supports both token penalties and DRY n-gram penalties:

| JSON key             | Type    | Baseline | Behavior |
| -------------------- | ------- | -------- | -------- |
| `repeat_penalty`     | number  | `1.0`    | Multiplies penalties for tokens seen in the recent window; `1.0` disables it. |
| `repeat_last_n`      | integer | `64`     | Number of recent tokens considered by repetition penalties; `0` disables them and `-1` uses the full context. |
| `frequency_penalty`  | number  | `0.0`    | Penalizes tokens in proportion to how often they appeared. |
| `presence_penalty`   | number  | `0.0`    | Applies a flat penalty to tokens that appeared at least once. |
| `dry_multiplier`     | number  | `0.0`    | Enables DRY and controls its strength. Baseline disabled; see the zero-value caveat in §10.1. |
| `dry_base`           | number  | `1.75`   | Exponential penalty growth for longer repeated sequences. |
| `dry_allowed_length` | integer | `2`      | Minimum repeated sequence length before DRY applies. |
| `dry_penalty_last_n` | integer | `-1`     | Recent-token window for DRY; `0` disables it and `-1` uses the full context. |

The repetition and DRY samplers are disabled by default because penalties can
also suppress structural tokens needed by tool-call and JSON formats. Enable
them only after testing the selected model and template.

## 10.4 Advanced Sampling

XTC probabilistically removes likely candidates to increase diversity:

| JSON key         | Type    | Baseline | Behavior |
| ---------------- | ------- | -------- | -------- |
| `xtc_probability` | number  | `0.0`    | Probability that XTC runs for a token. Baseline disabled; see the zero-value caveat in §10.1. |
| `xtc_threshold`   | number  | `0.1`    | Probability threshold used when culling candidates. |
| `xtc_min_keep`    | integer | `1`      | Minimum candidates retained by XTC. |

Adaptive-P dynamically adjusts a probability threshold as generation
continues:

| JSON key           | Type   | Baseline | Behavior |
| ------------------ | ------ | -------- | -------- |
| `adaptive_p_target` | number | `0.0`    | Target probability; values above `0` enable Adaptive-P. |
| `adaptive_p_decay`  | number | `0.0`    | Controls how quickly the adaptive state changes. |

These samplers are specialized controls. Leave them disabled unless you can
measure an improvement for a specific workload.

## 10.5 Generation and Reasoning

| JSON key           | Type    | Baseline | Behavior |
| ------------------ | ------- | -------- | -------- |
| `max_tokens`       | integer | model-dependent | Legacy/common maximum output-token field. |
| `max_completion_tokens` | integer | model-dependent | Chat Completions output limit; takes precedence over `max_tokens`. |
| `max_output_tokens` | integer | model-dependent | Responses API output limit; takes precedence over `max_tokens`. |
| `enable_thinking`  | boolean | `true`   | Requests thinking from models and templates that support it. |
| `reasoning_effort` | string  | template default | Requests a model-specific reasoning level, commonly `none`, `minimal`, `low`, `medium`, `high`, or `xhigh`. |

If neither the request nor model configuration supplies a positive output
limit, Kronk uses the model's configured context window. The actual output can
be shorter because the prompt and generated text share that window, the model
can stop naturally, or another limit can end generation. See Chapter 9 for the
limit and termination fields returned by each API format.

Reasoning controls are model- and template-dependent. Kronk accepts any string
for `reasoning_effort` so newer templates can add levels without requiring a
server change. Unsupported models may ignore the value, a parser can normalize
it, and a strict template can reject values it does not support.

When `reasoning_effort` is omitted from both the request and model
configuration, Kronk leaves it undefined so the selected chat template can
apply its native default.

The Kimi K3/K3.1 template uses native `thinking` and `thinking_effort` variables.
Pass them through `chat_template_kwargs`, for example
`{"thinking": true, "thinking_effort": "high"}`. Supported native efforts are
`low`, `high`, and `max`; the template defaults to thinking enabled and effort
`max`. Set `chat_template_kwargs: {"thinking": false}` to disable thinking,
including for grammar- or JSON-constrained output. These values can also be
set as model-level `chat-template-kwargs` defaults; request kwargs override
those defaults. Kronk does not translate `enable_thinking` or `reasoning_effort`
into these model-specific variables.

## 10.6 Structured Output

Kronk can convert JSON Schema to a GBNF grammar and constrain emitted tokens.
For OpenAI-compatible clients, prefer `response_format`:

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "messages": [
    {"role": "user", "content": "Return a language and its year of creation."}
  ],
  "response_format": {
    "type": "json_schema",
    "json_schema": {
      "name": "language",
      "schema": {
        "type": "object",
        "properties": {
          "name": {"type": "string"},
          "year": {"type": "integer"}
        },
        "required": ["name", "year"]
      }
    }
  }
}
```

Supported `response_format.type` values are `text`, `json_object`, and
`json_schema`. Kronk also accepts a schema directly in the top-level
`json_schema` field and accepts a custom GBNF string in `grammar`. Use one
structured-output mechanism per request. For `response_format.type: "json_schema"`,
the sibling `response_format.schema` is accepted when `json_schema` is absent;
an explicit `json_schema` wrapper takes precedence, even when empty.

The supported schema subset is:

- Basic `object`, `array`, `string`, `number`, `integer`, `boolean`, and `null`
  types, and nonempty `enum` lists. A declared type filters enum values.
- Objects with schema-valued `properties` and unique string `required` names
  referring to those properties. Declared properties are generated in sorted
  key order; optional properties may be omitted without leaving commas.
- Arrays with a single schema object in `items` (or unrestricted items when
  omitted).
- Boolean `additionalProperties`. Objects with declared properties emit only
  those properties, even when additional properties are allowed. An object
  without declared properties permits arbitrary JSON properties unless
  `additionalProperties` is `false`, in which case only `{}` is permitted.

Empty schema objects allow any JSON value. Annotation keywords (`title`,
`description`, `default`, `examples`, `$schema`, `$id`, `$comment`, `deprecated`,
`readOnly`, `writeOnly`, `contentEncoding`, `contentMediaType`, and `contentSchema`)
are accepted but do not constrain generation. `strict` is retained as format
metadata; it does not expand this supported subset.

Unsupported or malformed assertions return an invalid-request error instead
of being silently ignored. These include `allOf`/`anyOf`/`oneOf`, references,
union-type arrays, boolean schemas, numeric bounds, string length/`pattern`/
`format`, array length/uniqueness, schema-valued `additionalProperties`, and
unknown keywords. Combining `enum` with object/array structural constraints is
also rejected. Use a supported schema or custom GBNF for these requests.

When a constraint is present and `enable_thinking` is omitted, Kronk disables
thinking automatically so free-form reasoning does not precede the structured
answer. Explicitly enabling thinking overrides that default, but is generally
counterproductive for constrained output.

A grammar restricts which tokens can be emitted; it does not guarantee a
complete result. A response cut short by `max_tokens`, context limits, or
cancellation can still contain an incomplete JSON value.

Custom GBNF token rules match whole tokenizer tokens. Token IDs can be listed
or grouped into inclusive ranges, for example `<[1000,1005-1010]>`; prefixing
the expression with `!` negates the set. IDs are specific to the model's
vocabulary, not portable between models.

With the pinned llama.cpp b13107 runtime, any token explicitly named in a token
rule is excluded from character rules throughout that grammar, including `.*`
and character classes. A token rule also cannot match after a character rule
has consumed part of that token's text. When upgrading custom grammars that mix
token terminals with character rules, add explicit token alternatives wherever
those named tokens must be accepted; do not rely on a wildcard to consume them.
Character-only grammars, including Kronk's generated JSON-schema grammars, do
not need this token-rule migration.

## 10.7 Token Log Probabilities

Set `logprobs: true` to return the log probability of each generated token.
`top_logprobs` requests likely alternatives and is clamped to the range 0–5.
Any positive `top_logprobs` value implicitly enables `logprobs`.

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "messages": [
    {"role": "user", "content": "What is 2 + 2?"}
  ],
  "logprobs": true,
  "top_logprobs": 3,
  "max_tokens": 10
}
```

Each entry in `choices[].logprobs.content` contains the generated `token`, its
`logprob`, its UTF-8 `bytes`, and up to `top_logprobs` alternatives. Values
closer to zero were more probable under that generation step, but they are not
proof of factual correctness.

Streaming responses attach logprob data to individual delta chunks.
Non-streaming responses collect the entries in the final choice. This data is
useful for token-level diagnostics and comparative scoring; it does not alter
sampling after generation has occurred.

## 10.8 Cache Control

`imc_ignore` and `imc_readonly` are request booleans (both default `false`)
for Chat Completions, Responses, and SDK chat. They let one loaded model serve
normal conversations and one-shot requests without changing its IMC configuration.

Set `imc_ignore: true` for a one-shot request that should not participate in IMC.
The request processes its complete prompt without looking up or importing an
IMC checkpoint, reusing a live resident prefix, publishing a checkpoint, or
saving its conversation history to configured IMC storage. Existing IMC sessions
and persisted records remain unchanged. The request may replace disposable live
state in its execution slot. This applies to text and media requests and takes
precedence over `imc_readonly`.

Set `imc_readonly: true` on a text side request to
reuse a matching resident conversation prefix without advancing it or saving
the side request's history. Other requests can reuse the same checkpoint in
their own slots. If no prefix matches when the slot starts, the request
prefills in full without changing the cache.

Supported Qwen hybrid and Gemma4 text models can also reuse an earlier rollback checkpoint.
Any request served through that checkpoint runs as a read-only fork, even when
`imc_readonly` is false or omitted. Set `imc_readonly: true` explicitly when the
request must also avoid writes if no rollback checkpoint matches. See
[Rollback forks](https://www.kronkai.com/manual#523-rollback-forks).

Read-only requests do not reuse the System cache, load durable-only checkpoints,
or reuse media prefixes. Media requests with `imc_readonly: true` bypass IMC.
Both controls leave generation available when IMC is disabled on the model.

The pre-release name `cache_read_only` from PR #1214 has been replaced by
`imc_readonly`; it was not part of v1.33.3. There is no compatibility alias.
Callers using the pre-release Go field `model.Params.CacheReadOnly` must use
`model.Params.IMCReadOnly` instead.
SDK callers can use `model.Params{IMCIgnore: true}` or
`model.Params{IMCReadOnly: true}` with `model.AddParams`.
