# Cache latency diagnostic

A small public-SDK timing diagnostic, not a reliability test or an answer-correctness check. It uses installed models and llama.cpp libraries only. Nothing is downloaded automatically; it does not use a server or the reliability tools.

From `examples/` (the separate Go module):

```sh
go run ./cache-latency -slots=1 -imc=true
go run ./cache-latency -slots=1 -imc=false
go run ./cache-latency -slots=2 -imc=true
go run ./cache-latency -slots=2 -imc=true -evict
go run ./cache-latency -slots=2 -imc=false -evict
```

Defaults: `-model=Qwen/Qwen3-8B-Q8_0 -context=18432 -words=2550 -runs=3 -slots=1 -imc=true`. `-imc=false` disables IMC explicitly. Model IDs are resolved with `models.New` / `FullPath` in Kronk's normal model store; `KRONK_BASE_PATH` and `KRONK_LIB_PATH` retain their SDK meanings. For missing fixtures, install matching libraries explicitly with `kronk libs --local` and models with `kronk model pull SOURCE --local`, where `SOURCE` is the catalog source or GGUF URL for the desired model. There is no automatic model-source lookup from the model ID. Installed libraries must have `version.json` metadata and match the repository's binding version.

## Workload

Each run starts a new B conversation with a synthetic reference of `words` words and a short acknowledgement. Two short B followups preserve the full prior messages and actual assistant replies. One slot runs them sequentially. Two slots start A's streaming essay after B's seed, wait up to one minute for nonempty A content **or reasoning**, then submit both B followups while A runs. A is asked for `words` output words, capped at `min(context/2, words*3)` generated tokens; word counts are requests, not guarantees. B replies are capped at 64 tokens. Thinking is disabled in requests, but any reasoning deltas actually received still count as nonempty chunks.

`-evict` runs three unrelated unique conversations **after B's seed and before A starts or B continues**. Queue depth is explicitly 1, IMC session capacity explicitly 2, and minimum cached prefix size 1 token. Each control has a distinct first user message and a cacheable multi-message prefix; there is no shared system prompt and no configured disk storage. Three completed controls exceed the session capacity, replacing B's idle IMC prefix when IMC is enabled. Only the first IMC-enabled B followup is cold from this control; the second can reuse the rebuilt B prefix. With IMC disabled these are unrelated replacement requests, not forced IMC eviction: one slot necessarily overwrites B, but cache-aware multi-slot assignment may repeatedly replace another slot and preserve B. Even after overwrite, incidental shared template tokens can still be reused. It is not model unloading or pool eviction. The diagnostic does not inspect private cache state or certify cache correctness; use cached-token usage and correlated lifecycle logs to confirm the observed path, rather than assuming the control forced a resident miss.

## Reading output

- Metadata includes the installed library version/bundle, actual backend, Kronk version, model ID, and effective cache/context/batch settings. SDK lifecycle logs are enabled with insecure prompt logging explicitly disabled. Response IDs are printed as soon as observed and again at completion for correlation.
- `admission_begin` is the application timestamp immediately before calling `ChatStreaming`, **not** an internal scheduler/admission timestamp. TTFT includes that call and queueing. `first_nonempty` / `ttft` use the first nonempty content or reasoning delta; `first_content` / `content_ttft` exclude reasoning. `usage` is the SDK usage, including its own TTFT, cached prompt tokens, and generated/reasoning tokens. Missing observations print `missing`.
- Only nonempty deltas count as chunks. Role-only, terminal, usage-only, and error responses do not count. Chunk counts are **not token counts**. Timestamps are taken on receipt (wall-clock UTC for display; monotonic time for durations). A chunk records whether it contained content/reasoning, never the generated text.
- After A finishes, each B followup prints A's last chunk at/before and first chunk strictly after both boundaries: B admission beginning and B first content. Each `full_gap` is the **entire adjacent A inter-chunk interval**, including the portions outside B's measured interval, not a clipped duration starting at admission. `A_full_spanning_gap` exists only if the same adjacent A chunks enclose both boundaries. If A progressed between them, there is no single spanning gap: both real boundary gaps are printed instead. A missing bracketing chunk reports incomplete coverage, including when A finishes before B's first content or before the second followup. Do not interpret that as zero latency or a healthy overlap.
- `A_max_gap_during_B` finds the largest full adjacent A interval overlapping B admission-to-first-content, including intervals strictly inside that window. `coverage_complete=false` means it is only the largest observed interval, not a complete measurement of that window. It is not a per-token measurement.
- SDK error choices are detected through `FinishReason() == model.FinishReasonError`; their `Delta.Content` is error text and is neither counted nor printed. Empty content or a stream closed without a terminal choice is an error. Normal early A completion and token-limit finishes remain visible in timing/finish metadata; neither proves the requested essay length was achieved. There is no expected `DONE` output or content assertion.

