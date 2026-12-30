# Chapter 5: Message Caching

## Table of Contents

- [5.1 Understanding Message Caching](#51-understanding-message-caching)
- [5.2 How Conversation History Is Reused](#52-how-conversation-history-is-reused)
- [5.3 System Prompts and Conversation Branches](#53-system-prompts-and-conversation-branches)
- [5.4 Media Requests](#54-media-requests)
- [5.5 Request-Level Cache Controls](#55-request-level-cache-controls)
- [5.6 Session Capacity and Memory](#56-session-capacity-and-memory)
- [5.7 Configuration and Persistence](#57-configuration-and-persistence)
- [5.8 Invalidation and Limitations](#58-invalidation-and-limitations)
- [5.9 Measuring and Troubleshooting Cache Reuse](#59-measuring-and-troubleshooting-cache-reuse)

---

### 5.1 Understanding Message Caching

The Incremental Message Cache (IMC) lets Kronk skip work the model has
already done on the beginning of a prompt. This can shorten the wait for the
first token, especially when a conversation includes a long document, many
tool results, or an image that stays the same across turns. Kronk enables
IMC by default for ordinary generation models.

**Chat Completions clients still send the full conversation on every turn.**
Include earlier assistant replies, tool calls, tool results, and media that
the model needs. Kronk finds compatible history automatically. There is no
`cache_id` for selecting a conversation or retrieving omitted messages.

Suppose you ask Kronk to review a long Go source file. Each row below shows
what you send, assuming the earlier messages keep the same formatting and
the cache remains available.

| Turn | Conversation sent to Kronk                                                            | Work Kronk can reuse                                      |
| ---- | ------------------------------------------------------------------------------------- | --------------------------------------------------------- |
| 1    | System instructions, source file, and “Explain this worker pool.”                     | With an empty cache, the model processes the full prompt. |
| 2    | All of turn 1, the assistant's explanation, and “How would you improve cancellation?” | The instructions, file, and first question.               |
| 3    | All of turn 2, the assistant's recommendation, and “Show me those changes.”           | The earlier conversation through the second question.     |

Kronk may also reuse part of a previous response when you send it back as
input. **IMC does not replay an answer.** Each request generates a new
response using its own sampling settings. Repeating a prompt can produce a
different answer even when the cache matches.

Cached tokens still count toward the context window and remain part of the
history used for repetition penalties and DRY. Caching a long document does
not make room for a longer answer.

### 5.2 How Conversation History Is Reused

A **prefix** is the beginning of the prompt as the model sees it. The model's
chat template formats roles, messages, tools, and other instructions. Two
requests with the same visible chat text can therefore have different prefixes.

For best results, keep shared instructions and documents at the beginning,
keep tool definitions consistent, and append new turns at the end. For example,
put a changing task description after a shared document. Putting it before
the document can prevent reuse of the entire document.

| Change to the request                                       | What to expect                                                                                                      |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| Repeat the same eligible prompt                             | Kronk can reuse the saved prompt and generate a fresh response.                                                     |
| Append an assistant reply, user question, or tool result    | Kronk can reuse earlier history if it still forms the beginning of the new prompt.                                  |
| Edit or remove an earlier message                           | Kronk may still reuse a shorter compatible prefix. Expect to process the changed portion and what follows it again. |
| Change tools, thinking settings, or chat template arguments | An exact match can fail even if the visible text looks identical.                                                   |
| Change only the sampling temperature                        | The temperature changes how Kronk generates the answer without changing the prompt.                                 |

Some templates change how they format an earlier assistant reply when a new
turn arrives. Others add no separate cue for the next assistant turn. The
absence of a cue alone does not prevent text reuse. Even on an exact match,
Kronk can still have prompt work to do before generating the first token.

There are three common outcomes:

- **Reuse:** Kronk skips some previously completed prompt processing.
- **Rebuild:** Kronk processes the prompt again and can save the new history
  for later requests.
- **Bypass:** Kronk processes the prompt without using or updating IMC.

A match requires compatible history that is available when the request runs.
If two requests arrive together, one may process a prompt that the other is
still preparing. Sending requests concurrently does not guarantee that they
will share the work.

#### Reusing reasoning when a tool call changes

Suppose an agent keeps the assistant's reasoning but replaces an unfinished
tool call with empty arguments and an error result. Kronk can resume near
the end of the reasoning instead of processing it all again. This also works
when the client reformats a completed tool call. The formatted tokens must
match from the start of the prompt through the recovery point. Omitting the
reasoning or summarizing earlier messages can break that match.

Recovery is automatic for eligible text-only IMC requests on Metal. The
request must provide tools and allow tool calls. Neither `imc_readonly: true`
nor `imc_ignore: true` allows recovery.

| GGUF architecture | Minimum reasoning tokens | Supported decoding |
| --- | ---: | --- |
| `qwen4exp` | 512 | Target alone or embedded MTP |
| `nemochonk` | 256 | Target alone or a separate MTP companion |

Once the minimum is met, Kronk can save a recovery point near the end of
reasoning, slightly before `max_reasoning_tokens` if the model
approaches that limit. Kronk keeps the point only after a tool call or a
length stop. If the entire live sequence still matches, Kronk prefers to
continue it directly. Otherwise, it uses the recovery point only when it
can reuse more tokens than the ordinary cache would allow.

### 5.3 System Prompts and Conversation Branches

Kronk can reuse a **system prompt** across conversations that have different
user messages. For example, two agents can share the same long coding
instructions while working on different files. When the conversation history
no longer matches, Kronk may still skip processing those instructions.

The formatted system prompt must meet `cache-min-tokens` and match the
beginning of the conversation prompt. A template that formats system
instructions differently when user messages are present can prevent this
reuse. The System cache covers system instructions only. It does not grow
to include the first user message or a document supplied in that message.

#### Branching from an earlier point

Suppose two questions follow the same long document. An eligible model can
reuse an earlier saved point, called a **rollback checkpoint**, even when the
second question no longer matches the latest conversation.

```diagram
                 Shared document
                        │
               Saved earlier point
                        │
            ┌───────────┴───────────┐
            ▼                       ▼
    Summarize the risks      List the deadlines
    Main conversation        Read-only branch
```

Kronk can retain one earlier point per eligible conversation. Everything
before that point must match. You cannot select the point or assume that
Kronk can resume at any message boundary. A change near the beginning of
the document can prevent this kind of reuse.

Rollback applies to text-only history on models with GGUF architecture
`qwen35`, `qwen35moe`, `qwen4exp`, `gemma4`, `nemotron_h_moe`, or `nemochonk`,
with speculative decoding disabled or with supported Multi-Token Prediction
(MTP). Other speculative methods and conversations containing media do not
support rollback.
Earlier points require additional host RAM and disappear on model unload or
restart, even with optional persistence.

When Kronk uses an earlier checkpoint, the branch is automatically read-only.
It does not replace the original conversation or save the branch. If no
earlier point matches, a normal request can still create or update a cache
entry. Set `imc_readonly: true` whenever a side request must leave the cache
unchanged regardless of whether it matches.

### 5.4 Media Requests

For image and audio inputs, Kronk checks the content, order, and placement
of the media relative to the text. A follow-up question can reuse earlier
media processing even though the client must send the media again.

Suppose the first request includes a photograph and asks “What is on this
shelf?” The following examples assume you send the earlier conversation
along with each follow-up.

| Follow-up                                                                   | Expected behavior                                                                                                                    |
| --------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| Repeat the original request unchanged                                       | Kronk can reuse the earlier media prompt.                                                                                            |
| Append “Which items are glass?”                                             | Kronk can reuse the photograph without encoding it again for the model.                                                              |
| Append a second photograph and ask for a comparison                         | Kronk can reuse the first prompt if the model supports causal attention for the added media and the earlier prefix stays compatible. |
| Replace the original photograph, move it, or insert another image before it | The original media prefix no longer matches. Kronk needs another compatible entry or must process the prompt again.                  |

Reusing media does not eliminate the time needed to send and prepare the
input. The text minimum `cache-min-tokens` does not apply to the full media
prompt. It still applies to a separately reusable text-only system prompt.
See [Chapter 11](https://www.kronkai.com/manual#chapter-11-multimodal-models)
for supported inputs and model requirements.

### 5.5 Request-Level Cache Controls

Use these booleans on Chat Completions, Responses, or SDK chat requests.
Both default to `false`. Neither enables IMC when the model has it disabled.

| Request              | Can reuse history?                                | Can save or replace a session?               |
| -------------------- | ------------------------------------------------- | -------------------------------------------- |
| Default              | Yes, when eligible                                | Yes, except for automatic read-only branches |
| `imc_readonly: true` | Eligible text conversation history already in RAM | No                                           |
| `imc_ignore: true`   | No                                                | No                                           |

For example, an application can generate a title without adding the title
request to the main conversation. Send the same model ID, original messages,
and assistant reply, then append the title instruction. This abbreviated
`POST /v1/chat/completions` example shows the request format. In practice,
send the full original text so the shared prefix can meet the cache minimum.

```json
{
  "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
  "imc_readonly": true,
  "messages": [
    { "role": "user", "content": "Explain the worker pool in this Go file." },
    {
      "role": "assistant",
      "content": "The workers read jobs until the input channel closes."
    },
    {
      "role": "user",
      "content": "Give this conversation a title in five words or fewer."
    }
  ]
}
```

A read-only request can use an earlier rollback point, but it does not use
the separate System cache or load a conversation from persistent storage.
If the matching history is no longer available when the request runs, Kronk
processes the full prompt without creating or evicting a session. Media
requests with `imc_readonly: true` bypass IMC entirely.

Use `imc_ignore: true` for a one-shot task or to measure performance without
reuse. It takes precedence over `imc_readonly` for both text and media.
Existing sessions and persistent records remain unchanged. An ignored
request can still displace temporary history in the slot it uses. See
[Chapter 10 §10.8](https://www.kronkai.com/manual#108-cache-control).

### 5.6 Session Capacity and Memory

A **session** holds reusable conversation history. A **slot** runs one
request at a time. Keeping a conversation cached does not reserve a slot,
and a cache hit still requires admission and execution capacity.

By default, the number of working sessions equals `nseq-max × queue-depth`
after defaults apply. Kronk can retain the same number of separate System
entries. Several conversations can share one System entry.

| `nseq-max` | `queue-depth` | `imc-session-capacity` | Running requests | Admitted requests | Working sessions | System entries |
| ---------- | ------------- | ---------------------- | ---------------- | ----------------- | ---------------- | -------------- |
| 2          | 1             | Omitted                | 2                | 2                 | 2                | 2              |
| 2          | 2             | `0`                    | 2                | 4                 | 4                | 4              |
| 2          | 2             | `8`                    | 2                | 4                 | 8                | 8              |

These are maximum counts. When the cache fills, a new conversation can
replace the least recently used available entry. If clients often return
to conversations that have already been replaced, increase
`imc-session-capacity` rather than increasing `nseq-max` just to keep more
history. [Chapter 4](https://www.kronkai.com/manual#chapter-4-batch-processing)
covers admission, waiting, and execution limits.

Session capacity limits the number of entries, not their size in bytes.
Budget host RAM for the longest conversations you expect to keep available
together. Memory use depends on the model, cache precision, conversation
length, and how many entries have been used. System entries, earlier
checkpoints, and some [MTP configurations](https://www.kronkai.com/manual#chapter-6-speculative-decoding-and-mtp)
can require additional RAM.

Each slot can hold one reasoning recovery point in up to 96 MiB of additional
host RAM. This point lasts only while the slot holds the matching live
sequence. It does not occupy a session entry or survive a restart.

Memory use grows as conversations grow. A shorter replacement conversation
or a long idle period does not guarantee that memory use will fall. Kronk
can reuse allocated memory, and the operating system may not report an
immediate decrease even after Kronk releases it.

### 5.7 Configuration and Persistence

Configure IMC under the requested model ID in
`~/.kronk/models/model_config.yaml`. Restart the server after changing the file.

```yaml
version: 2
models:
  unsloth/Qwen3-1.7B-UD-Q8_K_XL:
    nseq-max: 2
    queue-depth: 2
    incremental-cache: true
    cache-min-tokens: 100
    imc-session-capacity: 8
```

This configuration can keep eight conversations available while admitting
up to four requests and running two at a time.

| Setting                | Default                        | Behavior                                                                                           |
| ---------------------- | ------------------------------ | -------------------------------------------------------------------------------------------------- |
| `incremental-cache`    | `true` for ordinary generation | Set to `false` to disable IMC for the model.                                                       |
| `imc-ram-copy`         | `true`                         | Set to `false` to reuse only compatible text history still in an idle slot.                        |
| `cache-min-tokens`     | `100`                          | Minimum reusable text prompt length. Zero or negative values select the default.                   |
| `imc-session-capacity` | Admission limit                | Omit or set to `0` to use the default. A positive value must be at least `nseq-max × queue-depth`. |

The text minimum applies to the reusable portion of the formatted prompt,
excluding material needed only to begin the next response. A text request
below the minimum still runs but does not create or reuse an IMC session.
The minimum also applies separately to system prompts and rollback points.

#### Slot-only reuse

For a text conversation that normally stays on one slot, keep
`incremental-cache: true` and set `imc-ram-copy: false` under the model ID
(`model.WithIMCRAMCopy(false)` in the SDK). This avoids copying the growing
conversation to host RAM each turn. A slot can still hold a reasoning
recovery point. The setting does not change where the live KV cache resides.

Keep the default if conversations take turns on the same slot, even on a
single-slot server. When no available slot can resume the prompt, Kronk
processes it from the beginning. This can also happen if a client omits
reasoning from the previous reply.

Slot-only mode keeps no portable sessions, separate System entries or
rollback points. Increasing `imc-session-capacity` cannot extend reuse.
Media and `imc_readonly` requests run without cache reuse. The SDK rejects
`WithStorage` with a configured store in this mode.

#### What survives a restart

The model server keeps its built-in cache in RAM. Unloading the model or
restarting the server clears that history. There is no model YAML setting
for durable IMC storage.

Applications that embed the SDK can supply persistent storage in addition
to the working RAM cache. With a durable store, a later request can recover
compatible conversation history after a model unload or process restart.
Unloading a model does not delete the application's saved records. Separate
System entries and rollback points remain RAM-only.

Persistence is best effort. A saved record may be unavailable, incompatible,
or too large to recover. Storage operations default to a five-second timeout
and a 4 GiB limit on the combined uncompressed data per record. Slow storage
can delay other requests. Kronk does not retry failed saves in the background.

The application controls access to saved records, their lifetime, and their
separation by user or tenant. **Separate storage namespaces do not isolate
in-memory cache matching within a shared model instance.** Do not use IMC
as the application's conversation database or as an access-control boundary.

### 5.8 Invalidation and Limitations

A cache miss normally means more prompt processing. It does not mean the
request failed or that Kronk deleted every earlier conversation. A different
branch, an earlier checkpoint, or the system prompt may still be reusable.

- A different model or an incompatible configuration can prevent reuse of
  previously saved history.
- If the template changes the beginning of the prompt when preparing it for
  generation, Kronk can bypass caching. Media formatting can also prevent
  reuse even when the original image or audio is unchanged.
- A failure to recover selected model state can fail the request. A later
  request with the full history can rebuild the affected entry.
- If the main model can reuse its history but the speculative model cannot,
  generation can continue without speculative decoding for that request.

Short, unrelated prompts often gain little from IMC. Formatting the full
conversation and recovering cached history still take time. Compare repeated
turns with and without reuse before changing the model-wide setting.

### 5.9 Measuring and Troubleshooting Cache Reuse

For Chat Completions, start with `usage.prompt_tokens_details.cached_tokens`.
It reports how many prompt tokens Kronk actually reused. For example, an
abbreviated response might contain:

```json
{
  "usage": {
    "prompt_tokens": 4200,
    "prompt_tokens_details": { "cached_tokens": 3800 },
    "completion_tokens": 150,
    "total_tokens": 4350
  }
}
```

Kronk reused 3800 of 4200 prompt tokens, leaving 400 uncached. All 4200
prompt tokens count toward context usage. The 150 output tokens bring the
total to 4350. Do not add the cached tokens a second time.

In the `batch-engine` logs, `imc_active` can be true even on a cold build.
Check `slot-finished` for the result: `imc_cache_hit` is true when
`imc_actual_reused_tokens` is positive. `imc_reuse_source` tells you whether
Kronk continued a live sequence (`resident`), resumed from a reasoning
recovery point (`resident-recovery`), restored a conversation checkpoint
(`checkpoint`) or a system prompt (`system`), or reused nothing (`none`).

`resident-recovery-captured` records a save, not a cache hit. Look for
`imc-resident-recovery-hit` on the follow-up. Subtract `fallback_position`
from `reused_input_tokens` to see how many extra tokens Kronk reused.
`resident-recovery-skipped` means the save failed. `resident-recovery-failed`
means Kronk could not restore the point and must fall back to ordinary IMC.

For text requests eligible for resident reuse, `imc-resident-miss` reports
how many of the slot's `resident_tokens` match the start of the new prompt
(`common_prefix_tokens`). `required_rewind_tokens` counts how many resident
tokens Kronk would have to discard to reach a usable boundary. This can
include matching tokens beyond the stable prefix.

`fallback_position` is where prefill starts instead. `input_tokens_to_decode`
counts all remaining prompt tokens. `additional_prefill_tokens` counts only
the extra work compared with resuming at the matching stable boundary.
For example, a one-token rewind with 10,000 extra prefill tokens means a
small rewind could save substantial work if the model supported it.

To check reuse, send a long text prompt, wait for the response, then send
the full conversation with the response and a follow-up question. Compare
the cached token count and `usage.time_to_first_token_ms` with the same
follow-up sent using `imc_ignore: true`. Keep the model, prompt, and load
comparable. For streaming Chat Completions, request usage with
`stream_options.include_usage: true`.

| Symptom                                                  | What to check                                                                                                                                          |
| -------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Cached tokens stay at zero                               | Check `incremental-cache`, the text minimum, request flags, and whether the client resends the complete history.                                       |
| Reuse disappears between turns                           | Compare earlier messages, tool definitions, template settings, and media. Check whether the model unloaded or other conversations displaced the entry. |
| Many tokens are cached but the first token is slow       | Compare admission and slot waits, prompt preparation, media processing, and cache recovery time.                                                       |
| Host memory grows across conversations                   | Check active and idle session sizes, capacity, conversation length, and MTP use.                                                                       |
| Background requests change the main conversation's cache | Use `imc_readonly` for eligible text reuse or `imc_ignore` for a complete bypass.                                                                      |
| Reuse disappears after restart                           | The server's built-in cache is temporary. SDK applications should check storage availability and model compatibility.                                  |

The BUI's **IMC Sessions** page shows working sessions and System entries on
separate tabs. It shows current entries, not a history of every conversation.
Use it to compare retained conversations with capacity. Use response usage
to check individual requests, since a planned match in the logs does not
guarantee actual reuse. See [Chapter 15](https://www.kronkai.com/manual#chapter-15-observability)
for session metrics, logs, and tracing.

---
