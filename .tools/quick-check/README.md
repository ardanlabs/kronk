# Kronk quick-check

Quick-check runs repeatable inference workloads to check engine behavior and compare performance between revisions. It tests message caching (IMC), speculative decoding, images, concurrent requests, cancellation, and recovery.

**PASS means the selected execution checks passed.** It does not certify answer quality, semantic conversation isolation, or acceptable performance. Missing execution evidence, server errors, and incomplete workloads can fail a run; answer wording is not graded.

- [Read the report](#read-the-report)
- [Run quick-check](#run-quick-check)
- [Models and cell selection](#models-and-cell-selection)
- [Compare results](#compare-results)
- [Prepare release history locally](#prepare-release-history-locally)
- [Find and preserve results](#find-and-preserve-results)

## Read the report

| Metric | Meaning |
| --- | --- |
| Workload (s) | Actual elapsed time to finish the workload. |
| Normalized (s) | Estimated processing time for fixed input and output token counts, using the run's measured processing rates. |

Answer lengths vary between runs. Normalized reduces that variation by scaling input-processing and generation times separately to fixed token counts for each cell, accounting for reused input tokens. It sums completed-request processing durations, which can overlap with two slots, so it can exceed Workload time. Compare each metric across runs, not Workload against Normalized within a run.

For example:

```text
Metric          Baseline median [SD]  Candidate median [SD]  Change
Workload (s)    25.07 [2.68]           28.53 [2.38]           +13.80%
Normalized (s)  24.64 [0.51]           26.55 [1.79]           +7.75%
```

The median is the middle timing across repetitions; SD is the sample standard deviation, showing how much those timings varied. Positive percentages mean slower; negative percentages mean faster. These differences are observations, not automatic performance-regression verdicts.

`n/a` means a measurement or comparison is unavailable, not zero change. Common reasons include a missing baseline, an unrun cell, or missing token calibration. Qwen4 and Inkling currently have no calibrated Normalized timings.

History comparisons require matching machine metadata. When both timings exist and the baseline is nonzero, the report shows their percentage difference. Changed normalization references produce a warning rather than hiding the difference. `References updated` means the token references or executed cell set changed; if token references changed, the normalized difference may reflect that change as well as processing performance.

## Run quick-check

**Keep the machine idle during measurement.** Do not run other tests, inference, or GPU-heavy work alongside quick-check. Use a dedicated server: the tool loads and unloads its model fixtures. Run only one quick-check invocation against that server at a time.

### GitHub Actions

Run **Quick-check macOS Metal** and **Quick-check Linux Vulkan** from the Actions tab using **Run workflow**, selecting the branch to test. Both also run daily at 02:00 America/New_York time on `main`.

Review each run's summary and logs. Confirm that **Run complete matrix** actually executed: a workflow skips measurement when its checked-out commit matches its latest saved artifact, even if that artifact recorded a failed or interrupted run. A successful skipped workflow is not a new measurement.

The jobs set up the libraries and models, run all 60 cells, compare against their platform's tracked release history, and save artifacts. They do not update the history files or create commits.

### Locally

Run commands from the repository root. Install Go, build the checkout's CLI, install its pinned native libraries, and download the [model fixtures](#models-and-cell-selection) you will use:

```sh
go install ./cmd/kronk
go run ./cmd/kronk libs --local
```

Start the tools server, then run the full matrix:

```sh
make server-for-tools
make quick-check-this-code
```

The server uses `zarf/kms/tools_model_config.yaml`. Defaults are two repetitions per cell, a five-minute per-request timeout, server URL `http://localhost:11435`, and local JSON server log `~/.kronk/kronk.log`. If authentication is enabled, supply `KRONK_TOKEN` in the environment. The tool needs access to the server's local log as well as its API.

To change settings:

```sh
make quick-check-this-code QUICK_CHECK_ARGS='-repetitions 3 -timeout 10m'
make quick-check-this-code QUICK_CHECK_ARGS="-host http://localhost:11435 -server-log $HOME/.kronk/kronk.log"
```

Restart the server after changing code or configuration. Verify **Tested commit** in the report: it identifies the running server, which can differ from your checkout. For release measurements, commit the code and rebuild/restart first; uncommitted changes are not flagged. Switching revisions does not automatically downgrade native libraries, so install the libraries pinned by the revision you intend to test.

Stop the server when finished:

```sh
make kronk-server-stop
```

## Models and cell selection

The full matrix has 60 cells: 16 each for MoE, Dense, and Qwen4, plus 12 for Inkling. A cell is one model/configuration combination. The tools configuration defines the aliases and settings.

| Cell family | Model | Coverage |
| --- | --- | --- |
| MoE | `unsloth/mtp-Qwen3.6-35B-A3B-UD-Q2_K_XL` | One/two slots, IMC on/off, MTP on/off, images on/off. |
| Dense | `ornith-ai/Ornith-1.5-9B-Q8_0` | Same combinations as MoE. |
| Qwen4 | `unsloth/Qwen4-35B-A3B-UD-Q2_K_XL` | Same combinations as MoE; no Normalized timing yet. |
| Inkling-UD | `unsloth/Inkling-2-Mini-UD-Q8_K_XL` | One/two slots, IMC on/off, DSpark/DFlash2/drafting off; text only, no Normalized timing yet. |

MoE and Dense use 32,768 tokens per slot; Qwen4 and Inkling use 8,192. Check available memory before running the full matrix; download size is not a peak-memory estimate.

Download MoE, Dense, and Qwen4 with their required projectors and MTP components:

```sh
kronk model pull --local unsloth/mtp-Qwen3.6-35B-A3B-UD-Q2_K_XL
kronk model pull --local ornith-ai/Ornith-1.5-9B-Q8_0
kronk model pull --local unsloth/Qwen4-35B-A3B-UD-Q2_K_XL
```

Inkling needs both draft companions. Pull them in this order to leave DFlash2 as the catalog default:

```sh
kronk model pull --local unsloth/Inkling-2-Mini-UD-Q8_K_XL \
  --draft-method dspark \
  --draft 'https://huggingface.co/unsloth/Inkling-2-Mini-GGUF/resolve/main/dspark-Inkling-2-Mini-Q8_0.gguf'
kronk model pull --local unsloth/Inkling-2-Mini-UD-Q8_K_XL \
  --draft-method dflash2 \
  --draft 'https://huggingface.co/maternion/Inkling-2-Mini-DFlash2-GGUF/resolve/main/Inkling-2-Mini-DFlash2-Draft-BF16.gguf'
```

Omit `-cell` to run all cells. To run a subset, repeat `-cell` with each exact ID:

```sh
make quick-check-this-code QUICK_CHECK_ARGS='-cell MoE/1s/IMC+/MTP+/img-'
make quick-check-this-code QUICK_CHECK_ARGS='-cell Dense/1s/IMC+/MTP+/img- -cell Dense/1s/IMC-/MTP+/img-'
make quick-check-this-code QUICK_CHECK_ARGS='-cell Qwen4/2s/IMC+/MTP-/img+'
make quick-check-this-code QUICK_CHECK_ARGS='-cell Inkling-UD/1s/IMC+/DSpark+/img- -cell Inkling-UD/1s/IMC+/DFlash2+/img- -cell Inkling-UD/1s/IMC+/Draft-/img-'
```

`1s`/`2s` selects one or two slots. `IMC+`/`IMC-` enables/disables message caching; `MTP+`/`MTP-` enables/disables MTP drafting; `img+`/`img-` includes/excludes images. Inkling uses `DSpark+`, `DFlash2+`, or `Draft-` instead of MTP. Unselected cells appear as `NOT_RUN`.

Image workloads exercise image history and recovery. Two-slot workloads exercise overlapping conversations, cancellation, and same-slot recovery. Text-only MoE, Dense, and Qwen4 workloads also check read-only rollback forks without changing the parent conversation's cached state.

## Compare results

Compare the latest local run with the macOS release history:

```sh
make quick-compare-against-release
```

For the Linux Actions output queue and Linux release history:

```sh
make quick-compare-against-release \
  QUICK_CHECK_HISTORY=.tools/quick-check/release-history-linux-vulkan.log \
  QUICK_CHECK_COMPARE_ARGS='-out .tools/quick-check/output/linux-vulkan'
```

The top history entry's Candidate values supply the baseline. History comparisons use medians rounded to 0.01 seconds. Reports are written as `comparison.log`, `comparison.md`, and `comparison.json` in the selected output directory. These comparisons do not change release history.

To compare two saved runs directly, supply both paths:

```sh
make quick-compare-against-release \
  QUICK_COMPARE_BASELINE=/path/to/baseline \
  QUICK_COMPARE_CANDIDATE=/path/to/candidate
```

Unlike a history-only comparison, a direct comparison of two explicitly promoted releases can also update their release-history entry.

## Prepare release history locally

**Update both histories before finishing a release.** Wait for successful measurements of the same release-candidate commit on both platforms, with no competing work on the runners.

Requires Go, authenticated GitHub CLI (`gh auth login`), `jq`, and `unzip`. When both platforms measured your current `HEAD`, run this command, changing the example version to the release you are preparing:

```sh
make quick-check-release-history QUICK_CHECK_RELEASE=v1.33.4
```

If they measured another commit, add `QUICK_CHECK_COMMIT` set to its actual full Git SHA. Find it under **Candidate commit** in each run's comparison log or `server_revision` in its saved `summary.json`. Do not assume the workflow head SHA identifies the measured server. Optionally set `QUICK_CHECK_BASELINE` to require a particular baseline release label.

The command downloads the newest available evidence matching that measured SHA on each platform. It updates these local files only after both platforms validate:

- `.tools/quick-check/release-history-macos-metal.log`
- `.tools/quick-check/release-history-linux-vulkan.log`

Entries are newest first. **Rerunning replaces the same release entry; keep the existing changes rather than undoing them.** The previous release remains its comparison baseline. Review both files and include them in the release commit. The command does not rerun tests, create commits or tags, or publish anything.

If it reports no available artifact, check the measured SHA and whether both runs actually executed. Artifacts may also have rotated out. Failed or invalid evidence, a baseline-label mismatch, or incompatible machine metadata blocks the update. Do not relabel evidence from a different commit to bypass a missing result.

## Find and preserve results

Local runs live under `.tools/quick-check/output/new-<commit>/`. Each run contains:

| File | Contents |
| --- | --- |
| `tool.log` | Verdict, timings, progress, and failure-triage commands. |
| `summary.json` | Environment, cell statuses, and measurements. |
| `events.ndjson` | Detailed requests, responses, and server evidence. |

All selected cells share these files. Keep the three together when investigating a failure. `FAIL` or `INTERRUPTED` does not establish coverage for work that did not finish.

Each finalized attempt replaces the previous `new-*` run, including when it fails. Copy evidence you need to keep into `output/saved_local_runs/` before rerunning. An explicitly promoted `release-*` baseline is retained separately; ordinary runs do not promote it. The entire output directory is Git-ignored.

Actions uses separate `output/macos-metal/` and `output/linux-vulkan/` queues. Downloadable artifacts are named `quick-check-<platform>-run-<run-id>-<attempt>` and contain `quick-check-run.tgz`, with the run evidence, comparison reports, and available server logs. Each workflow keeps only its latest two uploaded artifacts, including failed/interrupted attempts, subject to expiration. Download important results before another run replaces them.
