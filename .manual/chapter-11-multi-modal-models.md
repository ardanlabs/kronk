# Chapter 11: Multimodal Models

## Table of Contents

- [11.1 Models and Projectors](#111-models-and-projectors)
- [11.2 Supported Inputs](#112-supported-inputs)
- [11.3 Sending an Image](#113-sending-an-image)
- [11.4 Sending Audio](#114-sending-audio)
- [11.5 Multiple Media and Conversation History](#115-multiple-media-and-conversation-history)
- [11.6 Configuration and Resources](#116-configuration-and-resources)
- [11.7 Message Caching](#117-message-caching)
- [11.8 Limitations and Troubleshooting](#118-limitations-and-troubleshooting)
- [11.9 Text-to-Speech](#119-text-to-speech)

---

Multimodal chat lets you ask questions about images and recordings and get
a text answer. Choose the operation based on the result you need:

| Task                                              | Operation                                                                                      |
| ------------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| Describe a photograph or compare several images   | [Vision-capable chat](#113-sending-an-image)                                                   |
| Summarize a recording or ask what a speaker meant | [Audio-capable chat](#114-sending-audio)                                                       |
| Transcribe speech or translate it into English    | [Bucky transcription or translation](https://www.kronkai.com/manual#1861-request-and-response) |
| Read text aloud                                   | [Text-to-speech](#119-text-to-speech)                                                          |
| Generate or edit an image                         | [Malina](https://www.kronkai.com/manual#chapter-19-malina-image-generation)                    |
| Choose an option or score a question about media  | [Decisions](https://www.kronkai.com/manual#98-decisions) with a compatible model               |

### 11.1 Models and Projectors

A language model needs a matching projector to interpret images or audio.
The projector determines which kinds of media the model can use.

```diagram
Text-only chat
    Text ───────────────────────▶ Language model ──▶ Answer

Multimodal chat
    Image or audio ──▶ Projector ──┐
                                   ├──▶ Language model ──▶ Answer
    Text ──────────────────────────┘
```

With the server running, list the catalog and inspect a model before
downloading it:

```shell
kronk catalog list
kronk catalog show ggml-org/Qwen2.5-VL-3B-Instruct-Q8_0
```

The `MTMD` column marks entries with a companion file. It does not tell you
whether the model accepts images, audio, or both. Speech models can use a
similarly named file as an audio decoder. Check the catalog capabilities
or use the **Images**, **Audio**, and **Video** filters in the browser UI.

| Example catalog ID                          | Suitable input for chat                                                         |
| ------------------------------------------- | ------------------------------------------------------------------------------- |
| `ggml-org/Qwen2.5-VL-3B-Instruct-Q8_0`      | Images                                                                          |
| `ggml-org/Qwen2.5-Omni-3B-Q8_0`             | Images and audio                                                                |
| `ggml-org/Qwen3-Omni-30B-A3B-Instruct-Q8_0` | Images and audio. The catalog's video capability does not enable video uploads. |

Pulling a catalog entry downloads its declared projector with the model.
For the image examples below, run:

```shell
kronk model pull ggml-org/Qwen2.5-VL-3B-Instruct-Q8_0
```

**A successful answer does not prove the model saw the image or heard the
recording.** Without a projector, a model can answer just the text in a mixed
request. A loaded projector can also reject a media type it does not support.
Use the exact model ID from `kronk model list` and check the answer against
a detail present only in the media.

### 11.2 Supported Inputs

Kronk recognizes the following containers from the file contents. A filename,
MIME type, or `format` value cannot convert a file. Even a recognized container
can fail to decode if it is incomplete or uses an unsupported encoding.

| Media  | Recognized containers |
| ------ | --------------------- |
| Images | JPEG, PNG, GIF, WebP  |
| Audio  | WAV, MP3, Ogg, FLAC   |

Use the request format for your endpoint. The examples below use Chat
Completions. Other APIs use different fields for the same image.

| Endpoint                                                             | How to supply media                                                                                                                                                           |
| -------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `POST /v1/chat/completions`                                          | In `messages[].content`, use `image_url` with `image_url.url`, or `input_audio` with `input_audio.data`. Both accept raw base64 or a base64 data URL.                         |
| [Responses](https://www.kronkai.com/manual#94-responses-api)         | In an input message, use an `input_image` part with the data URL directly in `image_url`, alongside `input_text` parts.                                                       |
| [Messages](https://www.kronkai.com/manual#95-anthropic-messages-api) | Use an `image` block in a user message. Set `source.type` to `base64`, `source.media_type` to the image MIME type, and `source.data` to raw base64 without a data URL prefix. |
| [Decisions](https://www.kronkai.com/manual#98-decisions)             | Supply `images` or `files` separately from `state` according to the decision protocol. Only LFM3 d1 Omni supports spoken question instructions.                               |

Kronk does not fetch remote media URLs for inference. Download the file on
the client and embed its contents. Chat Completions and Responses reject
`file` and `input_file` parts. For Chat Completions, prefer an ordered array
over a single base64 string as the whole message. The older single-string
form can be treated as ordinary text if Kronk does not recognize the media.

Kronk does not decode MP4 or WebM video containers, even with a `video_url`
part or a video-capable catalog entry. Extract frames and send them as
ordered images. Include timestamps in the text if timing matters.

### 11.3 Sending an Image

Save a JPEG as `photo.jpg` in the current directory. The following shell
examples use the default local server in open mode. For protected inference,
add `-H "Authorization: Bearer $KRONK_TOKEN"` to each curl command. See
[Chapter 9 §9.2](https://www.kronkai.com/manual#92-endpoint-overview) for the
required grants.

Put the image before the question unless the model recommends another order.
Kronk preserves content order, so you can also interleave text and media.

```shell
IMAGE_B64=$(base64 < photo.jpg | tr -d '\n')

curl --fail-with-body http://localhost:11435/v1/chat/completions \
  -H 'Content-Type: application/json' \
  --data-binary @- <<EOF
{
  "model": "ggml-org/Qwen2.5-VL-3B-Instruct-Q8_0",
  "messages": [{
    "role": "user",
    "content": [
      {"type": "image_url", "image_url": {"url": "data:image/jpeg;base64,${IMAGE_B64}"}},
      {"type": "text", "text": "What is on this shelf?"}
    ]
  }],
  "max_completion_tokens": 1024
}
EOF
```

Read the answer from `choices[0].message.content`. Keep the original message
and the assistant's reply if you plan to ask a follow-up question.

### 11.4 Sending Audio

Install an audio-capable model and save a recording as `meeting.wav`. The
`input_audio` part carries the recording. The `format` field describes it
for compatible clients; Kronk identifies the format from the decoded bytes.

```shell
kronk model pull ggml-org/Qwen2.5-Omni-3B-Q8_0
AUDIO_B64=$(base64 < meeting.wav | tr -d '\n')

curl --fail-with-body http://localhost:11435/v1/chat/completions \
  -H 'Content-Type: application/json' \
  --data-binary @- <<EOF
{
  "model": "ggml-org/Qwen2.5-Omni-3B-Q8_0",
  "messages": [{
    "role": "user",
    "content": [
      {"type": "input_audio", "input_audio": {"data": "data:audio/wav;base64,${AUDIO_B64}", "format": "wav"}},
      {"type": "text", "text": "What did the speakers agree to do next?"}
    ]
  }],
  "max_completion_tokens": 512
}
EOF
```

The answer is text in `choices[0].message.content`. For a transcript rather
than an answer about the recording, use `POST /v1/audio/transcriptions`.
For an English translation, use `POST /v1/audio/translations`. Both accept
multipart file uploads. See [Chapter 18](https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription).

### 11.5 Multiple Media and Conversation History

To compare two photographs, send both in one user message. Refer to them
in the order they appear. This example uses `before.jpg` and `after.jpg`:

```shell
BEFORE=$(base64 < before.jpg | tr -d '\n')
AFTER=$(base64 < after.jpg | tr -d '\n')

curl --fail-with-body http://localhost:11435/v1/chat/completions \
  -H 'Content-Type: application/json' \
  --data-binary @- <<EOF
{
  "model": "ggml-org/Qwen2.5-VL-3B-Instruct-Q8_0",
  "messages": [{
    "role": "user",
    "content": [
      {"type": "image_url", "image_url": {"url": "data:image/jpeg;base64,${BEFORE}"}},
      {"type": "image_url", "image_url": {"url": "data:image/jpeg;base64,${AFTER}"}},
      {"type": "text", "text": "Which items appear in the second photo but not the first?"}
    ]
  }]
}
EOF
```

For mixed image and audio requests, use a model that supports both. Keep each
media part next to the text that identifies it. The number of items that fit
depends on their size, the model, and the remaining context.

#### Ask a follow-up question

Send the complete conversation each time, even with message caching enabled.
For example, suppose the answer in [§11.3](#113-sending-an-image) was
“Two glass jars and a wooden box.” Send the following body to the same endpoint,
replacing the placeholder with the original base64 data and using the actual
assistant reply:

```json
{
  "model": "ggml-org/Qwen2.5-VL-3B-Instruct-Q8_0",
  "messages": [
    {
      "role": "user",
      "content": [
        {
          "type": "image_url",
          "image_url": { "url": "data:image/jpeg;base64,ORIGINAL_IMAGE_BASE64" }
        },
        { "type": "text", "text": "What is on this shelf?" }
      ]
    },
    { "role": "assistant", "content": "Two glass jars and a wooden box." },
    { "role": "user", "content": "Which jar is closer to the box?" }
  ]
}
```

To compare a new image with the original, append it to the new user turn.
Replacing the earlier image changes what the previous question referred to.

### 11.6 Configuration and Resources

**Image detail and processing capacity are separate settings.** If the model
misses small print, a larger image-token budget may help. If a complete image
chunk does not fit, increase capacity to at least the size reported in the
error. Increasing capacity alone does not restore detail.

| Model setting                | What it controls                                                                                                                    |
| ---------------------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| `context-window`             | Space for the conversation, media, and generated answer.                                                                            |
| `image-token-budget`         | Image detail on supported projectors. A positive budget also requests at least that much batch capacity, subject to context limits. |
| `image-batch-token-capacity` | Minimum batch capacity for image processing, independent of normal text prefill size.                                               |
| `prefill-batch-size`         | Normal prompt processing capacity. A smaller text batch does not bound the latency of an entire media operation.                    |
| `physical-batch-size`        | Physical batch size. Some media chunks must fit in a single physical batch. Image capacity settings can raise the effective size.   |
| `proj-on-cpu`                | Set to `true` to reduce dedicated VRAM use at a possible speed cost. The projector still consumes memory on unified-memory systems. |
| `nseq-max`                   | Concurrent request capacity. More concurrent requests can require more memory.                                                      |

When `image-token-budget` is omitted, common dynamic-resolution projectors
use these defaults:

| Projector family               | Default maximum image tokens        |
| ------------------------------ | ----------------------------------- |
| Gemma 4                        | 280                                 |
| Qwen2-VL, Qwen2.5-VL, Qwen3-VL | 2116 or the projector's lower limit |

For example, to request more detail on a compatible Qwen2.5-VL projector,
merge this entry into `models` in `~/.kronk/models/model_config.yaml` and
restart the server:

```yaml
version: 2
models:
  ggml-org/Qwen2.5-VL-3B-Instruct-Q8_0:
    context-window: 8192
    prefill-batch-size: 512
    image-token-budget: 4096
```

This leaves normal text prefill at 512. If you only need room for a larger
image chunk, replace `image-token-budget` with `image-batch-token-capacity`
and use the required token count. Fixed-resolution projectors such as Gemma 3
do not support adjusting the detail budget.

Larger images, longer recordings, and more concurrent requests can increase
memory use and delay other answers. Use the BUI VRAM Calculator and leave
space for the projector and media. See [Chapter 3](https://www.kronkai.com/manual#image-preprocessing-and-token-budgets)
for sizing and [Chapter 4](https://www.kronkai.com/manual#chapter-4-batch-processing)
for concurrency. Classic, DSpark, and DFlash2 use the target model alone on
media requests. See [Chapter 6 §6.6](https://www.kronkai.com/manual#66-sampling-media-and-message-caching).

### 11.7 Message Caching

Incremental Message Caching (IMC) can avoid repeating work on unchanged
images and audio. It does not eliminate the time needed to send and prepare
the media. Kronk cannot reconstruct omitted inputs from the cache.

| Follow-up request                                         | Expected behavior with IMC enabled                                                                                         |
| --------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------- |
| Keep the original conversation and append a text question | Kronk can reuse previous media processing.                                                                                 |
| Append another image                                      | Kronk can reuse the earlier conversation when the model supports extending it with media and the prefix still matches.     |
| Replace, move, or remove earlier media                    | The original media prefix no longer matches. Kronk needs another compatible entry or must process the changed input again. |
| Set `imc_ignore: true`                                    | Bypass cache reads and writes.                                                                                             |
| Set `imc_readonly: true` on a request containing media    | Bypass media cache reuse and leave the conversation cache unchanged.                                                       |

A text question sent with an earlier photograph in the history still counts
as a media request. See [Chapter 5 §5.4](https://www.kronkai.com/manual#54-media-requests)
for reuse conditions and [§5.5](https://www.kronkai.com/manual#55-request-level-cache-controls)
for request controls.

### 11.8 Limitations and Troubleshooting

**Limit untrusted media before sending it to chat.** Multimodal chat has no
fixed per-image dimension, media-count, or media-payload limit. A small
compressed file can expand into a large image. Check the encoded size,
decoded dimensions, audio duration, and total number of items together.
The upload and pixel limits for [Malina image edits](https://www.kronkai.com/manual#910-models-image-generation-and-audio-transcription)
do not apply to chat.

| Symptom                                   | What to check                                                                                                      |
| ----------------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| The answer ignores the image or recording | Check the installed model, its companion, and the endpoint's content format. Try one known image or short clip.    |
| Media decoding fails                      | Verify that the original file opens, the base64 is complete, and the container and encoding are supported.         |
| An image chunk exceeds batch capacity     | Set `image-batch-token-capacity` to at least the reported requirement and verify that the context is large enough. |
| The model misses small print              | Check the source resolution. Increase `image-token-budget` if the projector supports it.                           |
| A long recording or conversation fails    | Try a shorter clip, fewer media items, or a larger supported context. Leave room for the answer.                   |
| Follow-ups remain slow                    | Check the model ID, original media, placement, conversation history, and cache controls.                           |
| Concurrent requests exhaust memory        | Reduce `nseq-max` or the media workload. Consider `proj-on-cpu` if dedicated VRAM is scarce.                       |

### 11.9 Text-to-Speech

Text-to-speech reads text aloud. It uses a speech model and matching audio
decoder, independently of chat and Bucky transcription. Both the HTTP API and
SDK return complete audio after synthesis finishes. Neither streams partial
audio or returns a playable fragment when synthesis fails.

#### 11.9.1 Supported Models and Installation

Choose a bundle based on its language and voice support. All four produce
24 kHz mono audio before any optional format conversion.

| Model ID                                 | Decoder       | Language and voice support                                                                                   |
| ---------------------------------------- | ------------- | ------------------------------------------------------------------------------------------------------------ |
| `ggml-org/chatterbox-turbo-Q8_0`         | F16           | English. Default voice or SDK reference recording.                                                           |
| `ggml-org/Qwen3-TTS-12Hz-1.7B-Base-Q8_0` | Matching Q8_0 | Ten languages. Default voice or SDK reference recording, with an optional transcript on compatible decoders. |
| `ggml-org/Kokoro-82M-F32`                | Matching F32  | US and British English. Default voice or supported presets such as `bf_emma`.                                |
| `ggml-org/tiny-voca-F32`                 | Matching F32  | English. `M2` by default or `F2`.                                                                            |

Run the command for the bundle you want. These examples use `--local` on
the server machine with the same data root and account as the server. Omit
`--local` to install through a running server instead.

```shell
kronk model pull --local ggml-org/chatterbox-turbo-Q8_0
kronk model pull --local ggml-org/Qwen3-TTS-12Hz-1.7B-Base-Q8_0
kronk model pull --local ggml-org/Kokoro-82M-F32
kronk model pull --local ggml-org/tiny-voca-F32
```

Kronk downloads the matching decoder automatically. Although the companion
filename begins with `mmproj-`, it decodes speech. Do not substitute a vision
projector or a decoder from another variant. The default store is
`~/.kronk/models/`. Use [Chapter 2 §2.4](https://www.kronkai.com/manual#24-libraries)
to install compatible libraries. Other sizes and variants in the same family
are not necessarily supported.

#### 11.9.2 Generating Speech

With Kokoro installed and the server running, request the British English
voice `bf_emma`. This example saves a WAV only if the HTTP request succeeds:

```shell
curl --fail http://localhost:11435/v1/audio/speech \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "ggml-org/Kokoro-82M-F32",
    "input": "Your turn!",
    "voice": "bf_emma"
  }' --output speech.wav && afplay speech.wav
```

`afplay` is the macOS WAV player. On other systems omit `&& afplay speech.wav`
and open the saved file with a WAV player. For protected access, include
the bearer header described in [§11.3](#113-sending-an-image). In
`full-protected` mode, a nonadmin token needs the `speech` grant.

The WAV contains signed 16-bit little-endian mono samples. The HTTP response
is binary, not JSON or base64. See [Chapter 9 §9.15](https://www.kronkai.com/manual#915-text-to-speech)
for format names, headers, and HTTP errors.

| Capability                    | HTTP API                                      | SDK                            |
| ----------------------------- | --------------------------------------------- | ------------------------------ |
| Complete WAV                  | Default                                       | Yes                            |
| Headerless PCM                | Yes                                           | WAV only                       |
| MP3, Opus, AAC, FLAC          | Requires ffmpeg and the encoder on the server | WAV only                       |
| Default voice                 | Required `voice` field, set to `"default"`    | Empty voice or `"default"`     |
| Named presets                 | Model-dependent                               | Model-dependent                |
| Reference recording           | No                                            | Qwen and Chatterbox            |
| Reference transcript          | No                                            | Qwen with a compatible decoder |
| Language selection            | No                                            | Model-dependent                |
| Custom generation-frame limit | No                                            | Qwen and Chatterbox            |
| Incremental audio streaming   | No                                            | No                             |

Chat sampling settings and `max_tokens` do not control speech. The HTTP API
accepts but ignores `speed` and `instructions`. There is no speech synthesis
playground in the BUI.

#### 11.9.3 Voices, Languages, and Reference Audio

Use `"default"` when unsure which voice names a bundle supports. Preset names
are case-sensitive. An unknown voice error lists the available choices.
Names such as `alloy` are not universal presets.

- Kokoro presets beginning with `a` use US English and those beginning with
  `b` use British English. The SDK accepts `en`, `en-us`, `en-gb`, or `english`.
- Tiny-Voca supports `M2` and `F2`. The SDK accepts `en`, `en-us`, or `english`.
- Chatterbox Turbo does not support explicit language selection or reference
  transcripts.
- Qwen defaults to English. The SDK accepts English (`en`), Chinese (`zh`),
  German (`de`), Italian (`it`), Portuguese (`pt`), Spanish (`es`), Japanese
  (`ja`), Korean (`ko`), French (`fr`), and Russian (`ru`). The installed
  model must support the selected language.

Language names and codes are case-insensitive. Language selection affects
pronunciation and does not translate text. Supply the words in the language
you want to hear.

For Qwen or Chatterbox, an SDK reference recording replaces the default
voice. Use only a recording you own or have permission to use. Leave the
voice empty or select `"default"`; a named preset cannot be combined with a
recording. Voice similarity varies with the model and recording.

| Reference requirement    | Accepted input                                                                                                                                |
| ------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------- |
| Recording                | WAV file contents, PCM16 little-endian mono, 8–48 kHz. Filenames, base64 text, stereo, and compressed audio are unsupported.                  |
| Duration and size        | One sample through 30 seconds, at most 8 MiB including metadata. A clip can meet these limits and still be too short to identify the speaker. |
| Optional Qwen transcript | The words in the recording, separate from the new text. Requires a recording. Nonblank UTF-8 without NUL bytes, at most 64 KiB.               |

Older Qwen decoders can warn and use only the recording, ignoring the
transcript. Kokoro and Tiny-Voca reject reference audio and transcripts.

#### 11.9.4 Input Limits and Resource Planning

Supply nonblank UTF-8 text without NUL bytes, at most 64 KiB. This is a byte
limit, not a guarantee that the entire passage fits. Split long passages at
sentence boundaries and request each part separately.

| Model               | Additional limits                                                                                                                                                                                                 |
| ------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Qwen and Chatterbox | The text, voice information, any supported transcript, and generation budget must fit 2048 context tokens per slot. The default generation ceiling is 512 frames.                                                 |
| Kokoro              | One segment of 1–510 mapped phoneme tokens after normalization. Speed is fixed at `1.0`.                                                                                                                          |
| Tiny-Voca           | 1–509 normalized phoneme symbols across all sentences, including word breaks and punctuation. Unknown words are limited to 512 bytes each. Each utterance must fit 3000 duration frames. Speed is fixed at `1.0`. |

Phoneme counts measure pronunciation rather than written characters. For
example, a short number can expand into several spoken words. Frames are
model-specific units, not seconds or audio samples. For Qwen and Chatterbox,
the SDK can lower the ceiling to 1–512 frames. Zero or omission selects 512.
Reaching the ceiling before speech finishes fails the request without audio.
Kokoro and Tiny-Voca reject nondefault frame limits. There is no `max-frames`
setting in `model_config.yaml`.

Speech uses fixed context, batch, and cache settings instead of chat tuning.
Qwen and Chatterbox use 512-token prefill and physical batches and partitioned
F16 caches. Kokoro and Tiny-Voca have their own normalized input limits.
Incompatible overrides, IMC, speculative decoding, and adapters are rejected.

`nseq-max` defaults to one speech slot. More slots allow requests to overlap
and require more memory, but synthesis runs serially and throughput may not
increase. Admission and queue limits still apply. Cancellation can take time
to finish. An active request protects its model from eviction.

Allow memory for both the model and decoder, plus working space for each
slot. Unified-memory systems charge shared memory once. Placing the decoder
on the CPU shifts its cost to RAM. Qwen and Chatterbox estimates allow for a
30-second reference even when none is supplied. Lowering the frame limit
does not remove that cost. Estimates are not peak guarantees, especially for
reference recordings and non-Metal backends. Leave spare RAM and VRAM.

| Problem                                    | Action                                                                                                                                                                                                 |
| ------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| Speech unavailable or decoder incompatible | Verify the exact bundle and matching decoder, then check the installed libraries.                                                                                                                      |
| Unknown voice                              | Use `"default"` or a preset listed in the error.                                                                                                                                                       |
| Input, context, or frame limit exceeded    | Shorten the passage or reference material. Retrying the same passage may fail again.                                                                                                                   |
| WAV works but compressed output fails      | Check ffmpeg and the requested encoder on the server.                                                                                                                                                  |
| Model cannot fit in memory                 | Reduce concurrency or choose a smaller bundle. If capacity is temporarily busy, wait or unload an idle model. See [Chapter 8 §8.4](https://www.kronkai.com/manual#84-model-pool-and-resource-budgets). |

---

_Next: [Chapter 12: Security & Authentication](https://www.kronkai.com/manual#chapter-12-security-and-authentication)_
