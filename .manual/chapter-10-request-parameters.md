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

Request parameters control what a model generates and how Kronk returns the
answer. They cannot change the loaded model's context capacity, device
placement, or concurrency. See [Chapter 3](https://www.kronkai.com/manual#chapter-3-model-configuration)
for those settings.

### 10.1 Scope and Defaults

The tables use Chat Completions JSON field names unless otherwise indicated.
Responses supports many of the same controls, with its own fields for output
length, reasoning, and structured output. Messages accepts a smaller subset.
See [Chapter 9](https://www.kronkai.com/manual#chapter-9-api-endpoints) for
request formats, tool selection, and streaming events.

#### Which value applies?

Sampling values must be finite and fit the parameter's numeric type. Kronk
rejects `"NaN"`, `"Inf"` and values that overflow a 32-bit float, such as
`1e100` for `temperature`.

For each sampling parameter, start at the top and use the first applicable
value. The **baseline** in each table is the fallback, so two models can
behave differently with the same request.

```diagram
Highest   Explicit request value
                    │
                    ▼
          Model or variant configuration
                    │
                    ▼
          GGUF sampling recommendation
                    │
                    ▼
Lowest    Kronk baseline
```

Kronk uses GGUF recommendations for `temperature`, `top_k`, `top_p`, `min_p`,
`repeat_last_n`, `xtc_probability`, and `xtc_threshold`. Missing or malformed
recommendations fall back to the baseline. A matching conversation can also
supply a retained [seed](#102-core-sampling).

Use `sampling-parameters` for supported model defaults and `chat-template-kwargs`
for template defaults. Send request-only controls such as `adaptive_p_target`,
`stream`, `stop`, `logprobs`, and `imc_ignore` in the request body. See
[Chapter 3 §3.7](https://www.kronkai.com/manual#37-advanced-features) for
configuration examples.

#### Zero and omission have different meanings

Omit a field to inherit its default. In model configuration, zero often means
unset. For example, `temperature: 0` in `sampling-parameters` allows the model's
recommendation or the baseline to apply. To request greedy generation, send
`"temperature": 0` in the request itself.

To disable top-k filtering by default, set `top_k: -1` in `sampling-parameters`.
In YAML, `top_k: 0` inherits the model default. In a request, `"top_k": 0`
disables the filter for that request.

| Request field set to `0`                                     | Effect                                                                                                     |
| ------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------- |
| `temperature`                                                | Select the most likely remaining token.                                                                    |
| `top_k`, `min_p`                                             | Disable the corresponding filter.                                                                          |
| `top_p`                                                      | Keep only the most likely candidate. Use `1` to disable this filter.                                       |
| `repeat_last_n`                                              | Disable the history window for repeat, frequency, and presence penalties.                                  |
| `dry_penalty_last_n`                                         | Disable the DRY history window.                                                                            |
| `dry_multiplier`, `dry_base`, `dry_allowed_length`           | Use the resolved model default for that field.                                                             |
| `xtc_probability`, `xtc_threshold`, `xtc_min_keep`           | Use the resolved model default for that field.                                                             |
| `repeat_penalty`                                             | Use `1.0`, disabling this penalty only.                                                                    |
| `frequency_penalty`, `presence_penalty`, `adaptive_p_target` | Disable the corresponding control.                                                                         |
| `max_tokens`, `max_completion_tokens`, `max_output_tokens`   | Use the resolved output limit on Chat Completions or Responses. Messages requires a positive `max_tokens`. |
| `max_reasoning_tokens`                                       | Remove the model's reasoning budget for this request. The overall output limit still applies.             |
| `seed`                                                       | Use zero as an explicit seed. This also works in model configuration.                                      |

For example, if the model enables DRY, sending `"dry_multiplier": 0` restores
that strength. Send `"dry_penalty_last_n": 0` to prevent DRY from penalizing
repeated sequences for this request. Similarly, `"xtc_probability": 0` does
not disable XTC when the resolved probability is positive.

### 10.2 Core Sampling

Start with the model's defaults and change one control at a time. Compare
results on representative prompts, including any tool calls or structured
answers your application needs.

| JSON key      | Type    | Baseline | Behavior                                                                                                                                |
| ------------- | ------- | -------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| `temperature` | number  | `1.0`    | Lower values favor likely tokens. Higher values give less likely candidates more opportunity. `0` requests greedy generation.           |
| `top_k`       | integer | `20`     | Keep at most the K most likely tokens. Smaller positive values narrow the choice. `0` disables the filter.                              |
| `top_p`       | number  | `0.95`   | Keep the smallest set of likely tokens whose cumulative probability reaches P. Lower values narrow the choice. `1` disables the filter. |
| `min_p`       | number  | `0.0`    | Drop tokens below a fraction of the leading token's probability. Higher values exclude more candidates. `0` disables the filter.        |
| `seed`        | integer | random   | Select a repeatable source of randomness. Valid values are 0 through 4294967295 inclusive.                                              |

The filters work together. With `top_k: 20`, `top_p` can narrow the choice
below 20 tokens. If the leading candidate has probability 0.4, `min_p: 0.1`
excludes candidates below 0.04. Raising the temperature cannot bring back
excluded candidates.

#### Greedy generation and seeded sampling

For a greedy Chat Completions request, use:

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "messages": [{ "role": "user", "content": "Suggest a name for a bakery." }],
  "temperature": 0
}
```

To sample among candidates while keeping the source of randomness fixed for
comparisons, send the same prompt with a positive temperature and a seed:

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "messages": [{ "role": "user", "content": "Suggest a name for a bakery." }],
  "temperature": 0.8,
  "seed": 42
}
```

Kronk selects the seed in this order:

1. The explicit request `seed`, including `0`.
2. The seed retained by a matching Incremental Message Cache (IMC) session.
3. The model's `sampling-parameters.seed`.
4. A newly generated random seed.

A writable session retains the selected seed across turns. An explicit request
seed replaces its previous seed. Read-only hits and automatic rollback forks
inherit the parent session's seed. An explicit seed on a fork applies only to
that request. Resetting or reassigning the session clears the retained value.
Without a match, the configured seed still applies.

Seeded requests do not consume each other's randomness. For repeatability,
keep the request, sampling settings, model files, Kronk and library versions,
backend, devices, speculative mode, and batching conditions the same. A seed
does not guarantee identical results when these change.

### 10.3 Repetition Control

Token penalties discourage individual tokens. DRY discourages repeated
sequences. Both can consider prompt tokens as well as generated tokens, so
penalties can make it harder to copy names, quote text, or repeat JSON keys.

| JSON key             | Type    | Baseline | Behavior                                                                                                                    |
| -------------------- | ------- | -------- | --------------------------------------------------------------------------------------------------------------------------- |
| `repeat_penalty`     | number  | `1.0`    | Values above `1` discourage recently seen tokens. `1` disables the penalty.                                                 |
| `repeat_last_n`      | integer | `64`     | Recent tokens considered by repeat, frequency, and presence penalties. `0` disables the window; `-1` uses the full context. |
| `frequency_penalty`  | number  | `0.0`    | Positive values discourage a token in proportion to its recent count. Negative values encourage frequent tokens.            |
| `presence_penalty`   | number  | `0.0`    | Positive values discourage a token once it has appeared, regardless of count. Negative values encourage reuse.              |
| `dry_multiplier`     | number  | `0.0`    | Positive values enable DRY and set its strength.                                                                            |
| `dry_base`           | number  | `1.75`   | Controls how quickly the penalty grows as a repeated sequence gets longer.                                                  |
| `dry_allowed_length` | integer | `2`      | Number of tokens a sequence can repeat before DRY discourages its continuation.                                             |
| `dry_penalty_last_n` | integer | `-1`     | Separate DRY history window. `0` disables the window; `-1` uses the full context.                                           |

For example, a token that occurred five times receives the same presence
penalty as one that occurred once, but five times the frequency penalty.
Changing `repeat_last_n` does not change the DRY window. See
[§10.1](#101-scope-and-defaults) before using zero to override model defaults.

### 10.4 Advanced Sampling

XTC occasionally excludes highly probable candidates to encourage less
predictable continuations. Increasing `xtc_probability` makes this happen
more often. Raising `xtc_threshold` makes fewer candidates eligible for
exclusion.

| JSON key          | Type    | Baseline | Behavior                                                                                             |
| ----------------- | ------- | -------- | ---------------------------------------------------------------------------------------------------- |
| `xtc_probability` | number  | `0.0`    | Probability of applying XTC at a generation step. A request value of `0` inherits the model default. |
| `xtc_threshold`   | number  | `0.1`    | Probability threshold for considering a candidate for exclusion.                                     |
| `xtc_min_keep`    | integer | `1`      | Minimum number of candidates to retain.                                                              |

Adaptive-P adjusts sampling as generation proceeds to favor tokens near a
target probability. Use it when you want to control how predictable the
continuation is over time. When enabled, Adaptive-P selects the token after
temperature scaling, replacing the usual random draw. Both fields are request-only.

| JSON key            | Type   | Baseline | Behavior                                                       |
| ------------------- | ------ | -------- | -------------------------------------------------------------- |
| `adaptive_p_target` | number | `0.0`    | Target probability. A positive value enables Adaptive-P.       |
| `adaptive_p_decay`  | number | `0.0`    | Controls how much earlier selections influence the adjustment. |

#### Effect on speculative decoding

Classic, DFlash2, and DSpark use the target model alone when a request uses
grammar constraints, Adaptive-P, DRY, XTC, nonzero frequency or presence
penalties, or a `repeat_penalty` other than `1.0`. Check inherited values as
well as explicit request fields. Disabling a history window does not reset
the corresponding penalty strength. MTP has different restrictions. See
[Chapter 6 §6.6](https://www.kronkai.com/manual#66-sampling-media-and-message-caching).

### 10.5 Generation and Reasoning

#### Output limits

| API              | Preferred integer field | Behavior                                                                                                 |
| ---------------- | ----------------------- | -------------------------------------------------------------------------------------------------------- |
| Chat Completions | `max_completion_tokens` | Overrides `max_tokens`. Reaching the limit gives `finish_reason: "length"`.                              |
| Responses        | `max_output_tokens`     | Overrides `max_completion_tokens` and `max_tokens`. Reaching the limit gives `status: "incomplete"` with reason `max_output_tokens`. |
| Messages         | `max_tokens`            | Required and positive. Reaching the limit gives `stop_reason: "max_tokens"`.                             |

On Chat Completions and Responses, an omitted or nonpositive limit uses the
model's `max_tokens` default. If that default is not positive, Kronk uses the
configured context window. The prompt and output share that window, and
reasoning and tool-call tokens count toward the output limit. The visible
answer can therefore be shorter than the requested maximum.

#### Reasoning budget

On Chat Completions and Responses, set `max_reasoning_tokens` to a positive
integer to limit reasoning across all reasoning blocks in one response.
At the limit, Kronk finishes any partial UTF-8 character, sends the model's
reasoning end marker, and continues generating an answer or tool call. The
marker counts toward the overall output limit. Leave room for both the marker
and the answer. A budget does not turn thinking on or guarantee a final answer.

Omit the field to inherit the model setting. The baseline is `0` (no separate
limit). Send `"max_reasoning_tokens": 0` to remove a configured budget for one
request. Kronk rejects negative values and positive budgets on models without
a supported reasoning end marker.

For example, under a model or variant in `model_config.yaml`, use:

```yaml
sampling-parameters:
  max_reasoning_tokens: 2048
  max_tokens: 16384
```

#### Stopping and delivery

| JSON key                       | Type                       | Baseline | Behavior                                                                                                             |
| ------------------------------ | -------------------------- | -------- | -------------------------------------------------------------------------------------------------------------------- |
| `stop`                         | string or array of strings | none     | Chat Completions and Responses stop at a matching sequence and omit the match. Supply at most four nonempty strings. |
| `n`                            | integer                    | `1`      | Chat Completions returns one choice. Omit the field or send `null` or `1`. Other values are rejected.                |
| `stream`                       | boolean                    | `false`  | Request Server-Sent Events instead of a single JSON response.                                                        |
| `stream_options.include_usage` | boolean                    | `false`  | On streaming Chat Completions, request a final usage chunk with empty `choices` before `[DONE]`.                     |

For example, `"stop": ["END", "\nUser:"]` stops at either sequence. An
empty array or `null` supplies no custom stop. Chat Completions reports a
matched sequence as `finish_reason: "stop"`. Messages rejects custom
`stop_sequences`.

Responses automatically includes usage in `response.completed` or
`response.incomplete`. Messages supplies cumulative totals in `message_delta`.
See [Chapter 9 §9.1](https://www.kronkai.com/manual#91-api-conventions) for
how to recognize successful and interrupted streams.

#### Reasoning and template arguments

| JSON key               | Type    | Baseline         | Behavior                                                                                        |
| ---------------------- | ------- | ---------------- | ----------------------------------------------------------------------------------------------- |
| `enable_thinking`      | boolean | template default | Requests or suppresses thinking on compatible models. Structured output changes the default.    |
| `reasoning_effort`     | string  | template default | Requests a model-specific level such as `none`, `minimal`, `low`, `medium`, `high`, or `xhigh`. |
| `chat_template_kwargs` | object  | model defaults   | Supplies variables used by the selected chat template.                                          |

On Responses, top-level `reasoning_effort` takes precedence over
`reasoning.effort`. When neither the request nor the model supplies an effort,
the template chooses its default. Kronk accepts strings beyond the examples
above. A model can ignore, normalize, or reject an unsupported value.

Request `chat_template_kwargs` override matching keys in the model's
`chat-template-kwargs`. The object cannot contain another `chat_template_kwargs`
key. Top-level `enable_thinking` wins over `enable_thinking` in the merged
template arguments. Other template variables only affect templates that use
them. For example, setting `temperature` inside `chat_template_kwargs` does
not change sampling. Put sampling controls at the top level.

Model-specific examples:

- Gemma 4 and Qwen3.5-0.8B templates in the catalog default to thinking off.
  Send `"enable_thinking": true` to request thinking.
- Qwen4 accepts `off`, `low`, `high`, and `xhigh`. With `enable_thinking`
  unset, `"reasoning_effort": "off"` disables thinking. If the model config
  sets `reasoning_effort: low`, override it with `"off"` when disabling
  thinking, including for JSON schema requests. The template rejects `none`
  and conflicting settings.
- Strict Mistral templates that support only `none` and `high` treat other
  nonempty efforts as `high`.
- NemoChonk Nano accepts `low`, `high` (default), and `max`. Its template
  cannot disable thinking. Kronk maps `none` and `minimal` to `low`, `xhigh`
  to `max`, and other unsupported efforts such as `medium` to `high`.
- Beam treats `none` as `minimal`.
- Spark-X2.6-4B defaults to thinking enabled. Its template accepts only
  `high` (default) and `low` for `reasoning_effort` while thinking is on.
  Send `"enable_thinking": false` to turn thinking off.
- Muse Glimmer defaults to `high`. To request a lower reasoning strength,
  send `"chat_template_kwargs": {"reasoning_strength": "low"}`. The embedded
  template does not read `reasoning_effort` or `enable_thinking`.
- Kimi K3/K3.1 uses `thinking` and `thinking_effort` in `chat_template_kwargs`.
  It defaults to thinking enabled and effort `max`. Supported efforts are
  `low`, `high`, and `max`. Kronk does not translate `enable_thinking` or
  `reasoning_effort` into these variables. To disable thinking, even for
  structured output, send `"chat_template_kwargs": {"thinking": false}`.

### 10.6 Structured Output

Use `response_format` for Chat Completions or `text.format` for Responses.
Choose `text` for unconstrained text, `json_object` when any JSON object is
acceptable, or `json_schema` to constrain the shape and values. For example,
this Chat Completions request requires both a language name and a year:

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "messages": [
    { "role": "user", "content": "Return a language and its year of creation." }
  ],
  "response_format": {
    "type": "json_schema",
    "json_schema": {
      "name": "language",
      "schema": {
        "type": "object",
        "properties": {
          "name": { "type": "string" },
          "year": { "type": "integer" }
        },
        "required": ["name", "year"]
      }
    }
  }
}
```

#### Which constraint applies?

Prefer one format control per request. When several are present, the order
from highest to lowest priority is:

1. Top-level `json_schema`, containing the schema directly.
2. A nonempty `grammar` in GBNF, including a model grammar inherited when the
   request omits `grammar`.
3. `response_format`.
4. `text.format` on Responses.

When `grammar` takes precedence, supply it as a string. If the grammar leaves
no token available after model suppression, generation fails for that request.

For example, `response_format: {"type":"text"}` alone does not clear an
inherited grammar. Send `"grammar": ""` to clear it for that request. On
Responses, `text.format` must still be valid even if another control wins.
See [Chapter 9 §9.4](https://www.kronkai.com/manual#94-responses-api) for the
Responses schema format.

For `response_format.type: "json_schema"`, Kronk also accepts the schema
directly in `response_format.json_schema` or, when that field is absent, in
`response_format.schema`. An explicit `json_schema` takes precedence over
its sibling `schema`, even when the former is an empty object.

#### Supported JSON Schema subset

- Basic `object`, `array`, `string`, `number`, `integer`, `boolean`, and `null`
  types, and nonempty `enum` lists. A declared type filters enum values.
- Objects with schema-valued `properties` and unique string `required` names
  referring to those properties. Declared properties appear in sorted key
  order. Optional properties may be omitted.
- Arrays with a single schema object in `items`, or unrestricted items when
  `items` is omitted.
- Boolean `additionalProperties`. Objects with declared properties emit only
  those properties, even when additional properties are allowed. An object
  without declared properties permits arbitrary JSON properties unless
  `additionalProperties` is `false`, in which case only `{}` is permitted.

Empty schema objects allow any JSON value. Annotation keywords (`title`,
`description`, `default`, `examples`, `$schema`, `$id`, `$comment`, `deprecated`,
`readOnly`, `writeOnly`, `contentEncoding`, `contentMediaType`, and `contentSchema`)
are accepted but do not constrain generation. `strict` does not expand the
supported subset.

Unsupported or malformed assertions return an invalid-request error.
These include `allOf`/`anyOf`/`oneOf`, references, union-type arrays, boolean
schemas, numeric bounds, string length, `pattern`, `format`, array length or
uniqueness, schema-valued `additionalProperties`, and unknown keywords.
Combining `enum` with object or array structural constraints is also rejected.

#### Thinking and incomplete answers

When a grammar or schema constrains output, Kronk disables thinking unless
`enable_thinking` is explicit at the top level or in the merged template
arguments. Enabling it can conflict with a constraint that requires the
answer to begin with JSON. See [§10.5](#105-generation-and-reasoning) for
Kimi's separate `thinking` control.

A constraint limits what the model can emit. It cannot guarantee that a year
is accurate or that a response finishes. A token limit, stop sequence,
context limit, or cancellation can leave an incomplete JSON value. Check the
termination reason and validate the result before using it.

#### Custom GBNF token rules

Token rules match whole tokens. List token IDs or inclusive ranges, for
example `<[1000,1005-1010]>`. Prefix the expression with `!` to negate the
set. IDs depend on the selected model's vocabulary.

Tokens explicitly named in a token rule cannot match character rules anywhere
in that grammar, including `.*` and character classes. A token rule cannot
match after a character rule consumes part of that token's text. Include
explicit token alternatives wherever those named tokens must be accepted.
This restriction does not affect character-only grammars.

### 10.7 Token Log Probabilities

On Chat Completions, set `logprobs: true` to request token log probabilities.
`logprobs` defaults to `false` and `top_logprobs` defaults to `0`. Kronk
clamps `top_logprobs` to 0–5. A positive value enables `logprobs` even if
you explicitly set it to `false`.

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "messages": [{ "role": "user", "content": "What is 2 + 2?" }],
  "logprobs": true,
  "top_logprobs": 2,
  "max_completion_tokens": 10
}
```

Streaming responses attach log probabilities to text chunks. If a UTF-8
character spans several tokens, the chunk reports only the token that
completed the character. Use a non-streaming request to collect the individual
token probabilities in the final choice. An example entry from
`choices[0].logprobs.content` is:

```json
{
  "token": "4",
  "logprob": -0.02,
  "bytes": "NA==",
  "top_logprobs": [
    { "token": "4", "logprob": -0.02, "bytes": "NA==" },
    { "token": "5", "logprob": -5.3, "bytes": "NQ==" }
  ]
}
```

The HTTP response encodes `bytes` as a base64 string. The top candidates
can include the chosen token. Values closer to zero indicate higher model
probability after token suppression, before temperature and sampling filters.
They do not necessarily represent the final chance of selection or the
likelihood that the answer is correct.

### 10.8 Cache Control

Chat Completions and Responses accept two request booleans, `imc_readonly`
and `imc_ignore`. Both default to `false`. Neither enables IMC on a model
that has it disabled.

| Request              | Can reuse cached history?                            | Can update cached history?                   |
| -------------------- | ---------------------------------------------------- | -------------------------------------------- |
| Default              | Yes, when eligible                                   | Yes, except for automatic read-only branches |
| `imc_readonly: true` | Eligible text conversation history already in memory | No                                           |
| `imc_ignore: true`   | No                                                   | No                                           |

Use `imc_readonly` for a side request, such as generating a conversation
title. It can reuse an eligible earlier rollback point, but cannot use the
System cache, a checkpoint available only in persistent storage, or a media
prefix. If no eligible history matches, Kronk processes the full prompt
without saving it. Read-only media requests bypass IMC.

Use `imc_ignore` for a one-shot request that must bypass IMC entirely. It
takes precedence when both flags are `true`. Existing sessions and persisted
records remain unchanged. See [Chapter 5 §5.5](https://www.kronkai.com/manual#55-request-level-cache-controls)
for examples and [§5.3](https://www.kronkai.com/manual#53-system-prompts-and-conversation-branches)
for automatic read-only branches.
