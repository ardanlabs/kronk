# Kronk quick-check

Matrix cells (60): **48 MTP cells** (MoE, Dense, or Qwen4 / one or two slots / IMC off or on / MTP off or on / images off or on), plus **12 Inkling cells** (DSpark, DFlash2, or one shared target-only control / one or two slots / IMC off or on / text only).
Models: **MoE** `unsloth/mtp-Qwen3.6-35B-A3B-UD-Q2_K_XL` and
**Dense** `ornith-ai/Ornith-1.5-9B-Q8_0`, using the `QUICK-CHECK` aliases
from `zarf/kms/tools_model_config.yaml`, with **32,768 tokens per slot**.
Both require their image projection files and contain embedded MTP;
no separate Dense MTP file is needed.

**Qwen4** uses `unsloth/Qwen4-35B-A3B-UD-Q2_K_XL`, its image projector,
and separate Q8_0 MTP companion. Its aliases use **8,192 tokens per slot**
and prefill batch 512, with `reasoning_effort: "off"` (Qwen4 does not accept
`none`). The fixed handbook has 12 procedures to leave room for
conversation and images. Cells have a distinct `Qwen4/` namespace and
`operations-qwen4-v1` (serial) or `operations-qwen4-concurrent-v1` workload.
They retain wall-clock timings without borrowing another fixture's normalized
token references or rewriting old baselines. The target shards total 27.68 GB
(25.78 GiB), plus about 1.87 GiB for the companion and 0.84 GiB for the
projector. These are file sizes, not measured peak memory: fitting all modes
under 48 GiB still requires backend-specific qualification.

Install the complete fixture with `kronk model pull --local unsloth/Qwen4-35B-A3B-UD-Q2_K_XL`.
The SDK suite is `sdk/kronk/tests/qwen4`: single/two-slot MTP with disabled
controls, state isolation, cache reuse, cancellation/recovery, and serial
image replay/history/replacement. Integration coverage is configured, not
qualified merely by adding the fixture.

**Inkling** uses the same `unsloth/Inkling-2-Mini-UD-Q8_K_XL` target for
both DSpark and DFlash2, with **8,192 tokens per slot**, prefill batch 512 and
draft depth 3. All twelve Quick-check aliases request `reasoning_effort: none`.
Inkling's template ignores `enable_thinking`, and minimum effort does not guarantee
reasoning-free output. SDK state requests allow 256 completion tokens and long
continuations allow 2,048, including reasoning; Inkling Quick-check requests also
allow 2,048. Existing MTP Quick-check limits remain unchanged. These are ceilings,
not required output lengths; completed state replies must still match exactly.
Both nightly jobs and the local fixture install pull both companions with explicit
methods and URLs, avoiding reliance on a cached catalog's companion entry. To
install them manually, pull DSpark first and DFlash2 last so DFlash2 remains the
production catalog default:

```sh
kronk model pull --local unsloth/Inkling-2-Mini-UD-Q8_K_XL \
  --draft-method dspark \
  --draft 'https://huggingface.co/unsloth/Inkling-2-Mini-GGUF/resolve/main/dspark-Inkling-2-Mini-Q8_0.gguf'
kronk model pull --local unsloth/Inkling-2-Mini-UD-Q8_K_XL \
  --draft-method dflash2 \
  --draft 'https://huggingface.co/maternion/Inkling-2-Mini-DFlash2-GGUF/resolve/main/Inkling-2-Mini-DFlash2-Draft-BF16.gguf'
```

The installed companion filenames are `dspark-Inkling-2-Mini-UD-Q8_K_XL.gguf`
and `dflash2-Inkling-2-Mini-UD-Q8_K_XL.gguf`. The DSpark source's `Q8_0`
name does not select a different target. Explicit `speculation: dspark` and
`speculation: dflash2` aliases select the matching installed companion;
`speculation: disabled` supplies one shared target-only control per IMC/slot
combination. Alias names under `unsloth/Inkling-2-Mini-UD-Q8_K_XL/` are:

| Mode | IMC on / one slot | IMC off / one slot |
| --- | --- | --- |
| DFlash2 | `QUICK-CHECK` | `QUICK-CHECK-NO-IMC` |
| DSpark | `QUICK-CHECK-DSPARK` | `QUICK-CHECK-DSPARK-NO-IMC` |
| Target only | `QUICK-CHECK-NO-DRAFT` | `QUICK-CHECK-NO-IMC-NO-DRAFT` |

Append `-2S` to any alias for two slots.
The fixed handbook contains 12 procedures instead of 72, leaving room for the
conversation in the smaller window. Inkling requests brief reviews without word
or paragraph counts; its concurrent survivor requests a detailed review to sustain
overlap with cancellation and recovery. This avoids spending the generation budget
counting and revising prose. Completed, nonempty answers are still required.
Inkling's two-slot cancellation handshake treats streamed reasoning as generation
progress and can cancel the peer before answer content arrives. The survivor must
still deliver answer content after cancellation, and recovery must execute on the
cancelled slot while the survivor remains active. A reasoning-only cancellation
records `first_output_seconds` instead of an unavailable `first_content_seconds`.
Serial Inkling uses `operations-inkling-ud-v1`; two-slot Inkling uses
`operations-inkling-ud-concurrent-v1`. The fixture-specific `Inkling-UD/` cell
namespace prevents comparison with prior ggml Q8_0 fixture timings, including
in rounded release-history tables that do not store workload metadata. Selectors
use `DSpark+`, `DFlash2+`, or `Draft-` (the shared target-only control).
Saved `Inkling/` DSpark and DFlash2 captures retain their original labels, backend
and workload; do not rename them or rewrite release-history logs. Old selectors
are not runnable aliases for this changed target. Establish new Unsloth baselines
before drawing same-workload performance conclusions. The existing MTP prompts,
limits and timing references are unchanged. DFlash2 currently supports text
drafting only, so image fallbacks are not counted as DFlash2 cells.

## Run

In GitHub Actions, **Quick-check macOS Metal** and **Quick-check Linux Vulkan**
run independently daily at 02:00 Miami time (including DST), or manually through
**Run workflow**. Manual runs test the selected branch; scheduled runs test the
default branch (`main`). A run skips if its checked-out SHA matches that
workflow's latest saved run, including a failed or interrupted attempt. Review
the release comparison in the run summary or job logs; download the run's artifact
to investigate.


Install the model and compatible native libraries first. From the repository root,
start a dedicated test server and run:

```sh
make server-for-tools
make quick-check-this-code # All 60 cells, one combined report.
```

To run a subset, repeat `-cell` with each exact cell ID:

```sh
make quick-check-this-code QUICK_CHECK_ARGS='-cell MoE/1s/IMC+/MTP+/img-'
make quick-check-this-code QUICK_CHECK_ARGS='-cell MoE/1s/IMC+/MTP+/img- -cell MoE/2s/IMC-/MTP-/img+'
make quick-check-this-code QUICK_CHECK_ARGS='-cell Dense/1s/IMC+/MTP+/img-'
make quick-check-this-code QUICK_CHECK_ARGS='-cell Qwen4/1s/IMC+/MTP+/img- -cell Qwen4/2s/IMC+/MTP+/img+'
make quick-check-this-code QUICK_CHECK_ARGS='-cell Inkling-UD/1s/IMC+/DSpark+/img- -cell Inkling-UD/1s/IMC+/DFlash2+/img- -cell Inkling-UD/1s/IMC+/Draft-/img-'
make quick-check-this-code QUICK_CHECK_ARGS='-cell Inkling-UD/2s/IMC+/DSpark+/img- -cell Inkling-UD/2s/IMC+/DFlash2+/img- -cell Inkling-UD/2s/IMC+/Draft-/img-'
```

