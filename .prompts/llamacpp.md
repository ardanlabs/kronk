Review the proposed llama.cpp and/or yzma upgrade for Kronk and produce a decision-ready report and implementation plan.

This prompt has two outcomes:

1. **Review gate:** If the upgrade changes an ABI or C API used by yzma or Kronk, or adds an API that Kronk might reasonably adopt, stop after the report and implementation plan. Do not modify files or run tests. The change requires review before implementation.
2. **Routine upgrade:** If the proposed versions are compatible and require only coordinated llama.cpp and yzma version updates, implement the upgrade without waiting for approval. Keep all version references aligned, update generated dependency data and documentation derived from changed sources, and run the focused verification required by the repository instructions. Report the changes and verification results.

## Upgrade range

- Upgrade llama.cpp to the latest completed release published at `https://github.com/hybridgroup/llama-cpp-builder/releases` at the time this prompt is run. Compare the currently committed `defaultVersion` in `sdk/tools/libs/libs.go` with that release and update its authenticated manifest digest only if the routine-upgrade path applies.
- Upgrade yzma to the latest commit on the upstream `hybridgroup/yzma` `main` branch at the time this prompt is run. Always use the head of `main`, not the latest tag or the version currently selected by a Go module. Compare every Go module's currently committed yzma version with that commit and keep all modules aligned if the routine-upgrade path applies.
- Resolve build numbers, tags, pseudo-versions, and commits to exact upstream SHAs.
- Verify the proposed llama.cpp build has a completed release in `hybridgroup/llama-cpp-builder`. Do not recommend a build Kronk cannot download.
- On every upgrade, check whether the proposed tag publishes the Linux amd64 ROCm archive selected by yzma and whether its authenticated manifest includes the matching digest. A Windows ROCm bundle alone does not qualify. Report the asset, digest status, and Docker decision. If either check fails or cannot be verified, leave the paused builds disabled.

## Review

Use authoritative llama.cpp and yzma source, history, release notes, tests, and documentation. Inspect Kronk's actual usage before deciding that a change applies.

