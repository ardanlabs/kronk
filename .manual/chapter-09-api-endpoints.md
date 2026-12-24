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

### 9.1 API Conventions

The examples use the default server address, `http://localhost:11435`. JSON
endpoints accept `Content-Type: application/json`. Streaming endpoints use
Server-Sent Events (SSE).

Send a single JSON object per inference request. Trailing whitespace is fine;
another value or other trailing data returns HTTP 400. The following limits
include all fields, base64 data and whitespace, even for chunked uploads:

| JSON request | Maximum body size |
| --- | ---: |
| Chat Completions, Responses, Messages and Decisions | 64 MiB |
| Embeddings, reranking, tokenization and image generation | 8 MiB |
| Speech | 1 MiB |

Decisions accept up to 128 nested objects and arrays, counting the root object.
Split oversized batches, shorten histories or resize inline media before retrying.

#### Authorization

| Mode             | Model discovery | Inference                     | Management  |
| ---------------- | --------------- | ----------------------------- | ----------- |
| `open` (default) | Public          | Public                        | Public      |
| `management`     | Public          | Public                        | Admin token |
| `authenticated`  | Valid token     | Valid token                   | Admin token |
| `full-protected` | Valid token     | Endpoint grant or admin token | Admin token |

Send a token in the request header when required. The examples assume open
access unless they show this header:

```text
Authorization: Bearer <token>
```

External auth providers must also be configured to enforce authentication. See
[Chapter 12](https://www.kronkai.com/manual#chapter-12-security-and-authentication)
for token creation, endpoint grants, and rate limits.

#### HTTP errors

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

Use the status and error message together to choose the next action:

| HTTP status | What to do                                                                                             |
| ----------- | ------------------------------------------------------------------------------------------------------ |
| 400         | Correct the request or select a model that supports the operation.                                     |
| 401 / 403   | Check the token, its expiry, and the required grant or admin access.                                   |
| 404         | Check the route, installed model ID, and URL encoding.                                                 |
| 409         | Resolve the conflict with the current resource state before retrying.                                  |
| 429         | Wait for a quota or admission limit to clear. For memory or model limits, reduce the workload instead. |
| 500 / 501   | Check the server logs for a failure or select a supported operation.                                   |
| 503         | Wait for capacity or unload an idle model.                                                             |
| 504         | Shorten the request or review the inference deadline and queue time.                                   |

See [Chapter 8 §8.11](https://www.kronkai.com/manual#811-diagnosing-server-and-resource-problems)
for resource and timeout errors.

#### Recognizing a complete response

Errors before streaming begins use the JSON error format and HTTP status above.
Once SSE headers have been sent, a generation failure is reported inside the
stream and the HTTP status cannot change. Clients must check stream error
records rather than treating HTTP 200 as successful completion.

| API                                | Normal end                                          | What else to check                                                                                     |
| ---------------------------------- | --------------------------------------------------- | ------------------------------------------------------------------------------------------------------ |
| Chat Completions                   | A final choice, optional usage chunk, then `[DONE]` | An `error` record can also precede `[DONE]`. Inspect `finish_reason` for an output limit or tool call. |
| Responses                          | `response.completed`                                | `response.incomplete` reports an output limit. `response.failed` and `error` report failures. |
| Messages                           | `message_stop`                                      | Check `stop_reason` in `message_delta` and watch for an `error` event.                                 |
| Streaming image generation or edit | `result`                                            | `error` reports a failure. The separate global progress feed has no per-request result.                |
| Speech                             | Complete audio body                                 | Errors return JSON. Speech does not support SSE.                                                       |

Treat a disconnected stream without its expected terminal record as interrupted.

### 9.2 Endpoint Overview

| Method and path                 | Purpose                           | Grant in `full-protected` |
| ------------------------------- | --------------------------------- | ------------------------- |
| `POST /v1/chat/completions`     | OpenAI-style chat                 | `chat-completions`        |
| `POST /v1/responses`            | OpenAI-style responses            | `responses`               |
| `POST /v1/messages`             | Anthropic-style messages          | `messages`                |
| `POST /v1/embeddings`           | Embed text                        | `embeddings`              |
| `POST /v1/rerank`               | Rank documents                    | `rerank`                  |
| `POST /v1/reranking`            | Alias for `/v1/rerank`            | `rerank`                  |
| `POST /v1/systemone`            | Evaluate decision questions       | `decision`                |
| `POST /v1/decide`               | Alias for `/v1/systemone`         | `decision`                |
| `POST /v1/tokenize`             | Count tokens                      | `tokenize`                |
| `GET /v1/models`                | List available models             | None                      |
| `GET /v1/models/{model}`        | Retrieve one model                | None                      |
| `POST /v1/images/generations`   | Generate an image                 | `image-generations`       |
| `POST /v1/images/edits`         | Edit an image                     | `image-generations`       |
| `GET /v1/images/events`         | Follow server-wide image progress | `image-generations`       |
| `POST /v1/audio/speech`         | Generate buffered speech          | `speech`                  |
| `POST /v1/audio/transcriptions` | Transcribe audio                  | `transcriptions`          |
| `POST /v1/audio/translations`   | Translate audio into English      | `transcriptions`          |

Model discovery requires a valid token in both protected inference modes,
even though it has no endpoint grant. Sections 9.11 through 9.14 cover
management routes. Speech requests are described in [§9.15](#915-text-to-speech).

### 9.3 Chat Completions and Tool Calls

`POST /v1/chat/completions` accepts an OpenAI-style `model` and `messages`
request:

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "messages": [
    { "role": "system", "content": "Be concise." },
    { "role": "user", "content": "What is the capital of France?" }
  ]
}
```

A non-streaming response contains one entry in `choices` with an assistant
`message` and a `finish_reason`. The response also includes token `usage`.
Thinking models can return
`reasoning_content`. Set the top-level `enable_thinking` boolean to request or
suppress thinking when the model and its chat template support that option.

The optional `n` field may be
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

For a streamed tool call, group `delta.tool_calls` by `index`. The function
name can arrive before its arguments. Append argument strings in arrival order
and wait for `finish_reason: "tool_calls"` before parsing and validating the
arguments. The final delta can be empty.

`usage.completion_tokens` includes all generated tokens, including reasoning,
control, and tool-call syntax that does not appear as
assistant text. `usage.completion_tokens_details.reasoning_tokens` reports the
reasoning subset. `usage.total_tokens` is the sum of `prompt_tokens` and
`completion_tokens`.

#### Tool calls

Add OpenAI-style function definitions in `tools` and use
`"tool_choice": "auto"` to let the model select one. Tool calling requires a
compatible model, chat template, and output parser; adding `tools` cannot give
an incompatible model tool-calling ability. Use `"none"` to withhold tools and
prevent structured tool-call output, `"required"` to request a call from a
compatible model template, or the OpenAI forced-function object to limit the
request to one declared function. With required or forced selection, generation
fails if the model calls a function outside the selection or finishes normally
without a call. A token limit or a client-supplied stop sequence can still end
generation without a call. Wait for successful completion before executing a
streamed call.

For example, send this request to `POST /v1/chat/completions`:

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "messages": [{ "role": "user", "content": "What is the weather in Paris?" }],
  "tools": [
    {
      "type": "function",
      "function": {
        "name": "get_weather",
        "description": "Get current weather for a city.",
        "parameters": {
          "type": "object",
          "properties": { "location": { "type": "string" } },
          "required": ["location"]
        }
      }
    }
  ],
  "tool_choice": "auto"
}
```

If the model requests the tool, `choices[0].message` can look like this:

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

Your application validates and executes the requested function. Append the
assistant message and one `tool` result per call, matching each `tool_call_id`
to the returned `id`. Send the full conversation to the same endpoint:

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "messages": [
    { "role": "user", "content": "What is the weather in Paris?" },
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
    },
    {
      "role": "tool",
      "tool_call_id": "call_abc123",
      "content": "18 °C and sunny"
    }
  ]
}
```

Read the answer from `choices[0].message.content`. Include `tools` again if
you want to allow more calls. To select a specific declared function, set
`tool_choice` to `{"type":"function","function":{"name":"get_weather"}}`.

### 9.4 Responses API

`POST /v1/responses` accepts `input` as a string:

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "input": "Explain quantum computing in simple terms."
}
```

