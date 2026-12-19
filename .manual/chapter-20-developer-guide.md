# Chapter 20: Developer Guide

## Table of Contents

- [20.1 How to Use This Guide](#201-how-to-use-this-guide)
- [20.2 Task-to-Owner and Verification Map](#202-task-to-owner-and-verification-map)
- [20.3 Repository Ownership Map](#203-repository-ownership-map)
- [20.4 Developer Setup and Daily Commands](#204-developer-setup-and-daily-commands)
- [20.5 Request and Model Lifecycle](#205-request-and-model-lifecycle)
- [20.6 Core Inference Invariants](#206-core-inference-invariants)
- [20.7 Server, BUI, and Generated Documentation](#207-server-bui-and-generated-documentation)
- [20.8 Audio and Image Lifecycles](#208-audio-and-image-lifecycles)
- [20.9 Verification for LLM Agents](#209-verification-for-llm-agents)
- [20.10 CI, Release, Containers, and Nix](#2010-ci-release-containers-and-nix)
- [20.11 Change and Release Checklists](#2011-change-and-release-checklists)

---

### 20.1 How to Use This Guide

This chapter is a durable orientation guide for contributors and coding agents. It
describes ownership boundaries, lifecycle contracts, and the smallest useful checks
for common changes. It intentionally does not narrate every function, reproduce
private structures, or freeze today's source layout at the individual-file level.

#### 20.1.1 Source-of-truth hierarchy

1. Read the root `AGENTS.md` and any instructions scoped to the paths you will
   change. More specific guidance applies within its subtree.
2. Check the current owner, its callers and focused tests for actual behavior.
   For generated material, inspect the authored input and generator first.
3. Use the Make targets, hooks and workflows for current build, CI and release
   procedures. Check prerequisites and side effects before invoking them.
4. Use this chapter to locate those sources and identify the contracts at risk.
   Use Chapters 1–19 for the behavior users expect to see.

#### 20.1.2 A productive agent loop

Start with a concrete outcome and a counterexample. For instance, if two callers
wait for one cold model, cancelling one caller must leave the other able to use
the model. Locate the owner of the shared load, then trace the two callers back
to their independent deadlines. A test that only acquires a warm model cannot
distinguish a correct change from one that cancels both callers.

Change the owner, verify the observable result and inspect cleanup after failure.
If implementation and documentation disagree, establish which contract the task
authorizes you to change before modifying either.

### 20.2 Task-to-Owner and Verification Map

Start in the row that owns the decision. If the change crosses a boundary, add
one check at the caller that can observe the difference. Apply the package checks
in [§20.9](#209-verification-for-llm-agents) to Go changes.

| Change | Start with | Smallest useful check |
| ------ | ---------- | --------------------- |
| CLI flags or output | `cmd/kronk` and the corresponding `sdk/tools` manager | Test flag translation and a safe invocation. Compare local and server modes where both exist. |
| Model or server settings | Backend config, `sdk/tools/modelconfig`, server configuration and `cmd/kronk/config` | Follow an omitted and an explicit value from configuration to the resolved model. Check interactive questions. |
| Route, grant or error | `cmd/server/app/domain`, `app/sdk/mid` and `app/sdk/errs` under `cmd/server` | Exercise the bound route with valid, invalid and unauthorized input. |
| Response shape or streaming | Follow the response writer to the domain or public SDK | Compare status, headers, records and terminal behavior, including failure after the first write. |
| Server startup | `cmd/server/api/services` | Check configuration and service composition, then build the affected service. |
| MCP | `mcpapp` and embedded or standalone service configuration | Check discovery and authentication through the service. |
| Language model API | `sdk/kronk` | Test the public call and its streaming counterpart where available. |
| Scheduling, caching or speculation | `sdk/kronk/model` | Exercise two distinct sequences, cancel one and reuse its slot. Check the survivor. |
| Parser | Family under `sdk/kronk/model/internal/parsers` and model selection | Compare complete and fragmented input, including literal delimiter text. |
| Persistence | `sdk/kronk/imc`, the model and the chosen storage backend | Exercise an exact restore, incompatible input, interrupted save and revision conflict. |
| Loading or eviction | Affected typed pool, `sdk/pool/engine` and its resource manager | Check shared acquisition, a failed load, active eviction refusal and reservation balance. |
| Transcription or translation | `audioapp` and `sdk/bucky` | Check input limits and state release after cancellation. |
| Speech synthesis | `audioapp` and `sdk/kronk` | Check voice validation, output format and missing encoder behavior. |
| Image generation or editing | `imageapp` and `sdk/malina` | Check bundle requirements, cancellation and subsequent context use. |
| BUI or manual | BUI source or `.manual` | Check the affected page and anchors, then the embedded build when in scope. |
| Code a TLA+ spec models | The spec's directory under `.tla`, listed in `.tla/README.md` | Update the spec with the code and run `make tla-check ARGS=<directory>`. |
| Packaging or CI | Workflow, build target and deployment owner in [§20.10](#2010-ci-release-containers-and-nix) | Validate the affected artifact or job without publishing it. |

### 20.3 Repository Ownership Map

![Kronk architecture: application access, SDKs, bindings, native engines, and models](https://raw.githubusercontent.com/ardanlabs/kronk/main/.manual/images/talk/02-kronk-architecture.svg)

#### 20.3.1 Commands and server

`cmd/kronk` owns the installed CLI, process control, command defaults and the
choice between local work and a server request. Put reusable catalog, library,
download and device behavior in `sdk/tools` so both modes agree. A local command
and a remote request may operate on different data roots.

The interactive configuration tool consumes server setting metadata, but its
model questions are authored separately. When adding a field, check the owning
backend, the server's effective settings and what `kronk config` actually writes.
A test that validates existing question names cannot detect a missing question.
Use the root instructions for the current field, enum and device checklists.

Under `cmd/server`, `api/services` composes dependencies, listeners and startup
policy. `app/domain` owns routes and protocol adapters. `app/sdk` owns shared
application middleware, authentication clients and error translation.
`foundation` provides the underlying HTTP lifecycle and logging primitives.
Keep application policy out of foundation and server dependencies out of SDKs.

#### 20.3.2 Language-model SDK and engine

`sdk/kronk` exposes a handle for one primary model. It owns public operations,
admission, active-use accounting and shutdown. Draft resources belong to that
model's lifecycle. Applications can use the handle without an HTTP server.

`sdk/kronk/model` owns execution: prompt planning, native contexts, sequence
isolation, sampling, caching and selection of the appropriate model runtime.
Family parsers, decision models, speech and speculation have separate concerns.
Keep format inspection, device-memory estimates and instrumentation with their
SDK owners instead of recreating them in client or server adapters.

#### 20.3.3 Pools and shared resources

`sdk/pool` gives the application access to the configured Kronk, Bucky and
Malina pools. Each backend's `pool` package translates a model ID and settings
into a load plan, handle, status and unload operation. Check both service wiring
and typed defaults before inferring what a standalone caller will receive.

`sdk/pool/engine` owns shared acquisition, residency, invalidation, expiration and
eviction policy. Its resource manager accounts for RAM and device reservations
across backends. Entry limits and eviction candidates belong to each typed pool.
A common budget does not make an idle model in another pool an eviction candidate.

#### 20.3.4 Bucky, Malina, tools, UI, examples, and deployment

Keep native Whisper work in Bucky and diffusion work in Malina. Their managers
under `sdk/tools` own installation and model discovery. See
[§20.8](#208-audio-and-image-lifecycles) for the differences between sharing
weights, reserving worker capacity and holding a native context.

The BUI under `cmd/server/api/frontends/bui` consumes the server API. `examples`
is a separate Go module that exercises public SDKs without server internals.
Both examples and public API comments feed generated documentation alongside
the CLI and `.manual`. Deployment material lives under `zarf`; workflows own
the supported build and publication matrix.

### 20.4 Developer Setup and Daily Commands

Run commands from the repository root unless noted. `.go-version` pins the
toolchain and `go.mod` declares the minimum Go version. Their major and minor
versions must agree. Check the examples module separately when changing a
dependency visible to examples.

```shell
./.github/scripts/check-go-version.sh
go build -o /dev/null ./cmd/kronk
```

The build checks compilation without replacing your installed CLI. To install
the checkout, use `go install ./cmd/kronk`. Use `make help` to find current
targets. Inspect the server target before comparing it with an installed CLI:
development targets can select repository configuration and environment files.

`make setup` configures the repository hooks. The pre-commit hook regenerates
documentation, builds the BUI and can refresh Nix dependency data. It stages the
BUI directory and embedded assets, which can include unrelated frontend edits.
Check the working tree and index before a partial commit.

#### Native Windows development

Use Windows PowerShell 5.1 or later from the repository root. With Go and Git
on your PATH, you can install the CLI and pinned libraries and start the server
without Make, Bash or WSL:

```powershell
.\pwr.ps1 help
.\pwr.ps1 install-libraries
.\pwr.ps1 kronk-diagnose
.\pwr.ps1 kronk-server
```

The development server uses `zarf/kms/model_config.yaml`. Use
`kronk-server-llama-log` instead for llama.cpp logs, or `kronk-server-detach`
to run in the background. Use `kronk-server-logs` to follow its output and
`kronk-server-stop` to stop it. Run `.\pwr.ps1 kronk-config` for interactive
configuration.

Choose a focused test before downloading the full test set:

| PowerShell target | What it installs and runs |
| --- | --- |
| `test-bucky` | Installs Whisper, the tiny model and voice activity detector, then runs the transcription tests. |
| `test-speech` | Installs libraries and runs speech tests. Run `install-speak-models` first for the speech bundles. |
| `test-decision` | Installs and tests the local decision model set. |
| `test-malina` | Installs the image library and all runnable image and video bundles, then runs SDK and server tests. |

Both `make test-malina` and `.\pwr.ps1 test-malina` run `install-test-malina`
first. The initial download can be large. To test only installed bundles with
Make, use `make -o install-test-malina test-malina` with the pinned library and
`sd-1.5` already installed.

PowerShell mirrors the installation, development, server, CLI, example and
agent targets. When changing those targets, run
`.\.github\scripts\check-powershell.ps1` to check registration, help and
example paths without downloading models. Windows CI runs the same check.

#### 20.4.1 Native-library compatibility and SDK initialization

Treat the binding, pinned native library and backend as a tested set. Check
the root and examples modules, installer defaults, README compatibility table,
container variants and Nix dependencies together. A successful Go build cannot
establish native ABI compatibility.

Resolve, install and verify the selected library before creating a model.
Initialize the SDK with that resolved library path so initialization cannot
silently choose a different bundle. Keep library setup separate from model
download. Reproduce failures with the same backend, device and model variant
before attributing them to scheduling or sampling.

#### 20.4.2 Server adversarial probes

Probes exercise a running service and can consume substantial model time. They
are separate from focused package checks. Agents need an explicit request and
permission before running reliability tools. Follow the repository's probing
guidance for the target, workload and evidence to retain.

For a maintainer investigation, `.tools/adversarial` owns the HTTP contract
probes and their result format. Check the harness help and the corresponding
Make target before selecting a tier. Confirm the server, model, credentials
and whether the harness or the operator owns shutdown. Avoid sending test
traffic to an unspecified server.

##### Triaging the findings

Distinguish a failed assertion, incomplete coverage and a run that never
started. Compare the saved request and response with the contract, then
correlate server logs before repeating a costly run. A probe finding can
originate in the expectation, transport, model, binding or native backend.
Keep captures private and redact credentials, prompts and media before sharing.

### 20.5 Request and Model Lifecycle

#### 20.5.1 Server request flow

```text
Request and cancellation context
  ↓
HTTP lifecycle and application middleware  → access, deadlines, tracing
  ↓
Domain route                              → protocol and model selection
  ↓
Application pool and typed backend         → residency and memory budget
  ↓
One-model handle                          → admission and active use
  ↓
Model runtime                             → native execution and isolation
  ↓
SDK or domain response writer             → one response or terminal stream
```

This is the inference path. Administrative routes and direct SDK calls enter
at different boundaries. A request waiting for a cold load, an admitted request
waiting for execution and a stream blocked on delivery hold different resources.
Before changing a timeout, identify which wait it bounds and who releases each
resource if the caller leaves.

#### 20.5.2 Typed pool acquisition, loading, and eviction

Resolve the backend configuration once for planning and loading. Concurrent
acquisitions of the same key share work. Cancelling one waiter must not cancel
the shared load for other callers. Reserve the plan before native loading and
publish only a fully initialized, validated handle. If a load fails validation
or finishes after shutdown, clean up the unpublished handle and reservation.

Distinguish a model that can never fit the budget from temporary pressure.
Eviction can only help if idle candidates release the resources the new plan
needs. A handle returned by a lookup is not a separate lease. Recheck active
use before unloading, including on explicit invalidation.

An asynchronous invalidation can return before cleanup finishes. A synchronous
one reports the outcome. If unload fails, restore the entry and retain its
reservation. Do not report available memory while the backend still owns it.

#### 20.5.3 Semaphore lifetime and cancellation

Admission limits operations on one handle. A permit lasts through the return
of a synchronous operation or terminal cleanup of a stream. Returning a stream
to the caller does not release capacity. Track active use across the operation
so eviction cannot destroy a context that is still in use.

Propagate cancellation into waits, execution and delivery. Release each owned
permit, counter, reservation and worker exactly once, including early errors.
The producer owns completion of its output. A consumer that stops reading must
signal cancellation so a blocked send cannot strand the operation.

Channel closure alone does not establish success for synchronous `Chat`.
Require a finish reason. If the channel closes without one, return the
context error when available, otherwise report an incomplete response.

Coordinate unload with admission and outstanding work. A caller's deadline
does not prove that native work has stopped. Check the backend's shutdown
contract before reusing a handle or releasing its memory budget.

#### 20.5.4 Batch slots and sequence isolation

![How two requests move from prefill to generation and how non-MTP and MTP batch sizing supports them](https://raw.githubusercontent.com/ardanlabs/kronk/main/.manual/images/talk/08-wait-for-execution-slot.svg)

A generation slot owns one active job at a time. Its sequence ID isolates
native state inside a shared context. Preserve the mapping from every input
token and media position to its sequence and from every output row to its job.
Test unequal prompt lengths and completion times so a swapped index is visible.

If a stream send would block, park that slot and let the batch loop continue
with other slots. The delivery worker owns only the unsent responses from
the current round. Deliver them in order, including tool deltas, finish and
usage. The batch loop retains the native state and keeps the slot assigned
until the worker reports completion, cancellation or shutdown. Only then can
the loop resume generation or finish the job and release the slot.

Reset request-specific parser, sampler, proposal, media, cancellation and error
state on reuse. Eligible successful text work can leave a resident sequence.
Reuse requires an exact token prefix and aligned target and companion state.
Cancellation and errors clear the affected state without disturbing other jobs.
A failed shared decode must identify all affected jobs and prevent publication
of partially advanced cache state.

#### 20.5.5 Generation versus embedding and reranking engines

Embedding and reranking process complete inputs or query-document pairs on
separate sequences. They do not consume generation slots. Keep result order,
pooling and normalization independent of batching. Test a mixed-length batch
against the individual inputs, including cancellation of one participant.

The model owns selection between sequence batching and a context-pool fallback.
Require compatibility evidence, an isolation test and performance measurements
before changing that selection. A native failure may terminate the process,
so catching a decode error and retrying is not a safe compatibility test.

### 20.6 Core Inference Invariants

#### 20.6.1 IMC sessions, slots, and external storage

An incremental message cache (IMC) session owns reusable input state. A slot
owns execution. A session may move between slots, and the next job on a slot
may belong to a different conversation. A matching ID or digest alone never
authorizes reuse. Verify the complete rendered prefix, model compatibility,
media plan and expected revision before restoring it.

| State | Ownership and lifetime |
| ----- | ---------------------- |
| Working checkpoint | The model publishes a stable input prefix and matching native snapshot together. A writer reserves the session across queueing, restore and publication. |
| Resident sequence | An idle slot can continue verified live state instead of restoring a less useful checkpoint. It does not own the session, sampler or request. |
| Reasoning recovery point | One partial checkpoint depends on the slot's live attention KV. Only a successfully delivered tool call or length stop transfers it from the request to the resident. |
| System prefix | The model retains immutable, independently rendered system prefixes in RAM. Readers restore into independent working state. |
| Rollback point | A RAM-only earlier boundary is usable only with its matching full checkpoint and required companion state. |
| Persistent record | An optional application-owned store holds a complete revision. The model decides whether it can be imported and restored. |

**Publication and borrowing.** Keep a checkpoint hidden while metadata and
bytes disagree. A restore borrows committed bytes read-only until the restore
finishes. Exclude reset, import and replacement during that borrow. Do not
retain a slice across preparation, commit, reset or close. Keep cache ownership
and native decode synchronization separate. A read-only fork restores into its
own sequence and never becomes a writer, even if its source disappears.

The stable boundary precedes the generation tail. Prime repetition penalties
and DRY from the complete logical prompt after restoring KV. Only rewind a
resident suffix when the runtime can recover the earlier state. Recurrent,
sliding-window and speculative state need a verified continuation boundary.
Never derive a shorter native checkpoint by slicing serialized bytes.

**Resident recovery.** Treat the reasoning closer as a capture hint. Near a
forced close, request capture early enough to allow for a verification round
and a client trimming the last token. Wait until all slots finish verification.
Require accepted token history and native positions to agree. Pair the target
partial state with independent MTP draft state and a copy of the hidden row
at that position. Count all three against the 96 MiB per-slot limit.

Prefer direct continuation. For recovery, require an exact prefix through
the saved position, stay within the stable input, leave the final logits
token to decode and improve on the planned fallback. Under `decodeMu`,
restore partial state over the matching live KV, remove the suffix and verify
the final target and draft positions. Discard the point with the resident.
Never replace the session's rollback point with a slot's recovery point.

**Failure contracts differ by path.**

| Failure | Required outcome |
| ------- | ---------------- |
| Stale expected revision | Treat as retryable contention. Leave the newer publication intact. |
| Failed resident recovery | Clear the slot's target and independent draft sequences before trying the original fallback. If cleanup fails, fail the request. |
| Empty or partially restored session target snapshot | Fail the request and invalidate the unusable state. |
| Incomplete target snapshot during a text build, append or initial media build | Invalidate that working checkpoint. Current generation can still continue if its live target is valid. |
| Failed staged media advance | Fail the advance and preserve the previous published anchor. An ordinary reassignment does not offer this guarantee. |
| Missing optional System retention or external save | Preserve valid working state and inference. |

**Rollback and companion state.** An earlier partial checkpoint supplements
the full snapshot. Restore the full state into the fork, recover the earlier
recurrent or sliding-window state and remove the suffix there. Keep the parent
intact. Require tested architecture support and matching positions. For MTP,
pair the earlier hidden state with the correct target and any independent draft
state. Reject incomplete pairs before reuse. A failed paired rollback must fail
the request, even where an ordinary draft-only restore could fall back to the
target. Shared target KV must never be serialized or restored a second time.

**Memory accounting.** Distinguish committed length from retained capacity.
A metadata reset normally keeps the allocation. Reclamation requires sustained
evidence from successful working publications and an exclusive reassignment to
a shorter conversation. Evaluate target and draft allocations independently.
Do not transfer the evidence to a new allocation, reclaim on failure or include
System entries in this policy. Include partial state when measuring capacity.

##### Template stability and the System cache pool

Look for exact or append reuse in working sessions first. A template can
change an earlier turn when the next message arrives. Only use an independently
rendered, nonempty, eligible System prefix if it exactly prefixes the stable
input. Protect it while restoring and never advance it with user content.
Concurrent readers can seed separate working sessions from the same source.
When testing, distinguish a working append, a System restart and a full rebuild.

**Persistence.** `sdk/kronk/imc` defines the store contract; `sdk/storage/disk`
provides a backend. The application owns access, retention and store lifetime.
Model unload must neither close a shared store nor delete saved records.
Storage namespaces do not isolate in-memory matching within a shared model.

Reserve a destination before import and keep storage I/O outside the cache
lock. Discovery returns bounded summaries. Open the exact candidate revision,
verify it and close the reader. A replaced revision can disappear between
discovery and open. Never silently substitute a newer one.

When persistence is enabled, keep the reservation through completion and the
synchronous save so borrowed data remains valid. Publish the complete input,
target, compatible draft and media together under a strictly increasing
revision. A failed save must not expose partial data. Inspect an uncertain
publication before retrying a conflict. System and rollback state stay in RAM.
See [Chapter 5](https://www.kronkai.com/manual#57-configuration-and-persistence)
for the user-visible limits.

#### 20.6.2 Prompt plans: text and media

The rendered plan, cache identity, accounting and native positions must agree.
Media identity includes ordered content, sizing, projection and placement, even
when the surrounding text is identical. Test a changed image, reordered parts
and an unchanged prefix followed by new text.

Use the media runtime's logical continuation positions. Embedding row counts
alone cannot establish where the next token belongs. Consume or copy borrowed
native outputs before another decode or projection can overwrite them. Replay
projected embeddings with their positions and pair any independent draft
snapshot with the same target boundary and hidden state.

For a text-only suffix after a cached M-RoPE media prefix, queue the tokens
for ordinary chunked text prefill. Decoding the entire suffix during slot
setup would delay other slots. Start at the cached logical position and use
the physical count of cached KV cells for prompt accounting.

#### 20.6.3 Parser registry ownership

The model owns the public parser contract, registration and selection. Custom
factories registered before model loading take precedence in registration
order. Built-ins follow, with the fallback last. Family packages own framing,
reasoning and tool extraction without importing the parent model. Keep generic
JSON repair independent of family recognition.

Distinguish complete native control tokens from ordinary text spelling the
same marker. Follow the loaded vocabulary and family's policy: a dedicated
delimiter requires token provenance, while a text delimiter can span chunks.
Preserve literal markers in argument data through final parsing. Treat end of
generation separately from request-level stop truncation.

Keep vocabulary policy across resets and clear request data. Compare streamed
and complete output for split tags, partial JSON, literal marker text, tool
arguments and the final flush. Include a second request on the same slot.

#### 20.6.4 Responses normalization

The public Responses operations in `sdk/kronk` prepare a shallow copy of the
request before chat validation. Normalization can mutate its working document.
Do not depend on top-level changes appearing in the caller's map or assume a
shallow copy isolates nested objects.

Existing `messages` take precedence. Convert `input` only when `messages` is
absent. Preserve validation of unsupported file inputs, tool choices and native
Responses controls. Keep the original request metadata available when forming
the response. Stream preparation requests usage without replacing the caller's
top-level options.

Check input-only and mixed requests, malformed tool output, reasoning and tool
item order, stable stream indexes, final usage and token-limit termination.
Compare public behavior with the working-document conversion separately.

#### 20.6.5 Tracing and logging

Propagate the request context through acquisition, queueing, prefill, execution
and delivery. Measure waits at their owner. Keep operation duration separate
from engine timings and distinguish success, failure and cancellation. A
successful-chat latency distribution cannot explain timeouts on its own.

Keep metric labels bounded. Do not use request IDs, raw errors, prompts or
media as labels. Avoid per-token spans and duplicate measurements at wrappers.
Check whether logs contain sensitive input before forwarding them. Use
[Chapter 15](https://www.kronkai.com/manual#152-prometheus-metrics) for metric
populations and the distinction between estimates, reservations and actual use.

#### 20.6.6 Speculative decoding and MTP

![Speculative decoding proposal, target verification, acceptance, and state synchronization](https://raw.githubusercontent.com/ardanlabs/kronk/main/.manual/images/chapter-06/speculative-decoding.svg)

The target decides what becomes visible. A separate draft model owns its own
context and KV. A multi-token prediction (MTP) head may use independent state
or share target KV. A separate file alone does not imply independent memory.
Use backend capabilities for planning, cleanup, snapshotting and rollback.

Read every slot's verification logits and required hidden-state rows before
mutating any slot's native state. A mutation can invalidate another slot's
borrowed output. After verification, sampled history, emitted tokens, positions
and target and draft state must agree on the accepted prefix.

Ordinary attention may support suffix removal. Recurrent state requires enough
effective rollback depth for the round or a complete pre-round snapshot and
replay of the accepted prefix. Restore independent draft state before mirroring
accepted target state. Never apply independent draft rollback to shared target
KV. If synchronization fails, fail the affected work or disable speculation only
where a valid target-only continuation is guaranteed.

Test rejection at the first and last proposed tokens, full acceptance and
different acceptance lengths in one batch. Check cancellation and the next
request as well as the current output.

### 20.7 Server, BUI, and Generated Documentation

#### 20.7.1 Routes, middleware, and domains

Follow a neighboring route from service composition through access policy,
request validation, model selection and response delivery. Register the correct
grant and timeout. Keep common authentication, tracing and recovery in shared
middleware. Map SDK error identities through `errs.FromSDK` before losing the
underlying cause.

Find the **response owner** before editing a wire format. Several inference
routes delegate headers, JSON and streaming writes to the SDK. Other domains
own typed responses, multipart validation or protocol translation. Once a writer
has committed a response, the outer handler must not append a second error body.
Test both sides of that boundary. Keep wire encoding on `encoding/json` v1 and
preserve field presence, numeric precision and streaming behavior.

#### 20.7.2 BUI ownership and embedding

The BUI owns client state, presentation and API consumption. Check its scoped
instructions. Verify the changed interaction in the browser, including loading,
empty and error states where applicable. A dev server can display newer code
than the installed binary. The service embeds the production bundle at build
time, so rebuild the BUI before rebuilding the service.

#### 20.7.3 Documentation generation

| Authored source | Generated surface |
| --------------- | ----------------- |
| Registered CLI commands, flags, descriptions and examples | CLI reference and navigation |
| Public SDK Go documentation | SDK reference |
| Public examples module | Example pages |
| `.manual` chapters and headings | Manual content and section anchors |

Edit the source and inspect the generated result. Keep API reference pages and
manual navigation in sync where they are authored separately. A heading change
can break another chapter, sidebar entry or repository skill even when the BUI
compiles. Check inbound links before renaming a section. Keep operational
defaults in the manual distinct from raw CLI flag defaults.

### 20.8 Audio and Image Lifecycles

#### 20.8.1 Owners

| Operation | Protocol owner | Execution owner |
| --------- | -------------- | --------------- |
| Transcription and translation | `audioapp` | Bucky handle and Whisper states |
| Text-to-speech | `audioapp` | Kronk handle and speech runtime |
| Image generation and edits | `imageapp` | Malina handle and diffusion contexts |

Administrative routes use the tooling managers. The service composes the
backends, while typed pools resolve configuration and reserve memory. Check
the actual route before documenting an SDK capability as a server feature.
Chapters 18 and 19 own user-facing setup, limits and examples.

#### 20.8.2 Lifecycle invariants

**Bucky.** A handle shares model weights and the Whisper context. Each active
transcription needs an isolated state. Admission can include queued work, but
waiting callers do not each allocate a state. Plan for the shared model once
and for every configured state. Use the same resolved concurrency when loading.

Release admission and state on success, error and cancellation. A live SDK
stream holds both until its worker exits. Normal close requests a final flush
and waits for completion. A terminal worker error also releases resources.
Keep close idempotent and prevent unload from destroying a context in use.
Test a cancelled waiter, a failed stream and a subsequent transcription.

**Speech.** Keep input and response-format validation in the audio route and
model and voice selection in the Kronk path. Check the native audio result
independently of optional encoding. A missing converter should be distinguishable
from a model-load failure.

**Malina.** Resolve the bundle and placement before planning. Each reusable
native context executes one generation at a time. A cancelled waiter must not
consume a worker. For running work, request cancellation, wait for native
execution to stop and ensure the context is safe before reuse. A failed reset
must not hand a damaged context to another request. If an unload caller times
out, cleanup can continue and a later call can wait for it.

Keep per-request progress and final results associated with the correct caller.
Test cancellation during a run, a second queued request and an error after
progress has started. Verify the next request succeeds or receives a clear
unavailable result. A progress event alone does not prove image delivery.

### 20.9 Verification for LLM Agents

#### 20.9.1 Required Go post-edit sequence

Run the repository's required tools for each changed Go package. For example,
after editing the pool engine, substitute the actual changed files in the
formatting command. Review any additional edits made by `go fix`.

```shell
go fix ./sdk/pool/engine
gofmt -s -w sdk/pool/engine/acquire.go
go vet ./sdk/pool/engine
staticcheck ./sdk/pool/engine
go build ./sdk/pool/engine
```

Before focused tests set `GITHUB_WORKSPACE` to the absolute repository root.
For example, check the shared-load cancellation contract with:

```shell
export GITHUB_WORKSPACE="$(pwd -P)"
go test -count=1 -run '^TestAcquireCallerCancellationDoesNotCancelSharedLoad$' ./sdk/pool/engine
```

Confirm the selected test actually ran. Agents must never run a full repository
test suite or tests under `sdk/kronk/tests`. Check Make prerequisites before
using a shortcut. Some install large fixtures or run broad integration suites.

#### 20.9.2 Choosing effective checks

- For pure logic, exercise the changed boundary and a nearby control. For a
  concurrency change, coordinate the contested lifetime and run focused race
  coverage where supported. Check recovery after cancellation.
- For HTTP requests, use the relevant service's API tests under
  `cmd/server/api/services`, including for in-process HTTP tests. Assert status,
  headers and body against a bound route. Keep parsing, conversion and stream
  state tests in their owning packages.
- For a settings change, check both the interactive tool and server settings:

```shell
go test ./cmd/kronk/config/... ./cmd/server/api/services/kronk/
```

- For native changes, separate model-free checks from integration evidence.
  Record the required model, libraries and device. If a fixture is authorized,
  use `kronk model pull <SOURCE> --local` with `--proj` where needed. Do not
  substitute a successful build for a native inference result.
- For public SDK changes, check a direct consumer and build the affected
  example from the examples module. Confirm generated documentation still
  describes the supported API.

#### 20.9.3 Markdown, generated docs, and BUI

For normal documentation work, run the following from the repository root
with frontend dependencies installed. For a BUI-only change, skip generation
unless its inputs changed.

```shell
make kronk-docs
make bui-build
go build -o /dev/null ./cmd/server/api/services/kronk
git diff --check
```

Check the generated diff, links, tables and examples. Build success alone
cannot detect a broken fragment or an incorrect command. If the task restricts
edits to Markdown, validate in an isolated copy or leave generation pending.
Do not hand-edit generated components or bundled assets.

#### 20.9.4 Formal specs

`.tla` holds small TLA+ models of the concurrent parts of the SDK: the pool
engine, request admission and unload, the batch engines, IMC publication and
the Bucky and Malina lifecycles. The TLC checker tries every interleaving of a
model's steps and prints the sequence that breaks a rule. `.tla/README.md`
maps each spec to its Go code and explains the files and how to read a trace.

The checker proves the model, not the Go code. When a change touches code that
a spec models, update the spec in the same change and run its checks. They
need Java 11 or later.

```shell
make tla-check ARGS=pool
.tla/check.sh --known pool
```

The first command checks the rules that must hold. The second confirms that
each rule recorded in a `Known.cfg` file, which lists what the code breaks
today, still fails. When a fix makes one hold, move it to the main config.

Some known rules have a Go reproduction named `TestKnownIssue...`. It asserts
the correct behaviour, so it fails until the code is fixed, and it is skipped
unless `KRONK_KNOWN_ISSUES=1` is set.

### 20.10 CI, Release, Containers, and Nix

#### 20.10.1 Linux CI

Use `.github/workflows` for the active jobs, triggers and permissions. Linux
separates static checks, race coverage, server API tests and SDK integration.
Inspect the shared setup action and `.github/test-models.txt` when changing
fixtures. A local unit test does not reproduce the CI device or model matrix.

The TLA+ workflow model-checks the specs in `.tla` on a hosted runner when a
spec or the Go code it models changes. See [§20.9.4](#2094-formal-specs).

Runner labels are cumulative requirements. Request the backend and Docker
capabilities the job actually uses. Keep custom labels aligned with actionlint.
Review the event trust boundary before routing work to self-hosted runners.
Unreviewed code must not gain access to persistent caches or trusted credentials.

##### Runner caches

`zarf/docker/runner` owns runner setup, isolation, proxy and cache policy.
Separate per-job state from persistent build layers and shared Go caches.
Never clear a fleet-wide cache from an individual job. Validate a change with
both a cold job and a subsequent warm job, checking that no private state or
live container crosses the boundary. Use the runner checks for the selected
fleet rather than inferring capabilities from a host name.

#### 20.10.2 Release

The release workflow controls the trigger, permissions, version checks and
publication. GoReleaser owns packaging. The tag must equal `v` followed by the
exported `sdk/kronk` version. Check the intended tag with
`.github/scripts/check-version.sh` before tagging. A local snapshot verifies
packaging, not publication, signing or attestations.

Keep the README compatibility row aligned with the candidate version without
the `-rc` suffix. Record incompatible public behavior and migration steps in
`BREAKING_CHANGES.md`. Document compatible additions in the manual. A matched
binding and native-library upgrade alone is not a public breaking change.

#### 20.10.3 Containers

The Docker workflow owns published variants, platforms and signing. `zarf/docker`
owns build inputs, entrypoint and runtime configuration. Verify the affected
variant's startup, native library selection, data mounts and listener addresses.
Test connectivity from the intended client network as well as inside the container.

For chart-only changes, run `zarf/helm/kronk/test.sh` with Helm and PyYAML.
Preserve single-replica storage, retained data, authenticated defaults, Secret
reconciliation and private metrics access. Use only an explicitly selected
disposable context for a cluster smoke test. Rendering cannot prove device
availability, and a CPU smoke test cannot establish GPU inference.

Keep the chart README and [Chapter 8](https://www.kronkai.com/manual#810-kubernetes-with-helm)
aligned with operator-facing changes. Bump the chart version for chart changes.
The application version must identify a published image.

#### 20.10.4 Nix

`zarf/nix` owns the flake and generated Go dependency data. Check the shell
hook for generated changes. After a dependency change, refresh the data with
the repository's configured generator and evaluate or build the affected
entry point. Keep packaging-specific environment choices in the package.

### 20.11 Change and Release Checklists

#### 20.11.1 Focused change checklist

- [ ] Identify the owner and the public behavior at risk.
- [ ] Verify a distinguishing success case and the relevant failure or cancellation path.
- [ ] Check the direct consumer, resource release and subsequent reuse where applicable.
- [ ] Inspect authored and generated diffs, including unrelated changes and sensitive data.
- [ ] Report what ran, what remains unverified and any required migration.

#### 20.11.2 Release checklist

- [ ] Match the SDK version, intended tag, toolchain and compatibility documentation.
- [ ] Check binding and library pairs, CI fixtures, release notes and dependency outputs.
- [ ] Rebuild documentation, the BUI and the embedded service from the release inputs.
- [ ] Confirm required CI jobs and review authorized integration and probe evidence.
- [ ] Validate packaging and review platform, publication, signing and attestation settings.
- [ ] Confirm the intended clean release commit before a maintainer authorizes publication.