The program retains B replies in memory only to continue its conversation. It prints no prompts, generated text, environment values, or credentials. It needs no credentials. Treat external SDK/native logs as a separate logging surface when sharing captures.

## Request summaries and agent captures

The model logger emits one `resident-reuse` summary for each request that starts an execution slot, including failed or cancelled requests, just before request-local counters reset. Requests rejected before slot startup have no such event. Eligible causal text without media, SWA, a configured drafter, or special positional modes can reuse resident state with IMC on or off. IMC-enabled exact/append/System-prefix plans require full coverage of the positive checkpoint boundary; rebuild and below-minimum plans retain existing prefill. The primary agent scenario is `-slots=2 -imc=true`. Existing `match_kind` values describe IMC planning, independently of residency.

| Fields | Meaning |
| --- | --- |
| `id`, `slot`, `seq` | Correlate with response IDs and existing request/slot lifecycle events. |
| `outcome`, `reason` | `hit` means the resident prefix was validated and trimmed during startup, not that the whole request succeeded. `imc-boundary-match` identifies skipped IMC restoration. `miss` means no resident reuse: IMC restores its checkpoint normally, while IMC-off requests prefill. Reasons include `empty`, `no-prefix`, `insufficient-coverage`, `position-mismatch`, and `trim-failed`. `bypass` explains excluded paths, such as `imc-no-boundary`, `unsupported-plan`, `read-only`, `media`, `drafter`, `unsupported-memory`, `sliding-window`, or `unsupported-positions`; `preparation-incomplete` means preparation did not reach reuse validation. |
| `request_status`, `cancelled` | Terminal lifecycle status and whether request context cancellation was observed. |
| `imc_enabled`, `cache_read_only`, `match_kind` | Effective request/cache path. |
| `input_counts_valid` | True only for completed, uncancelled ordinary text requests whose submitted and reused counts cover the logical input. |
| `decoded_input_tokens`, `reused_input_tokens` | Successfully submitted input and reused prefix counts certified at completion, excluding generated tokens. Both are `-1` for failures, cancellations, media, or unsupported accounting. |
| `submitted_text_input_tokens` | Accepted text input submissions, including IMC extension and ordinary suffix. On failure this does not certify completed native decoding. |
| `restore_bytes`, `restore_ms` | Target checkpoint bytes consumed and time around native restoration, including decode-lock acquisition. Excludes reading checkpoint backing storage and independent draft restoration. |
| `snapshot_bytes`, `extraction_ms` | Total target bytes extracted and time inside native extraction calls, including system and working checkpoints and partial transfers. Bytes measure transfer work, not retained allocation. |
| `checkpoint_ms` | Broader target checkpoint work: native size query (which can synchronize), staging/allocation, native extraction, and commit/reset work. Excludes the explicit pending-decode wait before checkpoint timing starts and independent draft extraction/publication. Native extraction is a subset; do not add these times together. |