One-slot image cells exercise image rebuild, replay, append, a different
image/session, cancellation, and recovery with the original image. Two-slot cells
exercise overlapping conversations, peer cancellation, and same-slot recovery.
Their image variants add a first image to text history, then another image to
image history, and recover with text while the other conversation continues.

Text-only MoE, Dense, and Qwen4 cells also validate automatic read-only rollback
forks for divergent conversations. The restore must match a previously published
parent checkpoint, account for the reused prefix and remaining prompt, preserve
MTP continuation when enabled, and publish no child snapshots or retained state.
The concurrent parent conversation must still append normally after the fork.
A continuation of an unpublished fork may restore System instead when its source
is reserved by another request; that path must publish its new working snapshot.
Image and Inkling cells retain their System-prefix recovery checks. Prompts,
phase sequences, and timing references are unchanged; old failed captures remain
failed records and do not acquire the repetitions that were skipped.


```sh
# Optional settings (KRONK_TOKEN supplies authentication):
make quick-check-this-code QUICK_CHECK_ARGS='-repetitions 3 -host http://localhost:11435 -server-log /path/to/kronk.log'
```

### Testing another revision

Restart the server after configuration changes. To test another revision, preserve
uncommitted work, then:

```sh
make kronk-server-stop
git switch <branch> # or: git switch --detach <commit>
make server-for-tools
make quick-check-this-code
```

The target revision must contain the tool/configuration. Verify `Tested commit:`;
the tested code is the running server. The header also shows the test start time.

Keep in mind that reverting to an older commit does not automatically downgrade the llama libraries.
If you wish, you can pin a specific version of a library to ensure a fair comparison.

**WARNING: We suggest to run quick-check right after a fresh commit, rebuilding/restarting
the server first. Uncommitted changes are not flagged, though they are taken into account as soon as the server is restarted using `server-for-tools`. Runs rotate under
the retention rules below. Copy any run you want to keep into
`output/saved_local_runs/` before running again.**


## Results

Runs are saved under `.tools/quick-check/output/`:

- `tool.log`: brief verdict/timings, failure triage commands, and phase progress.
- `summary.json`: environment first, then each cell's status and measurements.
- `events.ndjson`: detailed requests, responses, and server evidence with cell IDs.

All selected cells share these three files and one retention queue, directly under
`output/`.

Those files can be useful to feed a harness and investigate reasons for slowdowns or regressions, alongside the bigger reliability tools.

Quick-check validates **engine execution, not answer semantics**. Prompts provide a
repeatable generation workload; required words, stale or foreign words, animal
identification, paragraph counts, and answer length are not graded. A completed,
nonempty response with sufficient token usage is required, along with the requested
MTP, DSpark, or DFlash2 activity (or its absence when speculation is off).

Structured server evidence must attest the requested IMC reuse/rebuild behavior,
drafter activation and cleanup, slot/sequence ownership and cleanup, concurrent
progress, cancellation, and recovery. Unexpected server errors, missing evidence,
and incomplete execution still fail the job. `PASS` means those execution checks
passed; it does not certify answer quality or semantic conversation isolation.

Successful IMC text requests may retain aligned target/draft state on their slot
instead of clearing it. Quick-check validates retained token/position coverage and,
for a resident hit, the preceding owner of that same slot, actual reused tokens,
remaining prefill, and absence of checkpoint restores. The portable checkpoint
plan is still checked separately; actual resident reuse may exceed its fallback
prefix. Cancellation must clear the target and any paired drafter before recovery.
Media and IMC-off requests still require clearing rather than resident retention.

Response wording cannot stop repetitions or suppress completed workload and
normalized timings, comparison deltas, or local release-history updates. Raw
responses remain in `events.ndjson` for investigation. Existing saved evidence
retains its recorded findings; older failed/incomplete attempts are not rewritten
as successful runs, and no timings are invented for work that did not complete.
Existing MTP prompts and token budgets are unchanged to preserve their timing workload.