For conversations, send an array of messages, reasoning items, function calls
and call results. For a single user turn, you can instead send a flat array of
`input_text` and `input_image` parts. To include those parts alongside history,
put them in a message's `content` array. Mixing parts and history items at the
top level returns HTTP 400.

A non-streaming response places generated messages or function calls in `output`. Tools use
Responses-style tool definitions. `tool_choice` accepts `"none"`, `"auto"`,
or `"required"`. Select a specific function with the Responses form
`{"type":"function","name":"get_weather"}`. The same selection rules apply as
for Chat Completions.

In both modes, `output` is `[]` when the model produces no items. Message and
reasoning items appear in the order their text first appears. A reasoning-only
response has no empty assistant message. A call without arguments uses the
string `"{}"`.

This is a compatible inference interface, not a stored-response service. Send
the full conversation and function-call results in `input`;
`previous_response_id` does not retrieve earlier turns, and `store` does not
enable response persistence. File and `input_file` content parts are rejected.

For example, after executing a returned `function_call`, send its `arguments`
and `call_id` back with the original user message and a `function_call_output`
that references the same `call_id`. Both items require a nonblank string
`call_id`. A `function_call` also requires a nonblank string `name` and an
`arguments` string containing a JSON object. Use the call ID, not the output
item's `id`:

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "input": [
    { "role": "user", "content": "What is the weather in Paris?" },
    {
      "type": "function_call",
      "call_id": "call_abc123",
      "name": "get_weather",
      "arguments": "{\"location\":\"Paris\"}"
    },
    {
      "type": "function_call_output",
      "call_id": "call_abc123",
      "output": "18 °C and sunny"
    }
  ]
}
```

Responses-native `text.format` supports `text`, `json_object`, and `json_schema`.
For `json_schema`, provide a nonempty `name` and a `schema` object; optional
`description` and `strict` are retained in response metadata. The supported
schema subset is described in [Chapter 10 §10.6](https://www.kronkai.com/manual#106-structured-output).
For example:

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "input": "Return a language name.",
  "text": {
    "format": {
      "type": "json_schema",
      "name": "language",
      "schema": { "type": "string" }
    }
  }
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

Use `max_output_tokens` to set the Responses output limit. It takes precedence
over both compatibility aliases, `max_completion_tokens` and `max_tokens`,
in that order. As a Kronk extension, `stop` accepts a string or an array of up to four
strings and ends generation when one is encountered; the matched sequence is
omitted from the output. When the output-token limit is reached, the response
has `status: "incomplete"`, `completed_at: null`, and:

```json
{ "incomplete_details": { "reason": "max_output_tokens" } }
```

Output items have the same `incomplete` status. Usage reports all generated
output tokens in `output_tokens`, including reasoning and tool-call syntax;
`output_tokens_details.reasoning_tokens` supplies the reasoning subset, and
`total_tokens` includes both input and output.

With `"stream": true`, each SSE record has a named event and matching JSON
payload. Read `response.usage` from `response.completed` or
`response.incomplete`. Unlike Chat Completions, Responses includes these
totals automatically, without `stream_options.include_usage`. A text response
commonly includes:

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

On `response.failed`, read `response.error.code` and `response.error.message`
from the embedded response. On a standalone `error` event, read the top-level
`message` instead. Both end the stream. If the connection closes before any
terminal event, discard the in-progress snapshot as an incomplete result.

### 9.5 Anthropic Messages API

`POST /v1/messages` provides an Anthropic-style interface. `model` and a
positive `max_tokens` are required:

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "max_tokens": 256,
  "system": "Be concise.",
  "messages": [{ "role": "user", "content": "What is the capital of France?" }]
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

### 9.6 Embeddings

`POST /v1/embeddings` accepts one string or an array of strings:

```json
{
  "model": "Qwen/Qwen3-Embedding-0.6B-Q8_0",
  "input": ["First document", "Second document"]
}
```

The response contains `object`, `created`, `model`, a `data` array, and
`usage`. Each data item has an `index` and an `embedding` vector. Use an
embedding model with sequence pooling. A filename containing `embedding` does
not make a generation model compatible. Models without sequence pooling fail
to load for embedding.

Inputs exceeding the model's effective token limit are rejected by default.
Set `truncate: true` to truncate them; the default
`truncate_direction: "right"` drops the end, while `"left"` drops the beginning.
The effective limit can include batch limits as well as the context window.
Kronk includes the vocabulary's special tokens in the limit and in `usage`.
Do not manually append an end token. Truncation preserves required beginning
and end tokens, including a final separator for WordPiece models.

Omit `dimensions` for the full vector. For models that support shorter vectors,
set it to a positive integer no larger than the model's output width. Kronk
selects the first `dimensions` values before L2 normalization. Invalid inputs
and dimensions return HTTP 400.

Each request accepts up to 2,048 inputs and 4,194,304 returned vector values
in total. For example, at 4,096 dimensions, send up to 1,024 inputs per request.
Split larger batches or reduce `dimensions` where the model supports it.

### 9.7 Reranking

`POST /v1/rerank` and `POST /v1/reranking` are equivalent. Supply a reranker
model, a query, and a nonempty array of at most 2,048 documents. `top_n`
limits the results, not the number of documents scored:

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
    {
      "index": 0,
      "relevance_score": 0.91,
      "document": "Machine learning is a branch of artificial intelligence."
    }
  ],
  "usage": { "prompt_tokens": 24, "total_tokens": 24 }
}
```

