# Chapter 18: Bucky (Audio Transcription)

## Table of Contents

- [18.1 Overview](#181-overview)
- [18.2 Install Whisper Libraries](#182-install-whisper-libraries)
- [18.3 Manage Models](#183-manage-models)
- [18.4 Server Configuration](#184-server-configuration)
- [18.5 Browser UI](#185-browser-ui)
- [18.6 Transcriptions and Translations API](#186-transcriptions-and-translations-api)
  - [18.6.1 Request and Response](#1861-request-and-response)
  - [18.6.2 Bucky Management Endpoints](#1862-bucky-management-endpoints)
- [18.7 Capability Boundaries and Developer Resources](#187-capability-boundaries-and-developer-resources)
- [18.8 Languages](#188-languages)
- [18.9 Troubleshooting](#189-troubleshooting)

---

Bucky turns speech into text in the original language or translates it into
English. Use **Apps → Translator** for a recording or upload, or send a file
to the [audio API](#1861-request-and-response) for text, JSON or subtitles.
The `kronk bucky` commands manage libraries and models, not transcription.

### 18.1 Overview

You need a compatible whisper.cpp library bundle and a Whisper GGML `.bin`
model. A chat model in GGUF format cannot substitute for either. To try a
small multilingual model on a machine without a running server:

```sh
kronk bucky model pull tiny --local
kronk server start
```

By default the server installs or verifies the libraries at startup and loads
`tiny` on the first request. If the server is already running, use
`kronk bucky model pull tiny` instead. In another terminal, replace
`speech.wav` with a local recording and request plain text:

```sh
curl -sS http://localhost:11435/v1/audio/transcriptions \
  -F model=tiny -F file=@speech.wav -F response_format=text
```

The examples assume the default `open` mode. For protected requests, add
`-H "Authorization: Bearer $KRONK_TOKEN"` to curl. Both audio routes are public
in `management` mode. `authenticated` requires a valid token; `full-protected`
requires the `transcriptions` grant for non-admin tokens on **both** routes.
See [Chapter 12](https://www.kronkai.com/manual#chapter-12-security-and-authentication).

### 18.2 Install Whisper Libraries

To prepare the server host before startup, install the default bundle locally:

```sh
kronk bucky libs --local
kronk bucky libs --list-installs --local
```

Bucky v1.1.7 defaults to whisper.cpp v1.9.6 with this authenticated pin:

```text
v1.9.6@sha256:65201f945ec1c04b8a7da162675ce3f89c017f5fc5df12c9f418e70d3fbbd99a
```

The digest authenticates the release manifest; each downloaded archive is
verified against that manifest.

Use `kronk bucky libs --list-combinations --local` to check available builds:

| OS (`--os`)      | `--arch`         | `--processor`                               |
| ---------------- | ---------------- | ------------------------------------------- |
| macOS (`darwin`) | `amd64`, `arm64` | `cpu`, `metal`                              |
| `linux`          | `amd64`, `arm64` | `cpu`, `cuda`, `cuda12`, `cuda13`, `vulkan` |
| `windows`        | `amd64`          | `cpu`, `cuda`, `cuda12`                     |

The v1.9.6 Linux CPU, Vulkan, and CUDA 13 binaries use Ubuntu 26.04
(glibc 2.43) as their supported runtime baseline. For older distributions,
use a matching container or build the pinned native revision for that host;
do not assume these binaries will load. CUDA 12 bundles retain their older
build baselines: Ubuntu 24.04 for `amd64` and Ubuntu 22.04 for `arm64`.

Without `--local`, commands manage the running server. For example:

```sh
# Install the server's default bundle.
kronk bucky libs

# Install another bundle alongside the active one.
kronk bucky libs --install --arch=amd64 --os=linux --processor=cuda

# Install the Linux CUDA 13 bundle alongside CUDA 12.
kronk bucky libs --install --arch=amd64 --os=linux --processor=cuda13

# List bundles and remove an unused CUDA 12 installation.
kronk bucky libs --list-installs
kronk bucky libs --remove-install --arch=amd64 --os=linux --processor=cuda
```

The default library root is `~/.kronk/bucky-libraries/`. For local commands,
`--base-path` takes precedence over `KRONK_BASE_PATH`. Use the same base path
and account as the server. `kronk bucky libs --local` uses this library root,
not the server's `KRONK_BUCKY_LIB_PATH` override. Installing another bundle
does not switch the running server to it. Restart after changing libraries.

#### Automatic selection

Kronk treats the detected processor as a preference. CPU and Metal are retained
when published for the platform. CUDA is retained only when `nvidia-smi`
reports a compatible driver and every GPU visible through
`CUDA_VISIBLE_DEVICES` meets the bundle's compute-capability requirement:

| Platform | Minimum reported CUDA version | Minimum compute capability |
| -------- | ----------------------------- | -------------------------- |
| Linux `amd64` | 12.9 | 8.6 |
| Linux `arm64` | 12.9 | 8.7 |
| Windows `amd64` | 12.4 | 5.0 |

`cuda` and `cuda12` download the same CUDA 12 bundle into separate processor
directories. On Linux, automatic detection with a `cuda` preference first
tries `cuda13`: it requires a reported CUDA version of at least 13.0, the same
GPU capability thresholds above, and installed `libcudart.so.13` and
`libcublas.so.13`. If those checks fail, it tries CUDA 12. Linux CUDA 12 also
requires installed `libcudart.so.12` and `libcublas.so.12`. Library discovery
uses `ldconfig -p` and `LD_LIBRARY_PATH`; stale cache entries do not count.
The Linux bundles do not include these NVIDIA user-space libraries. A newer
driver alone does not supply them. Both CUDA runtime majors can coexist.
Keep Jetson Orin on CUDA 12 unless its JetPack/runtime supports CUDA 13.

The v1.9.6 CUDA 13 bundle is built with CUDA 13.5. Use CUDA 13.5 user-space
libraries and a driver supporting the generated PTX. Automatic selection
checks the driver version, GPU capability, and runtime-major libraries above;
it does not verify every required runtime symbol or PTX version. Passing that
probe alone does not establish compatibility with an older CUDA 13 installation.

An explicit `--install --processor=cuda13` downloads the requested bundle
without probing the current host, allowing installation for another machine.
CUDA 13 archives use `cuda-13` in their filenames; the Bucky processor option
is `cuda13`, without a hyphen. Windows remains CUDA 12 only.

If the preferred CUDA or Vulkan runtime is unavailable or incompatible, Linux
uses Vulkan when `vulkaninfo --summary` reports a usable GPU and otherwise
uses CPU. Other supported platforms fall back to CPU. Bucky has no separate
ROCm artifact, so a shared `KRONK_PROCESSOR=rocm` preference resolves to Vulkan
on a usable Linux Vulkan host and otherwise to CPU. Startup logs report the
preferred runtime, selected runtime, and reason.

#### Selecting a specific bundle

To use an installed bundle, set its directory before starting the server:

```sh
export KRONK_BUCKY_LIB_PATH="$HOME/.kronk/bucky-libraries/linux/amd64/cuda"
kronk server start
```

For CUDA 13, use the corresponding `linux/amd64/cuda13` or
`linux/arm64/cuda13` directory. Prefer this Bucky-specific override rather
than setting `KRONK_PROCESSOR=cuda13` for the whole server: llama.cpp uses
different CUDA-major option names.

A non-empty `KRONK_BUCKY_LIB_PATH` bypasses automatic compatibility selection.
If the directory contains `version.json`, Kronk adopts its recorded platform
metadata unless explicitly overridden. A non-empty existing directory without
that file is treated as a read-only user-managed build and is not installed,
upgraded, or replaced. Default verified startup requires managed installation
metadata and fails for such a build. Only use `--lib-verify-enabled=false`
for independently trusted builds. It disables verification for **all enabled
backends**, not just Bucky.

#### Upgrades and offline use

Default startup can replace a managed bundle even if it is **newer** than
the pinned release. Before going offline, install the exact pin for the target
platform. `kronk bucky libs --version=v1.9.6` requests a bare release tag, not
the authenticated pin above. `--upgrade` tracks the latest release instead
of requiring the default. Prefer the default for compatibility.

When upgrading from v1.9.5 to v1.9.6, replace the entire bundle, including
backend libraries and symlinks. The ggml library major changed from 0 to 1.
Do not mix files from independently built Whisper and llama.cpp bundles.

#### Platform overrides

| Variable          | Values                                  |
| ----------------- | --------------------------------------- |
| `KRONK_ARCH`      | `amd64`, `arm64`                        |
| `KRONK_OS`        | `linux`, `darwin`, `windows`            |
| `KRONK_PROCESSOR` | `cpu`, `metal`, `cuda`, `cuda-12`, `cuda-13`, `vulkan`; `rocm` maps to Vulkan or CPU |

Only combinations listed by `--list-combinations` can be installed. Platform
variables remain preferences during automatic Bucky selection; use
`KRONK_BUCKY_LIB_PATH` when the selected server directory must be exact.

The shared environment spellings `cuda-12` and `cuda-13` map to Bucky's
`cuda12` and `cuda13` processors. For Bucky install commands, use the
unhyphenated spelling shown by `--list-combinations`.

### 18.3 Manage Models

List the bundled model catalog:

```sh
kronk bucky model catalog
```

The transcription models currently included in that catalog are:

| Model            | Approximate size | Language support                         |
| ---------------- | ---------------- | ---------------------------------------- |
| `tiny`           | 75 MB            | Multilingual; fastest, lowest accuracy   |
| `tiny.en`        | 75 MB            | English only                             |
| `base`           | 142 MB           | Multilingual; fast                       |
| `base.en`        | 142 MB           | English only                             |
| `small`          | 466 MB           | Multilingual; balanced                   |
| `small.en`       | 466 MB           | English only                             |
| `medium`         | 1.5 GB           | Multilingual; accurate                   |
| `medium.en`      | 1.5 GB           | English only                             |
| `large-v3`       | 2.9 GB           | Multilingual; highest accuracy           |
| `large-v3-turbo` | 1.5 GB           | Multilingual; faster large-model variant |

The catalog also contains `silero-vad`, an optional voice-activity detector
for [live audio](#187-capability-boundaries-and-developer-resources). The
installed list reports `silero-v5.1.2`. **Bucky → Models → List** marks
`silero-vad` as installed and lets you remove it. **Apps → Translator**
omits the detector. If it is the only model installed, download a Whisper
model before transcribing audio.

To install a model and confirm its ID on the running server:

```sh
kronk bucky model pull tiny
kronk bucky model list
```

The pull command accepts a catalog name, a catalog filename such as
`ggml-tiny.bin`, or an HTTP or HTTPS URL to a compatible `.bin` file. Use
the installed ID for requests and configuration. For example, `ggml-tiny.bin`
appears as `tiny`. To delete its file, run `kronk bucky model remove tiny`.

Add `--local` to any model command to operate directly on disk. Installed
models are stored below `~/.kronk/bucky-models/` by default, using filenames
such as `ggml-tiny.bin` and `ggml-base.en.bin`.

### 18.4 Server Configuration

Models work without a configuration entry. To change the defaults, edit
`~/.kronk/models/model_config.yaml` and restart the server. Put `bucky-models`
at the top level, alongside `kms` and `models`, using the short ID shown by
`kronk bucky model list`. For example:

```yaml
version: 2
bucky-models:
  tiny:
    nseq-max: 2
    queue-depth: 4
    admission-timeout: 3m
    nthreads: 0
```

| Setting             | Default | Meaning                                                          |
| ------------------- | ------- | ---------------------------------------------------------------- |
| `nseq-max`          | `1`     | Concurrent operations on this model. Must be at least 1.          |
| `queue-depth`       | `0`     | Additional requests admitted to wait. Cannot be negative.        |
| `admission-timeout` | `3m`    | Time to wait for admission, not completion. Must be positive.     |
| `nthreads`          | `0`     | Nonnegative thread count per operation. Zero uses the library default. |

The example lets two requests run and four more wait. Further requests can
wait up to three minutes for admission before receiving HTTP `429`, unless
the request ends sooner. Increasing `nseq-max` uses more memory without
duplicating the weights. Increasing `queue-depth` does not increase throughput.

Bucky shares a memory budget with language and image models. The server's
`--models-in-pool` limit (default `10`) applies separately to each pool.
`--pool-ttl=0` disables idle expiry by default, not eviction under pressure.

`--media-backends-enabled=false` / `KRONK_MEDIA_BACKENDS_ENABLED=false` skips
both Bucky and Malina library downloads and initialization. Installing libraries
alone does not re-enable inference: enable media backends and restart. Library
installation/verification failures normally stop startup; native initialization
failures can leave Bucky unavailable while the server continues.

Use `--bucky-lib-path` or `KRONK_BUCKY_LIB_PATH` to select a whisper.cpp
directory. `--lib-path` and `KRONK_LIB_PATH` select llama.cpp only.

### 18.5 Browser UI

Open `http://localhost:11435/admin/`. Use **Bucky → Libs → Manage** to
install or remove bundles and **Bucky → Models → List → Pull** to download
a model. Then open **Apps → Translator**:

1. Select an installed Whisper model. Leave **Source language** on
   **Auto-detect** or choose the language spoken in the recording.
2. For English output from another language, select **Translate to English**
   with a multilingual model. Optionally enter names or terms in **Decoder prompt**.
3. Drop a file onto the page or select **Record from microphone**. Allow
   microphone access and stop when finished. Recording stops automatically
   after **30 seconds**. This timer does not apply to file uploads.
4. Select **Transcribe** or **Translate**. Expand **Segments** for timings.
   Copy the text or download it as plain text, SRT or WebVTT.

Translator submits the completed recording, not live audio. The same file
size and decoding requirements apply as for the API. Use the API directly
for word timestamps or sampling options.

### 18.6 Transcriptions and Translations API

#### 18.6.1 Request and Response

Send `multipart/form-data` to one of these routes:

| Route                           | Output                                      |
| ------------------------------- | ------------------------------------------- |
| `POST /v1/audio/transcriptions` | Original language unless `translate=true`   |
| `POST /v1/audio/translations`   | English, even if you send `translate=false` |

Both routes limit the **file to 25 MiB** and the **entire request to 26 MiB**,
including form fields and multipart headers. The total request timeout is
`--inference-timeout` / `KRONK_WEB_INFERENCE_TIMEOUT` (default `60m`).

WAV, MP3 and FLAC need no external decoder. Other formats, including WebM/Opus,
raw AAC (ADTS), MP4/AAC, OGG and M4A, require `ffmpeg` on the **server's PATH**. This applies
to browser recordings in those formats, even if the browser plays them locally.
Audio is converted to 16 kHz mono. The decoded limit is 26,214,400 samples
(about 27 minutes 18 seconds), even if the compressed file fits the upload
limit. Split longer recordings before uploading. Malformed or oversized audio
returns HTTP 400. This includes nonfinite float WAV samples and FLAC recordings
whose decoded length disagrees with a declared, nonzero sample count.
For SDK callers using `DecodeChannels`, the same sample limit applies across
all returned channels combined. A mono MP3 counts as one channel.

| Field                       | Required | Purpose |
| --------------------------- | -------- | ------- |
| `file`                      | Yes      | Audio file to decode and transcribe |
| `model`                     | Yes      | Installed model ID, such as `tiny` or `base.en` |
| `language`                  | No       | Whisper short language code such as `en`, `de`, or `fr`; empty means auto-detect |
| `prompt`                    | No       | Text that biases the initial decoder output |
| `translate`                 | No       | Kronk extension on the transcription route; `true` translates supported source speech to English |
| `temperature`               | No       | Initial decoding temperature |
| `temperature_inc`           | No       | Temperature increase used for fallback decoding |
| `entropy_threshold`         | No       | Entropy threshold for deciding whether to retry a decode |
| `logprob_threshold`         | No       | Average log-probability threshold for deciding whether to retry a decode |
| `no_speech_threshold`       | No       | Silence probability threshold. Only positive values override the default. |
| `greedy_best_of`            | No       | Number of candidates considered by greedy sampling |
| `beam_size`                 | No       | Positive beam size that selects beam-search sampling |
| `beam_search_patience`      | No       | Patience used by beam-search sampling |
| `length_penalty`            | No       | Decoder length penalty |
| `response_format`           | No       | `json` (default), `verbose_json`, `text`, `srt`, or `vtt` |
| `timestamp_granularities[]` | No       | `word` enables word-level timestamps in `verbose_json` |

Omit sampling fields to use library defaults. `greedy_best_of` and `beam_size`
accept signed 32-bit decimal integers. Other sampling fields require finite
numbers. Empty numeric fields are invalid. Decoding is greedy unless
`beam_size` is positive.

For a transcript with word timings, replace `speech.wav` with your file:

```sh
curl -sS http://localhost:11435/v1/audio/transcriptions \
  -F file=@speech.wav -F model=tiny \
  -F temperature=0 \
  -F response_format=verbose_json \
  -F 'timestamp_granularities[]=word'
```

For English subtitles from a Spanish recording:

```sh
curl -fsS http://localhost:11435/v1/audio/translations \
  -F file=@spanish.mp3 -F model=tiny -F language=es \
  -F response_format=vtt -o english.vtt
```

By default, both routes return a JSON object with one field, `text`:

```json
{"text":"And so my fellow Americans..."}
```

`verbose_json` adds `task`, `language`, audio `duration` and `segments`.
Each segment includes `id`, `text`, `start`, `end` and `no_speech_prob`.
With `timestamp_granularities[]=word`, the response also includes a top-level
`words` array with `word`, `start` and `end`. Durations and times are in
seconds. Segment `seek`, `tokens`, `temperature`, `avg_logprob` and
`compression_ratio` are zero or empty placeholders, not measurements.

The route determines the metadata. `/translations` reports `task: translate`
and `language: english`. `/transcriptions` reports `task: transcribe` and the
specified or detected source language, even with `translate=true`.

`text`, `srt` and `vtt` return UTF-8 content directly, with media types
`text/plain`, `application/x-subrip` and `text/vtt`, respectively.

#### 18.6.2 Bucky Management Endpoints

The CLI and BUI use these management routes:

| Method and path                            | Purpose |
| ------------------------------------------ | ------- |
| `GET /v1/bucky/libs`                       | Show the active library installation |
| `GET /v1/bucky/libs/integrity`             | Verify the selected library bundle |
| `GET /v1/bucky/libs/combinations`          | List supported platform combinations |
| `GET /v1/bucky/libs/installs`              | List installed library bundles |
| `POST /v1/bucky/libs/pull`                 | Install a library bundle |
| `DELETE /v1/bucky/libs/installs`           | Remove a library bundle |
| `GET /v1/bucky/models`                     | List installed models |
| `GET /v1/bucky/models/catalog`             | List the bundled catalog |
| `POST /v1/bucky/models/pull`               | Download a model |
| `GET /v1/bucky/models/{model}/details`     | Show model header and file details |
| `DELETE /v1/bucky/models/{model}`          | Remove a model |

All these routes, including list and details requests, require an admin token
outside `open` mode. For example, to download `tiny` and see progress:

```sh
curl -sSN http://localhost:11435/v1/bucky/models/pull \
  -H 'Content-Type: application/json' -d '{"source":"tiny"}'
```

### 18.7 Capability Boundaries and Developer Resources

The audio API and Translator return one result per upload. They do not label
speakers or stream partial transcripts. The Bucky SDK offers two additional
workflows:

- **Separate channels.** For WAV, MP3 or FLAC with one speaker per channel,
  each channel can have its own transcript. This does not identify speakers
  mixed on one channel. Formats requiring `ffmpeg` are mixed down to mono.
- **Live audio.** Partial transcripts can change as more speech arrives.
  Silence can finalize an utterance. The default energy detector needs no
  extra model; Silero voice detection is optional.

### 18.8 Languages

Whisper supports approximately 99 languages. Use its short language codes,
such as `en`, `de`, `fr`, `es`, or `zh`. An empty language value asks Whisper
to auto-detect the language.

Use a multilingual model (`tiny`, `base`, `small`, `medium`, `large-v3`, or
`large-v3-turbo`) for non-English speech. Models ending in `.en` are English
only. They accept `en` or an omitted or empty hint and reject translation,
even with `language=en`. For translation, `language` identifies the **source**;
the target is always English.

### 18.9 Troubleshooting

| Symptom | Action |
| ------- | ------ |
| Server logs `bucky init failed, running in degraded mode` | Install a library bundle compatible with the host, then restart the server. |
| Transcription reports an unknown model | Run `kronk bucky model list` against the running server. Pull the missing model there, not on the client with `--local`. |
| Translator cannot list models but audio requests work | Model listing is a management operation. Check the browser session and admin access. |
| HTTP `429` while waiting for admission | Reduce simultaneous requests or retry later. Check `admission-timeout` before increasing the total request timeout. |
| An English-only model rejects the language | Use `en`, omit the hint, or switch to a multilingual model. |
| The upload is rejected for its size | Keep the audio file at or below 25 MiB. Split long recordings or re-encode them at a lower bitrate. |
| Audio decodes to no samples | The file may be corrupt or unsupported. Re-encode it as a 16 kHz mono WAV and retry. |
| GPU inference is unexpectedly slow | Check `KRONK_BUCKY_LIB_PATH` and the active bundle. A CPU bundle runs without GPU acceleration. |
| Browser recordings fail to decode | Make ffmpeg available on the server/container PATH and restart after a previous failed lookup. |
| Server startup fails during library installation or verification | Check the selected directory and error. To reinstall a damaged managed bundle, use `kronk bucky libs --install --local` with its `--arch`, `--os` and `--processor`. Restart with verification enabled. |
| Libraries exist but audio inference is unavailable | Check `KRONK_MEDIA_BACKENDS_ENABLED`, enable it if needed, and restart. |

To convert an upload locally before sending it, run:

```sh
ffmpeg -i recording.webm -ac 1 -ar 16000 -c:a pcm_s16le speech.wav
```

Check the resulting size before uploading. Uncompressed WAV can be larger
than the original recording.

---

Next: [Chapter 19: Malina (Image Generation)](https://www.kronkai.com/manual#chapter-19-malina-image-generation)
