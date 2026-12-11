# Chapter 20: Developer Guide

## Table of Contents

- [20.1 How to Use This Guide](#201-how-to-use-this-guide)
- [20.2 Task-to-Owner and Verification Map](#202-task-to-owner-and-verification-map)
- [20.3 Repository Ownership Map](#203-repository-ownership-map)
- [20.4 Developer Setup and Daily Commands](#204-developer-setup-and-daily-commands)
- [20.5 Request and Model Lifecycle](#205-request-and-model-lifecycle)
- [20.6 Core Inference Invariants](#206-core-inference-invariants)
- [20.7 Server, BUI, and Generated Documentation](#207-server-bui-and-generated-documentation)
- [20.8 Bucky Implementation Map](#208-bucky-implementation-map)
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

When sources disagree, use this order:

1. **Applicable `AGENTS.md` files.** Read the root instructions and every scoped
   instruction file governing the path being changed. A deeper file overrides or
   supplements broader guidance for its subtree.
2. **Current source and tests.** Interfaces, call sites, focused tests, and generated
   code establish actual behavior. For generated documentation, the authored input and
   generator are authoritative over checked-in output from an older generation.
   Confirm assumptions in code before editing.
3. **Makefiles and GitHub workflows.** These establish supported build, generation,
   CI, packaging, and deployment procedures.
4. **This chapter.** It provides background and navigation, not a replacement for
   scoped instructions or source inspection.

Treat names and defaults in this chapter as wayfinding aids. Before relying on an
exact flag, timeout, model capability, or API signature, inspect its current owner.
Do not expand a task merely to make the repository resemble this overview.

#### 20.1.2 A productive agent loop

For most work, the safest loop is:

1. Identify the public behavior being changed and its owning package.
2. Read that package's scoped instructions, implementation, focused tests, and direct
   caller. Avoid broad repository scans when a precise search will answer the question.
3. Write down the invariants that must remain true: resource ownership, cancellation,
   mutation semantics, compatibility, generated artifacts, and error translation.
4. Make the smallest coherent change in the owner. Do not duplicate policy in a
   transport or facade when the lower layer already owns it.
5. Format and run package-scoped static checks, then focused tests. Regenerate only
   artifacts derived from changed sources.
6. Review the diff for accidental generated-file edits, private data in logs,
   unrelated formatting, and stale documentation.

### 20.2 Task-to-Owner and Verification Map

The following table is a starting point, not permission to skip local instructions.
“Focused verification” means the narrowest package or command that exercises the
change. Go commands require the environment described in [§20.9](#209-verification-for-llm-agents).

| Task | Primary owner | Read adjacent | Focused verification |
| --- | --- | --- | --- |
| CLI command, flag, or output | `cmd/kronk/` (command wiring is under its command tree) | corresponding `sdk/tools/` manager and server tool route when local/web modes share behavior | `go test` for changed command package; `go install ./cmd/kronk`; invoke the one command with harmless arguments |
| HTTP endpoint or response shape | `cmd/server/app/domain/<domain>app/` | that domain's `route.go`, `cmd/server/foundation/web/`, public SDK method, and service composition | domain package tests; relevant service API test; build `./cmd/server/...` |
| Server startup or dependency wiring | `cmd/server/api/services/` | `cmd/server/app/`, config tests, embedded assets | service package tests and `go build ./cmd/server/...` |
| Middleware, request context, errors, or tracing | `cmd/server/foundation/web/` | all route registration using the middleware | foundation tests plus one affected domain test |
| Public language-model SDK behavior | `sdk/kronk/` | `sdk/kronk/model/`, examples, generated SDK docs | focused `sdk/kronk` tests and compile an affected example when useful |
| Batch scheduling, KV state, IMC, media, sampling, or speculative inference | `sdk/kronk/model/` | yzma boundary, `sdk/kronk/tests/` suite definitions, observability | focused unit tests in `sdk/kronk/model`; model-backed integration suites are human/CI work |
| Tool/reasoning parser | `sdk/kronk/model/internal/parsers/<family>/` and public contract in `sdk/kronk/model/` | internal parser contract, model-owned selection, and JSON repair | parser-family tests and registry tests |
| Multi-model loading or eviction | typed owners `sdk/kronk/pool/`, `sdk/bucky/pool/`; shared mechanics `sdk/pool/engine/`; app facade `sdk/pool/` | resource-manager APIs and server composition | engine eviction tests, typed-pool tests, failed-load and budget tests |
| Resource accounting | shared resource manager used through `sdk/pool/engine/` | each typed loader's plan/display/unload methods | synthetic budget/reservation tests; never rely on host memory alone |
| Bucky handle, transcription, or stream | `sdk/bucky/` and `sdk/bucky/model/` | `sdk/bucky/pool/`, audio route, Chapter 18 for user behavior | package unit tests and focused `sdk/bucky/tests/transcribe` tests where dependencies are available |
| Bucky libraries/models tooling | `sdk/tools/bucky/` | `cmd/kronk/bucky/`, server `toolapp` routes | tooling package tests and a harmless `--local` listing command |
| Malina handle or image generation | `sdk/malina/` and `sdk/malina/model/` | `sdk/tools/malina/`, examples, Chapter 19 for user behavior | package unit tests and compile affected examples; model-backed generation is deliberate human work |
| Malina libraries/model-bundle tooling | `sdk/tools/malina/` | `sdk/malina/`, curated bundle catalog, examples | tooling package tests and catalog drift tests; do not download multi-gigabyte models merely to verify tooling |
| General library/model/catalog/device tooling | `sdk/tools/` | local CLI and `toolapp` web wrappers | changed package tests; compare local and default web behavior where both exist |
| BUI page or API client | `cmd/server/api/frontends/bui/` | scoped component instructions and matching HTTP route | `npm run build` from the BUI directory; server embedding check |
| Manual source | `.manual/` | docs manual generator and generated `DocsManual` | `make kronk-docs`, then BUI build |
| SDK/example docs generation | `cmd/server/api/tooling/docs/` plus source Go docs and `examples/` | generated BUI docs components | `make kronk-docs`; inspect generated diff; BUI build |
| Linux CI | `.github/workflows/linux.yml`, `.github/actions/setup-kronk/`, `.github/test-models.txt` | make targets and version-check scripts | syntax/action review; run changed scripts locally; package checks represented by changed job |
| Release | `.github/workflows/release.yaml`, `.goreleaser.yaml`, `.release/`, version scripts | `sdk/kronk` version constant and tag convention | version scripts and GoReleaser snapshot/check when appropriate |
| Container image | `.github/workflows/docker.yml`, `zarf/docker/` | entrypoint, native-library combinations, release tags | build the affected target/variant; workflow is authority for matrix and signing |
| Helm chart | `zarf/helm/kronk/` | container entrypoint, [Chapter 8 §8.10](https://www.kronkai.com/manual#810-kubernetes-with-helm), CPU/CUDA examples | `zarf/helm/kronk/test.sh`; smoke test on an explicitly selected disposable cluster context; no Go tests for chart-only changes |
| Nix development/package data | `zarf/nix/flake.nix` | Go module files and setup hook | evaluate/build the relevant Nix entry point; regenerate gomod2nix data when dependencies change |

Tests close to an owner are usually more diagnostic than a repository-wide command.
If a change crosses rows, verify each changed contract rather than choosing only the
largest command.

### 20.3 Repository Ownership Map

#### 20.3.1 Commands and server

- **`cmd/kronk/`** owns the installed `kronk` executable, command hierarchy, flags,
  local-versus-server dispatch, terminal presentation, and process control. Commands
  should orchestrate reusable managers rather than become a second implementation of
  catalogs, downloads, inference, or authentication. `make install-kronk` is simply
  `go install ./cmd/kronk`; there are no project build tags required for installation.
- **`cmd/kronk/config/`** is the interactive `kronk config` tool. `cmd.go` and
  `config.go` hold the command; the work is in `configfile` (edits
  `model_config.yaml`), `source` (local models, catalog, devices, templates),
  `questions` (the questions, answers and the changes they write) and `tui` (the
  Bubble Tea program). Chat model questions are written by hand in
  `questions/chat.go` and checked against `models.ModelConfig` by
  `TestQuestionKeys`; audio and image questions are in `questions/media.go`. Server questions are generated from the server's config struct
  through `Settings()` in `cmd/server/api/services/kronk/settings.go`, so every
  server field needs a `conf:"help:..."` tag. `AGENTS.md` lists what to update
  when a setting changes.
- **`cmd/server/api/`** composes executable services, startup configuration, embedded
  assets, and tooling binaries. `cmd/server/api/services/kronk/main.go` is the Kronk
  service composition root and the BUI embedding owner.
- **`cmd/server/app/domain/`** owns HTTP domain behavior. Packages such as `chatapp`,
  `respapp`, `embedapp`, `rerankapp`, `audioapp`, `toolapp`, and `playgroundapp`
  register routes and translate HTTP requests to application/SDK calls. Keep protocol
  validation and response formatting near the domain; keep inference policy in SDKs.
- **`cmd/server/app/`** also contains application wiring and adapters shared by
  domains. It is below service startup and above reusable SDK packages.
- **`cmd/server/foundation/`** owns cross-cutting server infrastructure. `web/` owns
  request lifecycle, context, middleware, error/response writing, and transport-level
  tracing; `logger/` owns server logging primitives. Domain packages should use these
  facilities rather than invent parallel conventions.

#### 20.3.2 Language-model SDK and engine

- **`sdk/kronk/`** is the public language-model handle and API surface. A
  `kronk.Kronk` owns **one primary loaded model** and a semaphore governing admission
  to that handle. Its low-level model may also own draft or MTP resources. The handle
  exposes chat, streaming, Responses, embeddings, reranking, tokenization, model
  information, and unload behavior. It is not a model pool.
- **`sdk/kronk/model/`** owns low-level llama/yzma inference: model/context creation,
  prompt planning, batch slots, sequence IDs, prefill/decode, media handling, IMC,
  samplers, parser interfaces, and draft/MTP behavior. Changes here must preserve
  cross-slot isolation and native-resource cleanup on every exit path.
- **`sdk/kronk/model/internal/parsers/`** contains built-in model-family parsers. Family packages own
  streaming state machines and extraction/normalization of reasoning and tool calls.
  The model package owns default selection, custom-parser registration, and conversion
  between the internal contract and public model types. Parser packages do not import
  the parent model package or reach into batch-engine state. Shared JSON repair lives
  alongside them in `sdk/kronk/model/internal/jsonrepair/`.
- **`sdk/kronk/observ/`**, `sdk/kronk/vram/`, `sdk/kronk/gguf/`,
  and `sdk/kronk/hf/` own their named concerns. Prefer these boundaries to embedding
  format or resource calculations in request handlers.

#### 20.3.3 Pools and shared resources

- **`sdk/pool/`** is the server-facing application facade over the language, audio, and image
  typed pools and their shared resource manager. It coordinates backends; it does not
  replace the public SDK handles.
- **`sdk/kronk/pool/`** adapts Kronk model discovery, planning, loading, display, and
  unloading to the generic pool engine.
- **`sdk/bucky/pool/`** performs the equivalent work for Whisper/Bucky models.
- **`sdk/malina/pool/`** performs the equivalent work for image-generation bundles.
- **`sdk/pool/engine/`** owns typed cache mechanics: acquisition coalescing, admission,
  idle-entry selection, expiry, invalidation, and eviction callbacks. The shared
  resource manager owns RAM/VRAM reservations and budget decisions across backends.
  Eviction is therefore budget-aware and constrained by active use and releasable
  reservations; it is not a simple model-ID LRU.

The service supplies shared-pool settings to all three typed pools. A typed pool used
independently may therefore have different fallback values. Check the composition
layer before documenting effective server behavior, and check the typed constructor
before documenting standalone behavior.

#### 20.3.4 Bucky, Malina, tools, UI, examples, and deployment

- **`sdk/bucky/`** is the public concurrent audio handle. **`sdk/bucky/model/`** owns
  whisper context/state operations, decoding, transcription, and stream mechanics.
- **`sdk/malina/`** is the experimental public image-generation handle.
  **`sdk/malina/model/`** owns stable-diffusion model configuration, native context
  lifecycle, generation, and Motion-JPEG encoding. The server exposes image generation
  and editing through Malina's typed pool; other SDK capabilities remain SDK-only.
- **`sdk/tools/`** owns reusable catalog, downloader, backend, device, diagnostics,
  library, and model-management operations used by CLI and server tools. Bucky-specific
  installers and catalogs live below `sdk/tools/bucky/`; Malina's native-library
  manager and curated diffusion bundles live below `sdk/tools/malina/`.
- **`cmd/server/api/frontends/bui/`** is the React/TypeScript browser application.
  Component-level conventions are deliberately delegated to the applicable
  `AGENTS.md`; this guide does not duplicate them.
- **`examples/`** is a separate Go module of runnable public-SDK examples and a source
  for generated documentation. Keep examples public and instructional: do not import
  internal server implementation to make them convenient.
- **`.manual/`** contains authored manual chapters. The docs tool converts manuals,
  public SDK documentation, and examples into BUI components.
- **`zarf/`**, `.github/workflows/`, `.goreleaser.yaml`, and `.release/`
  own deployment, reproducibility, and release automation. Runtime image behavior must
  agree with the Docker workflow and entrypoint, not with an old prose inventory.

### 20.4 Developer Setup and Daily Commands

From the repository root, install the CLI with:

```shell
go install ./cmd/kronk
```

The Make target is a convenient alias:

```shell
make install-kronk
```

Configure repository hooks and optional development tooling with:

```shell
make setup
make install-gotooling
make install-tooling
```

`make setup` configures the repository's hook workflow. Tool installation is separate;
inspect the Make targets before running them on a platform where package-manager
changes are undesirable. The pre-commit hook regenerates the manual and BUI and, when
`gomod2nix` is installed, refreshes `zarf/nix/gomod2nix.toml`. It stages only the
generated BUI source/bundle paths and the Nix dependency file; it does not run
`git add -A` or stage unrelated working-tree changes. Review the resulting staged diff
before committing, especially when committing only part of the worktree.

Common service commands include:

```shell
make kronk-server
make kronk-server-detach
make kronk-server-logs
make kronk-server-stop
```

Native llama and Whisper libraries and test models are large external prerequisites.
Use the CLI and Make targets appropriate to the focused test rather than downloading
every supported artifact. The Bucky CLI uses `--local` for direct filesystem work;
web/server operation is the default and there is no `--web` flag.

OpenVINO validation is deliberately opt-in and never runs in the normal local or
GitHub suites. On Linux/Windows amd64, run `make test-openvino` for the CPU target or
set `OPENVINO_DEVICE=GPU`, `GPU.<index>`, or `NPU`. The target uses the
`openvino_integration` build tag, installs the pinned llama.cpp bundle and diagnostic
model, and rejects an unavailable device that silently falls back to CPU. See
[Chapter 2 §2.4](https://www.kronkai.com/manual#24-libraries) for runtime selection and
host requirements.

#### 20.4.1 Native-library compatibility and SDK initialization

The versions in `go.mod`, `sdk/tools/libs` defaults, and the README compatibility
matrix describe one tested Kronk/Yzma/llama.cpp set. A dependency update is incomplete
unless the binding, pinned native build, root and examples modules, generated Nix
module data, and focused model tests remain aligned. Do not update Yzma or select a
newer llama.cpp build independently merely because it is available upstream.

Runnable examples should resolve, verify, and initialize the same native runtime.
Call `kronk.Init` after runtime detection and installation but before constructing a
Kronk model. Passing the manager's resolved `LibsPath` is required: calling bare
`kronk.Init()` can repeat default selection and load a different bundle from the one
the example just verified. Initialization is process-wide and should occur once.

Bucky examples follow the same sequence with `sdk/tools/bucky/libs`, `bucky.Init`,
and `bucky.WithLibPath(lib.LibsPath())`. Keep library installation separate from model
download in both example families so failures identify the correct dependency.

The exact development toolchain is pinned by `.go-version`, while `go.mod` declares
the minimum language version. Patch versions may differ, but major and minor must
match. The workflow version script enforces this relationship; read both files rather
than copying their current values into new documentation.

#### 20.4.2 Server adversarial probes

`.tools/adversarial/adversarial.sh` is an adversarial probe harness that exercises a running
Kronk server's HTTP API: constrained decoding, tool-call parsing, the
Anthropic and Responses translations, logprobs, and parameter validation. It treats
"returned 200 and quietly ignored what was asked" as a defect, and a probe that cannot
assert an invariant reports `NO SIGNAL` rather than `PASS`.
It does not establish MTP execution from a model name, measure memory leaks, or replace
the reliability and lifecycle tools' state, scheduling, and recovery assertions.

```shell
make test-adversarial
```

The target runs the default `deep` tier, which needs a real generation-capable model
and takes tens of minutes. Pass arguments through `ARGS`:

```shell
make test-adversarial ARGS="--tier=smoke"        # contract probes only, minutes
make test-adversarial ARGS="--tier=all"          # deep plus mixed HTTP soak
make test-adversarial ARGS="stream structured"   # only these probe groups
make test-adversarial ARGS="determinism"         # opt-in reproducibility diagnostics
make test-adversarial ARGS="evict"               # opt-in TTL probe; requires pool TTL
make test-adversarial ARGS="-l"                  # list groups and their tiers
```

The script requires Bash 3.2+, curl, jq, and Python 3. It probes an existing server by
default. Set `SERVER=1` to have the script start and stop its own server. Set
`KRONK_TOKEN` to a bearer token when authentication is enabled; it applies to preflight,
ordinary requests, and SSE. The token is not stored in reports. For an existing server,
set `SERVERLOG` to its local log file to collect request-correlated evidence. Both raw
JSON logs and the formatted output from `make kronk-server` are supported.
Only records appended during the run whose trace IDs match the harness are scanned.
Untraced/native stderr remains manual evidence; absent correlated logs do not prove
that the server was healthy. The truncation group reports incomplete coverage when
its final buffered-tool records are missing. Observed atomic parser rejection is not
silent tool-output loss. Cancellation during buffered generation can be established
by a client timeout plus correlated generated-token and canceled-execution telemetry;
initial SSE headers or an assistant-role delta alone do not establish it. This does
not prove that every slot was released or that cache state is correct.

`HOST`, `MODEL`, `THINK`, `TIMEOUT`, `SERVER_CMD`, and `KEEP_ALL` are other tuning knobs;
run `.tools/adversarial/adversarial.sh -h` for the full list and current defaults.

Results land under `.tools/adversarial/output` (ignored by Git, overridable with `OUT`):
`findings.txt` holds result lines, verdicts, and clipped evidence excerpts.
`summary.json` records the completed run's result, selected groups, findings,
coverage gaps, warnings, tool hash, and request trace IDs. `server-events.jsonl` contains
correlated log records normalized to JSON; `server-evidence.json` records log findings,
resolved coverage gaps, source record locations, and the analyzer hash. For a live run,
record line numbers are relative to the recorded log byte offset. `kronk-server.log` holds the original log when the script
manages the server. `.work/` retains exact request bodies, endpoints, responses, SSE,
HTTP/transport status, trace IDs, and console output. `KEEP_ALL=0` removes these captures
only after a clean run without warnings. Use a distinct `OUT` for each run: reusing it
replaces prior results. Captures can contain prompts and generated content; review
them before sharing.

Exit status is `0` for selected checks passed, `1` for findings, `2` when the run could
not proceed, and `3` for no findings but incomplete coverage. Findings take precedence
over incomplete coverage. Output variation across independent requests, canary latency,
and cache eviction are diagnostics, not automatic server defects. Such warnings remain
visible in the report and summary without changing the exit status.

If a server log becomes available after the run, reprocess the saved evidence without
contacting the server or rerunning inference:

```shell
python3 .tools/adversarial/server_evidence.py \
  --run .tools/adversarial/output \
  --server-log .tools/adversarial/output/kronk.log \
  --out "$HOME/kronk-adversarial-reprocessed"
```

`--run` must contain `summary.json` and its retained captures. `--server-log` can be
either supported format. Choose a new `--out` directory; an existing destination is
rejected, even when empty. The original run is unchanged. The new report references
the original captures, preserves prior findings, and adds server evidence to resolve
only demonstrated coverage gaps. It records source paths and hashes and uses the same
verdict exit statuses as the harness. Keep the original captures with the reprocessed
report. Raw JSON logs are preferred when lossless prompt/output log payloads are needed;
formatted fields containing unbalanced brackets cannot always be recovered.

Harness regression tests use a fake HTTP server, without loading models or contacting
Kronk:

```shell
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s .tools/adversarial -p 'test_*.py' -v
```

This is a deliberate human/integration run, not part of `make test` and not an agent
default — see [20.9.1](#2091-required-go-post-edit-sequence).

##### Triaging the findings

A finding is a flagged probe, not a proven defect: the probe itself can be wrong, and
the cause may sit in yzma or llama.cpp rather than in Kronk. `make test-adversarial` prints
a triage prompt after every run — including the exit-1 run that produced findings —
which hands the report to a coding agent for verification. The authoritative prompt is
`.tools/adversarial/adversarial-triage.md`. Follow it to correlate flagged requests
with server logs, check the probe's assumptions, and trace ownership before calling
a finding a defect. Report confirmed mechanisms separately from unproven findings.

The yzma and llama.cpp trees the prompt cites are working checkouts under `.extras/`,
which is untracked. Clone them there before triaging, or drop those two sources from
the prompt and accept that a defect below the Kronk boundary can only be localized to
the binding call site.

### 20.5 Request and Model Lifecycle

#### 20.5.1 Server request flow

The stable request path is:

```text
HTTP request
  -> foundation/web middleware and request context
  -> domain route validation and protocol translation
  -> sdk/pool facade
  -> typed pool acquisition (Kronk, Bucky, or Malina)
  -> one-model public handle admission semaphore
  -> model engine/state execution
  -> SDK result or stream
  -> protocol response
```

Every arrow is an ownership boundary. Middleware owns transport concerns. Domains own
HTTP compatibility. Pools own model residency and resource tickets. Handles own
per-model admission and shutdown coordination. Engines own native contexts, sequences,
and inference state. Preserve error identities long enough for the domain layer to map
capacity, cancellation, validation, and internal failures correctly.

#### 20.5.2 Typed pool acquisition, loading, and eviction

An acquisition first checks/coalesces a typed cache entry. A cold load is planned by
the backend loader, then reserved against the shared memory manager before expensive
native loading. The loaded handle becomes visible only after initialization succeeds.
Failed planning or loading must release its reservation and must not publish a partial
cache entry. Concurrent acquisition of the same key should share load work rather than
multiply memory commitments.

Item count and available RAM/VRAM are independent admission constraints. Normal
admission-driven eviction selects only idle handles; the pool observes each handle's
active-operation counter rather than owning a separate request lease. Invalidation
also rechecks active use: an active entry is restored rather than unloaded.

Asynchronous invalidation does not imply that its eviction callback has finished.
Synchronous invalidation reports callback errors. When unload fails, the engine
restores the entry and retains its reservation rather than pretending that memory
was released. Preserve the engine-level distinction between a model
that cannot fit the configured budget and temporary pressure where no idle candidate
can be evicted; typed/public APIs may translate those errors differently.

#### 20.5.3 Semaphore lifetime and cancellation

The `Kronk` handle's semaphore is admission control around one model. A permit belongs
to the operation, not merely to function setup. For a non-streaming call, hold it until
the operation returns. For streaming, hold it until the stream is terminal or closed,
including cancellation/error cleanup. Releasing at stream construction over-admits;
forgetting to release on an early error deadlocks future work. The handle's active-use
counter similarly spans the operation so pool eviction cannot unload native resources
while work is active.

Context cancellation must propagate inward to queue waits and inference. The layer
that creates a goroutine, stream, native object, or lease owns its shutdown. Do not
close caller-owned channels or unload a caller-owned handle. Unload prevents new work,
waits for owned active work according to its context, then tears down engine/native
resources. Pool shutdown owns handles created by that pool.

#### 20.5.4 Batch slots and sequence isolation

Text generation uses a batch engine. A slot is an execution reservation and mutable
per-request state; its sequence ID partitions KV/cache operations in the shared native
context. Scheduling several slots into one decode is safe only if every token, logit
index, sampler, parser, cancellation flag, speculative buffer, media position, and KV
operation remains associated with the correct slot/sequence.

The main invariants are:

- A slot has one active job and one sequence identity at a time.
- Batch construction must preserve token-to-sequence and output-index mappings.
- Successful eligible text completion may retain the slot's accepted decoded
  history, native sequence, and aligned sidecar continuation state. Cancellation
  or errors clear only the affected sequence pair.
- Slot reuse starts with fresh request state; no parser, sampler, proposals, media,
  or error state may leak to the next job. Retained native state is reused only
  after exact-token and target/sidecar boundary validation.
- A blocked or cancelled caller must not strand a slot or semaphore permit.
- Native decode failure is attributed to affected jobs and followed by deterministic
  cleanup; it must not silently publish partly advanced session state.

#### 20.5.5 Generation versus embedding and reranking engines

Text generation benefits from shared batched execution and sequence-partitioned KV.
Embeddings and reranking never use generation slots. All embedding and reranking models
currently use the separate sequence-batch engine, which schedules complete embedding
inputs or query-document pairs across sequence IDs on one context. A context-pool
fallback remains available for models proven incompatible with that engine, but no
architecture is currently excluded. Reranking must not allow one document's state to contaminate the
next. Embedding pooling and normalization are model/output concerns, not chat-slot
concerns. Do not merge the sequence-batch and generation engines merely to share code;
their lifecycle contracts differ.

Runtime selection belongs to `supportsBatchSeq`; do not add fallback heuristics in
HTTP handlers. Changes to compatibility need native/model-backed evidence, concurrent
isolation tests, and a benchmark. Some llama.cpp failures assert instead of returning
an error, so retrying a failed native decode is not a safe compatibility probe.

### 20.6 Core Inference Invariants

#### 20.6.1 IMC sessions, slots, and external storage

Incremental Message Cache (IMC) sessions are cache identities, not execution slots.
A stable cache/session identifier allows a conversation prefix to survive movement
between batch slots. A slot is short-lived compute capacity; binding a session to a
slot would reduce concurrency and make slot reuse unsafe.

Independently of sessions, each idle execution slot may own a `residentSequence`.
The batch loop ranks usable token prefixes; startup drains pending decode,
validates the reserved fallback version and live native/sidecar coverage, and
continues without checkpoint restoration when the resident boundary is at least
as useful. Ordinary full-attention state may rewind a suffix; speculative,
recurrent, and sliding-window state require complete retained-prefix continuation.
For fallback boundary C, resident boundary R, and stable target S, execution can
decode R→S instead of C→S. Publication still snapshots exactly S before the
generation tail, using the existing reservation, metadata and paired-draft rules.
No session binding, checkpoint buffer, sampler or request is retained by the slot.
Disk discovery/import remains in planning; ordinary warm continuations match RAM
before storage lookup, and resident execution skips RAM checkpoint reads/restores.

The model's `imcSessions` collection is the sole working-prefix lookup pool.
Each resident `imcSession` owns its prefix length and SHA-256 hash, RAM checkpoints,
execution binding, reservations, and usage accounting. Its `imcPrefix` holds cached
tokens, the render fingerprint, and text/media verification metadata. Hashes only
reject candidates; a hash match still requires exact prefix verification before
reuse. Publication refreshes the hash for the committed input prefix, and reset
clears it. There is no separate message-cache index or disk recovery.

The model's concrete `imcCheckpoint` buffer holds each session's native KV snapshot.
There is no replaceable checkpoint-storage interface. The model
layer owns when a snapshot is read, prepared, committed, reset, and closed. Prefix
metadata and the committed snapshot must describe the same prefix. Do not update
one independently and call the session valid.

Read-only text requests borrow a committed checkpoint synchronously on the batch
loop. The restore guard under `cacheMu` excludes request-side reset/import while
the loop restores into a private sequence under `decodeMu`. Do not hold both
locks or carry the borrow into generation. An in-loop writer may publish only
after the borrow returns, and must hide any mismatched metadata and bytes until
publication. A future output-token checkpoint must follow the same rule; an
off-loop publisher would need explicit ownership against outstanding borrows.

Qwen hybrid, Gemma4, and Nemotron hybrid-MoE text sessions with MTP or without a drafter can also own
one RAM-only `rollbackState` and `rollbackPosition`. Bounded preparation splits at the earlier boundary and
captures native `PARTIAL_ONLY` state; publication pairs it with the complete
snapshot and matching prefix tokens. The partial state omits ordinary attention
KV. A fork borrows both stores synchronously, restores the full snapshot into its
own sequence, restores the earlier recurrent state or sliding-window KV, and removes the suffix.
MTP capture also pairs `rollbackPendingH` with that boundary. Own-KV MTP restores
the latest full draft snapshot, overlays `rollbackDraftState` using `PARTIAL_ONLY`,
and truncates to the same position before installing the earlier hidden vector.
Shared-KV Gemma4 restores only the target memory and the earlier hidden vector;
never serialize or restore the assistant's aliased KV. A missing MTP pair rejects
rollback reuse, and a failed paired restore fails the request rather than silently
running the fork with inconsistent or disabled MTP. No additional full historical
draft snapshot is retained.
Never truncate the parent's saved state or turn a rollback fork into a session
writer. Automatic forks use the same nonpublishing path as `imc_readonly`, even
if their source disappears before execution. Reset invalidates the boundary,
snapshot accounting includes partial capacity, and persistence does not save it.
The architecture eligibility check is deliberately limited to tested Qwen, Gemma4, and `nemotron_h_moe` families;
new families require native recovery and request-level evidence before admission.

Store slices are borrowed rather than transferred. Treat `Bytes` results as read-only,
and do not retain a `Bytes` or `Prepare` result across the next prepare, commit, reset,
or close operation. `Prepare` invalidates the committed length until `Commit` succeeds;
a partial or failed snapshot must never become readable. `Len` and `Cap` are metadata
operations and must not perform storage I/O. Kronk serializes one store through the
session reservation. Stores for different sessions may run concurrently. The RAM
store is not a replaceable SDK extension and does not provide restart recovery.

Working-checkpoint reclamation evidence belongs to the `imcCheckpoint` backing
allocation, not the session's current prefix metadata. `Prepare` growth and `Close`
clear it; ordinary metadata resets do not. The first successful publication records
the allocation's checkpoint-byte and cached-input-message baseline. After planner
reassignment, three publications at increasing message counts at or above that
baseline must each require no more than 75% of the original bytes, rounded down.
The baseline requirement cannot exceed capacity, so this also establishes at least
25% spare capacity. Higher demand clears qualification. A planner reassignment
clears unfinished evidence, but preserves completed qualification until it is
disqualified or the array is released or replaced.

Only `resetSessionForRequest` may reclaim a qualified allocation: it runs under the
planner's exclusive reservation, requires successful target/draft resets, and compares
the incoming message count with both the allocation baseline and outgoing cached
message count before prefix metadata is cleared. Both comparisons must be strictly
smaller. `Reset` itself still clears bytes and retains capacity; invalidation and
failure resets must not trigger reclamation. Eligible arrays are released without
copying a live checkpoint, and snapshot-capacity accounting is refreshed during
metadata reset. No background worker, memory-budget eviction, or new configuration
is involved.

Observe target and draft allocations independently at successful publication; absent
or invalid draft snapshots must not count. Staged media advancement publishes a new
target allocation with fresh evidence, never the old target's evidence. System stores
do not participate. See [Chapter 5](https://www.kronkai.com/manual#built-in-ram-storage)
for the user-visible policy and limitations.

The session's `reserved` state serializes mutation and hides the session from competing
selection until metadata and snapshot bytes agree. The reservation begins in prompt
planning and survives the queue wait and restore; exact read-only hits keep it through
generation, while a successfully published text build/extension can release it after
the stable snapshot is committed. Restore only a committed snapshot whose complete
token or media plan and expected version still match. Ordinary text build/extension
prepares and commits through the session's existing store; if snapshot publication
fails, invalidate that current state so later work rebuilds it rather than claiming the
old or partial state is valid.

Text planning compares complete token sequences and searches every working session for
exact or append reuse before considering System. Each model owns a separate RAM-only
System cache pool with the same capacity as its working-session pool. Entries contain
only independently rendered, nonempty, cache-worthy system prefixes whose complete
token sequences prefix the stable request. They include target KV and compatible
own-KV MTP state and never advance.

On a System hit, reserve the immutable source during restoration and copy it into a
separately selected empty or least-recently-used working session. Multiple working
sessions may preload the same System entry. On a miss, publish into an empty System
entry or replace the least-recently-used entry that is not being restored. Retention
failure must not fail inference. Never trim a working session at an internal token
match.

##### Template stability and the System cache pool

Prefix-stable templates normally append from a working session. Reasoning-aware or
look-ahead templates may retroactively change an earlier assistant or tool turn; a
matching System entry then provides a conservative restart point.

Native sequence snapshots can consume hundreds of megabytes, RAM stores normally
retain backing capacity, and own-KV MTP configurations may require matching draft state. Do
not create System entries for empty or below-threshold system-only renderings, and do
not add user-turn or progressive checkpoint roles.

Do not attempt prefix sharing by slicing or pointing into the current serialized state
buffers. The native interface exposes complete per-sequence size/get/set operations,
not partial state serialization, base-plus-delta restoration, copy-on-write KV pages,
or immutable-prefix sharing. Hybrid recurrent state makes arbitrary byte slicing
especially unsafe. Meaningful shared-prefix storage requires explicit native backend
support rather than a different Go buffer layout.

When investigating another template, correlate `match_reason`, `reusable_tokens`,
`system_boundary_tokens`, and `full_input_snapshot_messages` from `plan-ready`
records with System creation/restore and `slot-finished` events. Distinguish clean
Current appends, System recovery, full rebuilds, and actual restored-token reuse.

Media-anchor advancement has a stronger replacement contract: it writes a separately
staged store and swaps the store plus matching plan/count metadata only after success,
so failure leaves the previous media snapshot published. Do not generalize that staged
replacement guarantee to every IMC path. The internal RAM store must honor
the read/prepare/commit/reset lifetime rules; callers must not assume bytes remain
stable across the next mutation or modify bytes returned for reading.

Restored KV and sampler history are separate correctness concerns. Prime sampler
penalties and DRY with the complete logical prompt after restore. An own-KV MTP session
may publish draft KV only with the matching target snapshot and final hidden row,
including media prefixes. Media cache decoding hands off every target batch before
another decode or projector encode can replace its borrowed buffers. Own-KV replay
preserves projected embeddings and explicit positions and shifts only hidden states;
logical continuation comes from mtmd rather than embedding-row count. A media advance
retains draft state only after a complete paired snapshot for that prefix.
Shared-target-KV MTP derives its resume point from
the restored target and must not allocate or restore an independent draft store. A
draft-only restore failure permits target-only fallback. Target-side rejection has two
distinct outcomes: a stale expected-version mismatch is a retryable busy error and
leaves the published session intact, while empty target bytes or a partial native target
restore are request-fatal and invalidate the affected current state.

Snapshot publication failures also differ by path. Ordinary text build/append and
initial media build write through the current store; incomplete target serialization
invalidates that current cache state, but target generation for the current request can
continue. Media-anchor advancement instead uses a replacement store and requires a
complete staged snapshot before swapping metadata; decode or snapshot failure fails the
request while preserving the old published anchor.

#### 20.6.2 Prompt plans: text and media

Prompt planning converts normalized messages and parameters into the exact work the
engine will execute. The plan, cache identity, token accounting, and decode positions
must agree. Text-only plans can compare rendered/tokenized prefixes directly and may
take optimized exact-hit paths. Media plans carry more than text tokens: ordered media
parts, placeholder/embedding expansion, positions, and render-affecting metadata are
part of identity and execution.

Do not treat a media prompt as text with an attachment ignored by caching. A text
prefix match is insufficient if image/audio/video content, ordering, sizing, or model
projection changes. Media prefill must align embeddings and positions with the same
sequence that receives surrounding text. A media-anchor advance stages replacement
state separately, so decode or snapshot failure leaves that anchor's prior published
snapshot authoritative. Do not claim the same preservation for an LRU rebuild: prompt
planning intentionally resets the selected session before rebuilding it.

#### 20.6.3 Parser registry ownership

Built-in parser implementations live under `sdk/kronk/model/internal/parsers/`, grouped
by model family. Their shared contract is independent of the parent model package.
The public custom-parser interface, registration entry point, and built-in selection
live in `sdk/kronk/model/`; loading a model requires no caller registration of defaults.
Custom factories registered before loading models are tried first, in registration
order, followed by the built-ins with the fallback last. A parser
plug-in supplies factories/state machines for its advertised family and must tolerate
stream chunk boundaries: tags, JSON, reasoning delimiters, and tool arguments may span
chunks. It must keep request state per parser instance and produce equivalent logical
results for streaming and non-streaming input.

To add or change a parser, edit the family package, update registration/selection only
where necessary, and test fragmented as well as complete input. Keep generic JSON
repair separate from family recognition. Unknown families need an intentional fallback
or error; registration order must not create accidental model-family selection.

State machines may optionally implement `TokenStateMachine.ClassifyToken(content,
special)`. The generation engine uses that method instead of `Classify` for decoded
output. `special` identifies one complete native vocabulary token classified as
`CONTROL` or `USER_DEFINED`; ordinary text and request-stop-truncated pieces are
not special. The parser still decides which tokens are protocol delimiters. GPT-OSS
uses this distinction so ordinary tokens spelling Harmony markers remain payload.
Qwen-compatible state machines, including Nemotron and LFM3, resolve their framing
markers against the loaded vocabulary at slot construction. Dedicated markers require
special-token provenance; markers encoded as ordinary text still support fragmented
matching. This preserves Qwen's ordinary-text XML framing while protecting LFM3's
dedicated XML framing. The vocabulary policy survives request resets, and synthetic
reasoning initialization still uses `Classify`. XML argument parsing and schema
normalization are unchanged. Inkling also requires complete special tokens for
message framing. Its buffered tool frames JSON-escape literal marker text so final
validation cannot mistake ordinary tokens for additional calls or terminators;
decoded argument values and strict header-name validation are preserved.
GLM/Laguna, Mistral and marked-JSON parsers also resolve marker policy from the
loaded vocabulary. GLM retains literal argument delimiters in an escaped internal
buffer until fields have been parsed; Laguna's ordinary-text argument tags still
support fragmented matching. Mistral validates native call and argument-separator
positions before handing its buffered calls to final parsing. Marked-JSON parsing
requires native wrappers for RNJ while retaining Ripple's ordinary-text wrappers.
Gemma also preserves native quote-token identity through final argument decoding,
so literal quote-marker text remains string data. LFM resolves native tool framing
without disabling ordinary-text reasoning markers and validates payloads before
serializing wrappers for final parsing.
These policies survive request resets without retaining request data. Remaining
built-ins and existing custom parsers retain their text-only behavior.
Vocabulary EOG handling remains a separate signal through `VocabEOGConsumer`.

#### 20.6.4 Responses normalization

The Responses API adapts to the chat/inference pipeline in `sdk/kronk/response.go`.
Normalization has a compatibility-sensitive mutation contract:

- Preserve existing `messages`; they win when already supplied.
- Convert Responses `input` into messages **only when messages are absent**.
- Normalize Responses item/content/tool forms needed by chat processing.
- Mutate the supplied `model.D` document map. Callers that require isolation must clone
  before invoking the Responses path.

Do not “clean up” this code by always rebuilding messages or silently switching to a
copy. Either change breaks callers that combine compatibility fields or inspect the
document after normalization. Add tests for existing messages, input-only requests,
and observable in-place mutation.

#### 20.6.5 Tracing and logging

Tracing should identify major waits and ownership boundaries: request handling, model
acquisition/load, queue wait, prompt/prefill, generation, and unload when relevant.
Keep spans concise. Avoid a span per token, duplicated nested timing, giant model-config
attribute sets, prompt/media payloads, and unbounded IDs. Propagate the request context
instead of creating unrelated roots. Logs and metrics should help distinguish queue,
capacity, cancellation, and inference failures without exposing user content unless an
explicit insecure-logging mode authorizes it.

Embedding/reranking metrics distinguish the operation and selected runtime. Sequence-
batch queue wait and batch width are engine-level measurements; request duration,
active requests, status, and prompt-token usage are operation-level measurements.
Resource reservations remain owned by the shared pool/resource manager and must not be
duplicated inside either inference engine.

#### 20.6.6 Speculative decoding and MTP

Speculative support has three ownership shapes:

1. **Separate GGUF draft model.** The draft has its own model/context/KV and proposes
   tokens; the target verifies them. Loading, memory planning, sequence cleanup, and
   rollback must account for both models.
2. **Embedded MTP.** A target GGUF exposes an embedded multi-token-prediction head.
   Model detection and MTP construction belong to the model package; speculative
   scheduling and verification coordinate with `model/internal/speculation`.
3. **Separate-file Gemma4/shared-target-KV MTP.** The MTP component is supplied as a
   separate file but shares target KV semantics rather than behaving like an ordinary
   independent draft model. Capabilities, not “has a draft path,” must decide whether
   draft KV can be trimmed or externalized.

Across all three, target output is authoritative. Proposal generation cannot expose a
token until target verification accepts it or chooses the replacement/bonus token.
Position counters, sampled-token history, target KV, draft/MTP state, and streamed
output must describe one accepted prefix after every round.

Verification in a multi-slot batch is explicitly read-before-mutate. First read all
target logits/hidden-state rows and decide each slot's accepted prefix while the shared
batch outputs are intact. Only then mutate KV, counters, slot buffers, stream output,
or MTP mirror state. Mutating one slot during the read phase can invalidate indices or
native output needed by another slot.

Ordinary transformer KV can often remove a rejected suffix. Hybrid recurrent/state-
space models cannot assume partial KV deletion restores prior state. Request bounded
recurrent rollback through `NRsSeq` and use it only when the context reports enough
effective rollback depth for the speculative round. Otherwise take a full pre-speculation
per-sequence snapshot, and on rejection restore it and re-decode exactly the accepted
prefix. Preserve captured target hidden-state rows needed to synchronize MTP. For own-KV
MTP, rollback removes speculative draft state before mirroring accepted target state. For
shared-target-KV Gemma4, do not apply independent-draft rollback to the shared target cache.
If rollback, restore, or synchronization fails, fail the affected slot or safely disable
MTP rather than retaining ambiguous state.

Unit-level owners are the batch/speculative files and tests in `sdk/kronk/model/`.
Model-backed MTP suites live in `sdk/kronk/tests/mtp` and
`sdk/kronk/tests/gemma4mtp`; they are CI/human suites, not commands agents should launch
from the forbidden integration-test tree.

### 20.7 Server, BUI, and Generated Documentation

#### 20.7.1 Routes, middleware, and domains

Route declarations belong with their domain package, normally in `route.go`. Keep
authentication/authorization, tracing, request IDs, panic recovery, and common response
behavior in foundation middleware. Domain handlers decode and validate protocol input,
select the appropriate application capability, call SDK/facade methods, and encode the
protocol result. They should not manipulate native model state or implement pool
eviction.

When adding an endpoint, follow a neighboring domain end to end: registration,
middleware order, request model, error mapping, streaming behavior, and service wiring.
Test malformed input and cancellation as well as success. A server build catches route
composition errors that a leaf-package test may miss.

#### 20.7.2 BUI ownership and embedding

The BUI lives at `cmd/server/api/frontends/bui/`. Follow its own package scripts and
the applicable component `AGENTS.md`; component structure and UI conventions change
more quickly than this chapter. The production bundle is embedded by
`cmd/server/api/services/kronk/main.go`. Editing TypeScript does not alter the server
binary until the frontend is rebuilt and embedded output is rebuilt into Go.

For frontend changes:

```shell
cd cmd/server/api/frontends/bui
npm run build
```

Then build the server (or the narrow service package) and verify that the expected
static bundle is present in the embedding location. Avoid hand-editing minified/static
output.

#### 20.7.3 Documentation generation

`cmd/server/api/tooling/docs/main.go` orchestrates four conceptual pipelines:

```text
registered Cobra commands   -> cli-reference.json -> CLI BUI reference and navigation
public SDK Go documentation -> SDK BUI documentation
examples source             -> example BUI documentation
.manual chapter Markdown    -> DocsManual.tsx
```

Author manual content in `.manual/`, public API descriptions in Go doc comments, and
examples in `examples/`. The shared CLI tree lives in `cmd/kronk/commands/`.
Author CLI descriptions and short examples in the owning Cobra command's `Long`
and `Example` fields; usage, flags, types, defaults, and inherited flags come from
the command definitions. The generator inspects the tree without executing commands
or their authentication/platform hooks. New top-level commands automatically appear
in the BUI sidebar. `DocsCLI.tsx` is the shared renderer, not a per-command reference.

Keep operational workflows and authoritative environment-variable guidance in the
manual rather than duplicating flag tables in React. Generated flag defaults are
not necessarily effective server defaults: environment variables and configuration
can override them. API reference components remain hand-written.

`cli-reference.json`, `DocsManual.tsx`, and generated SDK/example documentation are
outputs and must not be hand-edited. The pre-commit hook regenerates docs and builds
the BUI. To regenerate explicitly, run:

```shell
make kronk-docs
```

Review generated diffs for malformed Markdown conversion and then run `npm run build`
in the BUI. Finally build the server to check that generated components compile into
the embedded bundle. Generation may update more than one documented package; do not
discard legitimate generated changes. If the requested scope intentionally excludes
generated artifacts, report that regeneration remains pending.

### 20.8 Bucky Implementation Map

This is an implementation map only. Chapter 18 owns installation, configuration,
streaming usage, and API examples.

#### 20.8.1 Owners

- **`sdk/bucky/`** owns initialization and the public `Bucky` handle. A handle owns one
  Whisper model and admission/shutdown coordination.
- **`sdk/bucky/model/`** owns the Whisper context, its pool of model states, audio
  decode/transcription primitives, language operations, and stream implementation.
  Model weights/context are shared by the handle while state isolates concurrent work.
- **`sdk/bucky/pool/`** adapts Bucky model planning, loading, status, unloading, and
  reservations to the generic typed pool.
- **`sdk/pool/` and `sdk/pool/engine/`** let Bucky and Kronk share one resource budget
  while retaining backend-specific loaders and handles.
- **`sdk/tools/bucky/`** owns Whisper shared-library and model catalog/download work.
- **`cmd/kronk/bucky/`** exposes those tools. Web/server mode is default; `--local`
  requests direct local operation.
- **`cmd/server/app/domain/audioapp/`** owns the OpenAI-compatible transcription route.
  Administrative library/model routes are in `toolapp`. Service startup wires the
  Bucky backend and shared pool.

#### 20.8.2 Lifecycle invariants

`Init` registers/resolves/loads the backend. Technically, a failed `Init` can be called
again and retry. The current server calls it only during startup, however. Installing
missing libraries through CLI or BUI does **not** promise automatic server re-init;
restart the server so startup calls `Init` again.

A transcription acquires handle capacity and a model state, performs decode/inference,
then releases both on every completion path. A streaming session is longer-lived:
opening it reserves a state and capacity until its worker exits. `Close` requests the
normal final flush and waits for that exit; a terminal worker error also exits and
releases automatically. Callers should still defer the idempotent `Close`, including
when feed/event handling fails. Unload must not destroy the Whisper context while
transcriptions or streams remain active.

The state pool is sized by `Config.NSeqMax`, which defaults to 1. The admission channel
is sized by `NSeqMax + QueueDepth`; queue depth defaults to 0. Calls beyond that capacity
wait until their context is canceled, the configured admission timeout expires, or an
operation releases admission capacity. The admission timeout defaults to three minutes
and stops applying once capacity is acquired. The states isolate concurrent inference
while sharing the handle's model weights and Whisper context.

The Bucky planner reserves the shared model file size once and a conservative
200 MiB runtime allowance for every configured state. It does not charge
`QueueDepth`, because waiting calls do not allocate a state. Planning and model
loading use the same resolved configuration so the reservation scales with the
actual `NSeqMax` used by the handle.

The audio HTTP handler delegates file decoding and transcription to
`Bucky.TranscribeFile`. It explicitly enforces the 25 MiB upload limit before allowing
unbounded work. Keep protocol field validation/format selection in the handler and
audio/model mechanics in Bucky.

Focused tests that exist include unit tests under `sdk/bucky/model/` and
the shared `sdk/tools/ffmpeg/`, transcription/pool/stream suites under
`sdk/bucky/tests/transcribe/`, and the server audio API tests under
`cmd/server/api/services/kronk/tests/`. Choose the narrowest test whose native library
and model prerequisites are available. Do not duplicate Chapter 18's usage matrix here.

Ordinary CI speech voice and pool-lifecycle tests cover Chatterbox, Qwen,
Kokoro, and Tiny-Voca; the CI and local fixture installers include all four.
Additional native smoke/API suites use the `speech_integration` build tag,
not an environment-variable switch. Install the bundles with
`make install-speak-models` before using `make test-speech`.
Missing required fixtures fail rather than silently skipping.

### 20.9 Verification for LLM Agents

#### 20.9.1 Required Go post-edit sequence

After changing Go, obey the root instructions and scope work to the changed package.
For each changed Go file/package:

```shell
go fix ./path/to/changed/package
gofmt -s -w path/to/all-changed.go
go vet ./path/to/changed/package
staticcheck ./path/to/changed/package
```

Use exact package paths rather than `./...`. If several packages changed, list those
packages explicitly or run commands separately so failures remain attributable. Review
`go fix` output/diff because it may modify additional files; include every resulting Go
file in the subsequent `gofmt` and review.

Before focused Go tests, set:

```shell
export GITHUB_WORKSPACE="$(pwd -P)"
```

`GITHUB_WORKSPACE` must be the absolute repository root. Then run a package test or a
specific test, for example:

```shell
go test -count=1 ./sdk/kronk/model
go test -count=1 -run 'TestSpecificBehavior' ./sdk/kronk/model/internal/parsers/qwen
```

Agents must **never prescribe or run a full repository test run**, and must **never
launch tests from `sdk/kronk/tests`**. Those suites require managed libraries/models
and belong to CI or deliberate human integration runs. Commands such as `make test`
and `make test-adversarial` ([20.4.2](#2042-server-adversarial-probes)) exist as broad
human/CI-maintainer context, but they are not the agent default. Do not use a broad
command merely because focused ownership is unclear; inspect the owner.

#### 20.9.2 Choosing effective checks

- Pure logic changes: focused unit test plus package static checks.
- Public API changes: owner tests, direct dependent package build/test, and generated
  SDK docs when comments/signatures changed.
- Batch/native changes: focused model unit tests first; report model-backed validation
  as unavailable if prerequisites are absent rather than substituting unrelated tests.
- Pool changes: engine tests plus the affected typed pool's reservation/load tests.
  Include failure and cancellation, not only warm acquisition.
- Route changes: HTTP request/response tests belong in the service's API test package,
  not its domain package. This includes tests using `httptest.NewRequest` or a test
  HTTP server. Kronk endpoint tests live in `cmd/server/api/services/kronk/tests`;
  MCP endpoint tests live in `cmd/server/api/services/mcp/tests`. Exercise bound routes
  and assert HTTP status, headers, and bodies instead of calling private handlers.
  Model-free Kronk tests can bind the production mux with test-owned dependencies;
  JWT and native inference tests use the `apitest` shared-pool harness. Keep pure
  parsing, conversion, and stream-state unit tests in the owning domain package.
  Using a response recorder as an output buffer for a stream-state unit test does
  not make it an HTTP request test. Run focused API tests only when their server/model
  prerequisites are available, plus a server build. Keep optional model-backed
  coverage explicitly gated; do not make new fixtures an implicit CI requirement.
- CLI changes: command package tests, `go install ./cmd/kronk`, and one safe invocation.
- Bucky changes: package tests; transcription integration only with installed Whisper
  libraries/model. Streaming changes require close/cancellation coverage.
- Malina changes: package tests and affected example builds. Native generation requires
  compatible stable-diffusion.cpp libraries and multi-gigabyte model bundles, so keep
  model-backed runs deliberate and do not make them an unconditional CI requirement.

#### 20.9.3 Markdown, generated docs, and BUI

For a manual-only edit, run formatting/sanity checks appropriate to the task, including
`git diff --check`. `make kronk-docs` validates the manual conversion pipeline but also
changes generated `DocsManual`; honor any task restriction on edited files. For normal
documentation changes, commit source and generated output together, then run the BUI
build.

For BUI changes, install dependencies according to its lockfile/workflow and run:

```shell
npm run build
```

Run it from `cmd/server/api/frontends/bui/`. For docs or BUI work that affects the
production bundle, also build the server to verify the bundle embedded by
`cmd/server/api/services/kronk/main.go` exists and compiles. A successful Vite build
alone does not prove the Go binary contains current assets.

Always report what actually ran, including skipped integration prerequisites. Never
claim CI parity from a narrower local test.

### 20.10 CI, Release, Containers, and Nix

#### 20.10.1 Linux CI

`.github/workflows/linux.yml` is the authoritative Linux pipeline. It currently has
four parallel jobs:

- `static`: source/static quality checks;
- `race`: race-enabled focused coverage separated from static checks;
- `api-tests`: server/API integration coverage;
- `sdk-tests`: SDK/model integration coverage.

Self-hosted Linux runners come in fleets told apart by labels, and `runs-on` label
lists are AND-matched:

| Fleet | Labels |
| --- | --- |
| Vulkan GPU runners | `self-hosted, Linux, X64, gpu, vulkan` |
| ROCm GPU runners (optional) | `self-hosted, Linux, X64, gpu, rocm` |
| WSL2 runners on a Windows host (CPU only) | `self-hosted, Linux, X64, wsl2, docker` |

`start-runners.sh` adds the `docker` label exactly when a runner's jobs can reach
Docker, which is unless it is started with `DOCKER=none`. The GPU fleets run with
`DOCKER=none`: the GPU draws on the same host memory, and Docker jobs there could push
the host out of memory under GPU test load. Choose labels by what the job needs:

- A job that needs a Docker daemon (testcontainers, `docker build`) adds `docker`,
  for example `[self-hosted, Linux, X64, docker]`. Today only the WSL2 runners
  carry it.

- A job that needs no GPU selects `[self-hosted, Linux, X64]` and may land on any
  fleet. Today that is `linux.yml`'s `static` job for same-repository events. Such a
  job must not depend on a GPU: no `vulkaninfo` or `/dev/dri` checks, and if it runs
  Kronk, set `KRONK_PROCESSOR=cpu` so host detection cannot choose a GPU bundle. It
  must not use `setup-kronk` either, because that action pulls every model in
  `.github/test-models.txt`.
- A job that needs a GPU selects `gpu` plus its backend, such as
  `[self-hosted, Linux, X64, gpu, vulkan]`, with `KRONK_PROCESSOR` set to that
  backend. `race`, `api-tests`, `sdk-tests` and `quick-check-linux-vulkan.yml` do
  this; both workflows set `KRONK_PROCESSOR: vulkan` at workflow level.
  No `wsl2` runner has the `gpu` label, so these jobs never run there.
- Fork pull requests never reach self-hosted runners. `static` falls back to
  `ubuntu-latest` for them and the test jobs are skipped. A maintainer who has read
  the diff can dispatch `linux.yml` with the fork's head SHA. `docker.yml`,
  `release.yaml`, `cache-cleanup.yml`, `label-guard.yml` and `windows.yml` run only on
  GitHub-hosted runners.
- The org's `kronk` runner group also admits other, private Ardan Labs repositories.
  Their jobs select `wsl2` or `docker`, so they run only on the WSL2 runners and
  never on the GPU fleets. `linux.yml`'s review rule does not cover them: their own
  repositories decide what code reaches the runners.

On a runner with Docker, each job gets a Docker daemon of its own, started with the
job and removed when it ends. Images, containers, volumes and networks never reach
another job or runner, so images are pulled again in every job. Build cache does not
either, unless the fleet runs with `DIND_STORAGE=runner` (see Runner caches below):
then it carries over to later jobs on the same runner. Inside the job, `DOCKER_HOST` is
set and `docker`, `docker buildx` (including the `docker-container` driver that
`docker/setup-buildx-action` creates) and `docker compose` work as usual. A port the
job publishes is reachable at `127.0.0.1:<port>`, so testcontainers works with no
host override. Bind mounts of paths under the workspace and `$RUNNER_TEMP` work;
other paths in the runner container are not visible to the daemon. `docker ps` in a
job lists only that job's containers, and no other runner can reach the job's ports.
By default (`MEMORY_SCOPE=container`) `MEMORY` caps the runner and, separately, its
daemon (`DIND_MEMORY`, default `MEMORY`), so a job that uses Docker can use up to
`MEMORY + DIND_MEMORY`. With `MEMORY_SCOPE=slice`, `MEMORY` is one budget for the
whole job: the runner, its daemon and every container the job starts. The fleet's
runners together are capped by `FLEET_MEMORY`. A job past its budget loses its
largest process, on either side. Capped memory never spills into swap in either
mode.

The daemon is rootless by default (`DOCKER=rootless`), which has two limits. Containers
the job starts cannot write to bind-mounted workspace directories, so copy results
out with `docker cp` or `docker build --output`, or `chmod` the directory first.
They also ignore `--memory` and `--cpus`. `DOCKER=privileged` lifts both limits, but
a job can then take over the host. Use it only where every job is trusted that far.
Neither mode isolates one job from the next completely: each runner's model, Go
module and build caches persist between jobs and are shared by every repository whose
jobs that runner takes. A job that writes to them can affect the jobs that follow on
the same runner, including Kronk's; with the opt-in caches below, on every runner of
the fleet.

The fleets run from `zarf/docker/runner/`. `start-runners.sh` documents its settings
and the `@reboot` crontab line each fleet needs. A host needs Docker Engine,
`/dev/net/tun`, user namespaces enabled, and `bash`, `curl`, `jq` and `openssl`, plus
cron or a systemd unit to start the fleet at boot. GPU hosts also need `/dev/dri` and
the `video` and `render` groups. Build the image with
`docker build -t kronk-runner:vulkan zarf/docker/runner`, then start the fleet:

```shell
# GPU host: fail rather than register without `gpu` if the GPU is missing,
# and no Docker in jobs.
GPU=on DOCKER=none COUNT=2 APP_ID=<app-id> APP_KEY=$HOME/<app-key>.pem \
    zarf/docker/runner/start-runners.sh

# Host without a GPU (WSL2): no devices, and never the gpu or backend labels.
GPU=off LABELS=self-hosted,Linux,X64,wsl2 PREFIX=kronk-linux-wsl2 COUNT=4 MEMORY=12g \
    APP_ID=<app-id> APP_KEY=$HOME/<app-key>.pem zarf/docker/runner/start-runners.sh
```

`MEMORY_SCOPE=slice` needs Docker's `systemd` cgroup driver on cgroup v2
(`docker info -f '{{.CgroupDriver}} {{.CgroupVersion}}'` prints `systemd 2`) and a
systemd slice per runner, which root writes once per host. Run the installer again
with the new values whenever `COUNT`, `MEMORY` or `FLEET_MEMORY` changes, and give
`start-runners.sh` the same values. It refuses to start if a slice is missing or has
different limits.

```shell
sudo PREFIX=kronk-linux-wsl2 COUNT=4 MEMORY=12g FLEET_MEMORY=48g \
    zarf/docker/runner/install-slices.sh
MEMORY_SCOPE=slice PREFIX=kronk-linux-wsl2 COUNT=4 MEMORY=12g FLEET_MEMORY=48g \
    GPU=off LABELS=self-hosted,Linux,X64,wsl2 \
    APP_ID=<app-id> APP_KEY=$HOME/<app-key>.pem zarf/docker/runner/start-runners.sh
```

The fleet's slice is `kronk_linux_wsl2.slice` and runner `kronk-linux-wsl2-1`'s is
`kronk_linux_wsl2-1.slice`. The prefix's dashes become underscores because a dash
nests slices. `systemd-cgls -u kronk_linux_wsl2.slice` shows each job's containers.
`sudo PREFIX=kronk-linux-wsl2 zarf/docker/runner/install-slices.sh --remove`
deletes the slices once the fleet is stopped.

Every runner name in the org must be unique, so give each fleet its own `PREFIX`.
Reusing another host's prefix takes that host's idle runners offline. Add
`--recreate` to replace running runners. It kills any job they are running.
Stopping the fleet's systemd unit, or sending its `supervise-runner.sh` processes
`TERM`, removes every runner and sidecar container within seconds and takes the
runners offline. Running jobs are killed. `start-runners.sh` shows a unit that also
removes containers left by a supervisor killed with `SIGKILL`.

##### Runner caches

Four `start-runners.sh` settings warm a Docker fleet's builds. All are off by default:
a fleet started without them behaves as described above. They take effect only when
the fleet is restarted with them.

| Setting | Values | Effect |
| --- | --- | --- |
| `DIND_STORAGE` | `job` (default), `runner` | `runner` keeps each runner's daemon storage between its jobs. Every job still starts with no containers, volumes, networks or images; the build cache (layers, `RUN --mount=type=cache` contents) is kept. If the daemon cannot start on the kept storage, it is dropped and the next job starts cold. Needs a sidecar (`DOCKER` not `none`). |
| `DIND_CONFIG` | absolute host path | A `daemon.json` for every sidecar daemon. `zarf/docker/runner/dind-daemon.json` caps each runner's build cache at 40 GB (`builder.gc.defaultKeepStorage`). Use it with `DIND_STORAGE=runner`. |
| `GO_CACHE_SCOPE` | `runner` (default), `mod`, `fleet` | `mod`: one Go module cache for the fleet, volume `<prefix>-gomod` at `/root/go/pkg/mod` (`GOPATH/bin` stays per runner). `fleet`: also one Go build cache, volume `<prefix>-gocache`. |
| `GOPROXY_URL` | `http(s)://host:port` | A Go module proxy for jobs, ahead of proxy.golang.org; see below. |

With `GOPROXY_URL` set, jobs get this `GOPROXY`, so any error from the proxy (down,
refused, timeout, 5xx) falls back to proxy.golang.org:

```shell
GOPROXY=<GOPROXY_URL>|https://proxy.golang.org,direct
```

Trust: with `DIND_STORAGE=runner` a job can write build cache that later builds on
the same runner reuse without re-running the step, so it can poison cached layers for
later jobs on that runner. With `GO_CACHE_SCOPE=mod` or `fleet` a job that writes to
the shared Go caches affects later jobs on every runner of the fleet: a poisoned
module or build-cache entry is reused fleet-wide, and Go checks modules against
`go.sum` when it downloads them, not when it reuses the extracted cache. Both are
the same trust class as the per-runner caches: acceptable only while every job is
reviewed code.

Between jobs a kept daemon is reset (swarm left, containers, plugins, volumes,
custom networks and images removed) and then checked; anything left drops the
whole volume, build cache included, so the next job starts cold.

On a shared Go cache, no job may run `go clean -modcache` or `go clean -cache`: it
empties the cache for every runner of the fleet, mid-build. Jobs on such a runner see
`KRONK_RUNNER_SHARED_GO_CACHE` (`mod` or `fleet`), and `setup-kronk` fails instead of
clearing an invalid module ZIP there. Remove the bad module's files under
`/var/lib/docker/volumes/<prefix>-gomod/_data/cache/download/` on the host, as root.
Workflows of other repositories that use the fleet must follow the same rule.

`GOPROXY` reaches image builds only through `docker build --build-arg GOPROXY` and an
`ARG GOPROXY` in the Dockerfile stage. ⚠ Whether a build step inside the rootless
daemon reaches `GOPROXY_URL` is unverified. The daemon itself reaches the
pull-through cache over the same network, which suggests it does. Check it from a fleet
host with a name no live runner uses:

```shell
GOPROXY_URL=http://<tailscale-ip>:3000 IMAGE=kronk-runner:vulkan GPU=off \
    zarf/docker/runner/supervise-runner.sh kronk-proxy-check --exec bash -c '
    curl -fsS "${GOPROXY%%|*}/golang.org/x/text/@v/list" &&
    printf "FROM golang:alpine\nARG GOPROXY\nRUN wget -qO- \"\${GOPROXY%%%%|*}/golang.org/x/text/@v/list\"\n" |
        docker build --no-cache --progress=plain --build-arg GOPROXY -'
docker volume rm kronk-proxy-check-kronk kronk-proxy-check-go \
    kronk-proxy-check-gocache kronk-proxy-check-toolcache kronk-proxy-check-diag
```

Both commands print a version list: the first from the job, the second from a build
step. The proxy's log (`docker logs kronk-goproxy`) shows both requests.

The Go module proxy is Athens, started once on a host every fleet host reaches over
Tailscale, published on that host's Tailscale address only. On a Mac with OrbStack:

```shell
DOCKER_CONTEXT=orbstack GOPROXY_LISTEN=<tailscale-ip>:3000 \
    zarf/docker/runner/start-goproxy.sh
curl -fsS http://<tailscale-ip>:3000/golang.org/x/text/@v/list
```

`start-goproxy.sh --help` lists its settings; `--dry-run` prints the docker commands.
The container restarts with the Docker daemon. Athens never trims its storage; watch
`docker system df -v` on that host.

Rollout on a running fleet. The example is the WSL2 fleet under the systemd unit
from `start-runners.sh` (`PREFIX=kronk-linux-wsl2`, 4 runners, env file
`~/.kronk-runner.env`, scripts in `~/kronk-runner/`):

1. Start the proxy (above) and run the `kronk-proxy-check` harness on the fleet host.
2. Measure the per-runner Go caches, to pick the seed and size the disk:

   ```shell
   sudo du -sh /var/lib/docker/volumes/kronk-linux-wsl2-{1..4}-go/_data/pkg/mod \
       /var/lib/docker/volumes/kronk-linux-wsl2-{1..4}-gocache/_data
   ```

3. Stop the fleet at an idle moment. It kills running jobs; there is no drain.

   ```shell
   sudo systemctl stop kronk-runners
   docker ps --filter name=^kronk-linux-wsl2-    # must list nothing
   ```

4. Seed the shared caches from ONE runner, the largest. Merging several copies
   could carry half-written files from killed jobs.

   ```shell
   docker volume create kronk-linux-wsl2-gomod
   docker volume create kronk-linux-wsl2-gocache    # fleet only
   sudo cp -a /var/lib/docker/volumes/kronk-linux-wsl2-<n>-go/_data/pkg/mod/. \
       /var/lib/docker/volumes/kronk-linux-wsl2-gomod/_data/
   sudo cp -a /var/lib/docker/volumes/kronk-linux-wsl2-<n>-gocache/_data/. \
       /var/lib/docker/volumes/kronk-linux-wsl2-gocache/_data/    # fleet only
   ```

5. Copy `zarf/docker/runner/` to `~/kronk-runner/` and add to `~/.kronk-runner.env`:

   ```shell
   DIND_STORAGE=runner
   DIND_CONFIG=/home/kronk/kronk-runner/dind-daemon.json
   GO_CACHE_SCOPE=fleet
   GOPROXY_URL=http://<tailscale-ip>:3000
   ```

6. `sudo systemctl start kronk-runners`. The log line per runner shows
   `dind storage: runner, go caches: fleet, goproxy: http://...`. Check the mounts:

   ```shell
   docker inspect kronk-linux-wsl2-1 \
       -f '{{range .Mounts}}{{.Name}} -> {{.Destination}}{{"\n"}}{{end}}'
   ```

   It lists `kronk-linux-wsl2-gomod -> /root/go/pkg/mod` and
   `kronk-linux-wsl2-gocache -> /root/.cache/go-build`. After two jobs on one runner,
   `docker volume inspect kronk-linux-wsl2-1-dind-data -f '{{.CreatedAt}}'` is
   unchanged and image builds log `CACHED` for unchanged `go mod download` steps.
7. Soak for at least a week: parallel Go jobs green, no module lock or ZIP errors,
   `docker system df -v` shows each `-dind-data` volume at or under the 40 GB cap.
8. Reclaim the per-runner copies the shared volumes replaced. The runners' own
   `pkg/mod` is hidden under the shared mount, not removed:

   ```shell
   sudo rm -rf /var/lib/docker/volumes/kronk-linux-wsl2-{1..4}-go/_data/pkg/mod
   docker volume rm kronk-linux-wsl2-{1..4}-gocache    # fleet only
   ```

Rollback: remove the four lines from the env file and restart the unit. The next job
end removes each runner's `-dind-data`. Before step 8 the per-runner Go caches are
intact, so the fleet is back as it was; after it, the first jobs download modules
again. `docker rm -f kronk-goproxy` on the proxy host stops the proxy and keeps its
`kronk-goproxy-data` volume.

A new custom label must also be added to `.github/actionlint.yaml`. To check a fleet
after it is built, moved or re-registered, dispatch `runner-check.yml` with `target`
set to `linux` (GPU fleets), `wsl2`, `macos` or `all`. The `wsl2` probe fails unless
`docker version`, `docker run --rm hello-world` and a read-only bind mount of
`$GITHUB_WORKSPACE` succeed. It also builds Kronk and installs the CPU libraries; it
pulls no models. The `linux` probe warns if a GPU runner can reach a Docker daemon.

The shared setup action is under `.github/actions/setup-kronk/`. CI model dependencies
are declared in `.github/test-models.txt`; its contents also participate in cache
behavior. When a CI test gains a required model, update the manifest with the correct
backend and model ID and check the setup action's parser. Keep local human setup in
sync where the Make workflow maintains a separate install list.

The exact CI toolchain comes from `.go-version`, while `go.mod` declares the minimum
language version. Their major/minor versions must match. Update workflow assumptions
and run `.github/scripts/check-go-version.sh` when changing either.

#### 20.10.2 Release

The release workflow, GoReleaser configuration, scripts, and release notes divide
responsibility:

- `.github/workflows/release.yaml` owns trigger, permissions, setup, checks, and release
  execution.
- `.goreleaser.yaml` owns binary/archive packaging and related release products.
- `.github/scripts/check-version.sh` enforces the release identity.
- `sdk/kronk/kronk.go` owns the exported `Version` constant.
- `.release/` owns maintained release-note/checklist material.

The release tag must equal `v` plus the `Version` constant. Update the constant and
release material intentionally before creating the tag; do not bypass the guard. Also
confirm the Go major/minor guard, generated docs/BUI, clean tree, and relevant Linux
jobs before tagging.

#### 20.10.3 Containers

`.github/workflows/docker.yml` is authoritative for image variants, target/platform
matrix, registry publication, attestations, and signing. `zarf/docker/` owns Dockerfile,
runtime configuration, and entrypoint behavior. Native llama and Bucky processor
availability can differ by image variant, so inspect the workflow matrix and tooling
combination tables before changing an image. Avoid copying a variant table into docs;
it becomes stale faster than the workflow.

For a container change, build the affected target and architecture where practical,
exercise entrypoint startup/configuration, and verify expected native libraries. Do not
infer publication or signature behavior from a local build; review the workflow.

**Helm chart**

`zarf/helm/kronk/` owns the chart, CPU/CUDA examples, and chart checks. Validate
chart changes from the repository root with:

```shell
zarf/helm/kronk/test.sh
```

This requires Helm and Python 3 with PyYAML. Chart-only changes do not require Go
tests. For integration, use `zarf/helm/kronk/smoke-test.sh` only against an
explicitly selected disposable Kubernetes context; inspect its usage and required
tools first. Do not use your ambient production context. Rendering checks are not
proof of cluster startup or GPU inference. GPU examples require real-node
validation with compatible hardware, drivers, device plugins, and runtimes;
disposable kind smoke tests do not prove GPU inference.

Keep the single-replica/retained-PVC contract, authenticated defaults, Secret
keyset reconciliation, and private metrics Service intact. Update
`zarf/helm/kronk/README.md` when changing operator-facing values; keep
[Chapter 8 §8.10](https://www.kronkai.com/manual#810-kubernetes-with-helm)
focused on installation and essential warnings. Bump the chart `version` for chart changes;
`appVersion` must reference an already published container image, not an unreleased
CLI version. `zarf/helm/kronk/Chart.yaml` is authoritative for the default app
version. Installation uses the local checkout; there is no Helm OCI publication
workflow to run.

#### 20.10.4 Nix

The flake at `zarf/nix/flake.nix` defines how developers/users enter or build the
project; generated Go dependency data lives beside it. Entering a development shell
runs `gomod2nix import` from its shell hook and may dirty that generated material. When
Go module dependencies change, update the Nix dependency material with the repository's
configured command and evaluate/build the relevant entry point. Keep Nix fixes in Nix
owners rather than adding environment special cases to Go code.

### 20.11 Change and Release Checklists

#### 20.11.1 Focused change checklist

- [ ] Read all applicable `AGENTS.md` files.
- [ ] Locate the owning package, direct caller, and focused tests.
- [ ] State lifecycle/mutation/resource invariants before editing.
- [ ] Change the owner rather than duplicating logic in a facade or transport.
- [ ] Preserve cancellation and release behavior on every return path.
- [ ] For Go: run `gofmt -s`, `go fix`, `go vet`, and `staticcheck` scoped to changed
      files/packages.
- [ ] Set absolute `GITHUB_WORKSPACE` for focused tests.
- [ ] Do not run a full repository suite or launch tests from `sdk/kronk/tests` as an
      agent.
- [ ] Regenerate docs/BUI/Nix artifacts only when their sources changed and task scope
      permits it.
- [ ] Run `git diff --check` and inspect the complete diff for unrelated changes.
- [ ] Report commands, results, skipped prerequisites, and residual uncertainty.

#### 20.11.2 Release checklist

- [ ] Choose the release version and update `sdk/kronk`'s `Version` constant.
- [ ] Ensure the intended tag is exactly `v<Version>` and run the version guard.
- [ ] Confirm `.go-version` and `go.mod` major/minor agreement and run the Go-version
      guard.
- [ ] Update release notes/changelog material under the repository's release process.
- [ ] Ensure `.github/test-models.txt` covers model-backed CI requirements.
- [ ] Regenerate documentation and BUI assets; build the BUI and server embedding.
- [ ] Confirm focused package checks and the four Linux CI jobs are green.
- [ ] Run `make test-adversarial` against a generation-capable model on a machine that has
      one, and review `.tools/adversarial/output/findings.txt`.
- [ ] Review `.github/workflows/docker.yml` for the intended image variants and
      publication/signing behavior.
- [ ] Review Nix dependency outputs if Go dependencies changed.
- [ ] Verify GoReleaser configuration with an appropriate non-publishing check or
      snapshot.
- [ ] Confirm the release commit is clean, then create/push the guarded tag through the
      maintainer release process.

The purpose of these lists is to protect ownership and lifecycle contracts, not to
turn every patch into a release. Use the focused list for ordinary work and reserve
broad integration/release machinery for humans and CI with the required models,
native libraries, credentials, and platforms.