Inkling records wall-clock and per-phase timings immediately; its Normalized
timing remains `n/a` until fixture-specific token volumes are calibrated from a
native run. It never borrows Qwen or Ornith timing references. Older release
histories have no Inkling baseline, so initial comparisons report its deltas as
unavailable. The saved `mtp_backend` JSON field is a legacy name: Inkling records
`dspark` or `dflash2` there, attested by the trace-correlated matching
`draft-model-dspark` or `draft-model-dflash2` loaded event (the installed
Unsloth-target filename, draft depth 3 and positive context size) plus an active
`speculation` selection with that source and execution `text`. Both are required,
in either log order. DFlash2's load event does not have an `execution` field.
The scheduler's MTP flag correctly remains false for both sidecars. The wrong
backend or an old ggml-target companion filename cannot attest the requested path.
DFlash2 continuation requires aligned target/draft KV, not an auxiliary hidden
vector; resident retention must report zero hidden values.

Both nightly Quick-check jobs pull both sidecars and select all twelve Inkling cells
by default alongside the 32 MTP cells. These are real server workloads, separate
from the mock-backed harness unit tests and the SDK regression suites.
Configured coverage is not native qualification; review nightly artifacts for
executed-path evidence.

All of `output/` is Git-ignored. Up to two run directories are retained:

- `new-<commit>`: fresh run, including `FAIL` or `INTERRUPTED`.
- `release-<version>`: explicitly promoted release baseline.

Every finalized attempt replaces `new`; only Promote replaces `release`, even
when the same commit is tested again. Local archives under `output/saved_local_runs/`
remain outside retention. Older `old-*` directories are no longer managed.

Actions saves full evidence, comparison reports, and available complete server logs
(`server.log`, `server-start.log`, `server-stop-before.log`, and `server-stop.log`)
together in `quick-check-run.tgz`. Server logs are included when collected, even
for failed/interrupted checks; failures before a candidate is finalized may have
only Actions job logs. Download important evidence before it rotates out.

The artifacts are named `quick-check-macos-metal-run-<run-id>-<attempt>`
(macOS) or `quick-check-linux-vulkan-run-<run-id>-<attempt>` (Linux). After a
successful upload, each workflow keeps only its latest two full run artifacts,
including failed/interrupted attempts. Other workflows' artifacts are untouched.
Uploads request 90-day retention; repository limits and expiration still apply.
Each platform reads its tracked timing history from the checked-out branch:

| Platform | History document under `.tools/quick-check/` |
| --- | --- |
| macOS Metal | `release-history-macos-metal.log` |
| Linux Vulkan | `release-history-linux-vulkan.log` |

Nightlies never change checked-out history logs or write Git branches. No remote
baseline restoration, results branch, or snapshot cache is needed. Actions uses separate queues:
`output/linux-vulkan/` and `output/macos-metal/`. The manual commands above retain
their default `output/`; use `-out` to select a platform queue. Existing local
evidence is not automatically moved. Comparisons use the latest history entry.
Missing or zero baseline timings are reported as unavailable, not as zero-percent
changes, and do not block otherwise valid nightly evidence. Invalid or failed
candidate evidence fails comparison. Reports still appear in the summary, logs,
and saved artifact when comparison fails.


## Prepare release history locally

After both Actions quick-check jobs have measured the release-candidate commit,
run this from the repository root before finishing your release commit:

```sh
make quick-check-release-history QUICK_CHECK_RELEASE=v1.34.0 QUICK_CHECK_COMMIT=FULL_TESTED_SHA
```

Requires Go, authenticated GitHub CLI (`gh auth login`), `jq`, and `unzip`.
`QUICK_CHECK_COMMIT` defaults
to `HEAD`; it must identify the **measured server commit**, not just the workflow
run's head commit. Both Actions jobs test the selected branch on manual runs and
the default branch on scheduled runs. A release-branch SHA must actually have saved
quick-check evidence on both platforms; this command does not run tests.

