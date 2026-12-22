# Chapter 4: Batch Processing

## Table of Contents

- [4.1 Understanding Batch Processing](#41-understanding-batch-processing)
- [4.2 Admission and Execution Capacity](#42-admission-and-execution-capacity)
- [4.3 The Generation Request Lifecycle](#43-the-generation-request-lifecycle)
- [4.4 Prefill, Generation, and Streaming](#44-prefill-generation-and-streaming)
- [4.5 Timeouts and Cancellation](#45-timeouts-and-cancellation)
- [4.6 Embedding and Reranking](#46-embedding-and-reranking)
- [4.7 How Message Caching Affects Batching](#47-how-message-caching-affects-batching)
- [4.8 Measuring and Tuning Performance](#48-measuring-and-tuning-performance)

---

Kronk can process several requests together on one loaded model. When the
model is busy, a generation request can wait twice: first for admission,
then for a chance to run. Knowing which wait dominates helps you decide
whether to admit more requests, run more at once, or reduce the work per request.

### 4.1 Understanding Batch Processing

The unit of work depends on the task. For generation, a **slot** gives one
request room to process its prompt and generate a response. For embedding
and reranking, a single request can supply many inputs to a batch.

| Workload                             | What `nseq-max` limits per model instance           |
| ------------------------------------ | --------------------------------------------------- |
| Text generation                      | Requests occupying execution slots at the same time |
| Generation with image or audio input | The same slots used by text requests                |
| Embedding                            | Complete inputs evaluated together                  |
| Reranking                            | Complete query-document pairs evaluated together    |

Each generation request keeps its own history, sampling settings, and output.
With `context-window: 32768` and two slots, each request can use up to 32768
tokens of context. An idle slot does not double the other request's limit.
These limits apply in both partitioned and shared KV-cache modes.

Increasing `nseq-max` can improve total throughput when requests overlap.
It also increases generation memory requirements, and each response can take
longer when more requests share the same hardware. For speech transcription
with Bucky, see [Chapter 18](https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription).

### 4.2 Admission and Execution Capacity

**Admission** limits how many requests a model can have in progress, including
requests preparing their prompts or waiting for a slot. **Execution** limits
how many can process prompts and generate responses at once. For generation,
after configuration defaults apply:

```text
Maximum admitted requests = nseq-max × queue-depth
Maximum occupied slots   = nseq-max
```

For example, add the following settings to `~/.kronk/models/model_config.yaml`.
Use the model ID from your requests and restart the server after editing the file.

```yaml
version: 2
models:
  mradermacher/Qwopus3.5-4B-Coder.Q8_0:
    context-window: 32768
    nseq-max: 2
    queue-depth: 2
    admission-timeout: 3m
```

Suppose two responses are streaming when three more requests arrive. If
neither response finishes, the model can admit two more requests. The fifth
request must wait outside the admission limit.

```diagram
                      ┌────── 4 admitted requests ──────┐
 Waiting to enter     │ Preparing or waiting   Running  │
 Request 5       ───▶ │ Requests 3 and 4   ──▶ 1 and 2  │
                      └─────────────────────────────────┘
```

When a running request finishes, a waiting request can use the free slot
and another request can enter. The numbers illustrate capacity. They do not
guarantee the order in which requests start or finish.

`queue-depth` includes the requests already running. At `1`, this model
admits two requests in total. At the default of `2`, it admits four. Raising
the depth to `3` admits six but still leaves only two execution slots. A
deeper queue can absorb a short burst, but it cannot make a busy model run
more requests at once.

### 4.3 The Generation Request Lifecycle

1. **Wait for admission.** If the model has reached its admission limit,
   the request waits until another request leaves or a deadline expires.
2. **Prepare the prompt.** Kronk validates the generation settings and uses
   the model's chat template to format messages, roles, tools, and media.
   The formatted prompt determines how many tokens the model sees. A change
   to a tool definition can change both prompt length and cache reuse.
3. **Wait for a slot.** A prepared request still counts against admission
   while all slots are busy. A conversation has no permanent slot.
4. **Process the prompt and generate output.** The request occupies a slot
   during both phases. When it finishes, fails, or is cancelled, Kronk
   releases the capacity it used. Compatible history can remain available
   for a later request.

Time to first token includes both waits, preparation, processing the uncached
prompt, and producing the first token. A request can therefore start slowly
even if the rest of its response streams quickly.

### 4.4 Prefill, Generation, and Streaming

**Prefill** is the work the model does to process prompt tokens it cannot
reuse. A long prompt can delay another new prompt even when both requests
have slots. Each text prompt keeps its turn until it finishes. The next
waiting slot in rotation can use any remaining text prefill budget in the
same batch. For example, with a 2048-token budget, a prompt that needs 300
more tokens leaves 1748 for other slots. Responses already streaming can
continue during prefill, but clients may see longer pauses between tokens.

By default, Kronk processes up to 2048 text prompt tokens at a time. If a
long prompt interrupts the flow of another response, try these settings
under the model's entry:

```yaml
prefill-batch-size: 2048
prefill-batch-size-while-generating: 512
```

While another slot generates output, Kronk processes up to 512 tokens at a
time for ordinary text prefill and text-only message cache preparation.
Otherwise the 2048-token limit applies. Smaller groups can shorten pauses
in the existing stream at the cost of a longer wait for the new response.
The second setting has no effect with one slot.

If a follow-up request reuses a cached image or audio prefix and adds only
text, Kronk processes the new text in chunks under the same limits. Other
slots can generate between chunks. These limits do not split an image or
audio clip into smaller pieces.

Images and audio can add processing time before the first token. If Kronk
rejects an image because it cannot fit in a single batch, increase
`image-batch-token-capacity` and reload the model. This changes capacity,
not image detail.

Multi-Token Prediction (MTP) uses the same slot limit. With MTP, Kronk
normally uses one physical batch unless you set a positive
`physical-batch-size`. Image requirements can raise the effective size and
context limits can cap it. See [Chapter 3 §3.5](https://www.kronkai.com/manual#35-concurrency-and-batching)
and [Chapter 6](https://www.kronkai.com/manual#chapter-6-speculative-decoding-and-mtp).

Streaming clients receive output as it becomes available. Generation can end
normally when the model finishes its response, a stop condition matches, or
the request reaches `max_tokens`. See [Chapter 9](https://www.kronkai.com/manual#chapter-9-api-endpoints)
for stream formats and [Chapter 10](https://www.kronkai.com/manual#chapter-10-request-parameters)
for output limits.

If a client reads too slowly, Kronk pauses generation for that stream while
other slots continue. The paused stream still occupies its slot. With one
slot, the next request must wait until the stream finishes or is cancelled.

### 4.5 Timeouts and Cancellation

The server's inference deadline runs while a request waits for admission.
Whichever deadline expires first determines the timeout. Before the server
starts the response, the HTTP status distinguishes the two cases:

| Setting                                | Default | Time covered                                                               | HTTP status on timeout |
| -------------------------------------- | ------- | -------------------------------------------------------------------------- | ---------------------- |
| `admission-timeout` (per model)        | `3m`    | Waiting for admission only                                                 | 429 Too Many Requests  |
| `KRONK_WEB_INFERENCE_TIMEOUT` (server) | `60m`   | Entire inference request, including both waits, preparation, and execution | 504 Gateway Timeout    |

For example, if admission takes two minutes, the default server deadline
leaves about 58 minutes for the rest of the request. The three-minute
admission timeout no longer applies. There is no separate slot-wait timeout.
Once streaming begins, a failure can interrupt the response without changing
the HTTP status the client already received.

A caller can cancel while waiting, preparing, or generating. An earlier
caller deadline still applies. A waiting request does not cause Kronk to
cancel a running request. Model shutdown can interrupt pending and active
requests.

If you use the SDK, set an overall deadline on the request context.
`max_tokens` limits output length, not elapsed time. If you stop reading a
stream, cancel its context so Kronk can release the slot without waiting for
you to read the remaining output. If cancellation interrupts a synchronous
`Chat` call before it finishes, the call returns an error rather than treating
partial output as a complete response.

### 4.6 Embedding and Reranking

For embedding and reranking, `nseq-max` limits admitted requests without a
`queue-depth` multiplier. It also limits how many complete inputs can share
a batch. One request can span several batches, and a batch can contain inputs
from several requests.

Each embedding input or formatted reranking query-document pair counts once.
`prefill-batch-size` limits the **combined** tokens in a batch. With
`nseq-max: 8` and `prefill-batch-size: 2048`, assuming each input fits the
model's individual limits:

| Inputs          | Combined tokens | Fits one batch?     |
| --------------- | --------------: | ------------------- |
| 8 × 256 tokens  |            2048 | Yes                 |
| 2 × 1024 tokens |            2048 | Yes                 |
| 9 × 128 tokens  |            1152 | No, too many inputs |
| 8 × 2048 tokens |           16384 | No, too many tokens |

Splitting a request across batches cannot make a single oversized input fit.
Each input must fit the context window and the effective native batch limits.
Embedding and reranking use `prefill-batch-size` for both logical and physical
capacity. The generation setting `physical-batch-size` does not override it.
If a complete input cannot fit in the remaining space, smaller inputs may fill
that space. Deferred inputs take priority in the next batch.

- Embeddings reject oversized inputs by default. Set `truncate: true` to
  discard tokens from the end, or also set `truncate_direction: "left"`
  to discard tokens from the beginning. Required boundary tokens count toward
  the limit and survive truncation.
- Reranking rejects oversized pairs. Shorten the query or split the document,
  allowing room for the model's formatting and special tokens.

### 4.7 How Message Caching Affects Batching

Incremental Message Caching (IMC) can reduce prefill by reusing a compatible
prompt prefix. Some models can also reuse an earlier saved checkpoint when a
conversation changes. Similar wording alone does not guarantee a match.
A cache hit still requires admission and an execution slot.

Releasing a slot does not necessarily discard reusable history. A later
request can benefit from that history without returning to the same slot.
An unrelated request never inherits the previous conversation or its output.

With IMC enabled, omitting `imc-session-capacity` or setting it to `0`
uses the generation admission limit. A positive value must be at least that
large. In the two-slot example, four conversations can stay cached by default.
Setting the capacity to eight lets Kronk retain more conversations while
still admitting four requests and running two. Budget additional host RAM
for the extra history. See [Chapter 5](https://www.kronkai.com/manual#chapter-5-message-caching)
for cache eligibility and invalidation.

### 4.8 Measuring and Tuning Performance

Compare client timing with the `queue-wait` trace span and the
`chat_queue_wait_seconds` histogram. For requests that receive a slot, these
measure the wait from submitting a prepared request until it gets a slot.
They exclude admission and prompt preparation. A low queue wait alone cannot
rule out a busy model.

Use the request `id` to compare these log events:

- `schedule-job` (`status[complete]`): `engine_pickup_wait` measures time
  until the engine receives the prepared request. `pending_slot_wait` covers
  the rest of `queue_wait` through slot assignment. `available_slots_at_pickup`
  counts free slots at pickup, before assigning pending requests.
- `prefill-done`: `prepared_ttft` measures time from prepared submission to
  the first generated token, including queue wait. `ttft` starts after slot
  assignment. `prefill_owner_wait` is part of `ttft`: it sums the waits for
  the first turn of IMC text preparation and ordinary text prefill when used.
  These times exclude delivery to the client.
- `imc-preparation-chunk` and `prefill-scheduled`: compare `configured_chunk_limit`
  with `effective_chunk_limit`. `chunk_limit_reason` identifies the constraint:
  `configured`, `while-generating`, `batch-capacity`, `system-boundary`, or
  `rollback-boundary`. `chunk_tokens` can be smaller if fewer tokens remain.
  `available_slots`, `generating_slots`, and `preparing_slots` describe the
  workload when Kronk selected the chunk.

| Symptom                                      | What to check first                                                                |
| -------------------------------------------- | ---------------------------------------------------------------------------------- |
| Admission timeouts during bursts             | Compare the burst size with the admission limit and how quickly requests finish.   |
| Increasing slot wait                         | Compare request volume, prompt lengths, and response lengths with available slots. |
| Slow first token despite little slot wait    | Check admission delay, prompt preparation, cache reuse, and media processing.      |
| A stream pauses when a new prompt arrives    | Try a smaller `prefill-batch-size-while-generating` and measure both responses.    |
| Higher total throughput but slower responses | Compare per-request latency at a lower `nseq-max`.                                 |
| Few embedding inputs per batch               | Check whether long inputs consume the token budget or too few requests overlap.    |

For embedding and reranking, `inference_requests_total` and
`inference_active_requests` count admitted requests. They exclude requests
that time out or are cancelled before admission. Compare request duration
in `gen_ai_server_request_duration_seconds` with `batchseq_queue_wait_seconds`
for the wait until the first batch. Use `batchseq_items` for inputs per batch
and `batchseq_batches_total` for the number of batches evaluated.

Start with automatic tuning or use `nseq-max: 1` for a baseline. Repeat the
same mix of concurrent requests as you increase `nseq-max` one step at a time.
Keep an increase only if throughput improves and memory use, time to first
token, and response latency stay within your requirements.

If memory limits concurrency, try a smaller context window when prompts and
responses allow it, a smaller KV-cache type, or a smaller model. Use the BUI's
**Apps → VRAM Calculator** to estimate memory before increasing concurrency.
See [Chapter 3 §3.6](https://www.kronkai.com/manual#36-memory-planning-and-quantization)
for memory planning and [Chapter 15](https://www.kronkai.com/manual#chapter-15-observability)
for metrics and tracing.

---
