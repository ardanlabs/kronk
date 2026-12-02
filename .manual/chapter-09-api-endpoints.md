# Chapter 9: API Endpoints

## Table of Contents

- [9.1 API Conventions](#91-api-conventions)
- [9.2 Endpoint Overview](#92-endpoint-overview)
- [9.3 Chat Completions and Tool Calls](#93-chat-completions-and-tool-calls)
- [9.4 Responses API](#94-responses-api)
- [9.5 Anthropic Messages API](#95-anthropic-messages-api)
- [9.6 Embeddings](#96-embeddings)
- [9.7 Reranking](#97-reranking)
- [9.8 Decisions](#98-decisions)
- [9.9 Tokenization](#99-tokenization)
- [9.10 Models, Image Generation, and Audio Transcription](#910-models-image-generation-and-audio-transcription)
- [9.11 Kronk Administration](#911-kronk-administration)
- [9.12 Bucky and Malina Administration](#912-bucky-and-malina-administration)
- [9.13 Operations and Evaluation](#913-operations-and-evaluation)
- [9.14 Security Administration](#914-security-administration)
- [9.15 Text-to-Speech](#915-text-to-speech)

---

Kronk exposes several familiar inference API formats. This chapter describes
their wire contracts and the Kronk-specific details needed to use them. See
[Chapter 10](https://www.kronkai.com/manual#chapter-10-request-parameters) for generation and sampling
parameters.

## 9.1 API Conventions

The examples use the default server address, `http://localhost:11435`. JSON
endpoints accept `Content-Type: application/json`. Streaming endpoints use
Server-Sent Events (SSE).

Inference and model discovery are public in `open` and `management` modes.
`authenticated` requires a valid bearer token; `full-protected` additionally
requires the inference endpoint's grant:

```text
Authorization: Bearer <token>
```

Management routes require an administrator token in every mode except `open`.
External auth providers must also be configured to enforce authentication. See
[Chapter 12](https://www.kronkai.com/manual#chapter-12-security-and-authentication)
for token creation, endpoint grants, and rate limits.

Application errors use an OpenAI-style error object (the Messages API uses its
Anthropic error format):

```json
{
  "error": {
    "message": "missing model field",
    "type": "invalid_request_error",
    "code": "invalid_argument"
  }
}
```

The HTTP status reflects the error. Depending on the failure, clients may see
statuses such as 400, 401, 403, 404, 409, 429, 500, 501, or 503.

Errors before streaming begins use the JSON error format and HTTP status above.
Once SSE headers have been sent, a generation failure is reported inside the
stream and the HTTP status cannot change. Clients must check stream error
records rather than treating HTTP 200 as successful completion.

## 9.2 Endpoint Overview

| Endpoint                       | Method | Purpose                                |
| ------------------------------ | ------ | -------------------------------------- |
| `/v1/chat/completions`         | POST   | OpenAI-style chat completions          |
| `/v1/responses`                | POST   | OpenAI Responses API                   |
| `/v1/messages`                 | POST   | Anthropic Messages API                 |
| `/v1/embeddings`               | POST   | Text embeddings                        |
| `/v1/rerank`                   | POST   | Document reranking                     |
| `/v1/reranking`                | POST   | Alias for `/v1/rerank`                 |
| `/v1/systemone`                | POST   | Evaluate typed decision questions      |
| `/v1/decide`                   | POST   | Alias for `/v1/systemone`              |
| `/v1/tokenize`                 | POST   | Count tokens for text                  |
| `/v1/models`                   | GET    | List locally available models          |
| `/v1/models/{model}`           | GET    | Retrieve one locally available model   |
| `/v1/images/generations`       | POST   | Generate an image with Malina           |
| `/v1/images/edits`             | POST   | Transform an image with Malina          |
| `/v1/images/events`            | GET    | Stream server-wide Malina progress      |
| `/v1/audio/speech`             | POST   | Generate buffered speech audio          |
| `/v1/audio/transcriptions`     | POST   | Transcribe audio with Bucky            |
| `/v1/audio/translations`       | POST   | Translate audio into English with Bucky |

Sections 9.11 through 9.14 inventory the administration, diagnostics, and
evaluation endpoints used by the CLI and BUI. Administration endpoints are
open when administration authentication is disabled. When it is enabled, they
require an administrator token. `GET /v1/models` and
`GET /v1/models/{model}` instead follow inference authentication and do not
require a separate endpoint grant.

## 9.3 Chat Completions and Tool Calls

`POST /v1/chat/completions` accepts an OpenAI-style `model` and `messages`
request:

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "messages": [
    {"role": "system", "content": "Be concise."},
    {"role": "user", "content": "What is the capital of France?"}
  ]
}
```

A non-streaming response contains one or more `choices`, an assistant
`message`, a `finish_reason`, and token `usage`. Thinking models can also return
`reasoning_content`. Set the top-level `enable_thinking` boolean to request or
suppress thinking when the model and its chat template support that option.

Kronk currently generates one choice per request. The optional `n` field may be
omitted, `null`, or `1`; other values are rejected because multiple choices are
not supported.

Use `max_completion_tokens` to set the output-token limit. The legacy
`max_tokens` name remains supported; if both are supplied,
`max_completion_tokens` takes precedence. Use `stop` with a string or an array
of up to four strings to end generation when Kronk encounters one of those
sequences. The matched sequence is omitted from the response. A custom stop
has `finish_reason: "stop"`; a response that reaches its output-token limit has
`finish_reason: "length"`.

Set `"stream": true` to receive chat completion chunks as SSE records:

```text
data: {"id":"chatcmpl-...","object":"chat.completion.chunk",...}

data: [DONE]
```

By default, streaming chunks omit `usage`. To request usage, set
`"stream_options": {"include_usage": true}`. Each completion chunk then has
`"usage": null`, and Kronk sends one additional chunk before `[DONE]` with an
empty `choices` array and the final usage totals. This option affects the
streaming response; it does not change generation or server-side accounting.

Compatible tool-call parsers emit an OpenAI-style activity delta as soon as a
function name is known. Once parsing completes, Kronk emits the completed
arguments in a nonterminal tool-call delta followed by an empty terminal delta
with `finish_reason: "tool_calls"`.

`usage.completion_tokens` includes all generated tokens, including reasoning,
control, and tool-call syntax that a parser may buffer instead of exposing as
assistant text. `usage.completion_tokens_details.reasoning_tokens` reports the
reasoning subset. `usage.total_tokens` is the sum of `prompt_tokens` and
`completion_tokens`.

### Tool calls

Add OpenAI-style function definitions in `tools` and use
`"tool_choice": "auto"` to let the model select one. Tool calling requires a
compatible model, chat template, and output parser; adding `tools` cannot give
an incompatible model tool-calling ability. Use `"none"` to withhold tools and
prevent structured tool-call output, `"required"` to request a call from a
compatible model template, or the OpenAI forced-function object to limit the
request to one declared function. Required and forced selection remain subject
to the model and template honoring the requested mode.

When a tool is selected, the assistant message contains `tool_calls` and uses
an empty string for `content`:

```json
{
  "role": "assistant",
  "content": "",
  "tool_calls": [
    {
      "id": "call_abc123",
      "type": "function",
      "function": {
        "name": "get_weather",
        "arguments": "{\"location\":\"Paris\"}"
      }
    }
  ]
}
```

Execute the function in your application, then append the assistant message
and a `role: "tool"` message containing the result and matching
`tool_call_id`. Send the full conversation in the next request. Tool calls can
also stream incrementally. Chat Completions selects a specific function with
`{"type":"function","function":{"name":"get_weather"}}`.

## 9.4 Responses API

`POST /v1/responses` accepts `input` as a string:

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "input": "Explain quantum computing in simple terms."
}
```

It also accepts an array of input messages for conversations. A non-streaming
response places generated messages or function calls in `output`. Tools use
Responses-style tool definitions. `tool_choice` accepts `"none"`, `"auto"`,
or `"required"`. Select a specific function with the Responses form
`{"type":"function","name":"get_weather"}`.

This is a compatible inference interface, not a stored-response service. Send
the full conversation and function-call results in `input`;
`previous_response_id` does not retrieve earlier turns, and `store` does not
enable response persistence. File and `input_file` content parts are rejected.

Responses-native `text.format` supports `text`, `json_object`, and `json_schema`.
For `json_schema`, provide a nonempty `name` and a `schema` object; optional
`description` and `strict` are retained in response metadata. The supported
schema subset is described in [Chapter 10 §10.6](https://www.kronkai.com/manual#106-structured-output).
For example:

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "input": "Return a language name.",
  "text": {"format": {
    "type": "json_schema",
    "name": "language",
    "schema": {"type": "string"}
  }}
}
```

`reasoning.effort` accepts the same string values as Kronk's top-level
`reasoning_effort`. Model/template support determines its effect. Existing
top-level controls take precedence: `json_schema`, then a nonempty `grammar`,
then `response_format`, then `text.format`; `reasoning_effort` overrides
`reasoning.effort`. Prefer one format control per request.

Response metadata retains instructions, user, metadata, tool definitions,
reasoning configuration, and the selected text format. Generated reasoning is
returned in `output` items with `type: "reasoning"` and
`summary: [{"type":"summary_text","text":"..."}]`, not in the top-level
`reasoning.summary` configuration field. That configuration accepts `auto`,
`concise`, or `detailed`; it does not request a separate summarization pass or
change the model's emitted reasoning. Reasoning items resent in conversation
history are ignored; resend assistant messages and function calls as well.

The HTTP body must contain exactly one JSON document; trailing whitespace is
allowed, but additional values or garbage are rejected. Numeric schema values
retain their JSON precision when decoded by the model server.

Use `max_output_tokens` to set the Responses output limit. `max_tokens` remains
available as a compatibility alias, but `max_output_tokens` wins when both are
present. As a Kronk extension, `stop` accepts a string or an array of up to four
strings and ends generation when one is encountered; the matched sequence is
omitted from the output. When the output-token limit is reached, the response
has `status: "incomplete"`, `completed_at: null`, and:

```json
{"incomplete_details": {"reason": "max_output_tokens"}}
```

Output items have the same `incomplete` status. Usage reports all generated
output tokens in `output_tokens`, including reasoning and tool-call syntax;
`output_tokens_details.reasoning_tokens` supplies the reasoning subset, and
`total_tokens` includes both input and output.

With `"stream": true`, each SSE record has a named event and matching JSON
payload. Streaming usage is omitted unless the request sets
`"stream_options": {"include_usage": true}`. A text response commonly
includes:

```text
event: response.created
data: {"type":"response.created",...}

event: response.output_text.delta
data: {"type":"response.output_text.delta","delta":"...",...}

event: response.completed
data: {"type":"response.completed",...}
```

Function calls produce corresponding
`response.function_call_arguments.delta` and `.done` events. Reasoning has an
output-item lifecycle and `response.reasoning_summary_part.added`,
`response.reasoning_summary_text.delta`, `.done`, and
`response.reasoning_summary_part.done` events, with `item_id`, `output_index`,
and `summary_index` identifying each summary part. A token-limited
stream ends with `response.incomplete` instead of `response.completed` and its
embedded response carries the same incomplete details as a non-streaming
response.

## 9.5 Anthropic Messages API

`POST /v1/messages` provides an Anthropic-style interface. `model` and a
positive `max_tokens` are required:

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "max_tokens": 256,
  "system": "Be concise.",
  "messages": [
    {"role": "user", "content": "What is the capital of France?"}
  ]
}
```

`system` and message `content` may be strings or arrays of content blocks. The
API supports text, image, `tool_use`, and `tool_result` blocks, subject to the
selected model's capabilities. Anthropic-style tool definitions use `name`,
`description`, and `input_schema`.

Message roles must be `user` or `assistant`; `system` accepts only text.
Tool definitions require an object `input_schema`. The complete schema is
retained, but describing constraints in a tool schema does not guarantee that
every model enforces them. Tool-result `content` accepts a string or an array
of text/image blocks. Place `tool_result` blocks before any follow-up text or
images in the user message. `is_error: true` marks the result visibly as
`Tool execution failed: ...` for the model.

`tool_choice` supports `{"type":"auto"}`, `{"type":"any"}` (require a
tool), `{"type":"tool","name":"lookup"}` (select a declared tool), and
`{"type":"none"}`. These use Kronk's model-dependent tool selection;
they do not guarantee schema-valid arguments. Setting
`disable_parallel_tool_use` to `true`, or supplying `thinking` or
`output_config`, is not supported and is rejected.
Hosted tools, document blocks, and thinking blocks are not supported.

With `"stream": true`, Kronk emits Anthropic-style named events including
`message_start`, `content_block_start`, `content_block_delta`,
`content_block_stop`, `message_delta`, and `message_stop`.
Text streams as generated; tool blocks are emitted with complete arguments
after generation, not as fine-grained argument fragments. Initial
`message_start.usage.input_tokens` may be zero; final cumulative input/output
totals are supplied in `message_delta.usage`.

Responses include the standard `request-id` header and its legacy
`anthropic-request-id` alias. HTTP errors use
`{"type":"error","error":{"type":"invalid_request_error","message":"..."}}`
with the error type and HTTP status appropriate to the failure. After a
stream is committed, inference errors use SSE rather than appending an HTTP
JSON body; transport failures can terminate the stream without a final event.

Custom `stop_sequences` are not supported and are rejected. A request that
reaches `max_tokens` returns `stop_reason: "max_tokens"`; natural completion
uses `end_turn`, and a completed tool call uses `tool_use`. Streaming and
non-streaming responses use the same mapping.

## 9.6 Embeddings

`POST /v1/embeddings` accepts one string or an array of strings:

```json
{
  "model": "Qwen/Qwen3-Embedding-0.6B-Q8_0",
  "input": ["First document", "Second document"]
}
```

The response contains `object`, `created`, `model`, a `data` array, and
`usage`. Each data item has an `index` and an `embedding` vector. Use an
embedding model; models not marked as embedding models are rejected.

Inputs exceeding the model's effective token limit are rejected by default.
Set `truncate: true` to truncate them; the default
`truncate_direction: "right"` drops the end, while `"left"` drops the beginning.
The effective limit can include batch limits as well as the context window.

## 9.7 Reranking

`POST /v1/rerank` and `POST /v1/reranking` are equivalent. Supply a reranker
model, a query, and a nonempty string array:

```json
{
  "model": "gpustack/bge-reranker-v2-m3-Q8_0",
  "query": "What is machine learning?",
  "documents": [
    "Machine learning is a branch of artificial intelligence.",
    "The weather is sunny."
  ],
  "top_n": 1,
  "return_documents": true
}
```

Results are sorted by descending relevance and returned in `data`, not
`results`:

```json
{
  "object": "list",
  "created": 1738857600,
  "model": "gpustack/bge-reranker-v2-m3-Q8_0",
  "data": [
    {"index": 0, "relevance_score": 0.91, "document": "Machine learning is a branch of artificial intelligence."}
  ],
  "usage": {"prompt_tokens": 24, "total_tokens": 24}
}
```

Documents are omitted from results by default. Set `return_documents` to
`true` when the response should include their text. `top_n` defaults to all
documents.

### Model compatibility and scores

Reranking requires a GGUF with a supported relevance-scoring head. A model name
containing `rerank` is not sufficient; incompatible files fail to load instead of
returning placeholder scores. Embedding models cannot be used as rerankers.

Supported Qwen3 reranker GGUFs must include rank-pooling metadata, a two-class
`yes`/`no` head, and an embedded `rerank` prompt containing `{query}` and
`{document}`. Kronk uses that prompt and returns the probability of `yes`.
For example, install a compatible file with:

```shell
kronk model pull ggml-org/Qwen3-Reranker-0.6B-Q8_0-GGUF/qwen3-reranker-0.6b-q8_0.gguf --local
```

The `mradermacher/Qwen3-Reranker-4B-GGUF/Qwen3-Reranker-4B.Q8_0.gguf` file
does not contain a reranking head and is not supported by this endpoint. Use a
GGUF converted with the required reranking output; renaming a file or supplying
a chat template does not add that output.

BGE-style scalar classifier scores are mapped to `[0, 1]` with sigmoid.
Without an embedded rerank prompt, the query and document are encoded as a pair
with the model's separator and boundary tokens. Scores are model-specific:
do not reuse filtering thresholds across rerankers without evaluating them on
representative queries and documents.

Each formatted query-document pair, including prompt and special tokens, must
fit the context window and native batch token limits. Oversized pairs return an
error; they are not silently truncated, because truncation can remove required
scoring instructions or boundary tokens. Shorten or split the document, or
increase `context-window`, `prefill-batch-size`, and `physical-batch-size` as
needed within the model's supported limits.

## 9.8 Decisions

`POST /v1/systemone` and `POST /v1/decide` are equivalent. Both evaluate
typed questions independently against one shared `state` value and require a
model recognized as a decision model. Use `/v1/decide` for the descriptive
Kronk route name or `/v1/systemone` for SystemOne compatibility.

The request contains a model ID, any JSON-compatible shared state, and a
nonempty object of named questions:

```json
{
  "model": "chaoliangUNSW/Jev-Style-0.8B-Decision-v3-Q8_0",
  "state": {
    "customer_message": "I was charged twice and need this fixed today.",
    "account_tier": "business"
  },
  "questions": {
    "route": {
      "type": "choice",
      "instructions": "Which team should handle this request?",
      "criteria": {
        "billing": "Payments, invoices, refunds, and duplicate charges",
        "technical_support": "Product bugs and technical problems",
        "sales": "Plans, pricing, and new purchases"
      }
    },
    "urgency": {
      "type": "score",
      "instructions": "How urgent is this request?",
      "criteria": ["not urgent", "normal", "urgent", "critical"]
    },
    "requires_human": {
      "type": "noul",
      "instructions": "Should a human review this request?"
    }
  }
}
```

Question types have different criteria and response fields:

| Type | Request criteria | Response |
| ---- | ---------------- | -------- |
| `choice` | Object whose keys are option names and values describe each option | Selected `choice`, option `probabilities`, and `confidence` |
| `score` | Ordered array of 2 through 10 levels | Numeric `score`, level `legend`, level `probabilities`, and `confidence` |
| `noul` | Optional object with `false` and `true` descriptions | Calibrated `noul` probability from 0 through 1 |

Object order is part of the decision-model input. Kronk preserves the incoming
order of state fields, questions, choice options, instructions, and nested
criteria rather than normalizing them through unordered maps. Protocols may
apply their model's normalization rules: decision2 sorts structured state keys,
while Clef sorts choice options.

#### Decision images

Vision-capable Clef models accept an optional top-level `images` array of base64
strings or image data URLs, such as `data:image/jpeg;base64,...`. Remote URLs
are not fetched. In the Go SDK, set `DecisionRequest.Images` to an ordered
`[][]byte` containing encoded JPEG, PNG, GIF, or WebP files.

All images appear before `state`, in array order, outside question and option
spans. Image-shaped values inside `state` remain ordinary structured data;
Kronk does not extract chat-message attachments from decision state.

This requires a compatible projector configured through `ProjFile` and a Clef
GGUF whose `systemone` template supports images. A projection file alone does
not enable images for other decision protocols. LFM3-d1-omni supports image and
audio inputs as described below; OpenJEV and the remaining protocols stay
text-only. Video inputs are unsupported.

The complete text-plus-image prompt must fit both the context window and one
physical batch. Expanded image rows count toward `usage.input_tokens` and the
batch budget. Oversized inputs are rejected, never truncated; increase
`context-window` or `prefill-batch-size` as indicated by the error. Decoding
images also consumes memory proportional to their dimensions, so applications
accepting untrusted images should bound payload sizes, dimensions, and count.

#### LFM3-d1-omni inputs

LFM3-d1-omni models with a compatible projector accept an optional top-level
`files` array containing nonempty base64 strings or image/audio data URLs, such
as `data:image/png;base64,...` and `data:audio/wav;base64,...`. The existing
`images` field remains image-only. Images appear first, followed by `files` in
array order, before state. Remote URLs are not fetched and video data URLs are
rejected. Encoded media formats and protocol/projector support are validated by
the SDK.

A question can use audio instructions instead of text or structured data:

```json
{
  "type": "noul",
  "instructions": {
    "type": "input_audio",
    "input_audio": {
      "data": "data:audio/wav;base64,...",
      "format": "wav"
    }
  }
}
```

`input_audio.data` must contain nonempty base64 audio or an audio base64 data URL.
Only an instructions object with the exact `type` value `input_audio` triggers
audio decoding; other structured instructions and state remain ordinary JSON.

#### Clef-omni inputs

The `cloudflare-clef-omni` protocol accepts image and audio state through the
same `images` and `files` fields with a compatible projector. All images precede
all audio clips, preserving the original order within each media kind. Media
precedes state; the model's bundled template supplies image separators.
Video and spoken question instructions are not supported. Instructions must
remain text or structured data.

The complete prompt, including expanded media rows, must fit both the context
window and one physical batch. These rows count toward `usage.input_tokens`;
oversized inputs are rejected without truncation. Clef-omni uses batch-local
attention without a persistent KV cache. Its GGUF must declare
`clef-omni.decision.type=cloudflare-clef-omni` and include a compatible
`systemone` template. For an explicit SDK override, use
`model.WithDecisionProtocol(model.DecisionProtocolClefOmni)`.

#### Decision protocols

Kronk selects the decision protocol from the model's metadata and bundled
template. Use a compatible decision model rather than an ordinary chat model.
OpenJEV, Jev-Style, Laya/Julia, Lev, Kev, Nimble, and Clef are supported, along
with the following protocols:

| Protocol | User-visible behavior |
| --- | --- |
| `pplx-decider` | Independent decisions for each question |
| `granite-switch` | Text-only decisions with a non-null state and required instructions; uses the model's embedded decision adapter |
| `h2o-lightning` | Text-only decisions with a non-null state, optional instructions, and model-declared labels; supports 1–255 score levels within the model's label limit |
| `lfm2-d1` | Model-calibrated option probabilities |
| `lfm2-d1-omni` | Text-only whole-prompt decisions; permits null state, requires instructions, and applies per-question and per-option token budgets |
| `lfm3-d1` | Median score; confidence is maximum answer probability |
| `lfm3-d1-omni` | LFM3-d1 semantics with image/audio state and spoken instructions; requires a compatible projector |
| `cloudflare-clef-omni` | Joint Clef decisions with image/audio state; no video or spoken instructions; requires a compatible projector for media |
| `vllm-decision2` | Requires at least two choice options and text, object, or array state |
| `vllm-d3` | Allows omitted or empty instructions, using the template's default question |

These protocols apply model-provided temperatures and score-level biases.
Decision2 and D3 return normalized entropy concentration as `confidence` for
choice and score questions; `noul` still returns the true-option probability.
Decision2 requires at least two choice options and a state that is text, an
object, or an array. D3 and H2O Lightning permit omitted or empty instructions,
using the template's default question; the other protocols require instructions.

Granite Switch requires a GGUF with the embedded decision adapter and its
bundled decision template; a separate LoRA file is not required. Each question
is evaluated independently. Structured state, instructions, and option
descriptions retain their JSON values, and ordered objects retain their field
order. Score answers use the probability-weighted mean level. Inputs that
exceed the configured context window are rejected rather than truncated.
Automatic selection uses the GGUF's `graniteswitch.decision.type` metadata.
For an explicit SDK override, use
`model.WithDecisionProtocol(model.DecisionProtocolGraniteSwitch)`.

H2O Lightning requires a converted decision GGUF with its bundled `systemone`
template and decision labels. Kronk preserves label order and whitespace for
probability readout; the template supplies the displayed labels. Structured
state uses compact Python-compatible JSON, instructions use indented ASCII
JSON, and option descriptions use spaced Unicode JSON. Ordered objects retain
their field order. Text matching the vocabulary's control or user-defined
tokens is quoted so it remains data. Score answers use the probability-weighted
mean level; Noul returns the true-option probability.

H2O state is limited to 32,000 tokens before special-token quoting, and each
complete prompt must also fit the configured context window. Unlike
llama-server's head/tail truncation, Kronk rejects oversized inputs without
discarding state. Choice and score option counts cannot exceed the GGUF's
label count or Kronk's 255-option limit. For an explicit SDK override, use
`model.WithDecisionProtocol(model.DecisionProtocolH2OLightning)`.

LFM2-D1-Omni requires a converted decision GGUF with its bundled `systemone`
template and three-output decision head. Structured state, instructions, and
descriptions retain their JSON values and ordered field order. Control-token
spellings and decision markers in user data are escaped. Choice probabilities
follow the original option order; Score returns the probability-weighted mean
level, and Noul returns the true-option probability.

Despite its name, Kronk's `lfm2-d1-omni` implementation is text-only. Images,
audio state, and spoken instructions are rejected even with a projector.
Each complete prompt is limited to 16,384 tokens or the configured context
window, whichever is smaller. Question and option budgets also apply: for
`n` options, let `B = max(96, min(24 × n + 32, 8192))`. The question piece,
including its control token, permits `max(16, B)` tokens. Each option-text
piece, including its leading space and key, permits
`max(2, floor((B - 3 × n)/n))` tokens. For two options, these limits are 96 and
45 tokens respectively. State occupies the remaining whole-prompt budget.
Unlike llama-server, Kronk rejects oversized pieces or prompts without
truncation. Automatic selection uses `lfm2.decision.type=lfm2-d1-omni`; an SDK
override is `model.WithDecisionProtocol(model.DecisionProtocolLfm2D1Omni)`.

Decision2, D3, LFM2-D1-Omni, and LFM3 d1 evaluate each complete prompt in a single
physical batch, regardless of the configured prefill batch size. D3,
LFM2-D1-Omni, and LFM3 d1 use one execution sequence even when `NSeqMax` is
larger. Large context windows can
therefore increase working memory requirements for these models. LFM3 d1 does
not reuse persistent sequence state; question sets and concurrent requests
are serialized through that single execution sequence.

LFM3 d1 preserves structured JSON state and option descriptions, returns the
median score level rather than an expected level, and uses maximum answer
probability for choice and score `confidence`. The `lfm3-d1-omni` protocol
shares these semantics and supports image/audio state and spoken instructions
with a compatible projector. All expanded media rows count toward usage and
the whole-prompt budget; inputs are never truncated.

With the pinned runtime's attention-scope support, LFM3 d1 and LFM3 d1 Omni
automatically pack up to 16 text-instruction questions from one request into
each shared-state set. Sets also split at the configured context-window
limit. State and media are evaluated once per set, and `usage.input_tokens`
counts the actual evaluated rows rather than repeating the state for every
question. Questions still retain their own options and answer IDs. The
full-attention mask blocks direct attention between different question groups;
shared-state rows remain visible to all questions. Packed probabilities and
confidence can differ from evaluating the same questions individually.

Requests containing spoken instructions, and runtimes without attention-scope
support, continue evaluating questions independently. Packing does not combine
unrelated requests, apply to other decision protocols, or increase the maximum
size of an individual prompt.

Model-backed compatibility has been exercised for LFM3 d1 text and Omni media
decisions, not decision quality. The other additional protocols, including
Granite Switch, H2O Lightning, and LFM2-D1-Omni, still need model-backed
validation. Protocol support alone is not a quality guarantee.

A response is keyed by the caller's question IDs:

```json
{
  "model": "chaoliangUNSW/Jev-Style-0.8B-Decision-v3-Q8_0",
  "answers": {
    "route": {
      "type": "choice",
      "choice": "billing",
      "probabilities": {
        "billing": 0.96,
        "technical_support": 0.03,
        "sales": 0.01
      },
      "confidence": 0.96
    },
    "urgency": {
      "type": "score",
      "score": 2.7,
      "legend": {
        "0": "not urgent",
        "1": "normal",
        "2": "urgent",
        "3": "critical"
      },
      "probabilities": {
        "0": 0.01,
        "1": 0.04,
        "2": 0.2,
        "3": 0.75
      },
      "confidence": 0.75
    },
    "requires_human": {
      "type": "noul",
      "noul": 0.83
    }
  },
  "usage": {
    "input_tokens": 132,
    "output_tokens": 0
  }
}
```

Decision models read logits directly rather than generating text, so
`output_tokens` is zero. Exact scores and probabilities depend on the model
and request. In `full-protected` mode, both aliases require the same
`decision` endpoint grant.

Call either route with curl:

```shell
make curl-kronk-decide
make curl-kronk-systemone
```

### SDK examples

The bundled SDK reference documents typed decision requests and responses.
Runnable examples are in `examples/decision`, `examples/decision-image`, and
`examples/decision-audio`. From a source checkout:

```shell
make example-decision
make example-decision-image
make example-decision-audio
```

These examples can download models and projectors into the normal Kronk store
and run inference. Media decisions require a compatible decision model,
projector, and systemone template; a text-only conversion cannot accept images
or audio merely because the request includes media.

## 9.9 Tokenization

`POST /v1/tokenize` returns a token **count**, not token IDs:

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "input": "The quick brown fox",
  "apply_template": true,
  "add_generation_prompt": true
}
```

`apply_template` defaults to `false`. When enabled, Kronk wraps the input as a
user message and includes chat-template overhead in the count.
`add_generation_prompt` controls the assistant prefix when the template is
applied and defaults to `true`.

```json
{
  "object": "tokenize",
  "created": 1738857600,
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "tokens": 11
}
```

## 9.10 Models, Image Generation, and Audio Transcription

`GET /v1/models` returns an OpenAI-style list of models and configured model
extensions available locally. It is not limited to models currently loaded in
memory. Each item includes `id`, `object`, `created`, and `owned_by`. The `id`
uses the canonical `provider/modelID` form.
`owned_by` comes from model metadata when available and otherwise defaults to
`kronk`.

`GET /v1/models/{model}` returns the corresponding OpenAI-style model object
for one model ID. It returns `404 Not Found` when the model is not available.

`POST /v1/images/generations` accepts an OpenAI-style text-to-image request
and generates one PNG with a locally installed Malina model bundle:

```json
{
  "model": "sd-1.5",
  "prompt": "A lighthouse during a thunderstorm",
  "size": "512x512",
  "response_format": "b64_json",
  "negative_prompt": "blurry",
  "steps": 20,
  "cfg_scale": 7,
  "seed": -1
}
```

`size` defaults to `512x512`. The response contains `created` and a `data`
array whose single item contains `b64_json`, `seed`, `width`, and `height`.
Only `n: 1`, `response_format: "b64_json"`, and PNG output are supported.

`POST /v1/images/edits` accepts the same controls as multipart form fields and
requires an `image` PNG or JPEG file. The optional `strength` field controls
how far the result may depart from the source and defaults to `0.75`; its range
is greater than zero through `1`. When `size` is omitted, Kronk preserves the
source aspect ratio, scales dimensions down to at most 1024 pixels per side,
and aligns them to multiples of eight. Uploads are limited to 25 MiB. Both image
routes support `negative_prompt`, `steps`, `cfg_scale`, and `seed` and require
the `image-generations` inference permission in `full-protected` mode.

```sh
curl http://localhost:11435/v1/images/edits \
  -F model=sd-1.5 \
  -F prompt='A watercolor illustration at sunset' \
  -F image=@source.png \
  -F strength=0.6 \
  -F steps=20
```

`GET /v1/images/events` is a persistent server-sent event stream for Malina
model-loading and image-generation progress. Each event reports `scope:
"global"`, `step`, `steps`, `percent`, and `seconds_per_step`. The native
callback is process-global, so an event describes server-wide Malina activity
and is not attributable to the client or request consuming the stream. This
route also requires the `image-generations` inference permission in
`full-protected` mode.

For request-local progress instead, set `stream: true` in the generation JSON
body or `stream=true` in the edit multipart fields. The POST returns SSE with
named `progress` events (`scope: "request"`, `stage`, `detail`, `unit`,
`sample_pass`, `step`, `steps`, `percent`), followed by a `result` event containing
the normal image response or an `error` event containing `code` and `message`.
A zero `steps` means unknown total work. Disconnecting requests cooperative
native cancellation. Requests without streaming retain their JSON response.

MOSS Image Edit HQ requires `/v1/images/edits` and dimensions divisible by 16.
Qwen Image 2.1 requires dimensions divisible by 32; Qwen and Klein Base edit
with reference conditioning rather than generic img2img. Automatic edit sizes
align to each model's required multiple. Generic `strength` does not control
these three editing workflows. Klein Base defaults to CFG 4 and Qwen to CFG 6;
both default to 20 steps. Other image models retain CFG 7.

ControlNet, ADetailer, video generation, and upscaling remain available through
the Malina SDK rather than the model-server API.

`POST /v1/audio/transcriptions` accepts multipart audio uploads and uses the
Bucky speech-to-text runtime. `POST /v1/audio/translations` accepts the same
file, model, prompt, temperature, and response-format fields and translates
speech from a supported language into English. Their request fields, formats,
and administrative operations are documented in
[Chapter 18](https://www.kronkai.com/manual#1861-request-and-response).

## 9.11 Kronk Administration

These routes manage the llama.cpp runtime, local GGUF models, and the personal
model catalog. Mutating routes may stream progress or perform network and disk
operations. Clients should use the exact `/v1/kronk/...` prefix; the shorter
`/v1/libs`, `/v1/models/pull`, and `/v1/catalog` forms are not aliases.

### Libraries

| Method and path | Purpose |
| ---------------- | ------- |
| `GET /v1/kronk/libs` | Show the active llama.cpp library installation and upgrade state |
| `GET /v1/kronk/libs/integrity` | Hash and verify the selected llama.cpp bundle against Yzma's release manifest |
| `GET /v1/kronk/libs/combinations` | List supported operating-system, architecture, and processor combinations |
| `GET /v1/kronk/libs/installs` | List installed library bundles |
| `POST /v1/kronk/libs/pull` | Install a library bundle and stream progress |
| `DELETE /v1/kronk/libs/installs` | Remove the bundle selected by `arch`, `os`, and `processor` query parameters |

`POST /v1/kronk/libs/pull` accepts optional `arch`, `os`, `processor`, and
`version` query parameters. Supply `arch`, `os`, and `processor` together for a
cross-platform bundle; omit all three to operate on the active platform. A
version can be externally pinned as `VERSION@sha256:<64-hex-digest>`. Yzma
checks the raw release-manifest bytes against that digest and then verifies the
selected archive before extraction.

`GET /v1/kronk/libs/integrity` hashes the installed files and compares them
with the file digests in Yzma's release manifest. Its optional `version` query
parameter accepts the same pinned syntax, allowing the caller to supply the
trusted manifest digest rather than trusting the server's install record or
manifest host. The response identifies the backend, version, platform triple,
overall result, per-file states, and changed, missing, or unexpected counts.
Kronk's default llama.cpp version already carries its published manifest
digest, so default downloads and startup verification use the authenticated
manifest without an operator-supplied version.

Every successful runtime-integrity response includes `verified_at`,
`bundle_manifest_version`, and `bundle_digest`. The digest is a stable identity
for the selected runtime files, independent of archive serialization. The
response also exposes per-file verification evidence. When verification fails,
the digest and verification time are omitted.

This digest identifies the installed bytes; it does not establish that they are
acceptable. Compare it with an allowlist obtained outside the server's mutable
runtime environment. `manifest_authenticated` separately reports whether the
publisher manifest was authenticated by an externally supplied pin.

Verification requires a Yzma install record and a release manifest containing
per-file hashes. A release or upstream asset with archive hashes only returns
an error rather than claiming the installed files are verified.

### Models

| Method and path | Purpose |
| ---------------- | ------- |
| `GET /v1/kronk/models` | List locally installed GGUF models with Kronk metadata |
| `GET /v1/kronk/models/integrity` | List local artifact digests and persisted verification evidence without hashing model files |
| `GET /v1/kronk/models/integrity/{model}` | Return integrity information for one local model without inspecting other models |
| `GET /v1/kronk/models/{model}` | Show detailed metadata and effective configuration for one model |
| `GET /v1/kronk/models/ps` | List models currently loaded in the pool |
| `GET /v1/kronk/models/imc-sessions` | List active incremental-message-cache sessions |
| `POST /v1/kronk/models/index` | Rebuild the local model index |
| `POST /v1/kronk/models/pull` | Download a model and optional companion files and stream progress |
| `POST /v1/kronk/models/autotune` | Resolve an automatically tuned runtime configuration for a model |
| `POST /v1/kronk/models/vram` | Estimate model memory use for the requested runtime settings |
| `POST /v1/kronk/models/unload` | Unload a model or playground instance from the pool |
| `DELETE /v1/kronk/models/{model}` | Remove a locally installed model |

The native model list and detail routes are distinct from the OpenAI-compatible
`GET /v1/models` and `GET /v1/models/{model}` routes. Use the native routes for
administration metadata and effective Kronk configuration.

`GET /v1/kronk/models/integrity` returns each indexed physical model with its
weight shards, projection, and MTP artifacts. Each artifact includes the local
filename and size, its Hugging Face SHA-256 digest when available, and one of
these evidence states. For example:

```json
{
  "object": "model_integrity.list",
  "data": [
    {
      "id": "Qwen3-VL-30B-Q4_K_M",
      "owned_by": "unsloth",
      "model_family": "Qwen3-VL-30B-GGUF",
      "status": "unavailable",
      "verified": false,
      "artifacts": [
        {
          "role": "weights",
          "filename": "Qwen3-VL-30B-Q4_K_M.gguf",
          "digest": "sha256:1111111111111111111111111111111111111111111111111111111111111111",
          "size": 18456789012,
          "status": "verified",
          "verified": true,
          "verified_at": "2026-08-07T14:35:09Z"
        },
        {
          "role": "projection",
          "filename": "mmproj-Qwen3-VL-30B-Q4_K_M.gguf",
          "size": 734567890,
          "status": "unavailable",
          "verified": false,
          "reason": "digest_unavailable"
        }
      ]
    }
  ]
}
```

Use `GET /v1/kronk/models/integrity/{model}` when only one model is needed. It
reads the index and inspects sidecars and filesystem metadata only for that
model. The response is the matching model object directly, without the list
envelope:

```json
{
  "id": "Qwen3-VL-30B-Q4_K_M",
  "owned_by": "unsloth",
  "model_family": "Qwen3-VL-30B-GGUF",
  "status": "verified",
  "verified": true,
  "artifacts": [
    {
      "role": "weights",
      "filename": "Qwen3-VL-30B-Q4_K_M.gguf",
      "digest": "sha256:1111111111111111111111111111111111111111111111111111111111111111",
      "size": 18456789012,
      "status": "verified",
      "verified": true,
      "verified_at": "2026-08-07T14:35:09Z"
    }
  ]
}
```

The targeted route returns `404 Not Found` when the model is not present in the
local index. It is preferable to the collection route on installations with a
large model inventory when a caller needs only one model.

The response envelope and model fields are:

| Field | Meaning |
| ----- | ------- |
| `object` | Always `model_integrity.list`. |
| `data` | Models physically present in the local model index. Configured extension aliases are not duplicated here. |
| `id` | Kronk model ID from the local index. |
| `owned_by` | Provider or organization directory containing the model. |
| `model_family` | Model-family directory containing the artifacts. |
| `status` | Least trustworthy status among the model's required artifacts: `unavailable`, then `stale`, then `unverified`, then `verified`. |
| `verified` | `true` only when every required artifact has status `verified`. |
| `artifacts` | Physical weight shards followed by an optional projection and optional MTP drafter. |

Each artifact provides:

| Field | Meaning |
| ----- | ------- |
| `role` | `weights`, `projection`, or `mtp`. Each weight shard is a separate artifact. |
| `filename` | Basename of the local artifact. |
| `digest` | Hugging Face Git LFS SHA-256 identity in `sha256:<hex>` form. Omitted when unavailable. |
| `size` | Current local file size in bytes. It is `0` when an indexed file is absent. |
| `status` | Current evidence state described below. |
| `verified` | Convenience boolean that is `true` only for status `verified`. |
| `verified_at` | UTC time of the last successful full-file verification. Omitted when no usable verification record exists. |
| `reason` | Machine-readable explanation when applicable: `digest_unavailable` or `file_metadata_changed`. |

Artifact statuses mean:

- `verified` — the published digest, persisted verification record, and current
  file size and modification time agree;
- `unverified` — a published digest exists, but no persisted verification
  record exists;
- `stale` — persisted verification or current file metadata no longer agrees;
- `unavailable` — the published digest sidecar is missing or malformed.

This endpoint reads only the model index, small sidecar files, and filesystem
metadata. It does not hash model contents or freshly verify their bytes. A
`verified` result means Kronk previously hashed that artifact successfully and
the tracked file metadata has not changed since. It does not prove the current
bytes through a new content read.

### Catalog

| Method and path | Purpose |
| ---------------- | ------- |
| `GET /v1/kronk/catalog` | List personal catalog entries and local validation state |
| `GET /v1/kronk/catalog/{id...}` | Show one catalog entry; the ID may contain slashes |
| `POST /v1/kronk/catalog/lookup` | List GGUF files for a HuggingFace repository or URL |
| `POST /v1/kronk/catalog/resolve` | Resolve a model source to canonical download files without downloading |
| `POST /v1/kronk/catalog/reconcile` | Reconcile catalog metadata with locally installed models |
| `DELETE /v1/kronk/catalog/{id...}` | Remove a catalog entry and its downloaded and cached files |

`POST /v1/kronk/catalog/lookup` accepts `{"input":"..."}`. The resolve route
accepts `{"source":"..."}` and may add successfully resolved metadata to the
personal catalog even though it does not download model files.

## 9.12 Bucky and Malina Administration

The Bucky management API mirrors the library and model lifecycle for the
whisper.cpp backend:

| Method and path | Purpose |
| ---------------- | ------- |
| `GET /v1/bucky/libs` | Show the active whisper.cpp library installation |
| `GET /v1/bucky/libs/integrity` | Hash and verify the selected whisper.cpp bundle against Bucky's release manifest |
| `GET /v1/bucky/libs/combinations` | List supported platform combinations |
| `GET /v1/bucky/libs/installs` | List installed library bundles |
| `POST /v1/bucky/libs/pull` | Install a library bundle and stream progress |
| `DELETE /v1/bucky/libs/installs` | Remove the selected library bundle |
| `GET /v1/bucky/models` | List installed whisper models |
| `GET /v1/bucky/models/catalog` | List the bundled short-name model catalog |
| `POST /v1/bucky/models/pull` | Download a whisper model and stream progress |
| `GET /v1/bucky/models/{model}/details` | Show model header and file details |
| `DELETE /v1/bucky/models/{model}` | Remove an installed whisper model |

`POST /v1/bucky/libs/pull` accepts the same optional platform and `version`
query parameters as the Kronk library route. Bucky always verifies the selected
archive against its release manifest before extraction. A version in
`VERSION@sha256:<64-hex-digest>` form also authenticates the manifest itself.
The default Bucky version already includes its published manifest digest.

`GET /v1/bucky/libs/integrity` hashes the installed files. With no `version`
query parameter, Kronk uses the version recorded for the active installation;
the default installation therefore retains its authenticated manifest pin. The
response includes `manifest_authenticated` and `source` in addition to the
common library integrity fields.

See [Chapter 18](https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription)
for installation, model naming, transcription formats, and Bucky-specific
runtime behavior.

### Malina Models and Runtime Integrity

The Malina management API exposes installed text-to-image bundles and the
selected stable-diffusion.cpp runtime identity:

| Method and path | Purpose |
| ---------------- | ------- |
| `GET /v1/malina/models` | List installed model bundles intended for basic text-to-image generation |
| `GET /v1/malina/libs/integrity` | Hash and verify the selected stable-diffusion.cpp bundle against Malina's trusted manifest |

The integrity endpoint accepts an optional `version` query parameter, including
`VERSION@sha256:<64-hex-digest>`. Its response uses the same canonical bundle
identity and per-file evidence as the llama.cpp and whisper.cpp endpoints and
reports `backend` as `stable-diffusion`.

## 9.13 Operations and Evaluation

| Method and path | Purpose |
| ---------------- | ------- |
| `GET /v1/pool/budget` | Report shared host and device memory budgets and current reservations |
| `GET /v1/devices` | List detected compute devices |
| `GET /v1/diagnose` | Return the JSON diagnostic report; use `bench=true` to include a benchmark |
| `GET /v1/accuracy/functions` | List functions available to the code-recall accuracy test |
| `POST /v1/accuracy/test` | Run one code-recall comparison using `model` and `function` |
| `POST /v1/efficiency/run` | Warm a model, run one prompt, and report throughput measurements |

`GET /v1/diagnose` also accepts optional `model` and `processor` query
parameters for its benchmark. The accuracy request body is
`{"model":"...","function":"..."}`. The efficiency request body contains
`model`, `prompt`, and an optional positive `max_tokens`, which defaults to
512. These evaluation routes can load models and may take several minutes.

## 9.14 Security Administration

| Method and path | Purpose |
| ---------------- | ------- |
| `POST /v1/security/token/create` | Create a token with administrator status or endpoint grants and quotas |
| `GET /v1/security/keys` | List signing keys |
| `POST /v1/security/keys/add` | Create a signing key |
| `POST /v1/security/keys/remove/{keyid}` | Remove a non-master signing key and revoke its tokens |

These routes are authorized by the authentication service. In protected modes
they require an administrator token. Token creation accepts `admin`, `duration`,
and an `endpoints` map of endpoint grants and rate limits. See
[Chapter 12](https://www.kronkai.com/manual#chapter-12-security-and-authentication)
for the request model, key rotation, and the effects of deleting a signing key.

## 9.15 Text-to-Speech

`POST /v1/audio/speech` generates speech from text using an installed Kronk
speech model and its matching audio decoder. It does not use Bucky. All four
supported bundles, installation commands, and model-specific text limits are
listed in [§11.9](https://www.kronkai.com/manual#119-text-to-speech-sdk).

### Request

Send `Content-Type: application/json`. In `full-protected` mode, a nonadmin
token needs the independent `speech` grant; `transcriptions` is not sufficient.
See [Chapter 12](https://www.kronkai.com/manual#124-endpoint-grants-and-rate-limits).

| Field | Type | Behavior |
| ----- | ---- | -------- |
| `model` | string, required | Installed model ID, such as `ggml-org/Kokoro-82M-F32` |
| `input` | string, required | Nonblank UTF-8 text without NUL bytes, at most 64 KiB; model-specific limits also apply |
| `voice` | string, required | `default` or a supported preset in the selected bundle; names are case-sensitive |
| `response_format` | string, optional | `wav` (default), `pcm`, `mp3`, `opus`, `aac`, or `flac`; omission, empty string, or null selects WAV |
| `stream_format` | string, optional | Omission, empty string, null, or `audio` returns buffered audio; `sse` is not supported |
| `speed` | any JSON value, optional | Accepted and ignored; no speed control |
| `instructions` | any JSON value, optional | Accepted and ignored; no style control |

The complete JSON body is limited to 1 MiB, allowing JSON escaping of the
64 KiB decoded text limit. Missing, null, or empty required fields, non-string
values for stored string fields, malformed/trailing JSON, and invalid UTF-8
return 400. Unknown fields are ignored; they do not enable language selection,
reference audio, voice cloning, chat sampling, or a `max_frames` override.

### Generate and save a WAV

Install a bundle first (use `--local` on the same machine and data root as the
server), then send the request. Set `KRONK_TOKEN` to a speech-enabled token for
protected servers; omit the Authorization header for open access.

```shell
kronk model pull --local ggml-org/Kokoro-82M-F32

curl --fail-with-body http://localhost:11435/v1/audio/speech \
  -H "Authorization: Bearer $KRONK_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "ggml-org/Kokoro-82M-F32",
    "input": "Your turn!",
    "voice": "default"
  }' \
  --output speech.wav

afplay speech.wav # macOS; use a WAV player on other systems.
```

HTTP 200 returns raw audio bytes, not JSON or base64. WAV uses
`Content-Type: audio/wav` and contains complete PCM16 little-endian mono audio
with its sample rate in the header. All four currently supported bundles
produce 24 kHz audio.

For headerless samples, add `"response_format": "pcm"` and save as
`speech.pcm`. The response uses `Content-Type: audio/pcm` and contains the
same signed 16-bit little-endian mono samples without a WAV header or
resampling. A raw PCM player must be configured for the model's sample rate
(24 kHz for these bundles), mono, and signed 16-bit little-endian samples.

### Additional formats through ffmpeg

MP3, Opus, AAC, and FLAC require `ffmpeg` on the **server's PATH**, with the
corresponding encoder available. WAV and PCM do not require ffmpeg. For example,
install it with `brew install ffmpeg` on macOS or `sudo apt-get install ffmpeg`
on Debian/Ubuntu, and ensure the service/container can find that executable.

| `response_format` | Content-Type | Container / encoding |
| ----------------- | ------------ | -------------------- |
| `mp3` | `audio/mpeg` | MP3 (`libmp3lame`) |
| `opus` | `audio/ogg` | Ogg Opus (`libopus`); reports a 48 kHz playback rate |
| `aac` | `audio/aac` | AAC in ADTS, not M4A/MP4 |
| `flac` | `audio/flac` | Lossless FLAC |

Set `"response_format": "mp3"` in the request above and change the output
filename to `speech.mp3`; use the other format names and matching extensions
in the same way. MP3, AAC, and FLAC retain the generated 24 kHz mono rate;
Opus uses its codec-specific playback rate. Encoding uses memory and pipes,
not temporary files. Installing ffmpeg on the client alone is not sufficient.

If ffmpeg cannot be found, a compressed-format request returns an actionable
400 before loading a model. A missing encoder or other encoding failure
returns 500; the server never falls back to another format or returns a
successful partial file. A deadline or disconnect cancels encoding as well as
synthesis.

All formats are buffered: successful audio is returned only after synthesis
and any encoding finish. `stream_format: "audio"` does not enable incremental delivery.
Failures return JSON instead of a successful partial audio response. When
using curl, inspect the exit status before playing the output file: an HTTP
error saved by `--fail-with-body` contains JSON, not audio.

### Errors and compatibility

| HTTP status | Meaning |
| ----------- | ------- |
| 400 | Invalid request, unknown voice, unsupported format/stream format, missing ffmpeg for a compressed format, model-specific input limit, or model without supported speech capability |
| 401 / 403 | Missing/invalid token or missing speech grant in a protected mode |
| 404 | Model not installed |
| 429 | Endpoint quota, admission/resource capacity, or autoregressive frame limit exceeded |
| 503 | Pool busy with no evictable model |
| 504 | Request deadline exceeded |
| 500 | Internal synthesis, response-conversion, or ffmpeg encoding failure |

Unknown-voice errors list supported choices, including the `default` alias.
An autoregressive frame-limit failure returns no partial audio; split long
passages into smaller requests rather than treating 429 as successful output.
Kokoro and Tiny-Voca use their own normalized-text/duration limits instead of
the autoregressive frame cap.

This is an OpenAI-compatible subset, not complete speech API parity. Unlike
OpenAI's MP3 default, Kronk defaults to WAV. SSE and true streaming are
unsupported. OpenAI voice names such as `alloy` are not universal
Kronk presets: use `default` or a name supported by the loaded bundle. SDK
reference-audio and language controls are not exposed by this endpoint. There
is no BUI speech playground; the BUI token form can grant speech access.