All byte counts are numeric bytes and durations are numeric milliseconds (possibly fractional). No prompts or token contents are added to the summary. This is target-state instrumentation, not total drafter or end-to-end latency accounting.

An eligible successful request leaves its completed input state in the idle sequence; the next request can reuse a matching prefix without a checkpoint transfer. IMC-off exact repeats decode at least one input token for fresh logits; IMC-on retains its existing nonempty inference tail. IMC appends still extract and publish their extended checkpoints, while eligible exact repeats skip that work as before. Generated state is trimmed rather than credited as input reuse. Cancellation, failure, and read-only overwrite invalidate the resident record. The slot remains available for unrelated work. This adds no native concurrency or checkpoint pool; it does keep the idle sequence occupied. A hit's zero restore bytes does not imply zero latency or prove a fix for the two-slot agent pause.

Selection preserves pending-job order and ignores active/quarantined slots. IMC-on full boundary matches beat empty slots; otherwise empty wins before LRU replacement, and partial matches do not avoid restoration. Rebuild/no-boundary plans retain first-available scheduling. With IMC off, complete prefix continuations and identical/shorter repeats beat empty slots; empty slots beat partial overlap; otherwise the longest partial overlap wins before LRU replacement. IMC-off match lengths are capped to leave fresh logits, and ties use assignment-order LRU then stable slot order. A busy match never causes waiting while another slot is available. Startup still revalidates native coverage and trimming, falling back in the assigned slot if reuse is unsafe. `kv_logical_positions` in slot-start logs includes idle retained sequences; it is not a physical-memory byte measurement.

For the primary comparison, keep IMC enabled and compare `hit` requests with `miss` requests that restore the same compatible prefix. Verify cached-token counts and suffix work, not just TTFT. IMC-off avoided full prefill is a secondary low-memory scenario, not evidence for IMC restore savings. A resident miss alone should not produce a full rebuild when the IMC checkpoint remains available.

For an agent run, use a server binary built from this checkout and keep its model lifecycle logging enabled. Send the full correlated `resident-reuse`, `start-slot`, and `slot-finished` events for the affected requests, together with model ID, native library version, backend, context, slot count, cache settings, and drafter configuration. Server summaries cannot measure the pauses observed by an external agent; include its chunk timestamps if available. These logs do not require enabling insecure prompt logging.

To capture this example from `examples/`:

```sh
go run ./cache-latency -slots=2 -imc=true -runs=3 > cache-latency.log 2>&1
```

## Bounds and limitations

Startup waits at most two minutes, readiness one minute, each stream ten minutes, and shutdown fifteen seconds; Ctrl+C cancels work. B followups in the two-slot case share A's ten-minute deadline. Worker errors propagate to the caller; cleanup errors are reported. Native initialization/loading and native teardown are not forcibly interruptible by Go contexts: a startup timeout returns to main and the CLI exits, while any load returning before exit attempts bounded cleanup. These deadlines are caller-side bounds, not guarantees that native work stops immediately. There is no inference performed by the pure tests.

Runs share one model handle and are not process-cold samples. Unique first messages prevent deliberate cross-run prefix reuse, but allocator/backend warmup and scheduling still affect results. Default model/context need substantial memory; reduce context/words for smaller hardware, keeping enough context for full B history and A's output. Words are not tokens and arbitrary settings can exceed model limits. Chunk receipt timing includes Go scheduling and SDK buffering, not just native decode time. No latency threshold, speedup, output quality, state isolation, memory footprint, or cache correctness is certified.

## Package-only checks (no inference or fixture downloads)

```sh
# From examples/
gofmt -s -w cache-latency/*.go
go vet ./cache-latency
staticcheck ./cache-latency
go fix ./cache-latency
GITHUB_WORKSPACE="$(git rev-parse --show-toplevel)" go test ./cache-latency
go build -o /tmp/kronk-cache-latency ./cache-latency
```