Documents are omitted from results by default. Set `return_documents` to
`true` when the response should include their text. Omit `top_n` to return all
documents or set it to a positive integer. Values larger than the document
count return all documents. Invalid queries, document arrays, oversized pairs
and invalid `top_n` values return HTTP 400.

#### Model compatibility and scores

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

BGE-style scores range from 0 to 1. Scores are model-specific:
do not reuse filtering thresholds across rerankers without evaluating them on
representative queries and documents.

Each formatted query-document pair, including prompt and special tokens, must
fit the context window and batch token limits. Kronk rejects oversized pairs
without truncation. Shorten or split the document, or
increase `context-window`, `prefill-batch-size`, and `physical-batch-size` as
needed within the model's supported limits.

### 9.8 Decisions

`POST /v1/decide` and `POST /v1/systemone` accept the same request and return
one answer per question about a shared `state`. Use a decision model. Its
protocol determines which inputs it accepts, how it scores answers, and
whether asking several questions together can change the results.

#### Decision requests

Supply a model ID, shared JSON state, and a nonempty `questions` object.
Choose a distinct ID for each question. For example, save this request as
`decision.json`:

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

Send it to the server with the decision model installed:

```shell
curl --fail-with-body http://localhost:11435/v1/decide \
  -H 'Content-Type: application/json' \
  --data-binary @decision.json
```

#### Question types

Each question needs a `type`. Include `instructions` unless the protocol
allows you to omit them. Use `criteria` to define the possible answers.

| Type     | Request criteria                                                                | Response                                                                 |
| -------- | ------------------------------------------------------------------------------- | ------------------------------------------------------------------------ |
| `choice` | Object whose keys are option names and values describe each option              | Selected `choice`, option `probabilities`, and `confidence`              |
| `score`  | Ordered array of 2–10 levels by default, 1–255 for H2O Lightning, or 2–256 for Nemotron | Numeric `score`, level `legend`, level `probabilities`, and `confidence` |
| `noul`   | Optional object with `false` and `true` descriptions                            | Probability of `true` in `noul`, from 0 through 1                        |

Most protocols, including Kev, accept 1–255 options per `choice` question.
Check the model's limits on individual questions and on the entire request:

- NVIDIA Nemotron 3.5 Decision accepts up to 512 questions per request.
  Each `choice` question needs 2–256 options and each `score` question needs
  2–256 levels. The state and each individual question must fit together
  in the context window.
- Decision2 accepts 2–255 options per choice question. Two questions with
  128 options each are valid if each prompt fits.
- Clef and Clef Omni allow 255 scores across the entire request. Count one
  per choice option, one per score level, and two per `noul` question.
  For example, 127 two-option questions fit this limit, but 128 do not.
- OpenJEV with a `systemone` template accepts at most 52 options. Other
  OpenJEV models compare larger sets in groups, then compare the winners.
- Models that assign a label to each option need enough usable single-token
  labels for all options or score levels. The available labels depend on the model.