On every upgrade, check each open entry in [Kronk #1309](https://github.com/ardanlabs/kronk/issues/1309) against the proposed llama.cpp headers, exported symbols, and yzma bindings. Look for C-compatible replacements, including renamed APIs, with documented ownership and lifetimes that pure Go can use safely. An exported symbol that still returns a C++ container does not resolve the blocker. Apply the review gate to newly usable APIs.

For each relevant upstream change, trace the affected contract through yzma and all Kronk consumers, including locally maintained representations of upstream behavior or data. Verify that every affected consumer remains aligned; updating one representation or passing existing tests is not evidence that the others are complete. Identify any verification gaps in the report.

Audit the complete upstream commit range, commit by commit; do not sample commits or rely only on release summaries. Review every llama.cpp commit between the exact old and proposed revisions against Kronk's actual llama, MTMD, speculative decoding/MTP, batching, cache, sampler, tokenizer, grammar and tool-calling, model-loading, multimodal, and backend usage. If yzma changes, perform the same commit-by-commit audit for its exact old-to-proposed range. For each commit, inspect the source diff and classify it as:

- an internal fix or optimization Kronk inherits automatically;
- an API, ABI, behavioral-contract, model-support, or packaging change that requires Kronk or yzma work;
- a new capability or better API that Kronk could reasonably adopt; or
- unrelated to Kronk.

Account for every commit in the report. Commits with no Kronk impact may be grouped, but material changes and opportunities must be discussed individually with supporting evidence. Complete this audit before changing any files. The review itself is read-only; only proceed to implementation afterward when the routine-upgrade path applies.

Determine:

1. Whether llama.cpp changed any ABI or C API used by yzma, including symbols, signatures, structs, enums, ownership, lifetimes, or behavioral contracts.
2. Whether the selected yzma version is compatible with the proposed llama.cpp build.
3. Whether upstream changes break or alter Kronk behavior, correctness, performance, model support, build, packaging, or supported backends.
4. Whether yzma must expose any new or changed llama.cpp APIs required by Kronk.
5. Whether Kronk or yzma should replace deprecated or superseded APIs with better current APIs.
6. Whether any other upstream change needs review or offers a meaningful benefit to Kronk.
7. Which version references must stay aligned, including root and example Go modules, generated dependency data, `sdk/tools/libs`, the README compatibility table and version text, and relevant manual documentation.

Pay particular attention to model loading and GGUF support, tokenization and chat templates, sampling, context and KV cache management, batching, speculative decoding/MTP, multimodal, embeddings/reranking, grammar and tool calling, CPU/GPU backends, quantization, memory and performance, thread safety, security, and library artifacts.

Do not infer impact from commit titles alone. Cite the source or diff that supports each material conclusion, and distinguish verified findings from unresolved risks.

## Report

Keep the report concise and include:

- Exact old and proposed llama.cpp and yzma revisions.
- A compatibility verdict: safe, blocked, or needs investigation.
- At the next upgrade, revisit opt-in `activation-type: bf16` with Bill before the release decision around January 11, 2027. Check for changes to BF16 support, especially Metal `MUL_MAT` (b13753 fell back to F32 on all four quick-check models in local tests). Ask for same-prompt F32/BF16 timings and review available response checks. Count only runs with native `resolve_act_type` evidence of BF16 on the relevant model and backend. Default F32 nightlies and fallback runs do not test BF16. Keep F32 as the default unless Bill decides otherwise.
- Required changes, separated by llama.cpp, yzma, Kronk, and documentation.
- Recommended API migrations or worthwhile opportunities.
- Proposed updates to #1309: the build checked, remaining and new C++ container blockers, and the first supporting tag and yzma issue or release for each resolved entry. Report any verification gaps. Leave the issue unchanged during review.
- While `.github/workflows/linux.yml` uses Julia-specific Vulkan flags, check [llama.cpp #35685](https://github.com/ggml-org/llama.cpp/issues/35685) on every upgrade and report whether the proposed build includes a fix for batch-dependent scores. Recommend removing the flags only after Julia-1-Q8_0 passes the existing serial vs. concurrent test 10/10 times on Radeon 8060S (RADV) with default Vulkan settings and unchanged tolerance. If the review gate applies, include the retest in the plan only.
- While `sdk/kronk/model/speech_engine.go` sets `TopP = math.Nextafter32(1, 0)` for Qwen3-TTS on Vulkan, check `tools/mtmd/models/qwen3tts-gen.cpp` on every upgrade. Does seeded sampling at `top_p = 1` now handle unordered `ggml_top_k` results deterministically? [llama.cpp #36316](https://github.com/ggml-org/llama.cpp/pull/36316) exposed this in b13850. Cite the upstream evidence. If the review gate applies, plan the retest only. Otherwise, test the proposed build in a scratch copy without the TopP override on Linux Vulkan (Radeon 8060S, RADV). Keep `GGML_VK_DISABLE_COOPMAT=1` to isolate the separate cooperative-matrix issue. Recommend removing only the TopP override after an upstream fix and two consecutive passes of the unchanged Qwen3-TTS cases in `TestSpeechVoices`, `TestSpeechModelLifecycle` (1, 2 and 4 slots) and `TestSpeechReferenceLifecycle` with exact WAV equality. Keep it on failure or if unverified.
- While `.github/workflows/linux.yml` sets `GGML_VK_DISABLE_COOPMAT` for Qwen4, check [llama.cpp #33751](https://github.com/ggml-org/llama.cpp/issues/33751) on every upgrade and report whether the proposed build includes a potential fix such as [PR #35719](https://github.com/ggml-org/llama.cpp/pull/35719). Retest the proposed build on Linux Vulkan (Radeon 8060S, RADV) with the variable unset and IMC and MTP enabled. Use a standalone reproduction of the one- and two-slot `Active/Isolation` cases. Report pass, fail, or unverified. Recommend removing only the Qwen4 override once both cases pass repeatedly for serial and concurrent requests, including `DELTA` rather than `ZULU` for serial baseline 2. If the review gate applies, include the retest in the plan only.
- Notable upstream changes that do not apply to Kronk, only when useful to rule out a concern.
- A prioritized implementation order with affected files/symbols, rationale, risk, and focused validation needed after each step.
- Evidence links for every required change and compatibility conclusion.
- Open questions or items that could not be verified.

When the review gate applies, do not modify code, dependencies, generated files, documentation, or this prompt, and do not run tests. Stop after the report and plan so I can choose what to implement and in what order.

When the routine-upgrade path applies, make the smallest complete version-alignment change after the review. The Docker restoration below counts as routine packaging work. Do not introduce API migrations, behavior changes, refactors, or unrelated cleanup under that path. Follow repository guidance for formatting, generated files, dependency updates, and focused checks; never run a prohibited full-repository test suite.

## Restore Linux ROCm when the bundle returns

When both ROCm checks pass, restore Docker support in the same upgrade. If the review gate applies, include these steps in the plan only.

- In `.github/workflows/docker.yml`, restore the amd64-only `rocm` variant (llama.cpp and Malina ROCm, Bucky Vulkan) and add ROCm to the amd64 `all` image for llama.cpp and Malina. Keep arm64 free of ROCm. Update both main and release image descriptions.
- Align `zarf/docker/kronk/Dockerfile` defaults and ROCm runtime packages with the restored bundles. Keep digest and linkage checks enabled. Update `DockerHub.md` and the installation manual, remove the pause notices, and regenerate the docs.
- Verify both `rocm` and `all` on Linux amd64 and confirm `all` on arm64 excludes ROCm. The default PR checks only CPU amd64. Use the `build all` PR label for full Docker coverage or report which builds remain unverified.