The baseline is each platform's latest tracked history entry, not a Git tag or
cached run. Optionally require that its label matches an expected release:

```sh
make quick-check-release-history QUICK_CHECK_RELEASE=v1.34.0 \
  QUICK_CHECK_COMMIT=FULL_TESTED_SHA QUICK_CHECK_BASELINE=v1.33.1
```

The command downloads the newest saved candidate evidence whose actual
`server_revision` matches the requested commit on each platform. It stages copies
of both tracked history logs and invokes `compare-history -release` against them.
No baseline artifacts, snapshots, cache, release tags, or code-diff checks are needed.
An uninitialized placeholder permits recording the first measured release without
inventing percentage changes.

Both comparisons are prepared before either project history file is replaced:

- `.tools/quick-check/release-history-macos-metal.log`
- `.tools/quick-check/release-history-linux-vulkan.log`

Review these files and include them directly in your release commit. Rerunning
upserts the measured release entry instead of duplicating it. No branches,
commits, tags, releases, or remote writes are created. Missing artifacts, failed
or invalid candidate evidence, or a baseline-label mismatch stops preparation
without copying either staged history back. Candidate artifacts must still be
available in the platform's two-artifact queue. Tracked history is sufficient
for baseline timings, but cannot reconstruct full request evidence.

For manually collected evidence already in a local run queue:

```sh
go run ./.tools/quick-check compare-history -out .tools/quick-check/output \
  -history .tools/quick-check/release-history-macos-metal.log -release v1.34.0
```

## Compare

Compare a saved run against the latest release entry in the tracked history log:

```sh
make quick-compare-against-release  # local output/ versus the macOS history log

make quick-compare-against-release \
  QUICK_CHECK_HISTORY=.tools/quick-check/release-history-linux-vulkan.log \
  QUICK_CHECK_COMPARE_ARGS='-out .tools/quick-check/output/linux-vulkan'
```

Comparison alone never changes history. Only the explicit local
`compare-history -release vX.Y.Z` operation records a release. The latest entry's
**Candidate median [SD]** supplies the next baseline, not its older Baseline column.
Deltas use 0.01-second median precision to match the log. Positive percentages
mean slower. A report marked PASS validates the recorded checks; it is not an
automated performance-regression approval or threshold gate.

Machine metadata must match before timing deltas are shown. Normalized deltas
also require the same normalization reference ID (token references and cell set).
Missing cells or timings are explicit, and zero-filled placeholders never produce
percentages. Logs retain rounded summaries, not full environment metadata or raw
samples; detailed request/environment validation still needs the saved evidence.

For diagnostic comparisons between two complete saved runs or snapshots, supply
both paths. This retains the richer evidence comparison independently of the
nightly log-based report:

```sh
make quick-compare-against-release \
  QUICK_COMPARE_BASELINE=/path/to/baseline \
  QUICK_COMPARE_CANDIDATE=/path/to/candidate
```

The lower-level `compare` and `promote` commands remain available for these
explicit local snapshot workflows; comparing two promoted releases can record
history. They are not used to choose nightly timing baselines.

The initial v1.33.1 entry is included once in the code branch. Machine descriptions
include the operating system recorded by the test server.
`References updated` indicates whether the reference token values or compared
cell set changed since the previous entry on that machine (`unknown` initially).

## Read the timings together:

- **Workload:** “How long did the actual workload take?”
- **Normalized:** “How much processing time would this workload require for fixed input and output token counts?”

The same test can produce different answer lengths across runs, changing Workload time even when processing performance stays the same. Normalized scales measured prefill and generation times to fixed token counts for each cell, reducing that variation and helping compare processing performance between code versions.

Lower is better, when comparing the same cell with unchanged references on the same machine. Read it alongside Workload: Normalized sums request processing durations, so overlapping slots can make it exceed actual elapsed time. It is an index, not a prediction of total workload duration.
