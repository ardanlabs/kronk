# Chapter 5: Message Caching

## Table of Contents

- [5.1 What IMC Does](#51-what-imc-does)
  - [5.1.1 Quick Semantic Understanding](#511-quick-semantic-understanding)
- [5.2 How Kronk Reuses a Text Prefix](#52-how-kronk-reuses-a-text-prefix)
  - [5.2.1 System Cache Lifecycle and Template Behavior](#521-system-cache-lifecycle-and-template-behavior)
  - [5.2.2 Read-only side requests](#522-read-only-side-requests)
  - [5.2.3 Rollback forks](#523-rollback-forks)
- [5.3 Sessions, Slots, and Snapshots](#53-sessions-slots-and-snapshots)
- [5.4 Media Requests](#54-media-requests)
- [5.5 Configuration and Storage](#55-configuration-and-storage)
- [5.6 Invalidation and Limitations](#56-invalidation-and-limitations)
- [5.7 Observability](#57-observability)

---

## 5.1 What IMC Does

Chapter 4 explains where IMC participates in the generation lifecycle. This
chapter explains how Kronk chooses reusable state and preserves it safely.

Incremental Message Cache (IMC) reduces repeated prompt processing in
multi-turn conversations. Without IMC, the model must prefill the complete
conversation before generating each response. With IMC, Kronk can restore a
previously processed prompt prefix or continue compatible live slot state,
prefilling only the new portion.

IMC is enabled by default for generation models. It is most useful for:

- Long-running chat and coding-agent conversations
- Tool-calling workflows that append results to the existing history
- Multiple agents or conversation branches sharing one model
- Prompts with expensive media that remains unchanged across follow-up turns

Chat-completion clients still send the complete conversation on every request,
including earlier media. IMC avoids repeated model computation; it does not
store a client-visible conversation history or let a later request omit it.
Built-in cache state is lost when the model unloads or the server restarts.
There is no `cache_id` contract for choosing a session: Kronk automatically
matches compatible rendered prefixes.

Short, one-shot prompts generally gain little from caching. IMC also performs
host-side rendering, tokenization, snapshot, and restore work, so it is not a
replacement for choosing an appropriate context window and concurrency level.

### 5.1.1 Quick Semantic Understanding

IMC is best understood as **prompt planning backed by reusable model state**.
Before assigning a request to an execution slot, Kronk determines the exact
rendered prompt, its reusable stable portion, the inference-only tail, the
compatible saved state, and the work required to move from that state to the
current request.

IMC retains both the complete reusable prefix and the model state computed for
it. Matching the prefix establishes whether reuse is safe; restoring the saved
state avoids processing that prefix again. The saved state depends on the
model and may include attention, recurrent, and speculative-decoding state.

This is prompt-oriented rather than message-oriented because the model does not
consume message objects directly. It consumes rendered tokens, media
embeddings, and positions. Requests with apparently unchanged messages can
render differently when tools, thinking settings, templates, media, or other
render-affecting inputs change.

Each model owns two bounded pools with equal capacity:

- **Working sessions** retain the latest complete stable prompt states and are
  the normal exact and append paths.
- **System caches** retain immutable, rendered system-only prefixes. Multiple
  working sessions can preload the same System cache entry.

System provides a conservative restart point when a chat template retroactively
changes historical turns. It does not retain a user-turn boundary or a
progressively discovered common prefix.

Kronk never restores an arbitrary longest common prefix (LCP). It restores only
a complete Current or System snapshot, or a supported earlier rollback checkpoint,
whose full token prefix matches the new stable rendering. Without compatible saved
or live slot state, Kronk rebuilds from the beginning. The LCP itself is not model
state and is not a safe restoration boundary.

The complete generation lifecycle is introduced in
[Chapter 4 §4.3](https://www.kronkai.com/manual#43-the-generation-inference-lifecycle).
IMC first searches every available working cache and selects the longest
complete match. Eligible Qwen, Gemma4, and Nemotron requests can then use an earlier checkpoint as a
read-only fork. Otherwise, Kronk searches the model's System cache pool.
A System hit is copied into a separately selected working session.
If none of these sources matches, Kronk selects an empty working session or
resets an available least-recently-used one.

The planning process has five steps.

#### Step 1: Render the complete prompt with and without the generation suffix

Kronk independently renders the complete conversation in two forms:

```text
Stable rendering:           [complete conversation]
Generation-ready rendering: [complete conversation][generation suffix]
```

The stable rendering disables the generation prompt and becomes the reusable
cache target. The generation-ready rendering is the prompt used for inference.
Its suffix is normally template material that begins the next assistant turn,
such as an assistant header or control tokens; it is not the answer generated
by the model.

After tokenization or media-plan construction, the stable plan must be a strict
prefix of the generation-ready plan, and the generation-ready plan must
contribute a nonempty tail. For media, that tail must also be text-only. Kronk
renders both complete prompts instead of independently rendering a suffix
because a chat template can make separators, control tokens, and role
formatting depend on the surrounding messages. If the resulting plans are not
prefix-compatible, Kronk safely processes the complete generation-ready prompt
without IMC reuse.

#### Step 2: Build a canonical token or media plan

For text, the canonical plan is the complete sequence of rendered token IDs:

```text
Stable plan: [A B C D]
Actual plan: [A B C D][G]
```

`[G]` is the generation-ready tail. It is processed for inference but is not
part of the reusable stable snapshot.

For media, token equality alone is insufficient. Kronk builds an ordered
logical plan containing text tokens and media-content identities:

```text
[token][token][image digest][token][audio digest][token]
```

This plan captures media content, count, order, and placement relative to text.
It is called canonical because it is the authoritative logical description of
what the engine must execute, not merely a normalized version of the client's
messages.

A media item is one logical plan unit, but the multimodal pipeline may expand it
into many physical KV cells. Models using M-RoPE can also distinguish the next
logical decode position from the physical KV-cell count. IMC therefore keeps
the logical plan, logical position, and physical snapshot accounting consistent
without pretending that media is an ordinary text token.

#### Step 3: Select a complete safe prefix by tier

Kronk first searches every available working cache and selects the longest
complete plan that prefixes the new stable plan. It searches the separate
System pool only when no working cache matches:

```text
New stable plan: [A B C D E F]

Session 1 Current:  [A B]          -> safe prefix
Session 2 Current:  [A B C D]      -> safe prefix and better
Session 3 Current:  [A B X]        -> not safe
Session 4 Current:  [A B C D E F]  -> exact and best
System cache pool:                 -> not searched; working cache matched

If every Current diverges:
System cache 1:     [A B]          -> safe verified system-only prefix
Empty/LRU session:                 -> destination for the copied state
```

Choosing the longest compatible working cache minimizes new prefill work.
System lookup instead requires an exact match with the independently rendered
system-only candidate; it does not choose an arbitrary shorter System prefix.
A prefix is safe only when:

- It ends at a complete, committed session boundary.
- The saved plan and snapshot metadata describe the same model state.
- The complete saved plan prefixes the new stable plan.
- The session is available rather than reserved by another request.
- For media, the saved plan remains unchanged. Added media must also pass
  attention-mode and native-prefix compatibility checks.

"Longest complete working prefix" does not mean the longest coincidental token overlap.
For example, `[A B C D]` is not shortened and reused for `[A B X D]`, even
though `[A B]` matches. The LCP is not selected as the boundary. Kronk restores
only model state that it explicitly serialized as Current or System. This
avoids assuming that an internal KV cut remains valid across
template boundaries, media embeddings, M-RoPE positions, hybrid recurrent
state, or draft/MTP state.

When establishing a text session, Kronk independently renders the system-only
prefix without a generation cue:

```text
[SYSTEM]
   ^ fixed checkpoint candidate
```

The candidate is accepted only when it is nonempty, cache-worthy, and its
complete token sequence exactly prefixes the request's stable rendering. Kronk
serializes matching target and compatible draft/MTP state into the model-owned
System pool. An exact duplicate refreshes the existing entry. A new prefix uses
an empty entry or replaces the least-recently-used entry that is not being
restored.

#### Step 4: Select a reuse action or rebuild

The selected action follows from the stable plan and the best safe session.

**Exact** means the cached stable plan and new stable plan are identical:

```text
Cached stable: [A B C D]
New stable:    [A B C D]
Actual:        [A B C D][G]
```

Kronk restores the snapshot and processes only `[G]`. Because the stable state
did not change, it can usually skip serializing the same snapshot again.

**Append** applies to a text-only stable extension:

```text
Cached stable: [A B C D]
New stable:    [A B C D E F]
Actual:        [A B C D E F][G]
```

Kronk restores `[A B C D]`, prefills `[E F]`, snapshots the new reusable state
`[A B C D E F]`, and then processes `[G]` without adding it to that stable
snapshot.

If Current diverges because a template retroactively changes historical
rendering, append can begin from System only when the complete System token
sequence prefixes the new stable rendering. Kronk restores that fixed state and
prefills everything after it; it never rewinds Current or deletes an arbitrary
KV range.

**Anchor** is the media-safe form of append:

```text
Cached plan: [A B][image-1][C D]
New plan:    [A B][image-1][C D E F]
```

The unchanged media-bearing plan acts as an anchor. Kronk restores its snapshot,
does not encode `image-1` again, prefills only `[E F]`, and stages an advanced
snapshot before processing the generation tail. The staged snapshot and its
matching metadata are published together only after success, so a failed
advance leaves the previous media snapshot authoritative.

Changing, removing, or reordering an existing media prefix is not an anchor
extension:

```text
[A B][image-2][C D]             -> rebuild: changed media
[A B][image-1][image-2][C D]    -> rebuild: inserted media before cached C D
[A B][C D][image-1]             -> rebuild: reordered media
[A B][C D]                      -> rebuild: removed media
```

These outcomes describe comparison with the shown anchor. Because Kronk
searches the full available session pool, it can still reuse another session
whose complete media plan is compatible with the request.

**Media append** can reuse a complete cached text or media prefix while adding
new media after it:

```text
Cached plan: [A B][image-1][C D]
New plan:    [A B][image-1][C D E F][image-2]
```

This requires compatible causal attention and a verified native media prefix.
A non-causal cached session or a native-prefix mismatch can require a rebuild.
The cached portion avoids repeated model media encoding and prefill, but the
complete input may still require host-side media preparation and tokenization.

**Rebuild** means no eligible working cache, rollback checkpoint, or exact System
checkpoint matches.
Kronk selects an empty session or the least recently used available session,
resets it, processes the stable plan from the beginning, snapshots the
resulting state, and then processes the generation tail. Rebuild is not a
request failure; it means only that the request receives no saved-prefill
benefit.

#### Step 5: Reserve the selected session

Planning and execution do not happen at the same instant. A request may wait
for an execution slot after selecting a session, so Kronk immediately reserves
it for that request:

```text
select session -> reserve -> queue -> restore/build stable state

ordinary text append/rebuild or initial media build:
    publish complete stable snapshot -> release -> generate

exact read-only hit or media-anchor advance:
    keep reservation -> generate -> release at completion
```

Other planners skip reserved sessions. Reservations apply to exact matches,
appends, media anchors, empty sessions selected for rebuild, and LRU sessions
selected for replacement. Even an exact match needs a reservation: another
request must not rebuild or replace its snapshot between selection and restore.

If every session is reserved, Kronk returns a retryable busy error rather than
evicting an active session. The reservation also prevents a partially updated
session from becoming visible. Snapshot bytes and metadata must describe the
same stable prefix before the session can be selected again.

## 5.2 How Kronk Reuses a Text Prefix

Kronk compares the complete stable token sequence with the Current and fixed
System sequences in available sessions. The result is one of four match
types for the portable snapshot path. Compatible live slot state can avoid
restoration and some of this processing, as described in
[Sessions, Slots, and Snapshots](#53-sessions-slots-and-snapshots).

- **Exact** — The new stable sequence is identical to a cached sequence. Kronk
  restores that session and processes only the generation-ready tail.
- **Append** — A cached sequence is a complete prefix of the new stable
  sequence. Kronk restores it, processes the appended stable tokens, and then
  processes the generation-ready tail.
- **Rollback fork** — No available complete Current sequence matches, but a
  supported earlier checkpoint matches. Kronk reuses that boundary without
  advancing or replacing the parent session. The fork remains read-only even
  when the request does not set `imc_readonly`.
- **Rebuild** — No complete cached sequence prefixes the new stable sequence.
  Kronk uses an empty session or replaces the least recently used available
  session and processes the stable prefix from the beginning.

Outside supported rollback forks, only complete-prefix snapshot reuse is allowed.
If an earlier message is edited, removed, reordered, or rendered differently,
Kronk can reuse System only when
that complete fixed state still prefixes the new rendering. Kronk
does not turn a coincidental partial token match into cached model state.

Without a compatible rollback checkpoint, for example:

```text
Cached stable tokens: [A B C D]

New stable tokens:    [A B C D]       -> exact
New stable tokens:    [A B C D E F]   -> append E F
New stable tokens:    [A B X D]       -> rebuild
```

This comparison uses rendered tokens, not only the message objects supplied by
the client. Changes to the chat template, tool definitions, thinking options,
or other inputs that affect rendering can therefore prevent reuse even when
the visible message text appears unchanged.

### 5.2.1 System Cache Lifecycle and Template Behavior

The preload pool has one role: **System**. Kronk renders the system-only prompt
independently and verifies its complete token sequence against the stable
rendering. If it is nonempty and at least `cache-min-tokens`, Kronk retains that
model state in a model-owned, RAM-only cache. There is no entry when the request
has no cache-worthy system-only prefix.

The normal lifecycle is:

1. Search all working sessions first and use the normal exact or append path
   when one matches.
2. If none matches, search System entries by exact rendered system-token
   sequence.
3. On a System hit, reserve a separate empty or least-recently-used working
   session, copy the immutable System state into it, prefill the suffix, and
   publish the complete stable state there.
4. On a System miss, rebuild from the beginning and attempt to retain the new
   System state. Retention failure never fails inference.
5. When the equal-capacity System pool is full, replace its least-recently-used
   available entry. An entry currently being restored cannot be replaced.

For example:

```text
System:  [SYSTEM]                                      (fixed)
Current: [SYSTEM][USER1][ASSISTANT/TOOLS]

Next stable rendering is prefix-compatible:
  restore Current -> append new stable tokens -> replace Current

Next stable rendering retroactively changes an assistant turn:
  reject Current -> restore System -> recompute after System -> replace Current
```

The exact token lengths depend on the template; the brackets show logical
regions, not token counts. The diagram combines normal deterministic growth
with the System-only recovery path used when every Current cache diverges.

![IMC cache population and session selection](https://raw.githubusercontent.com/ardanlabs/kronk/main/.manual/images/talk/07-select-imc-session.svg)

System never advances to a user, assistant, tool, or computed token boundary.
The pool has the same number of entries as the working-session pool, and one
immutable entry can preload multiple conversation branches.

### 5.2.2 Read-only side requests

Set `imc_readonly: true` on a text side request such as a title, summary,
or suggested reply. The request can reuse a complete cached conversation
prefix without publishing its own branch. Multiple requests can reuse the same
prefix in separate execution slots. Reuse is decided when the slot starts: a
side request can miss if a normal turn has already replaced the prefix.

On a miss, the side request prefills normally without creating, importing, or
evicting a session.

On supported Qwen, Gemma4, and Nemotron models, a side request can also reuse an earlier rollback
checkpoint when the latest complete conversation prefix no longer matches.
It still cannot publish its branch or change the parent's saved state.

For one-shot requests that should neither read nor write IMC, set
`imc_ignore: true`. This bypasses IMC for text and media requests without changing
the model's cache setting or existing sessions and persisted records. It takes
precedence over read-only mode. See
[Chapter 10](https://www.kronkai.com/manual#108-cache-control).

### 5.2.3 Rollback forks

Text-only models with GGUF architecture `qwen35`, `qwen35moe`, `qwen4exp`,
`gemma4`, or `nemotron_h_moe` retain one earlier checkpoint alongside their latest complete IMC
snapshot with MTP enabled or with speculative decoding disabled. This supports
changed questions after a shared document and subagents that fork an earlier conversation.
Gemma4 E4B and 26B-A4B have been validated with `swa-full` both enabled and disabled.
Nemotron 3.5 Super VL 120B-A12B has been validated with its embedded MTP head;
other Nemotron architectures and separate Nemotron MTP companions are not included.
Other speculative methods, other architectures including earlier Gemma generations,
and media-bearing sessions keep their existing reuse paths.

The initial checkpoint leaves 512 stable prompt tokens to replay, or half the
stable prompt for prompts shorter than 1,024 tokens. Its prefix must meet
`cache-min-tokens`. A normal append can replace it with a newer checkpoint when
prefill reaches a suitable later boundary; otherwise the earlier checkpoint stays.
This is one saved restart point, not arbitrary history access. Every token before
that point must match the fork's rendered prompt.

Rollback reuse is automatically read-only. The fork runs in its own execution
sequence and does not create or advance a working session, replace the parent's
snapshots, or save a new persistent revision. Exact and append matches retain their
normal behavior unless the caller explicitly sets `imc_readonly: true`. If a planned
fork's source is unavailable when execution starts, the request prefills without
writing IMC. Set `imc_readonly: true` when a side request must never write IMC,
including when no rollback checkpoint matches during planning.

The extra RAM holds the earlier recurrent state for Qwen and Nemotron hybrids or the required
sliding-window KV for Gemma4, not another full attention-KV snapshot. Measured partial
checkpoints were approximately 19.27 MiB for Qwen3.5-0.8B Q8, 63.09 MiB for
Qwen4-35B-A3B Q8, 20.01 MiB for Gemma4 E4B Q4, 200.01 MiB for Gemma4 26B-A4B Q4,
and 164.69 MiB for Nemotron 3.5 Super VL 120B-A12B Q4.
Size depends on the model's recurrent or window state rather than the full context length.
MTP additionally retains its hidden vector at the earlier boundary and any required
partial draft state. Independent draft attention KV comes from the existing latest
snapshot; Gemma4's assistant reuses the target KV. Neither requires another complete
historical draft snapshot, and MTP remains active on the fork.
This allocation is lazy per working session, retains capacity across resets, and
is included in snapshot memory accounting. Earlier checkpoints are RAM-only and
disappear on model unload or restart; persistent conversation records retain their
existing format.

## 5.3 Sessions, Slots, and Snapshots

An IMC **session** is a reusable conversation identity and its saved model
state. An execution **slot** is a lane that can actively run a request. These
are deliberately separate:

- By default, Kronk retains `max(nseq-max, 1) × queue-depth` working sessions
  and the same number of System cache entries; `imc-session-capacity` can
  increase both pool capacities.
- Only `nseq-max` requests can decode concurrently.
- A session can be restored into any available execution slot; it is not tied
  permanently to one slot.
- Snapshot bytes and backing storage are allocated lazily as conversations
  begin using them.

For example, `nseq-max: 2` with the default `queue-depth: 2` provides two
concurrent decode slots and four warm IMC session identities. The default
working-session pool therefore matches generation admission capacity, and the
System pool has four entries as well. Raising `nseq-max` also adds another full
`context-window` KV stream and its memory cost, so do not raise it solely to
retain more conversation branches without considering the effects described in
[Chapter 4](https://www.kronkai.com/manual#chapter-4-batch-processing).

Setting `queue-depth: 1` with two slots instead provides two working sessions
and two System entries. It does not reduce two-request execution concurrency;
it prevents additional requests from passing admission until a slot's request
finishes.

An explicit `imc-session-capacity` must be at least
`nseq-max × queue-depth`. This preserves one reservable session identity for
every admitted generation request. Values above that floor retain more
completed conversation branches and may reduce LRU rebuilds, at the cost of
additional session-store capacity.

Admission waiting is controlled separately by the per-model
`admission-timeout` setting (default `3m`). It only bounds the wait for an SDK
admission permit. The server's `KRONK_WEB_INFERENCE_TIMEOUT` (default `60m`)
instead bounds admitted preparation, slot waiting, and inference; neither
setting changes IMC session retention.

Slot assignment and cache preparation are separate steps. Text and media
cache builds and extensions run as scheduled work after a request receives a
slot. One preparing request retains priority until its reusable prefix is
ready, cancelled, or no longer eligible. Work proceeds in bounded steps, so
already-generating requests can continue between steps. Media encoding and
indivisible image chunks can still take longer; this is not a fixed latency
guarantee. Text preparation uses `prefill-batch-size`, 2048 tokens by default.
While another active slot is generating, text-only preparation instead uses
the smaller of that size and `prefill-batch-size-while-generating`. The latter
follows the normal prefill size when omitted. It does not limit media chunks,
snapshot saving, or restoration, so it cannot eliminate pauses from those operations.

Kronk reserves a session as soon as it selects it for an exact match, append,
or rebuild. Other requests cannot select that identity while the reservation
is held. If all session identities are reserved, the request returns a busy
error and should be retried. Kronk does not evict an active session to make
room.

For eligible text requests, Kronk first prefers an idle slot with the longest
usable live token prefix. A successful previous request can leave both input
and accepted, decoded output resident. When the next rendering matches that
history and the target and speculative state are aligned, Kronk continues
directly without restoring target or draft snapshots. It still decodes at
least one input token for fresh generation logits and uses the complete prompt
for sampling history.

Live reuse supports ordinary decoding, DSpark, DFlash2, and own-KV and shared-KV MTP.
It excludes media, read-only side requests, and classic separate-model drafting.
Partial-prefix rewind is limited to ordinary, non-sliding attention state;
speculative, recurrent, and sliding-window state require a complete live-prefix
match. Unsupported or less useful live state falls back to the selected
portable snapshot. Cancellation and errors discard the affected live state.

Whether execution resumes from live state or restores a snapshot, a new or
appended stable prefix receives an updated portable snapshot exactly at its
stable input boundary. The generation-ready tail is then processed without
making it part of that snapshot. Resident continuation does not skip configured
persistence or completed-history revisions.

Repetition penalties and DRY still account for the complete prompt, including
the restored portion. Cache reuse does not remove earlier text from sampling
history merely because the model computation was skipped.

Kronk can retain an independently rendered and verified text-only system
preload, including matching draft/MTP state when available. These
preloads live in a model-owned RAM pool whose capacity equals the working
session count. Working snapshots also live in RAM and already contain the
System prefix.

An exact match may skip rewriting the snapshot when the stable state has not
changed. This avoids an unnecessary serialization of the state that was just
restored. Exact media-plan reuse can receive the same optimization. This does
not change which content is considered part of the cache.

Snapshots externalize inactive session state from the model's active KV cache.
They therefore do not permanently occupy an execution slot or pin their state
in accelerator KV memory between requests. Independently, each idle execution
slot may retain its last eligible live sequence until replacement or model
unload; this does not reserve a session or prevent other requests using the slot.
Snapshots consume the configured session-store capacity, as described in
[Configuration and Storage](#55-configuration-and-storage).

## 5.4 Media Requests

IMC supports media processed by Kronk's multimodal pipeline. Instead of relying
only on text-token equality, Kronk builds a logical plan containing the ordered
text and media inputs.

Kronk can reuse a media session in three cases:

- **Exact plan** — The complete stable media plan is unchanged.
- **Text extension from an anchor** — The stored media plan remains unchanged
  and is followed only by new text. Kronk restores the media state and processes
  the text extension without encoding the media again.
- **Compatible media append** — A complete cached text or media prefix is
  followed by new media. Kronk reuses the prefix when causal-attention and
  native-prefix checks permit it, then encodes and processes the added media.

Kronk rebuilds when earlier media changes or an append is incompatible and no
available session has a compatible plan. This conservative rule lets the model-specific multimodal pipeline remain
authoritative for media embeddings, token placement, and position handling.

For example, a user can submit an image and then ask several text-only
follow-up questions. The saved media plan acts as an anchor for those turns.
Replacing the image cannot extend that anchor; it requires a rebuild unless
another session already holds the new plan. Adding media after a complete
cached prefix can reuse it when the compatibility checks permit.

See [Chapter 11](https://www.kronkai.com/manual#chapter-11-multimodal-models) for supported media inputs and
model requirements.

## 5.5 Configuration and Storage

IMC settings belong under the model ID in
`~/.kronk/models/model_config.yaml`:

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

Restart the server after changing the file. This example retains eight working
cache identities while admitting up to four requests for two execution slots.

The relevant settings are:

| Setting              | Default | Description                                                         |
| -------------------- | ------- | ------------------------------------------------------------------- |
| `incremental-cache`  | `true`  | Enables IMC for the model.                                          |
| `cache-min-tokens`   | `100`   | Minimum stable text-token-plan length required for text IMC reuse.  |
| `imc-session-capacity` | Derived | Reusable identities; must be at least admission capacity.          |

When `imc-session-capacity` is omitted, Kronk derives the capacity from
`nseq-max` and `queue-depth`. The same admission-capacity floor applies to an
explicit value in `model_config.yaml`.

The `cache-min-tokens` setting applies to the stable text-token-plan length. A
text request below the threshold still works, but Kronk processes its complete
generation-ready prompt without creating or reusing an IMC session. The current
media working-plan cache does not apply this threshold; media safety depends
on compatible stable and generation-ready plans. Text-only System checkpoints
still use the threshold, including those created during media requests.
Zero or negative `cache-min-tokens` values use the default of 100 rather than
making every text prompt eligible.

Set `incremental-cache: false` if a workload is entirely short-lived or if you
need to compare behavior without prompt caching.

### Built-in RAM storage

IMC keeps snapshots in process memory. Storage is not replaceable through
server configuration or the SDK. Each session's snapshot storage grows as
needed and normally retains its allocation for reuse. Actual memory use
depends on the model, cached conversation lengths, KV data types, and number of
sessions that have been used. Budget for peak conversation state across the
branches you expect to keep warm, not just the `nseq-max` requests that can run
simultaneously.

Kronk can release an oversized working-session allocation when that session is
already being reset to rebuild a shorter history. This does not shrink or
discard a reusable checkpoint merely to reclaim memory. The automatic policy
uses the following rules:

- The baseline is the checkpoint byte requirement and cached-input message
  count first successfully saved for the current allocation. A new or enlarged
  allocation starts a fresh baseline.
- A replacement history must produce three successful saved checkpoints at
  strictly increasing message counts, each at least the baseline message
  count. Each checkpoint must need at least 25% fewer bytes than the baseline
  requirement, which also guarantees at least 25% of the allocation is unused.
  Repeated requests at the same message count and exact cache hits do not add
  evidence. A checkpoint exceeding the byte threshold clears the evidence.
- Partial evidence from different replacement histories is not combined.
  Completed qualification remains until higher demand clears it or the
  allocation is released or replaced.
- Release occurs only at a later successful rebuild reset whose incoming
  history has fewer messages than both the baseline history and the outgoing
  cached history. The next saved checkpoint allocates storage as needed.

Target and compatible MTP draft snapshots qualify independently. System caches
are excluded. Message counts refer to the cached input, not the generated
assistant response. The policy has no configuration setting, timer, or idle
sweep: an inactive session can retain spare capacity indefinitely. A shorter
history alone does not qualify an allocation for release.

This is allocation reuse with conservative reclamation, not a memory budget,
checkpoint compression, or a limit on native execution memory. A later large
request may allocate again, and releasing an allocation does not guarantee an
immediate decrease in process memory reported by the operating system.

Some MTP configurations maintain draft-model cached state and saved hidden
state in addition to the target model snapshot. Account for this extra storage
when sizing memory. See [Chapter 6](https://www.kronkai.com/manual#chapter-6-speculative-decoding-and-mtp) for
MTP configuration and behavior.

## 5.6 Invalidation and Limitations

IMC favors safe reuse over partial recovery. A session is rebuilt when Kronk
cannot prove that its complete saved prefix matches the new stable prompt.
Common causes include:

- Editing, deleting, or reordering earlier conversation content
- Changing tools or settings that alter the rendered prompt
- Changing, removing, or reordering cached media, or adding incompatible media
- Loading a different model or an incompatible model configuration

If the stable rendering does not prefix the generation-ready prompt, or a media
plan cannot be proven safe, Kronk bypasses IMC and processes the complete
request. Examples include media-marker mismatches or a non-text generation
tail. A cache bypass is different from rebuilding an eligible stable snapshot.

An unload or server restart clears the built-in in-memory sessions. Do not rely
on IMC sessions surviving model or process lifecycles.

IMC has several practical costs:

- Planning text reuse requires rendering and tokenizing complete prompts.
- Snapshot and restore operations use host memory bandwidth.
- Edited text rebuilds unless a supported rollback checkpoint, complete System
  prefix, or compatible live slot state provides a safe restart point.
- The session pool is finite, so inactive least-recently-used branches can be
  replaced as new branches arrive.
- MTP can require additional draft-side state. If Kronk restores the target
  prefix without compatible draft state, it can still use the target cache but
  disables speculative decoding for that request.
- A corrupt, empty, or partial target snapshot is never treated as a shorter
  reusable prefix. Kronk invalidates the affected current state and fails that
  restore so a later request can rebuild safely. An independently retained,
  compatible System entry remains available; a failed staged media-anchor
  advance leaves its previously published media snapshot authoritative.

Evaluate IMC using a representative conversation workload rather than a single
prompt benchmark. The benefit grows with reusable prefix length and follow-up
frequency.

## 5.7 Observability

IMC planning events identify the selected `match_kind`
(`exact`, `append`, or `rebuild`) and report reusable, extension, stable, and
tail token counts. Media planning events also identify `media-append` and
System-preload append decisions. The server emits these through its Info
logger; embedded application logging depends on the configured logger.
Request-completion events include whether IMC participated
and whether a prior snapshot was restored.

`rollback-checkpoint` reports the saved earlier position and partial-state bytes.
`rollback-restored` identifies read-only recovery at that position; completion
reports `read-only-hit` and the actual reused token count for the fork.

`imc-resident-hit` identifies direct live-state reuse, including
`reused_input_tokens`, `input_tokens_to_decode`, the fallback and stable
positions, zero target/draft restore calls, and target restore bytes avoided.
`imc-resident-miss` reports the fallback reason. A planning cache hit or cached
token count alone does not establish that execution avoided restoration.

Text preparation emits `imc-preparation-queued`, `imc-preparation-chunk`, and
`imc-cache-ready` events. Chunk progress and elapsed time distinguish a large
cache build from a request waiting for execution. Media preparation has
corresponding media-specific events. Compare these with generation activity
and end-to-end request latency when investigating responsiveness.

The Prometheus counters `imc_snapshot_skipped_total` and
`imc_pure_hit_stale_session_total` expose exact-hit snapshot skips and rejected
stale-session races. A rising rebuild rate usually means clients are changing
earlier prompt content, media, tools, or rendering inputs rather than appending
to a stable conversation.

Per-working-entry gauges expose token/allocation values, latest-request
input/output/context, peak context, and context-window utilization. The BUI
**IMC Sessions** page exposes working sessions and model-owned System caches on
separate tabs. These are bounded current-state views, not a history of every
conversation transition.

See [Chapter 15](https://www.kronkai.com/manual#chapter-15-observability) for logging, metrics, tracing, and
profiling configuration.