Field order can affect results. Keep the order of state fields,
questions, instructions, and criteria stable when comparing runs. Nemotron, Nimble, and
both LFM3 d1 protocols preserve nested field order. Lev and Decision2 sort
structured state keys. Clef sorts structured keys and choice options.

#### Decision responses

Match `answers` to your question IDs. Score levels start at zero, so the
four urgency levels below run from 0 to 3. A fractional score is possible
even when every level is an integer. For example:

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
      "confidence": 0.94
    },
    "urgency": {
      "type": "score",
      "score": 2.69,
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
      "confidence": 0.69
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

Decision answers do not generate text, so `usage.output_tokens` is zero.
`confidence` measures how strongly the model favors an answer. It need not
equal the winning probability. Evaluate thresholds on representative data
before applying them to a different model or protocol.

#### Protocol compatibility

Kronk selects the protocol from the installed model. Unless noted below,
provide instructions for every question and use text or structured JSON
without media attachments.

| Protocol or family           | Request and answer behavior                                                                                                                                                                   |
| ---------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| OpenJEV and Jev-Style        | Choice confidence compares the winning probability with a uniform distribution. Score confidence reflects how closely the probabilities cluster around the most likely level.                 |
| Laya/Julia, Lev, Kev, Nimble | Text and structured inputs only. Use the model's supported criteria and check the returned legend for scores.                                                                                 |
| Clef                         | Vision-capable models accept images with a compatible projector and image-capable `systemone` template.                                                                                       |
| `cloudflare-clef-omni`       | Accepts image and audio state with a compatible projector. Spoken instructions are unsupported.                                                                                               |
| `pplx-decider`               | Evaluates each question independently.                                                                                                                                                        |
| `granite-switch`             | Requires non-null state and a model with the embedded decision adapter and template. Evaluates questions independently and reports the probability-weighted mean score.                       |
| `h2o-lightning`              | Requires non-null state. Omitted or empty instructions use the default question. Choice and score counts cannot exceed the model's label count or 255. Scores are probability-weighted means. |
| `lfm2-d1`                    | Returns model-calibrated option probabilities.                                                                                                                                                |
| `lfm2-d1-omni`               | Accepts null state. Text only, even with a projector. Reports the probability-weighted mean score.                                                                                            |
| `lfm3-d1`                    | Reports the median score level. Choice and score confidence equal the highest answer probability.                                                                                             |
| `lfm3-d1-omni`               | Same scoring as `lfm3-d1`, with image and audio state and spoken instructions when a compatible projector is installed.                                                                       |
| `nvidia-nemotron-decision`   | Accepts text and structured JSON only. Scores are probability-weighted means of zero-based levels. Choice and score confidence follow the same rules as OpenJEV and Jev-Style. |
| `vllm-decision2`             | Requires text, object, or array state and at least two choice options. Confidence measures how concentrated the answer probabilities are using normalized entropy.                            |
| `vllm-d3`                    | Omitted or empty instructions use the default question. Uses the same confidence measure as Decision2.                                                                                        |

For Nemotron, the HTTP request must include `state`, but its value can be
`null`. If you omit `instructions` or set them to `null`, Kronk sends the
model a null question. Nemotron has no default question. An empty string
stays an empty string.

#### Images and audio

Send media separately from `state`. Use nonempty base64 strings or base64
data URLs such as `data:image/jpeg;base64,...` and `data:audio/wav;base64,...`.
Kronk does not fetch remote URLs or interpret attachments nested inside
`state`. Video is unsupported. A projector alone cannot enable media on a
text-only model. See [Chapter 11](https://www.kronkai.com/manual#chapter-11-multimodal-models)
for media and projector requirements.

| Model               | Top-level fields and order before `state`                                                          |
| ------------------- | -------------------------------------------------------------------------------------------------- |
| Vision-capable Clef | `images` only, in array order. Use JPEG, PNG, GIF, or WebP.                                        |
| LFM3 d1 Omni        | `images` first, then the image and audio entries in `files` in array order.                        |
| Clef Omni           | `images` and mixed `files`. All images precede all audio clips, preserving order within each kind. |

Only LFM3 d1 Omni accepts spoken question instructions. Replace the placeholder
with the encoded audio in this example:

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

#### Input limits and concurrency

The formatted prompt must fit `context-window`. Media counts toward
`usage.input_tokens` and the prompt limit. For Kev, Laya/Julia, Clef and
Clef Omni, each prompt must also fit one physical batch. If the prompt exceeds
that batch, shorten it or increase `prefill-batch-size` in the model configuration.
For Kev, start with the default `prefill-batch-size: 2048`. Larger batches can
reserve substantially more GPU memory even for short prompts.

Requests that exceed option, label, or prompt limits return HTTP 400
(`invalid_argument`). In the Go SDK, check `model.ErrDecisionRequest` for
option or label counts and `model.ErrDecisionBudget` for prompt limits.
Limit the number and dimensions of images from untrusted
sources. See [Chapter 3](https://www.kronkai.com/manual#chapter-3-model-configuration)
for context and batch settings.

- Laya/Julia trims each option to 48 text tokens and may shorten options
  further or trim the question to meet the model's head target. It preserves
  the state. The model reserves at least eight tokens for the question and
  four per option including its marker, so the head can exceed that target.
  The context and physical batch limits still apply to the resulting prompt.
- H2O Lightning limits state to 32,000 tokens before escaping special tokens.
- LFM2 d1 Omni limits a prompt to the smaller of 16,384 tokens and the context
  window. For `n` options, the question budget is `B = max(96, min(24 × n + 32, 8192))`
  tokens, including its control token. Each option allows
  `max(2, floor((B - 3 × n) / n))` tokens, including its leading space and key.
  Two options allow 96 question tokens and 45 tokens per option. State must
  fit the remaining prompt budget.
- Decision2, D3, LFM2 d1 Omni, and both LFM3 d1 protocols can require more
  memory as the context window increases, even with a small prefill batch.
  Increasing `nseq-max` does not increase parallel execution for D3, LFM2 d1
  Omni, or either LFM3 d1 protocol.

With a compatible runtime, LFM3 d1 and LFM3 d1 Omni can evaluate up to 16
questions together within one request. Groups also split at the context
limit. `usage.input_tokens` counts shared state and media once per group.
Probabilities and confidence can differ from asking each question separately.
Changing one question can affect other answers in the same group, even when
the replacement has the same token count.
For independent comparisons, submit one question per request.

Requests with spoken instructions and runtimes without grouping support
evaluate questions separately. Grouping never combines different requests
or raises the limit for a single question. Concurrent requests to the same
LFM3 d1 model run one at a time.

### 9.9 Tokenization

`POST /v1/tokenize` requires a nonempty input string and returns a token
**count**, not token IDs:

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "input": "The quick brown fox",
  "apply_template": true,
  "add_generation_prompt": true
}
```

`apply_template` defaults to `false` for a raw count. When enabled, Kronk
counts a single user message with the model's Chat template defaults,
including thinking and reasoning effort. Set `add_generation_prompt` to
override the model's assistant prefix setting, which defaults to `true`.
Use JSON booleans for both flags. Raw counts ignore `add_generation_prompt`.

```json
{
  "object": "tokenize",
  "created": 1738857600,
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "tokens": 11
}
```

### 9.10 Models, Image Generation, and Audio Transcription

#### Model discovery

`GET /v1/models` returns an OpenAI-style list of models and configured model
variants whose base models are installed locally. A catalog entry alone does
not make a model available. An installed model need not be loaded in memory.
Use `GET /v1/kronk/models/ps` to see loaded models. Each discovery item
includes `id`, `object`, `created`, and `owned_by`. The `id` uses the
canonical `provider/modelID` form, including any variant suffix.
`owned_by` comes from model metadata when available and otherwise defaults to
`kronk`.

`GET /v1/models/{model}` returns the corresponding OpenAI-style model object
for one model ID. It returns `404 Not Found` when the model is not available.
For routes with `{model}`, encode the entire ID as one URL path segment.
For example, use `unsloth/Qwen3-0.6B-Q8_0` in JSON but encode `/` as `%2F`
in the URL:

```shell
curl --fail-with-body http://localhost:11435/v1/models/unsloth%2FQwen3-0.6B-Q8_0
```

#### Image generation and editing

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
is greater than zero through `1`. When `size` is omitted, Kronk scales the
source proportionally to fit within 1024 pixels per side, then rounds down
to the model's required multiple (normally eight). The file must be at most
25 MiB, the entire multipart request at most 26 MiB, and the decoded image
at most 33,554,432 pixels. Resizing that needs more than 256 MiB of temporary
storage is rejected. For very tall or wide inputs, resize locally before
uploading. Both image
routes support `negative_prompt`, `steps`, `cfg_scale`, and `seed` and require
the `image-generations` inference permission in `full-protected` mode.

```shell
curl http://localhost:11435/v1/images/edits \
  -F model=sd-1.5 \
  -F prompt='A watercolor illustration at sunset' \
  -F image=@source.png \
  -F strength=0.6 \
  -F steps=20
```

`GET /v1/images/events` opens a server-wide SSE stream. The first event reports
`scope: "global"` and `status: "connected"`. Subsequent `status: "progress"`
events report Malina sampling only, with `step`, `steps`, `percent`, and
`seconds_per_step`. This feed does not report model loading or identify the
request or client.

For loading and generation progress on one request, set `stream: true` in the
generation JSON body or `stream=true` in the edit multipart fields. Failures
before the first event return a JSON error with an HTTP error status, including
HTTP 429 for an admission timeout. Once streaming begins, the POST returns SSE with
named `progress` events with `scope: "request"`, `step`, `steps`, and `percent`.
Events may also include `stage`, `detail`, `unit`, and `sample_pass`.
The stream ends with a `result` event containing the normal image response
or an `error` event with `error.code`, `error.type`, and `error.message` in
its JSON data.
A zero `steps` means unknown total work. Disconnecting requests cancellation,
which may take time. Requests without streaming return JSON.

Mage-Flow Turbo and MiniT2I B/16 accept text generation only. MiniT2I requires
512×512 and defaults to 100 steps and CFG 6. Both Mage-Flow bundles default
to 4 steps and CFG 1 and require dimensions divisible by 16.

Mage-Flow Edit Turbo and MOSS Image Edit HQ require `/v1/images/edits`.
Automatic sizing rounds both down to multiples of 16. Mage-Flow Edit Turbo
and Klein Base use the upload as a reference. Omit `strength` for reference
edits and MOSS Image Edit HQ. Klein Base defaults to 20 steps and CFG 4.

The HTTP API does not offer ControlNet, ADetailer, video generation, or
upscaling. See [Chapter 19](https://www.kronkai.com/manual#chapter-19-malina-image-generation)
for Malina model requirements and capabilities.

#### Audio transcription and translation

`POST /v1/audio/transcriptions` accepts multipart audio uploads and uses the
Bucky speech-to-text runtime. `POST /v1/audio/translations` accepts the same
file, model, prompt, temperature, and response-format fields and translates
speech from a supported language into English. Their request fields, formats,
and administrative operations are documented in
[Chapter 18](https://www.kronkai.com/manual#1861-request-and-response).

### 9.11 Kronk Administration

These routes manage the llama.cpp runtime, local GGUF models, and the personal
model catalog. Mutating routes may stream progress or perform network and disk
operations. Clients should use the exact `/v1/kronk/...` prefix; the shorter
`/v1/libs`, `/v1/models/pull`, and `/v1/catalog` forms are not aliases.

#### Libraries

| Method and path                   | Purpose                                                                       |
| --------------------------------- | ----------------------------------------------------------------------------- |
| `GET /v1/kronk/libs`              | Show the active llama.cpp library installation and upgrade state              |
| `GET /v1/kronk/libs/integrity`    | Hash and verify the selected llama.cpp bundle against Yzma's release manifest |
| `GET /v1/kronk/libs/combinations` | List supported operating-system, architecture, and processor combinations     |
| `GET /v1/kronk/libs/installs`     | List installed library bundles                                                |
| `POST /v1/kronk/libs/pull`        | Install a library bundle and stream progress                                  |
| `DELETE /v1/kronk/libs/installs`  | Remove the bundle selected by `arch`, `os`, and `processor` query parameters  |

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

#### Models

| Method and path                          | Purpose                                                                                     |
| ---------------------------------------- | ------------------------------------------------------------------------------------------- |
| `GET /v1/kronk/models`                   | List locally installed GGUF models with Kronk metadata                                      |
| `GET /v1/kronk/models/integrity`         | List local artifact digests and persisted verification evidence without hashing model files |
| `GET /v1/kronk/models/integrity/{model}` | Return integrity information for one local model without inspecting other models            |
| `GET /v1/kronk/models/{model}`           | Show detailed metadata and effective configuration for one model                            |
| `GET /v1/kronk/models/ps`                | List models currently loaded in the pool                                                    |
| `GET /v1/kronk/models/slots`             | Inspect processing slots and their current activity by model                                |
| `GET /v1/kronk/models/imc-sessions`      | List active incremental-message-cache sessions                                              |
| `GET /v1/kronk/models/imc-system-caches` | Inspect cached system prompts by model                                                      |
| `POST /v1/kronk/models/index`            | Rebuild the index and return file counts: `verified`, `failed`, `unverified` (no checksum) |
| `POST /v1/kronk/models/pull`             | Download a model and optional companion files and stream progress                           |
| `POST /v1/kronk/models/autotune`         | Resolve an automatically tuned runtime configuration for a model                            |
| `POST /v1/kronk/models/vram`             | Estimate model memory use for the requested runtime settings                                |
| `POST /v1/kronk/models/unload`           | Unload a model or playground instance from the pool                                         |
| `DELETE /v1/kronk/models/{model}`        | Remove a locally installed model                                                            |

Use `GET /v1/kronk/models?extended-config=true` to include resolved model
settings where available. For discovery without administrative metadata, use
[§9.10](#910-models-image-generation-and-audio-transcription). See
[Chapter 5](https://www.kronkai.com/manual#chapter-5-message-caching) for
the difference between conversation sessions and shared system caches.

#### Download or update a model

Send a catalog ID or a model source in `model_url`. This example checks for
updates even if the server already has a complete copy:

```shell
curl --fail-with-body -N http://localhost:11435/v1/kronk/models/pull \
  -H 'Content-Type: application/json' \
  -d '{"model_url":"unsloth/Qwen3-0.6B-Q8_0","update":true}'
```

Omit `update` to reuse complete files. To override a projector, supply
`proj_url`. A `draft` override requires both `method` and `url`. For example,
send this JSON to the same endpoint to select a specific companion:

```json
{
  "model_url": "ggml-org/Inkling-2-Mini-Q8_0",
  "draft": {
    "method": "dflash2",
    "url": "https://huggingface.co/maternion/Inkling-2-Mini-DFlash2-GGUF/resolve/main/Inkling-2-Mini-DFlash2-Draft-BF16.gguf"
  }
}
```

Read each SSE `data` record as JSON. Progress records can include `meta`
and `progress`. A successful pull ends with `status: "downloaded"` and
`model_files`, even when files were reused. `proj_file` and `draft_file`
identify installed companions when present. A failure after HTTP 200 can
appear as an error message in `status`. Do not assume success if the stream
closes without the success record.

Unload a running model before expecting it to use updated files. See
[Chapter 8 §8.6](https://www.kronkai.com/manual#86-catalog-operations) for
source selection and updates, and [Chapter 6](https://www.kronkai.com/manual#chapter-6-speculative-decoding-and-mtp)
for draft compatibility.

#### Model integrity

`GET /v1/kronk/models/integrity` returns each indexed physical model with its
weight shards and any projector or draft companion. Each artifact includes the local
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

`GET /v1/kronk/models/integrity/{model}` returns one model object without
the list envelope. For example, a model with only verified weights returns:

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

| Field          | Meaning                                                                                                                         |
| -------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| `object`       | Always `model_integrity.list`.                                                                                                  |
| `data`         | Models physically present in the local model index. Configured extension aliases are not duplicated here.                       |
| `id`           | Kronk model ID from the local index.                                                                                            |
| `owned_by`     | Provider or organization directory containing the model.                                                                        |
| `model_family` | Model-family directory containing the artifacts.                                                                                |
| `status`       | Least trustworthy status among the model's required artifacts: `unavailable`, then `stale`, then `unverified`, then `verified`. |
| `verified`     | `true` only when every required artifact has status `verified`.                                                                 |
| `artifacts`    | Weight shards followed by an optional projector and optional draft companion.                                                   |

Each artifact provides:

| Field         | Meaning                                                                                                       |
| ------------- | ------------------------------------------------------------------------------------------------------------- |
| `role`        | `weights`, `projection`, `mtp`, or `draft` for a non-MTP companion. Each weight shard is a separate artifact. |
| `filename`    | Basename of the local artifact.                                                                               |
| `digest`      | Hugging Face Git LFS SHA-256 identity in `sha256:<hex>` form. Omitted when unavailable.                       |
| `size`        | Current local file size in bytes. It is `0` when an indexed file is absent.                                   |
| `status`      | Current evidence state described below.                                                                       |
| `verified`    | Convenience boolean that is `true` only for status `verified`.                                                |
| `verified_at` | UTC time of the last successful full-file verification. Omitted when no usable verification record exists.    |
| `reason`      | Machine-readable explanation when applicable: `digest_unavailable` or `file_metadata_changed`.                |

Artifact statuses mean:

- `verified`: the published digest, previous verification, file size, and
  modification time agree.
- `unverified`: a published digest exists without a verification record.
- `stale`: the earlier verification no longer matches the digest or file metadata.
- `unavailable`: the published digest is missing or malformed.

**Neither model integrity route performs a fresh checksum.** A `verified`
result describes a previous successful check with unchanged file metadata.

#### Catalog

| Method and path                    | Purpose                                                                |
| ---------------------------------- | ---------------------------------------------------------------------- |
| `GET /v1/kronk/catalog`            | List personal catalog entries and local validation state               |
| `GET /v1/kronk/catalog/{id...}`    | Show one catalog entry; the ID may contain slashes                     |
| `POST /v1/kronk/catalog/lookup`    | List GGUF files for a HuggingFace repository or URL                    |
| `POST /v1/kronk/catalog/resolve`   | Resolve a model source to canonical download files without downloading |
| `POST /v1/kronk/catalog/reconcile` | Reconcile catalog metadata with locally installed models               |
| `DELETE /v1/kronk/catalog/{id...}` | Remove a catalog entry and its downloaded and cached files             |

`POST /v1/kronk/catalog/lookup` accepts `{"input":"..."}`. The resolve route
accepts `{"source":"..."}` and may add successfully resolved metadata to the
personal catalog even though it does not download model files.

### 9.12 Bucky and Malina Administration

The Bucky management API mirrors the library and model lifecycle for the
whisper.cpp backend:

| Method and path                        | Purpose                                                                          |
| -------------------------------------- | -------------------------------------------------------------------------------- |
| `GET /v1/bucky/libs`                   | Show the active whisper.cpp library installation                                 |
| `GET /v1/bucky/libs/integrity`         | Hash and verify the selected whisper.cpp bundle against Bucky's release manifest |
| `GET /v1/bucky/libs/combinations`      | List supported platform combinations                                             |
| `GET /v1/bucky/libs/installs`          | List installed library bundles                                                   |
| `POST /v1/bucky/libs/pull`             | Install a library bundle and stream progress                                     |
| `DELETE /v1/bucky/libs/installs`       | Remove the selected library bundle                                               |
| `GET /v1/bucky/models`                 | List installed whisper models                                                    |
| `GET /v1/bucky/models/catalog`         | List the bundled short-name model catalog                                        |
| `POST /v1/bucky/models/pull`           | Download a whisper model and stream progress                                     |
| `GET /v1/bucky/models/{model}/details` | Show model header and file details                                               |
| `DELETE /v1/bucky/models/{model}`      | Remove an installed whisper model                                                |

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

#### Malina Models and Runtime Integrity

Use the catalog to find available bundles and the installed list to see which
ones are on disk. Check `basic_text_to_image` and `image_to_image` separately:
an editing bundle can support edits without supporting generation from text.

| Method and path                    | Purpose                                                                                    |
| ---------------------------------- | ------------------------------------------------------------------------------------------ |
| `GET /v1/malina/libs`              | Show the active stable-diffusion.cpp installation                                          |
| `GET /v1/malina/libs/integrity`    | Hash and verify the selected stable-diffusion.cpp bundle against Malina's trusted manifest |
| `GET /v1/malina/libs/combinations` | List supported platform combinations                                                       |
| `GET /v1/malina/libs/installs`     | List installed library bundles                                                             |
| `POST /v1/malina/libs/pull`        | Install a library bundle and stream progress                                               |
| `DELETE /v1/malina/libs/installs`  | Remove the selected library bundle                                                         |
| `GET /v1/malina/models`            | List installed model bundles and their capabilities                                        |
| `GET /v1/malina/models/catalog`    | List available bundles, licenses, access restrictions, capabilities, and files             |
| `POST /v1/malina/models/pull`      | Download a catalog bundle and stream progress                                              |
| `DELETE /v1/malina/models/{model}` | Remove an installed model bundle from disk                                                 |

For a model pull, send the catalog ID as `{"source":"sd-1.5"}`. The final
success status is `downloaded:sd-1.5` for this example. For a library pull,
omit the platform to use the active one or supply `arch`, `os`, and `processor`
together. `version` is optional. Specify all three platform parameters when
removing a library installation.

The integrity endpoint accepts an optional `version` query parameter, including
`VERSION@sha256:<64-hex-digest>`. Its response uses the same canonical bundle
identity and per-file evidence as the llama.cpp and whisper.cpp endpoints and
reports `backend` as `stable-diffusion`.

### 9.13 Operations and Evaluation

| Method and path              | Purpose                                                                    |
| ---------------------------- | -------------------------------------------------------------------------- |
| `GET /v1/pool/budget`        | Report shared host and device memory budgets and current reservations      |
| `GET /v1/devices`            | List detected compute devices                                              |
| `GET /v1/diagnose`           | Return the JSON diagnostic report; use `bench=true` to include a benchmark |
| `GET /v1/accuracy/functions` | List functions available to the code-recall accuracy test                  |
| `POST /v1/accuracy/test`     | Run one code-recall comparison using `model` and `function`                |
| `POST /v1/efficiency/run`    | Warm a model, run one prompt, and report throughput measurements           |

`GET /v1/diagnose` also accepts optional `model` and `processor` query
parameters for its benchmark. The accuracy request body is
`{"model":"...","function":"..."}`. The efficiency request body contains
`model`, `prompt`, and an optional positive `max_tokens`, which defaults to 512. These evaluation routes can load models and may take several minutes.

### 9.14 Security Administration

| Method and path                         | Purpose                                                                |
| --------------------------------------- | ---------------------------------------------------------------------- |
| `POST /v1/security/token/create`        | Create a token with administrator status or endpoint grants and quotas |
| `GET /v1/security/keys`                 | List signing keys                                                      |
| `POST /v1/security/keys/add`            | Create a signing key                                                   |
| `POST /v1/security/keys/remove/{keyid}` | Remove a non-master signing key and revoke its tokens                  |

These routes are authorized by the authentication service. In protected modes
they require an administrator token. Token creation accepts `admin`, `duration`,
and an `endpoints` map of endpoint grants and rate limits. See
[Chapter 12](https://www.kronkai.com/manual#chapter-12-security-and-authentication)
for the request model, key rotation, and the effects of deleting a signing key.

### 9.15 Text-to-Speech

`POST /v1/audio/speech` generates speech from text using an installed Kronk
speech model and its matching audio decoder. It does not use Bucky. All four
supported bundles, installation commands, and model-specific text limits are
listed in [§11.9](https://www.kronkai.com/manual#119-text-to-speech).

#### Request

Send `Content-Type: application/json`. In `full-protected` mode, a nonadmin
token needs the independent `speech` grant; `transcriptions` is not sufficient.
See [Chapter 12](https://www.kronkai.com/manual#124-endpoint-grants-and-rate-limits).

| Field             | Type                     | Behavior                                                                                             |
| ----------------- | ------------------------ | ---------------------------------------------------------------------------------------------------- |
| `model`           | string, required         | Installed model ID, such as `ggml-org/Kokoro-82M-F32`                                                |
| `input`           | string, required         | Nonblank UTF-8 text without NUL bytes, at most 64 KiB; model-specific limits also apply              |
| `voice`           | string, required         | `default` or a supported preset in the selected bundle; names are case-sensitive                     |
| `response_format` | string, optional         | `wav` (default), `pcm`, `mp3`, `opus`, `aac`, or `flac`; omission, empty string, or null selects WAV |
| `stream_format`   | string, optional         | Omission, empty string, null, or `audio` returns buffered audio; `sse` is not supported              |
| `speed`           | any JSON value, optional | Accepted and ignored; no speed control                                                               |
| `instructions`    | any JSON value, optional | Accepted and ignored; no style control                                                               |

The complete JSON body is limited to 1 MiB, allowing JSON escaping of the
64 KiB decoded text limit. Missing, null, or empty required fields, non-string
values for stored string fields, malformed/trailing JSON, and invalid UTF-8
return 400. Unknown fields are ignored; they do not enable language selection,
reference audio, voice cloning, chat sampling, or a `max_frames` override.

#### Generate and save a WAV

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

#### Additional formats through ffmpeg

MP3, Opus, AAC, and FLAC require `ffmpeg` on the **server's PATH**, with the
corresponding encoder available. WAV and PCM do not require ffmpeg. For example,
install it with `brew install ffmpeg` on macOS or `sudo apt-get install ffmpeg`
on Debian/Ubuntu, and ensure the service/container can find that executable.

| `response_format` | Content-Type | Container / encoding                                 |
| ----------------- | ------------ | ---------------------------------------------------- |
| `mp3`             | `audio/mpeg` | MP3 (`libmp3lame`)                                   |
| `opus`            | `audio/ogg`  | Ogg Opus (`libopus`); reports a 48 kHz playback rate |
| `aac`             | `audio/aac`  | AAC in ADTS, not M4A/MP4                             |
| `flac`            | `audio/flac` | Lossless FLAC                                        |

Set `"response_format": "mp3"` in the request above and change the output
filename to `speech.mp3`; use the other format names and matching extensions
in the same way. MP3, AAC, and FLAC retain the generated 24 kHz mono rate;
Opus uses its codec-specific playback rate. Installing ffmpeg on the client
alone is not sufficient.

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

#### Errors and compatibility

| HTTP status | Meaning                                                                                                                                                                            |
| ----------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 400         | Invalid request, unknown voice, unsupported format/stream format, missing ffmpeg for a compressed format, model-specific input limit, or model without supported speech capability |
| 401 / 403   | Missing/invalid token or missing speech grant in a protected mode                                                                                                                  |
| 404         | Model not installed                                                                                                                                                                |
| 429         | Endpoint quota, admission/resource capacity, or autoregressive frame limit exceeded                                                                                                |
| 503         | Pool busy with no evictable model                                                                                                                                                  |
| 504         | Request deadline exceeded                                                                                                                                                          |
| 500         | Internal synthesis, response-conversion, or ffmpeg encoding failure                                                                                                                |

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
