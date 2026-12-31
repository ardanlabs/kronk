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

Use Malina to turn a prompt into a PNG or change an existing image. To ask
questions about an image and get a text answer instead, use
[multimodal chat](https://www.kronkai.com/manual#113-sending-an-image).

### 19.1 Overview

Malina needs both the [stable-diffusion.cpp](https://github.com/leejet/stable-diffusion.cpp)
libraries for your machine and an image model bundle. A language model and
its vision projector cannot replace either one.

For a first image, run these commands on the server machine as the user who
will run Kronk. Allow about 4.3 GB for the SD 1.5 model plus space for the
libraries and temporary downloads.

```shell
kronk malina libs --local
kronk malina model pull sd-1.5 --local
kronk malina model list --local
kronk server start
```

Check that the list includes `sd-1.5`. Leave the server running and use the
[Image Generator](#195-browser-ui) or the [API](#196-image-generation-and-editing-api)
from a second terminal. If the server is already running, you can install a
model through the browser instead of starting a second server.

The Malina CLI requires `--local`. It manages files on the machine where
you run it, not on a remote server. It does not generate images. The server
and browser support generation and editing. The experimental Malina SDK
also supports [other workflows](#198-limitations-and-developer-resources).

### 19.2 Install Stable Diffusion Libraries

The server normally installs and verifies compatible libraries at startup.
To check platform support, install the default release for this machine and
see which releases are on disk, run:

```shell
kronk malina libs --list-combinations --local
kronk malina libs --local
kronk malina libs --list-installs --local
```

The host install reports the version and path after it loads the libraries.
The default directory is `~/.kronk/malina-libraries/<os>/<arch>/<processor>/`.

| Operating system | Architecture | Processors                         |
| ---------------- | ------------ | ---------------------------------- |
| `darwin` (macOS) | `arm64`      | `cpu`, `metal`                     |
| `linux`          | `amd64`      | `cpu`, `cuda`, `vulkan`, `rocm`    |
| `windows`        | `amd64`      | `cpu`, `cuda`, `vulkan`, `rocm`    |

The macOS choices share a Metal-capable archive. Selecting `cpu` does not
force CPU execution. On Ubuntu, use **26.04 or newer**. Although the Linux
archives were built on Ubuntu 24.04, its glibc can crash when Malina loads
GGML alongside other engines. Other Linux distributions need compatible
system libraries. Vulkan needs the Vulkan loader and ROCm needs hipBLAS
and hipBLASLt.

On Linux amd64, the CUDA bundle includes the CUDA 12.8 runtime and cuBLAS.
Install an NVIDIA driver first. To prefer CUDA, run:

```shell
KRONK_PROCESSOR=cuda kronk malina libs --local
```

Check that the reported path ends in `linux/amd64/cuda`. Automatic selection
requires `nvidia-smi` to report CUDA 12.8 or newer and compute capability
5.0 or higher for all visible GPUs. Otherwise Kronk tries Vulkan, then CPU.
An explicit `--install` downloads the named bundle without testing the GPU.

To install for a specific platform, supply all three values. For example:

```shell
kronk malina libs --local --install --os=darwin --arch=arm64 --processor=metal
```

Use `--remove-install` instead of `--install` with the same three values
to remove a managed installation you no longer use.

| Setting                  | Effect                                                                 |
| ------------------------ | ---------------------------------------------------------------------- |
| `KRONK_BASE_PATH`        | Changes the data root for libraries and models. Does not move files.    |
| `KRONK_OS`, `KRONK_ARCH`, `KRONK_PROCESSOR` | Set platform preferences. Kronk may select a compatible fallback. |
| `KRONK_MALINA_LIB_PATH`  | Sets the exact server library directory and bypasses automatic selection. |

For a server override, specify the installation directory, not its parent.
An empty directory can receive a new installation. Kronk treats a nonempty
directory without `version.json` as read-only. Default verification requires
managed metadata. The local install command uses the data root, so check
that the server actually selects the directory you installed.

**Upgrades and offline use.** Malina v1.3.1 uses `master-1352-400a530`.
Stop the server, run `kronk malina libs --local` with the new CLI, then
restart. The default install replaces a different managed release, even a
numerically newer one. Install the matching runtime and models before going
offline. `--upgrade` and `--version` select downloads, but cannot make an
incompatible release loadable. Kronk checks the recorded release and manifest
digest before loading, even when file verification is disabled.

If you manage your own directory, replace or rebuild the entire library set
at the pinned revision, including GGML and its backends. Do not mix releases
even if the main library loads. Kronk cannot identify or update unmarked
builds. Older Metal builds can crash when running Wan S2V.

### 19.3 Manage Model Bundles

The catalog lists available bundles, file counts, licenses, access restrictions
and descriptions. The installed list shows sizes and local paths.

```shell
kronk malina model catalog --local
kronk malina model pull sd-1.5 --local
kronk malina model list --local
```

Bundles live under `~/.kronk/malina-models/<bundle>/` by default. A bundle
can be a single checkpoint or several matching files. Pull the bundle ID,
not a repository URL or individual component. Complete downloads are reused.
To delete the example **after** you finish using it, run
`kronk malina model remove sd-1.5 --local`.

The API defaults to **20 steps** and **CFG scale 7** unless noted below.
Steps control how many sampling iterations you request. CFG scale controls
how strongly the prompt guides generation. Recommended settings in the table
are not automatic overrides.

| Bundle                                   | Use and starting settings                                                     |
| ---------------------------------------- | ----------------------------------------------------------------------------- |
| `sd-1.5`, `sdxl-base-1.0`               | General generation and editing. Start with the defaults.                       |
| `z-image-turbo`                         | Set 8 steps and CFG 1.                                                        |
| `llada-image-turbo`                     | Set 4 steps and CFG 1. Its separate reference editing mode is not available.   |
| `moss-image-sft`                        | Try CFG 3 and dimensions divisible by 16.                                      |
| `mage-flow-turbo`                       | Text only. Defaults to 4 steps and CFG 1. Use multiples of 16.                |
| `mage-flow-edit-turbo`                  | Reference editing only. Defaults to 4 steps and CFG 1. Use multiples of 16.   |
| `minit2i-b-16`                          | Text only, 512×512. Defaults to 100 steps and CFG 6.                          |
| `flux2-klein-4b`                        | Distilled generation and reference editing. Defaults to 4 steps and CFG 1.   |
| `flux2-klein-base-4b`                   | Undistilled generation and reference editing. Defaults to 20 steps and CFG 4. |
| `moss-image-edit-hq`                    | Editing only. Requires a source image. Use multiples of 16.                    |

All 24 bundles are ungated. Check each bundle's license before use. If your
`flux2-klein-4b` installation uses `ae.safetensors`, run
`kronk malina model pull --local flux2-klein-4b` to install the matching
`flux2-vae.safetensors` and refresh the manifest. The two
Mage-Flow bundles each store a copy of the Qwen3-VL encoder and Mage VAE.
For reference editing, pull `kronk malina model pull mage-flow-edit-turbo --local`.
The text-only checkpoint cannot replace the editing checkpoint.

### 19.4 Server Configuration and Resources

Media backends are enabled by default. `--media-backends-enabled=false` or
`KRONK_MEDIA_BACKENDS_ENABLED=false` skips startup downloads and initialization
for **both Malina and Bucky**. Installing files does not enable a disabled
backend. To enable both on startup:

```shell
kronk server start --media-backends-enabled=true
```

To let two requests wait behind one running SD 1.5 request, merge this
example into `~/.kronk/models/model_config.yaml`. Replace `malina-models: {}`
if present, keep the other sections and restart the server.

```yaml
version: 2
malina-models:
  sd-1.5:
    concurrency: 1
    queue-depth: 2
    admission-timeout: 3m
    cpu-threads: 0
```

| Setting             | Default | Meaning                                                                 |
| ------------------- | ------- | ----------------------------------------------------------------------- |
| `concurrency`       | `1`     | Simultaneous generations. Each additional slot loads another model copy. |
| `queue-depth`       | `0`     | Extra requests admitted to wait. Does not increase generation speed.     |
| `admission-timeout` | `3m`    | Maximum wait to enter a full queue or take a free slot.                  |
| `cpu-threads`       | `0`     | Use the library default. Set a positive count to override it.            |

In this example a fourth request can wait up to three minutes **to enter**
the queue. Even with `queue-depth: 0`, callers can wait for admission.
The separate `--inference-timeout` (default `60m`) covers the entire POST,
including waits and generation.

Start with one slot. For each context, Kronk reserves the installed model
file sizes plus 2 GiB for execution. Actual memory use depends on the request.
The server normally retains up to ten models per backend with no idle expiry.
The backends share a memory budget, but Malina can evict only its own idle
models. An idle language model can still prevent an image model from loading.
See [Model Pool and Resource Budgets](https://www.kronkai.com/manual#84-model-pool-and-resource-budgets).

### 19.5 Browser UI

1. Open `http://localhost:11435/admin/`. Check **Malina → Libs → Manage**
   and **Malina → Models → List**. Choose **Pull** if the model is missing.
2. Open **Apps → Image Generator**. Select an installed generation model.
   Changing models resets **Steps** and **CFG scale** to the API defaults.
3. Choose **Text to image** and describe the result, or **Image to image**,
   upload a PNG or JPEG and describe the change. The browser selects the
   mode automatically when a bundle supports only one operation.
4. Leave **Size** on **Automatic** or choose an output size. Open
   **Generation settings** to adjust sampling, seed and, where available,
   edit strength.
5. Choose **Generate Image** or **Transform Image**. Check the dimensions
   beside the result and choose **Download PNG** to save it.

The progress panel follows this request only. An indeterminate bar means
the total is not known yet. **Cancel generation** asks the server to stop.
The slot may remain busy until the current operation stops.

### 19.6 Image Generation and Editing API

The `/v1/images/` routes are public in `open` and `management` modes.
`authenticated` requires a valid token. `full-protected` also requires the
`image-generations` grant. For protected requests, add
`-H "Authorization: Bearer $KRONK_TOKEN"` to each `curl` command below.

#### Generate and save a PNG

Send JSON to `POST /v1/images/generations`. These shell examples use `jq`
and `base64` to save just the PNG rather than print the encoded image.

```shell
curl -fsS http://localhost:11435/v1/images/generations \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "sd-1.5",
    "prompt": "A lighthouse during a thunderstorm",
    "size": "512x512",
    "steps": 20,
    "cfg_scale": 7,
    "seed": 42,
    "response_format": "b64_json"
  }' -o generation.json &&
jq -er '.data[0].b64_json' generation.json | base64 -d > lighthouse.png
```

The response contains `created` (Unix seconds) and a one-element `data`
array. Inspect the dimensions and seed without displaying the image data:

```shell
jq '.data[0] | {width, height, seed}' generation.json
```

Expect `width` and `height` of `512` and `seed` of `42`. The response echoes
the requested seed, including `-1` for random selection. It does not reveal
the random seed used. Set a fixed seed to compare settings. Changing models,
libraries or hardware can change the result even with the same seed.

#### Request fields

Use these fields for either operation. Generation rejects unknown JSON fields.

| Field             | Default       | Accepted values                                                               |
| ----------------- | ------------- | ----------------------------------------------------------------------------- |
| `model`           | Required      | Installed bundle ID for the operation                                         |
| `prompt`          | Required      | Nonblank description or editing instruction                                    |
| `negative_prompt` | Empty         | Features to avoid. Neither prompt may contain a NUL character.                 |
| `size`            | Automatic     | `WIDTHxHEIGHT`, 64–1024 each, multiples of 8 unless stricter rules apply below |
| `steps`           | By bundle     | Integer from 1 to 1,000. See [bundle defaults](#193-manage-model-bundles).    |
| `cfg_scale`       | By bundle     | Positive finite number. See [bundle defaults](#193-manage-model-bundles).     |
| `seed`            | `-1`          | Signed 64-bit integer. Use `-1` for a random result.                            |
| `n`               | `1`           | One image only. Zero also selects the default.                                 |
| `response_format` | `b64_json`    | Base64 PNG only. No URL output.                                               |
| `stream`          | `false`       | `true` for [progress and result events](#197-progress-and-administration)     |
| `user`            | Empty         | Optional string. Does not select a model or grant access.                     |

Omit `size` for automatic sizing. Text generation defaults to `512x512`.
MiniT2I accepts only `512x512`. Both Mage-Flow bundles require multiples of 16.

#### Edit an image

Send `multipart/form-data` to `POST /v1/images/edits`. This example uses the
PNG from the previous request. The response has the same JSON format.

```shell
curl -fsS http://localhost:11435/v1/images/edits \
  -F model=sd-1.5 \
  -F prompt='A watercolor illustration at sunset' \
  -F image=@lighthouse.png \
  -F strength=0.6 \
  -F steps=20 -o edit.json &&
jq -er '.data[0].b64_json' edit.json | base64 -d > watercolor.png
```

Supply one PNG or JPEG in `image`. The file limit is 25 MiB, the entire
multipart body limit is 26 MiB and the decoded image limit is 33,554,432
pixels. The server determines output dimensions and uses the upload
differently depending on the model:

| Workflow                           | How the upload is used                                                        | Output alignment |
| ---------------------------------- | ----------------------------------------------------------------------------- | ---------------- |
| Standard image-to-image            | Resizes the source to the output size and uses it as the starting image.       | 8 pixels         |
| `moss-image-edit-hq`               | Resizes the source for the bundled editing workflow. No strength control.      | 16 pixels        |
| `mage-flow-edit-turbo`             | Uses the source as a reference for the instruction. No strength control.       | 16 pixels        |
| `flux2-klein-4b`, `flux2-klein-base-4b` | Use the source as a reference for the instruction. No strength control. | 8 pixels         |

For standard edits, `strength` defaults to `0.75`. Use a finite number
greater than 0 and at most 1. Lower values retain more of the original.
Omit `strength` for MOSS Image Edit HQ and reference edits.

With automatic sizing, the server scales down proportionally to fit within
1024×1024, then rounds each side down to the required multiple. For example,
1600×901 becomes 1024×576 with SD 1.5. A 139×119 source becomes 128×112
with MOSS Image Edit HQ or Mage-Flow Edit Turbo. If a side falls below 64 pixels,
crop or resize the source first.

An explicit `size` must already be aligned. It can stretch a standard or
MOSS edit if the proportions differ. For reference edits it sets the output
size, not the reference size. The server scales the reference down only if
a side exceeds 1024 pixels.

### 19.7 Progress and Administration

#### Follow one request

Set `"stream": true` in generation JSON or add `-F stream=true` to an edit.
Use `curl -N` to see server-sent events as they arrive. This example saves
the stream, including the large final image, to `generation.sse`:

```shell
curl -NsS http://localhost:11435/v1/images/generations \
  -H 'Content-Type: application/json' \
  -d '{"model":"sd-1.5","prompt":"A lighthouse at dusk","stream":true}' \
  -o generation.sse
```

The POST returns `text/event-stream` instead of a single JSON document.
Each named event has a JSON `data` payload:

| Event      | Meaning                                                                                 |
| ---------- | --------------------------------------------------------------------------------------- |
| `progress` | `scope: "request"`, `status: "progress"`, `step`, `steps` and `percent` for current work |
| `result`   | The complete image response, including `data[0].b64_json`                                |
| `error`    | Generation failed. Check `error.code`, `error.type` and `error.message`.                 |

Progress can include `stage`, `detail`, `unit` and `sample_pass`. A total
of `steps: 0` means unknown. The total can differ from the requested sampling
steps or change between stages. A stage reaching 100% does not mean the PNG
is ready. Wait for `result`. Errors before streaming starts, including input
validation failures, use HTTP errors. Closing the POST requests cancellation.

#### Watch server-wide sampling

```shell
curl -N http://localhost:11435/v1/images/events
```

This separate stream sends an initial `connected` status, then unnamed
events with `scope: "global"`, `status: "progress"`, `step`, `steps`,
`percent` and `seconds_per_step`. It reports sampling across all requests,
not loading stages or individual results. Closing this stream stops monitoring,
not generation. Neither stream provides preview images.

#### Manage the server installation

The `/v1/malina/` routes require administrator access except in `open` mode.
This includes listing installed models, even when image generation is public.

| Method and path                         | Purpose                                                                |
| --------------------------------------- | ---------------------------------------------------------------------- |
| `GET /v1/malina/libs`                   | Inspect the selected library installation.                              |
| `GET /v1/malina/libs/integrity`         | Verify that installation.                                               |
| `GET /v1/malina/libs/combinations`      | List supported platforms.                                               |
| `GET /v1/malina/libs/installs`          | List installed libraries.                                               |
| `POST /v1/malina/libs/pull`             | Install for the host or specify `os`, `arch` and `processor` together as query parameters. |
| `DELETE /v1/malina/libs/installs`       | Remove the installation named by `os`, `arch` and `processor` query parameters. |
| `GET /v1/malina/models`                 | List installed bundles, sizes and supported image operations.             |
| `GET /v1/malina/models/catalog`         | List available bundles, files, licenses and access restrictions.          |
| `POST /v1/malina/models/pull`           | Download a bundle with a JSON body such as `{"source":"sd-1.5"}`.         |
| `DELETE /v1/malina/models/{model}`      | Remove a bundle by ID.                                                   |

For example, to see which installed bundles can generate or edit images:

```shell
curl -fsS http://localhost:11435/v1/malina/models |
  jq '.models[] | {id, basic_text_to_image, image_to_image}'
```

### 19.8 Limitations and Developer Resources

The catalog includes more than the server can run. A successful pull means
the files are installed, not that the bundle works with `/v1/images/`.
Image Generator lists only installed bundles with `basic_text_to_image` or
`image_to_image` enabled.

| Bundle                                                         | Availability outside the image API                                         |
| -------------------------------------------------------------- | -------------------------------------------------------------------------- |
| `controlnet-canny-sd1.5`, `controlnet-union-sdxl`, `z-image-turbo-controlnet-union` | SDK only. Guide generation with a control image. |
| `adetailer-face-yolov8n`                                       | SDK only. Refine faces with SD 1.5.                                        |
| `animatediff-sd1.5`, `wan2.1-t2v-1.3b`, `wan2.2-s2v-14b` | SDK only. Generate video from text or use audio-conditioned Wan S2V. |
| `realesrgan-x4-anime`                                          | SDK only. Upscale an image with Real-ESRGAN.                                |
| `kandinsky-imagesr-2.0`, `kandinsky-imagesr-2.0-int8`, `kandinsky-imagesr-2.0-flash` | SDK only. Enhance or enlarge an image with `malina.UpscaleKandinsky`. |
| `nucleus-image`, `fastwan2.2-ti2v-5b` | Download only. Neither the Kronk SDK nor the server offers these workflows. |

SDXL Union requires a prepared control image and an explicit task: pose,
depth, scribble, Canny edges, surface normals or segmentation. Selecting a
task does not prepare the input. The SD 1.5 Canny bundle needs no task
selection. ADetailer inpainting and AnimateDiff output dimensions must be
multiples of 64. AnimateDiff does not accept image or audio conditioning.

**Video.** For `wan2.1-t2v-1.3b`, pass `model.WithWan21T2V()` with the
bundle's diffusion, T5XXL and VAE paths to `malina.NewWithContext`. Supply
only text. Use dimensions divisible by 16 and one frame plus groups of four.
The SDK uses Euler, CFG 6 and flow shift 3. For example, with a loaded handle:

```go
p := model.NewVideoParams()
p.Prompt = "A red sailboat crossing a blue lake"
p.Width, p.Height = 432, 256
p.Frames, p.FPS, p.Steps = 33, 16, 20
video, err := handle.GenerateVideo(ctx, p)
if err != nil {
    return err
}
return model.SaveAVI("sailboat.avi", video.Frames, video.FPS, 90)
```

Wan 2.1 honors the requested FPS. Wan S2V outputs 16 fps and now uses Metal
for both text and audio encoding on Apple Silicon. Use the returned FPS for
playback. Video results can include audio, but Motion-JPEG AVI is video-only.

**ImageSR.** After `malina.Init`, pass the installed bundle's paths and an
`image.Image` up to 1024×1024. Set `Flash` only for the Flash transformer.
Scale 1 enhances at the original size, while 2 and 4 enlarge. Creativity
ranges from 0 to 8 and defaults to 4 when omitted. Higher values allow more
changes. Memory use grows with output area even with tiling.

```go
result, err := malina.UpscaleKandinsky(ctx, input, model.KandinskyParams{
    DiffusionModelPath: manifest.Files[models.RoleDiffusion.String()],
    VAEPath: manifest.Files[models.RoleVAE.String()],
    Flash: manifest.Bundle == models.BundleKandinskyImageSR20Flash,
    Scale: 2, Creativity: new(0),
})
```

On success, `result.Image` and `result.GenerationInfo` remain valid after
the call. `malina.NewUpscaler` accepts ESRGAN weights only.

**SDK loading and attention.** `model.WithPreloadModels(true)` loads generic
generation components during construction without sampling. It does not
force GPU placement. Dedicated workflows such as AnimateDiff and ADetailer
still load on execution. Batched CFG now defaults to enabled on Metal too.
Use `model.WithBatchedCFG(false)` to disable it. `model.WithAttentionType`
accepts `auto`, `flash`, `off` or per-module settings such as
`auto,diffusion=sage2,vae=off`. Sage variants, INT8, Sol and Spark require a
compatible diffusion backend. Leave the type empty to retain legacy Flash
and Sage flags.

Kronk leaves segmented execution on automatic. The SDK and server do not
expose native dry runs, forced segmentation or the `strength_as_noise_level`
and `force_first_sigma` sampling options. For image-to-image generation,
`Strength` controls the fraction of the sampling schedule to use.

For direct SDK use, set `Steps` and `CFGScale` explicitly to match the table.
Both Klein bundles use `DiffusionModelPath`, `LLMPath` and `VAEPath`. Supply
`RefImages` for editing and leave `InitImage` unset.
For Mage-Flow, set `DiffusionModelPath`, `LLMPath` and `VAEPath`. For editing,
also set `LLMVisionPath` and supply `RefImages` instead of `InitImage`.
For MiniT2I, set `DiffusionModelPath` and point `T5XXLPath` at FLAN-T5 Large.
Leave `VAEPath` empty. Kronk does not expose embedded media metadata inspection.

The server does not accept masks, multiple reference uploads, video inputs
or arbitrary generation scripts. A prompt containing a path or URL does
not upload an image. Use the multipart edit endpoint. For SDK-specific
options, see the Malina and Malina Model references in the browser's SDK
documentation. The SDK is experimental and its interface may change.

### 19.9 Troubleshooting

| Symptom | What to check |
| ------- | ------------- |
| Startup stops during installation or verification | Run `kronk malina libs --local` on the server host. Check the version and path, remove unintended path overrides and restart. Keep verification enabled. |
| Server runs but images are unavailable | Check startup logs for a disabled backend, unsupported runtime or initialization failure. Check `kronk malina libs --list-combinations --local` and driver compatibility. Restart after repairs. |
| Files exist but Image Generator has no model | Compare `kronk malina model list --local` with `GET /v1/malina/models`. Check the server user, data root and image operation flags. Reload the page after a CLI download. |
| A model download returns 401 or 403 | Check license acceptance and the Hugging Face read token on the downloading machine. For a Kronk management route, check administrator access instead. |
| The request is rejected | Check the bundle ID, nonblank prompt, output alignment and upload limits. Use `/v1/images/edits` for MOSS Image Edit HQ. Remove unsupported JSON fields. |
| The edit looks stretched or changes too much | Try automatic sizing. For standard edits, reduce `strength`. For reference edits, describe what should stay the same. |
| Images are black or white, or logs report NaN | Check the pinned runtime and bundle settings. Record the processor, bundle, dimensions, steps, CFG and fixed seed when reporting the problem. |
| Requests time out or the model will not load | Check active requests and available memory. Unload unused models and try one slot and a smaller image. A deeper queue cannot free memory. |
| Progress reaches 100% but no PNG appears | Check the POST for a final `result` or `error`. Global progress cannot identify your request. |

See [Chapter 15](https://www.kronkai.com/manual#157-diagnosing-performance-and-availability)
for logs, metrics and checks that distinguish a running server from one
that can serve your request.

---

Next: [Chapter 20: Developer Guide](https://www.kronkai.com/manual#chapter-20-developer-guide)
