# Chapter 19: Malina (Image Generation)

## Table of Contents

- [19.1 Overview](#191-overview)
- [19.2 Install Stable Diffusion Libraries](#192-install-stable-diffusion-libraries)
- [19.3 Manage Model Bundles](#193-manage-model-bundles)
- [19.4 Server Configuration and Resources](#194-server-configuration-and-resources)
- [19.5 Browser UI](#195-browser-ui)
- [19.6 Image Generation and Editing API](#196-image-generation-and-editing-api)
- [19.7 Progress and Administration](#197-progress-and-administration)
- [19.8 Limitations and Developer Resources](#198-limitations-and-developer-resources)
- [19.9 Troubleshooting](#199-troubleshooting)

---

**Experimental:** Malina's public SDK API is subject to change.

### 19.1 Overview

Malina is Kronk's image-generation subsystem, powered by
[stable-diffusion.cpp](https://github.com/leejet/stable-diffusion.cpp). It needs
both compatible native libraries and a supported model bundle. A bundle can be
a single checkpoint or several pipeline components; downloading a language-model
GGUF does not supply an image-generation pipeline.

| Surface | Supported workflows |
| ------- | ------------------- |
| Model server and BUI | Text-to-image and image editing; PNG results, request progress, and cancellation |
| Local CLI | Library and curated model-bundle installation, listing, and removal |
| SDK | Image generation/editing plus ControlNet, ADetailer, video generation, upscaling, and Motion-JPEG encoding |

The server shares memory admission and retention controls with the language
and Bucky backends. Advanced SDK features are not additional HTTP routes.

### 19.2 Install Stable Diffusion Libraries

Install the pinned bundle for the current host:

```shell
kronk malina libs --local
kronk malina libs --list-combinations --local
kronk malina libs --list-installs --local
```

The Malina CLI currently requires `--local`. Server-side management is available
through the BUI and `/v1/malina/...` APIs, not through default CLI web mode.
Run `kronk malina libs --help` for version selection, installation for another
platform triple, and removal.

Libraries normally live under
`~/.kronk/malina-libraries/<os>/<arch>/<processor>/`. Supported combinations
for the pinned release include:

| Operating system | Architecture | Processors |
| ---------------- | ------------ | ---------- |
| macOS | `arm64` | `cpu`, `metal` |
| Linux | `amd64` | `cpu`, `vulkan`, `rocm` |
| Windows | `amd64` | `cpu`, `cuda`, `vulkan`, `rocm` |

Use `--list-combinations` for the installed release's current list. The macOS
`cpu` and `metal` choices use the same Metal-capable archive; selecting its CPU
directory alone does not force CPU execution. This pin has no Linux CUDA or
Linux/Windows arm64 bundle.

The Linux CPU, Vulkan, and ROCm archives are built on Ubuntu 24.04. GPU bundles
also need a compatible driver/runtime; the ROCm archive targets ROCm 10.1.0.
The previous pin's Ubuntu 26.04/glibc 2.43 requirement does not describe this
release. Other distributions still need binary compatibility with the selected
archive; CPU fallback does not bypass operating-system library requirements.

| Variable | Purpose |
| -------- | ------- |
| `KRONK_BASE_PATH` | Select the data root without migrating existing files |
| `KRONK_MALINA_LIB_PATH` | Select an exact stable-diffusion.cpp library directory |
| `MALINA_LIB` | Legacy fallback for the Malina library path |
| `KRONK_ARCH`, `KRONK_OS`, `KRONK_PROCESSOR` | Runtime-selection preferences; compatibility checks can select a fallback |

An explicit library path is authoritative. A nonempty directory without
`version.json` is a read-only user-managed build, not a managed installation.
Default verified server startup requires managed metadata and can reject it.
Using independently trusted custom builds requires an advanced verification
exception; do not disable verification as routine recovery.

Use the libraries pinned to this Kronk release. Newer native libraries are not
necessarily ABI-compatible; upgrade bindings and libraries together. Offline
managed installations must match the requested pin and platform. Installation
is staged so a failed download does not replace the working bundle. Restart
after changing the selected libraries; the process does not hot-reload them.

After upgrading Kronk, run `kronk malina libs --local` again. A managed bundle
recorded for the previous pin is replaced, even if its files still exist; an
arbitrary newer build is not accepted by default either. User-managed library
paths are never upgraded automatically. Rebuild or replace those libraries
from the pinned revision, especially when an upgrade changes the native ABI.

Malina v1.2.7 requires native release `master-1218-1f84309`, authenticated by
manifest SHA-256 `d3e0c33435481a453881c2825e7797429603a005d42152a12ab014c33e13aa28`.
This release replaces the native progress callbacks and changes the logging
callback ABI. The v1.2.6 native bundle (`master-1171-f93d45b`) and v1.2.7 bindings
are not interchangeable, in either direction. Upgrade the bindings and native
libraries together, then restart before generating. Existing Kronk image and
video request/result types remain compatible.

With default verification enabled, installation or verification failures stop
server startup. Repair the managed bundle locally, then restart. A later native
initialization failure can instead leave Malina unavailable while the server
continues; BUI repair is useful only if the server actually remains running.

### 19.3 Manage Model Bundles

Use the curated catalog rather than an arbitrary repository layout:

```shell
kronk malina model catalog --local
kronk malina model pull sd-1.5 --local
kronk malina model list --local
kronk malina model remove sd-1.5 --local
```

Models normally live under `~/.kronk/malina-models/<bundle>/`. The catalog
reports component files, licenses, gating, and download sizes. Budget disk for
multi-gigabyte downloads and installation staging, not just inference memory.
Complete installations are reused on subsequent runs.

| Bundle | Intended use |
| ------ | ------------ |
| `sd-1.5`, `sdxl-base-1.0` | Single-checkpoint image generation |
| `z-image-turbo`, `llada-image-turbo`, `moss-image-sft` | Component-based image generation |
| `flux2-klein-4b`, `flux2-klein-9b` | Component-based, license-gated image generation |
| `flux2-klein-base-4b` | Undistilled component-based image generation |
| `qwen-image-2.1` | Component-based image generation; research/evaluation license |
| `moss-image-edit-hq` | Image editing with an explicit LoRA; SDK, API, and BUI |
| `controlnet-canny-sd1.5`, `controlnet-union-sdxl`, `z-image-turbo-controlnet-union` | SDK ControlNet workflows |
| `adetailer-face-yolov8n` | SDK face refinement |
| `animatediff-sd1.5`, `wan2.2-s2v-14b` | SDK video workflows |
| `realesrgan-x4-anime` | SDK upscaling |
| `kandinsky-imagesr-2.0` | Download-only diffusion super-resolution bundle; execution is not exposed by Kronk |
| `nucleus-image`, `fastwan2.2-ti2v-5b` | Download-only bundles; their generation presets are not exposed by Kronk |

For gated FLUX.2 bundles, accept the provider's license and supply a read token
through `KRONK_HF_TOKEN` or `HF_TOKEN`. Review each model's license for your use;
availability in the catalog is not a grant of commercial rights.

Image requests default to 20 steps and CFG 7, except Klein Base defaults to
CFG 4 and Qwen Image 2.1 to CFG 6. The BUI resets these settings on model
selection. Apply other model-specific recommendations explicitly:

- **Z-Image-Turbo:** 8 steps and CFG scale 1.
- **LLaDA-Image-Turbo:** 4 steps and CFG scale 1. Its distinct native
  reference-image instruction-editing path is not exposed by Kronk.
- **MOSS-Image-SFT:** dimensions divisible by 16 and CFG scale 3. The curated
  bundle has not been locally inference-validated.
- **FLUX.2 Klein Base 4B:** 20 steps and CFG scale 4; do not use the distilled
  Klein sampling defaults for this undistilled model.
- **Qwen Image 2.1:** 20 steps and CFG 6, with output dimensions divisible by 32.
  Editing uses reference conditioning and the included vision projector.

The server maps the required component roles for supported generation bundles;
operators do not need to configure individual component paths.

For SDK SDXL Union generation, install `controlnet-union-sdxl` with
`kronk malina model pull controlnet-union-sdxl --local`. Load its `model` and
`control_net` paths with `model.WithModelPath` and `model.WithControlNetPath`.
Supply a preprocessed control image in `GenerateParams.ControlImage` and select
`ControlType` explicitly: `model.ControlTypeOpenPose`, `model.ControlTypeDepth`,
`model.ControlTypeScribble`, `model.ControlTypeCanny`, `model.ControlTypeNormal`,
or `model.ControlTypeSegment` for this six-task checkpoint. For example,
`params.ControlType = model.ControlTypeCanny` selects edge-map guidance.
`model.ParseControlType` accepts task names and aliases such as `"lineart"` and
`"hed"`, rejecting unknown names without requiring native libraries to be loaded.
The zero value leaves task selection unset; both unset and `model.ControlTypeNone`
are accepted by ordinary ControlNet but rejected by SDXL Union. Task selection
does not preprocess the input; use `Canny` for built-in edge detection or supply
your own map. The Canny-only SD 1.5 bundle does not need a task selector.
The bundle's ~9.5 GB download size is not a VRAM estimate.

### 19.4 Server Configuration and Resources

Enable media backends and restart after installation.
`--media-backends-enabled=false` / `KRONK_MEDIA_BACKENDS_ENABLED=false` skips
both Malina and Bucky downloads and native initialization. Installing files
alone does not override this setting.

Configure bundles under `malina-models` in the versioned model configuration:

```yaml
version: 2
malina-models:
  sd-1.5:
    concurrency: 1
    queue-depth: 2
    admission-timeout: 3m
    cpu-threads: 0
```

Merge this mapping into the existing file rather than replacing its other
sections. `concurrency` defaults to 1. Each additional slot loads another
native model context and increases RAM/VRAM use substantially. Queue depth
adds waiting requests without adding execution capacity; it defaults to 0.
Additional callers can wait for admission up to the configured timeout,
default three minutes. Restart after changing configuration.

The shared server pool defaults to ten entries per backend with idle expiry
disabled. Memory pressure and count limits can still evict idle Malina models.
The three backend pools share a budget but evict only their own idle entries;
an idle language model is not automatically unloaded to admit an image model.
See [Chapter 8](https://www.kronkai.com/manual#84-model-pool-and-resource-budgets).

### 19.5 Browser UI

Use the library and model-management pages to prepare a compatible installation.
In **Image Generator**, select an installed generation model, enter a prompt,
and set dimensions, steps, CFG scale, and seed. Upload a PNG/JPEG to select
image-to-image; choose strength for workflows that use it. The result shows dimensions and can be
downloaded as PNG.

The progress panel reports only the current request, including workflow stage,
units, and sampling pass when available. Unknown totals display indeterminate
progress. **Cancel generation** aborts the HTTP request and requests cooperative
native cancellation; resource release may take time.

MOSS Image Edit HQ is available only in image mode and requires a source image.
Its dimensions align to multiples of 16. Qwen Image 2.1 and Klein Base use the
upload as a reference for instruction-based editing, not an img2img starting
latent. These three workflows do not use the generic strength control. Qwen's
research/evaluation license requires separate commercial permission.
See Chapter 13 for browser authentication.

### 19.6 Image Generation and Editing API

All image routes follow inference authorization. `authenticated` requires a
valid token; `full-protected` additionally requires `image-generations`.
Inference is public in `open` and `management` modes.

Create an image with JSON:

```shell
curl http://localhost:11435/v1/images/generations \
  -H "Authorization: Bearer $KRONK_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "sd-1.5",
    "prompt": "A lighthouse during a thunderstorm",
    "size": "512x512",
    "steps": 20,
    "cfg_scale": 7,
    "seed": 42,
    "response_format": "b64_json"
  }'
```

Omit Authorization for an unprotected local server. Unknown JSON fields are
rejected. Request controls are:

| Field | Default | Contract |
| ----- | ------- | -------- |
| `model` | Required | Installed generation bundle ID |
| `prompt` | Required | Nonempty text prompt |
| `negative_prompt` | Empty | Undesired features |
| `size` | `512x512` for generation | `WIDTHxHEIGHT`; multiples of 8, each 64–1024, at most 1,048,576 pixels |
| `steps` | `20` | 1–1,000 |
| `cfg_scale` | `7` | Positive finite value; follow model recommendations |
| `seed` | `-1` | `-1` requests random selection |
| `n` | `1` | Only one image is supported |
| `response_format` | `b64_json` | Only base64 PNG output is supported; no URL response |

The response has `created` and a one-element `data` array containing
`b64_json`, `seed`, `width`, and `height`. Decode `b64_json` to save the PNG.
The returned seed retains the requested value, including `-1`; it does not
expose a resolved random seed. Do not expect identical pixels across model,
backend, or native-library changes.

Transform an image with multipart form fields:

```shell
curl http://localhost:11435/v1/images/edits \
  -H "Authorization: Bearer $KRONK_TOKEN" \
  -F model=sd-1.5 \
  -F prompt='A watercolor illustration at sunset' \
  -F image=@source.png \
  -F strength=0.6 \
  -F steps=20
```

Editing accepts the same generation controls plus required PNG/JPEG `image`
and optional `strength` (default `0.75`, greater than zero through 1). Uploads
are limited to 25 MiB and decoded images to 32 Mi pixels. Without `size`, the
server preserves aspect ratio, scales down to at most 1024 pixels per side,
and rounds dimensions down to multiples of eight. Explicit dimensions resize
the source to that size. The response has the same base64 PNG shape.

Both operations use the server's inference deadline. Cancellation requests
native work to stop but can take time to finish; it is not a guarantee of
immediate resource release.

### 19.7 Progress and Administration

Set `stream: true` in a generation JSON body, or `stream=true` in edit multipart
fields, to receive `text/event-stream` on the POST response. Named `progress`
events contain `scope: "request"`, `stage`, `detail`, `unit`, `sample_pass`,
`step`, `steps`, and `percent`. A zero `steps` means an unknown total; do not
interpret its percentage as measurable completion. The final `result` event
contains the normal image response. An `error` event contains an error code
and message. Without streaming, the JSON response is unchanged. Closing the
request requests cancellation. Errors before streaming starts use HTTP errors.

`GET /v1/images/events` is an SSE stream reporting `scope: "global"`, `step`,
`steps`, `percent`, and `seconds_per_step`. Progress is process-global and not
request-correlated; it must not be treated as the completion signal for an
individual request. Use the POST response for that result.

SDK callers can set `Progress` on `model.GenerateParams`, `model.DetailParams`,
or `model.VideoParams` for request-specific, context-local events:

```go
params := model.NewGenerateParams()
params.Prompt = "A lighthouse during a thunderstorm"
params.Progress = func(event model.GenerationProgress) {
    if event.Total == 0 {
        fmt.Printf("%s %s: %d %s (total unknown)\n",
            event.Stage, event.Detail, event.Completed, event.Unit)
        return
    }
    fmt.Printf("%s pass %d: %d/%d %s\n",
        event.Stage, event.SamplePass, event.Completed, event.Total, event.Unit)
}
result, err := mln.Generate(ctx, params)
```

Events retain `Stage`, `Detail`, `Unit`, `SamplePass`, `Completed`, and `Total`.
Totals reflect the actual native schedule, not necessarily the requested step
count. `Total == 0` means unknown; do not divide by it. Sampling passes count
from one per request; preparatory events can have pass zero. Callbacks run
synchronously and must not panic or reenter the model. Different model contexts
may invoke callbacks concurrently. Handlers are cleared before context reuse,
including after cancellation or failure. Legacy `malina.WithProgress` remains
available for process-global sampling progress only, including video and DGL
sampling. Its seconds-per-step value measures the completed native step, not a
running average. Loading events require the request-local callback. Passing nil
or `malina.DiscardProgress` disables the global handler; neither restores native
terminal progress. Context-local SDK events do not change the global HTTP/BUI
stream, which likewise reports sampling only.

Malina v1.2.7 also provides context-local preview options, preview frames,
per-step timing, and loading-byte/elapsed-time payloads. Kronk's SDK progress
type and HTTP progress events retain the stage, detail, unit, pass, and work
counts only; preview configuration and the additional payloads are not exposed.
Use Malina's raw `sd.SetGenerationProgressCallbackWithOptions` when building
an application that owns its native contexts and needs those payloads.

Canceling the request context requests cooperative native cancellation for
image generation, ADetailer, AnimateDiff, and MOSS editing. Calls retain their
admission slot until native execution and cancellation have stopped, then clear
progress handlers before context reuse. Cancellation is not an immediate
interruption of every native operation. ESRGAN upscaling cannot currently be
interrupted after entering native code; a canceled result is discarded.

Management APIs require administrator access in every authorization mode except
`open`:

| Method and path | Purpose |
| --------------- | ------- |
| `GET /v1/malina/libs` | Active native library installation |
| `GET /v1/malina/libs/integrity` | Verify the selected library bundle |
| `GET /v1/malina/libs/combinations` | Supported platform combinations |
| `GET /v1/malina/libs/installs` | Installed bundles |
| `POST /v1/malina/libs/pull` | Install libraries |
| `DELETE /v1/malina/libs/installs` | Remove an installation |
| `GET /v1/malina/models` | Installed model bundles |
| `GET /v1/malina/models/catalog` | Curated model catalog |
| `POST /v1/malina/models/pull` | Download a bundle |
| `DELETE /v1/malina/models/{model}` | Remove a model bundle |

See Chapter 9 for API conventions and Chapter 15 for server logs and metrics.

### 19.8 Limitations and Developer Resources

The server exposes basic text-to-image and image-to-image only. ControlNet,
ADetailer, video, upscaling, and AVI encoding remain SDK workflows. A feature
in upstream stable-diffusion.cpp does not establish a supported Kronk workflow
or a curated, licensed model bundle. The catalog is intentionally bounded.

SDK video results retain the effective frame rate, generated audio, and
generation metadata; AVI encoding remains video-only.

The SDK's `NewGenerateParams()` defaults to 512×512, 20 steps, CFG scale 7,
a random seed, image-to-image strength 0.75, and ControlNet strength 1.
The HTTP API and BUI use the bundle-specific CFG defaults described above. Set
`params.Canny = model.NewCannyParams()` to enable Canny preprocessing on a
control image; a zero `CannyParams` disables it. Preprocessing does not mutate
the caller's image.

ADetailer accepts an SD 1.5 checkpoint and detector. `NewDetailParams()` defaults
to 64×64 inpainting, 20 steps, CFG 7, strength 0.75, a random seed, confidence
0.3, detector input size 640, four regions, padding 32, and mask blur 4. Override
these through the typed `DetailParams` fields, not an `ExtraArgs` string.
Inpaint dimensions must be multiples of 64. AnimateDiff likewise requires an
SD 1.5 checkpoint and output dimensions divisible by 64; its bundled workflow
does not support image or audio conditioning.
These workflows create reusable execution contexts before loading weights;
model-file errors can surface on the first generation rather than construction.
Their `ModelInfo.ModelVersion` is empty.

MOSS editing uses `Generate` with an `InitImage` and output dimensions divisible
by 16. Configure diffusion weights, LLM, vision projector, tokenizer, VAE, and
`MOSSImageEditLoraPath` from the `moss-image-edit-hq` bundle. Its LoRA weight is
1; generic img2img `Strength` does not control this workflow. ControlNet is not
supported for MOSS editing.

For Qwen Image 2.1 and FLUX.2 Klein Base instruction editing, pass source images
in `GenerateParams.RefImages`, not `InitImage`. Reference images condition the
output without setting its starting latent. Qwen output dimensions must be
divisible by 32. The HTTP edit endpoint maps its single upload to this reference
collection for these bundles.

Upscaling uses the loaded model's actual scale and retains native generation
metadata through `UpscaleWithInfo`. Image pixels, video frames, audio samples,
and generation metadata returned by the SDK remain valid after model unloading.
`GeneratedVideo.Audio` is a value: empty `Audio.Data` means no generated audio.
Copying result structs does not deep-copy their pixel or sample slices.

`GenerationInfo` on image, video, and upscale results contains the executed DGL
source, not JSON. `Seed` retains the requested seed, including -1 for random.
Call Malina's `sd.GenerationMetadata(result.GenerationInfo)` for best-effort
inferred image-parameter JSON; video and upscale workflows may return `{}`.
GenerationInfo is separate from PNG/AVI output. Treat DGL as executable code:
do not run untrusted source; it has the process's file permissions.

Malina provides `sd.RunDGLWithInputs` for named image, string, and byte
inputs, but Kronk does not expose arbitrary DGL execution through its SDK or
HTTP API. Existing typed workflows continue to supply image inputs without
losing result metadata. No application-controlled file or URL resolver is added.

The `kandinsky-imagesr-2.0` bundle can be downloaded with
`kronk malina model pull kandinsky-imagesr-2.0 --local` (MIT; about 8.1 GB).
Its transformer and matching FLUX VAE implement diffusion-based 2×/4× image
super-resolution, not ESRGAN. Kronk's `Upscaler` cannot load this bundle and
the generation pool rejects it. Executing it requires Malina's separate
`sd.UpscaleKandinskyImage` workflow; Kronk does not yet provide its scale
selection, tiled-output memory budgeting, SDK operation, HTTP endpoint, or BUI
generation controls. The generic bundle weight estimate is not an inference
memory guarantee for this workflow; the full output accumulator still consumes
memory despite tiling.

`nucleus-image` (Apache-2.0; about 18 GB) and `fastwan2.2-ti2v-5b`
(Apache-2.0; about 15.1 GB) can also be downloaded with
`kronk malina model pull <bundle> --local`. They are not selectable in Image
Generator and the generation pool rejects them before reserving memory.
Nucleus is a 17B-total sparse MoE model (about 2B active); its text-only preset
uses 24 steps, CFG 4.5, Euler/discrete sampling, and flow shift 1.0. Those model
defaults and text-only restrictions are not integrated into Kronk's generator,
so this release exposes its download rather than claiming a supported workflow.
FastWan
needs a three-step text/image-to-video workflow, distinct from the existing
AnimateDiff and audio-conditioned Wan workflows. Download sizes and the generic
weight estimate do not establish an inference memory budget for either bundle.

Malina's `sd.VideoFrameCount` can query a model's effective frame count, and
`sd.DecodeVideo` can decode in-memory video and its soundtrack. Kronk does not
add video uploads, a frame-count query, or new media formats in this upgrade;
its existing video results already retain the actual returned frames and FPS.
`sd.DeviceMemory` supplies backend memory estimates, possibly zero when unknown;
it does not replace Kronk's shared resource budget or model-memory estimates.
Per-upscaler progress callbacks, the new INT8/Sol attention selector, and
Ideogram4.6 dev workflows are also not exposed by Kronk. Existing flash/Sage
attention settings remain available; an upstream option does not add a new
Kronk configuration field or a curated model bundle.

RelayVSR and SeedVR2 video upscaling are not bound by Malina and are not exposed
by Kronk. The existing upscaler supports ESRGAN-style image upscaling, not those
video workflows. Upstream MiniMax-H3-Image and HyperFlow capabilities do not add
curated Kronk bundles or establish verified server support.

MiniMax ClipProj encoder variants, pi-H3 audio/video generation, frame-indexed
guides, and audio/video continuation are not exposed as Kronk workflows. Native
DGL media decoding and FFmpeg-backed encoding do not add new Kronk upload or
export formats; `SaveAVI` remains video-only Motion-JPEG AVI.

Interleaved `<image:source>` prompt-image resolution is not exposed by Kronk's
SDK or HTTP API. It is distinct from image-to-image editing and requires a
compatible vision conditioner, additional model components, input limits, and
an application-controlled image resolver. A prompt marker does not authorize
Kronk to read a local file or fetch a URL. The curated bundles and memory
estimates do not claim support for that additional workflow.

Use the generated Malina SDK reference and `examples/malina*` for application
development. Source-checkout targets include `make example-malina`,
`make example-malina-img2img`, `make example-malina-controlnet`,
`make example-malina-adetailer`, `make example-malina-animatediff`,
`make example-malina-s2v`, and `make example-malina-upscale`. These can download
multi-gigabyte model bundles and execute native inference. They are not
required steps for operating the HTTP server.

### 19.9 Troubleshooting

| Symptom | Action |
| ------- | ------ |
| Startup fails during library installation or verification | Install the pinned managed bundle locally, inspect the error, then restart. Do not routinely disable verification. |
| No compatible host bundle | Check `kronk malina libs --list-combinations --local`; use a published platform/backend. |
| Files exist but image inference is unavailable | Enable media backends and restart; inspect native initialization errors. |
| Custom libraries cannot be upgraded or removed | Directories without managed metadata are read-only; manage them independently. |
| Gated download returns 401/403 | Accept the provider's license and supply a read token privately. |
| Invalid generation request | Check installed bundle ID, prompt, dimensions, steps, CFG scale, and edit strength. |
| Black/white images or NaN diagnostics | Verify the pinned library/model combination and model-specific guidance; report backend, format, and settings rather than changing unrelated defaults. |
| Admission timeout or server busy | Inspect running work and shared memory; reduce concurrency/sizing or unload unused models. Increase waiting only if callers can tolerate it. |
| Library path changed but behavior did not | Restart; native libraries are not hot-reloaded. |

---

Next: [Chapter 20: Developer Guide](https://www.kronkai.com/manual#chapter-20-developer-guide)
