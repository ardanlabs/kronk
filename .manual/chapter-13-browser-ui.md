# Chapter 13: Browser UI (BUI)

## Table of Contents

- [13.1 Accessing the BUI](#131-accessing-the-bui)
- [13.2 Browser and Server Responsibilities](#132-browser-and-server-responsibilities)
- [13.3 Authentication](#133-authentication)
- [13.4 Apps](#134-apps)
- [13.5 System](#135-system)
- [13.6 Kronk](#136-kronk)
- [13.7 Bucky](#137-bucky)
- [13.8 Malina](#138-malina)
- [13.9 Security](#139-security)
- [13.10 Testing](#1310-testing)
- [13.11 Documentation](#1311-documentation)
- [13.12 State, Persistence, and Restarts](#1312-state-persistence-and-restarts)

---

Use the Browser UI (BUI) to install models, try them interactively, and
monitor the server. Kronk includes the BUI. You don't need a separate
installation.

For a first chat, open **Kronk → Catalog → List**, select a chat model,
and choose **Pull → Pull Model**. Once the download finishes, select the
model in **Apps → Chat** and send a message. Open **System → Running** to
see how much of the server's resource budget the model uses.

### 13.1 Accessing the BUI

Start the server:

```shell
kronk server start
```

Open `http://localhost:11435/admin/` on the server machine. The BUI shares
the API address (`KRONK_WEB_API_HOST`, default `127.0.0.1:11435`). When the
BUI is enabled, `/` and `/admin` redirect to `/admin/`.

In the default `open` mode, **anyone who can reach the server can manage
it.** Configure [authentication](#133-authentication) before allowing remote
access. To run without the BUI, set `KRONK_WEB_ADMIN_ENABLED=false` before
startup or run:

```shell
kronk server start --web-admin-enabled=false
```

Disabling the BUI leaves the API available under the same authorization policy.

### 13.2 Browser and Server Responsibilities

The BUI manages the server at the address you opened. If you connect from a
laptop to another machine, pulling a model uses disk space on that machine.
Downloading a transcript or generated image saves a file on your laptop.

```diagram
Browser                              Connected server
├── Current chat                     ├── Installed models and libraries
├── Saved conversations              ├── Catalog and configuration
├── Saved test results               ├── Loaded models and active requests
└── Interface preferences            └── Playground sessions and caches
```

Browser data does not automatically follow you to another browser, profile,
or server address. Server operations such as unloading a model, deleting
files, or revoking a signing key can affect other clients. See
[§13.12](#1312-state-persistence-and-restarts) before clearing data or restarting.

### 13.3 Authentication

In `open` mode the BUI opens without a login. In `management`, `authenticated`,
and `full-protected` modes, enter the browser administrator password and
choose **Sign in**. Use **Security → Token → Session** to check whether
authentication is disabled or you have an authenticated admin session.

The default session lasts 12 hours from login. Activity does not extend it.
If the session expires, sign in again. A long test sweep can be interrupted,
and signing back in or refreshing the page does not resume an unfinished run.
Changes to the session lifetime apply to new logins.

Choose **Sign out** in the sidebar to clear the browser session cookie.
Signing out does not revoke the underlying token or erase local chat history.
On a shared machine, manage saved conversations separately.

Protected browser login requires the embedded authentication provider.
For password setup, session duration, external authentication restrictions,
and HTTPS proxy settings, see [Chapter 12 §12.8](https://www.kronkai.com/manual#128-browser-authentication-and-sessions).

### 13.4 Apps

Use **Apps** to try a model or estimate memory before downloading it.
For chat and decisions, install models under **Kronk**. For speech input
to Translator use **Bucky**. For Image Generator use **Malina**.

#### 13.4.1 Chat

Select an installed chat model. Set a system prompt if you want instructions
to apply throughout the conversation. Adjust sampling for subsequent requests
without changing the model's saved defaults. Press Enter to send a message
or Shift+Enter for a new line. Use **Stop** to interrupt generation.

Attach images or audio when the model supports them. Once the BUI knows
the loaded model's input capabilities, it limits the available attachment
types. An available attachment control alone does not prove the model can
interpret a file. See [Chapter 11](https://www.kronkai.com/manual#chapter-11-multimodal-models)
for media requirements and [Chapter 10](https://www.kronkai.com/manual#chapter-10-request-parameters)
for sampling controls.

**Clear chat** starts a new conversation. Switching models also clears the
current conversation. What happens to the previous messages depends on the
**Chat History** switch:

| Behavior                                                             | ON (default) | OFF |
| -------------------------------------------------------------------- | ------------ | --- |
| Keep the current conversation in this browser across page reloads    | Yes          | Yes |
| Save a nonempty chat to history when clearing it or switching models | Yes          | No  |
| Keep previously saved conversations                                  | Yes          | Yes |

**Turning history off is not a private browsing mode.** Open the history
panel to restore a conversation or select saved entries to delete. Saved
history keeps attachment names and types, not the original media. Attach
the files again if a follow-up depends on their contents.

Browser history lets you revisit messages. The server's Incremental Message
Cache (IMC) reduces repeated prompt processing. Deleting a saved chat does
not clear the server cache, and a cache entry cannot restore a deleted chat.
See [Chapter 5](https://www.kronkai.com/manual#chapter-5-message-caching).

#### 13.4.2 Decision

Try a customer-support example with a decision model from the catalog. Select
a model that is already loaded or has been downloaded and validated. If the
model is missing or failed validation, pull it from **Kronk → Catalog → List**.

Edit the customer request and evaluate three fixed questions against the
same information: which team should handle it, how urgent it is, and whether
a person should review it. Compare the answers, probabilities, token usage,
and raw response. To define your own questions, see the
[Decisions API](https://www.kronkai.com/manual#98-decisions).

#### 13.4.3 VRAM Calculator

Estimate memory for a Hugging Face model before downloading all its files.
You can also open **VRAM Calculator** from an installed model or catalog entry.

1. Match the intended context window, sequence slots, and cache precision.
2. Select the devices, cache placement, layer and expert offload, and tensor split.
3. Compare the weights, KV cache or recurrent state, and compute buffers on
   each device with the memory available there.

For supported sparse models on Linux or macOS, turn on **KV Cache Offload**
to estimate temporary disk space. The mapped bytes also count toward host
RAM. In the playground, leave **Offload Directory** empty for the server's
default or enter an absolute path on the server. Loading the session checks
the directory and available space. See [File-backed KV cache](https://www.kronkai.com/manual#file-backed-kv-cache).

For example, increasing the context or the number of simultaneous requests
can increase cache memory while the model weights stay the same. For sliding
window attention (SWA), an explicit calculator choice takes precedence over
an installed model's `swa-full` setting. If neither specifies a value, the
runtime default applies. Leaving the control unset does not guarantee compact SWA.

The estimate neither reserves memory nor guarantees that the model will load.
Leave headroom and check **System → Running** after loading. See
[Chapter 3](https://www.kronkai.com/manual#chapter-3-model-configuration) for sizing guidance.

#### 13.4.4 Translator

Select an installed Bucky model, then record audio or upload a file. Leave
the source language on automatic detection or choose the language spoken.
An optional prompt can supply context such as names or specialized vocabulary.

| Goal                                       | What to choose                                                   |
| ------------------------------------------ | ---------------------------------------------------------------- |
| Transcribe speech in the original language | Leave **Translate to English** unchecked.                        |
| Translate non-English speech into English  | Choose a multilingual model and enable **Translate to English**. |

English-only models disable translation and restrict the source language to
English. After processing, inspect the timestamped segments or copy the text.
Download `.txt` for plain text, `.srt` for SubRip subtitles, or `.vtt` for
WebVTT subtitles. These are export choices for the result. See
[Chapter 18 §18.5](https://www.kronkai.com/manual#185-browser-ui).

#### 13.4.5 Image Generator

Select an installed Malina model and enter a prompt. The model determines
which generation modes and controls are available.

| Operation               | Input and result                                                                                                                     |
| ----------------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| Text-to-image           | Describe the image to generate from scratch.                                                                                         |
| Image-to-image          | Upload a PNG or JPEG and describe the transformation. Adjust strength where supported.                                               |
| Reference-image editing | Upload a reference and describe the edits. Mage-Flow Edit Turbo and Klein Base use this approach without a strength control. |

Mage-Flow Edit Turbo and MOSS Image Edit HQ select image mode automatically.
Mage-Flow Turbo and MiniT2I B/16 use text mode only. MiniT2I fixes the size
at 512×512. Adjust the negative prompt, output size,
steps, CFG scale, and seed as appropriate. Progress shows the stages and
sampling steps for the current request. **Cancel generation** asks the
server to stop; cancellation can take time. Check the dimensions and download
the finished PNG to your browser machine. See
[Chapter 19](https://www.kronkai.com/manual#chapter-19-malina-image-generation) for model limitations.

### 13.5 System

Use **Running** to check memory, **Slots** to investigate a request in
progress, **IMC Sessions** to inspect cache reuse, and **Info** to check
the server environment.

#### 13.5.1 Running

An installed model occupies disk space. It appears in **Running** when the
server starts loading it and can stay in memory after a request finishes.
Check the model's status, active streams, and expiration alongside the
resource budget for each device.

A reservation counts against the budget even while the model is loading.
During loading or unloading, the reservations and loaded model list can
temporarily differ. **Unload** is disabled while a model is loading or has
active streams. Unloading releases the model from memory and keeps the files
for the next request.

#### 13.5.2 Slots

A slot is idle when available for a request. An occupied slot can be
processing the prompt (prefill) or generating the answer. Check request age,
progress, and context usage to see which phase is taking time and how many
requests are active together.

**TTFT** measures time from the start of the model request to the first
sampled token, including preparation and queue time. **Prefill tok/s** counts
only uncached prompt tokens over the time from slot assignment to that first
token, including cache restores. **TPS** measures output tokens per second
after the first token, including reasoning. A dash means the measurement is
unavailable. TTFT and prefill appear at the first token, TPS at the second.

**Recent requests** shows the last 10 successful requests for each loaded
model, newest first, even when a request finishes between screen refreshes.
Compare **Total** with TTFT and both rates to spot slow steps in a tool loop.
The list includes all clients and slots, not just one conversation. Unloading
the model clears it.

Models on disk alone have no live slots. Embedding and reranking models
do not use generation slots, so they can appear in **Running** without
appearing here. See [Chapter 4](https://www.kronkai.com/manual#chapter-4-batch-processing).

#### 13.5.3 IMC Sessions

Filter by loaded model and choose the view that matches your question:

| Tab              | What to inspect                                                                                                                               |
| ---------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| Working Sessions | Compare the latest request's input and output with the retained messages and tokens. Check allocated memory, peak usage, media, and last use. |
| System Caches    | Check reusable system prompts, their token and memory costs, restore counts, active restores, and last use.                                   |

For example, a rising restore count shows repeated use of a system prompt.
Peak usage can exceed the current conversation size. Neither tab lists
conversations saved in your browser.

#### 13.5.4 Info

Check the server, host, devices, libraries, and model diagnostics. If a model
does not load as expected, confirm the server sees the intended device and
library installation before changing model settings.

### 13.6 Kronk

Use **Catalog** to find a model, **Models** to inspect installed files and
profiles, and **Libs** to manage the supporting libraries.

#### 13.6.1 Models

| Page under Kronk → Models | When to use it                                                                                                      |
| ------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| List                      | Inspect installed GGUF models and configuration profiles, check for updates, or remove files.                       |
| HF Pull                   | Choose a GGUF file from a Hugging Face repository. A source such as `owner/repo/file.gguf` selects that exact file. |
| KMS Pull                  | Copy a model from another Kronk Model Server to the connected server.                                               |

A configuration profile gives the same model files a different set of
settings. Selecting another profile does not require another copy of the
weights. Updating files through a profile affects the underlying model.

#### 13.6.2 Model Details and Updates

Select a model or profile to open **Summary**. Available tabs depend on the
model and whether its files are installed.

| Tab                 | What to look for                                                                                       |
| ------------------- | ------------------------------------------------------------------------------------------------------ |
| Summary             | Trained and configured context, architecture, capabilities, quantization, size, and sampling overview. |
| Model Card          | Model metadata and characteristics.                                                                    |
| Draft Model Card    | Details of a separate draft model when configured.                                                     |
| Model Configuration | Effective runtime settings, including configuration overrides.                                         |
| Sampling Parameters | Sampling defaults to compare with the model's recommendations.                                         |
| Template            | How the model expects chat messages to be formatted.                                                   |
| VRAM Calculator     | Estimated memory for the selected settings.                                                            |
| Update              | Upstream file changes, download progress, results, and cancellation.                                   |

**Unknown** means a fact is unavailable. **Not specified** means the model
did not provide a recommendation. Neither means a feature is unsupported.
Tool-calling and reasoning badges indicate likely capabilities. An MTP
declaration alone does not guarantee working speculative decoding. YaRN
shows the configured extension, not a tested maximum context.

The configuration display is read-only. To change persistent settings, edit
`~/.kronk/models/model_config.yaml` or your selected configuration file and
**restart the server**. Use [Testing](#1310-testing) for temporary experiments.

An ordinary pull reuses complete installed files without checking upstream.
Choose **Update → Check for Updates** to check the selected revision and
download changes. Unchanged files are reused and commit-pinned files stay
pinned. Unload and reload a running model to use updated files.

#### 13.6.3 Catalog

Open **Kronk → Catalog → List** to browse the personal catalog, normally
`~/.kronk/catalog/catalog.yaml`. Use **Refresh** to reread it. Search or
filter by capabilities, size, download status, and validation status.
Downloaded means the files are present. Validation reports whether they
passed integrity checks.

Select an entry to inspect its summary, files, template, and memory estimate.
Entries without installed files do not show effective configuration or
sampling defaults. Choose **Pull → Pull Model** to install the files.

**Check which page you are on before selecting Remove Model.** Both pages
use the same button label, but removing a catalog entry also deletes files.

| Action                                | What changes on the server                                               |
| ------------------------------------- | ------------------------------------------------------------------------ |
| System → Running → Unload             | Releases the loaded model. Keeps installed files and the catalog entry.  |
| Kronk → Models → List → Remove Model  | Deletes installed model files. Keeps the catalog entry for a later pull. |
| Kronk → Catalog → List → Remove Model | Deletes the catalog entry, its cached GGUF header, and downloaded files. |

See [Chapter 8](https://www.kronkai.com/manual#chapter-8-model-server) for catalog sources and updates.

#### 13.6.4 Libraries

Under the appropriate subsystem, choose **Libs → Manage**. Select the
operating system, architecture, and processor for the **server** and download
the bundle. You can also remove unused installations here.

| Subsystem | Library              | Default directory            | Select a bundle with    |
| --------- | -------------------- | ---------------------------- | ----------------------- |
| Kronk     | llama.cpp            | `~/.kronk/libraries/`        | `KRONK_LIB_PATH`        |
| Bucky     | whisper.cpp          | `~/.kronk/bucky-libraries/`  | `KRONK_BUCKY_LIB_PATH`  |
| Malina    | stable-diffusion.cpp | `~/.kronk/malina-libraries/` | `KRONK_MALINA_LIB_PATH` |

Downloading a library does not switch the running server to it. To select a
specific installation, set the corresponding variable to the bundle's folder
on the server and restart. See [Chapter 2 §2.4](https://www.kronkai.com/manual#24-libraries).

### 13.7 Bucky

Open **Bucky → Models → List** to download or remove Whisper models. Choose
a multilingual model if you need translation into English. Check **Bucky →
Libs → Manage** for compatible whisper.cpp libraries. Once both are available,
open **Apps → Translator** and select the model. See
[Chapter 18](https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription).

### 13.8 Malina

Open **Malina → Models → List** to browse image model bundles and check
which ones are installed. Choose **Pull** to download a bundle, **Cancel**
to stop a download, or **Remove** to delete an installed bundle. Check
**Malina → Libs → Manage** for compatible stable-diffusion.cpp libraries.
Open **Apps → Image Generator** to use the installed model. Installing a
library alone does not install an image model. See
[Chapter 19](https://www.kronkai.com/manual#chapter-19-malina-image-generation).

### 13.9 Security

Use **Security** to manage the connected server's credentials. In `open`
mode, anyone who can reach these tools can use them.

| Page under Security | Action                                                                                                |
| ------------------- | ----------------------------------------------------------------------------------------------------- |
| Key → List          | Inspect signing key IDs before rotating keys.                                                         |
| Key → Create        | Create a new signing key. Existing tokens remain valid.                                               |
| Key → Delete        | Invalidate all tokens and sessions signed by the selected key. The master key cannot be deleted here. |
| Token → Create      | Set a duration and issue a user or administrator token.                                               |
| Token → Session     | Check the browser's admin authentication status.                                                      |

For a user token, leave **Admin privileges** unchecked. For example, enable
`/v1/audio/speech`, select **Per Day**, and set **Max Requests** to `100`.
This grants speech synthesis separately from transcription and translation.
The BUI has no speech synthesis playground. Use the
[speech API](https://www.kronkai.com/manual#915-text-to-speech) to generate audio.

Only `full-protected` enforces user grants and quotas. Administrators bypass
both. A successful request from an admin session does not verify a user
token's permissions. See [Chapter 12](https://www.kronkai.com/manual#chapter-12-security-and-authentication)
for token checks and key rotation.

### 13.10 Testing

Choose the test that answers your question. Use **Accuracy** and **Efficiency**
to compare models, **Basic** for manual checks, and **Sampling** or
**Configuration** to compare settings across repeated runs.

#### 13.10.1 Accuracy

Compare a model's reproduction of known source functions with the original
source. Run an individual comparison, a batch, or a comparison across models.
The result measures reproduction on that material. It does not establish
general reasoning ability or factual accuracy.

#### 13.10.2 Efficiency

Use equivalent prompts and comparable server conditions across runs. Check
input and output token counts, prompt and generation throughput, time to first
token, and total elapsed time. Compare saved runs in **History**. A model that
generates more tokens per second can still take longer to start answering.

#### 13.10.3 Basic

1. Choose an installed model and inspect its runtime settings.
2. Adjust any settings you want to test and select **Load Model**.
3. Try a conversation, inspect the rendered prompt, or exercise tool calling.
4. Review the result and select **Unload Model** when finished.

For example, try **Prefill Batch Size While Generating** at `512` with
**Prefill Batch Size** at `2048` and more than one slot. While another slot
generates, smaller text prompt chunks can improve streaming responsiveness
at the cost of a longer wait for the new answer. Leave the field blank to
inherit the model setting. See [Chapter 3 §3.5](https://www.kronkai.com/manual#35-concurrency-and-batching).

#### 13.10.4 Sampling and Configuration

A sweep repeats a workload with different combinations of settings. Keep the
workload comparable so you can tell which changes helped.

| Tool          | What varies                                     | What to compare                                                   |
| ------------- | ----------------------------------------------- | ----------------------------------------------------------------- |
| Sampling      | How the model selects output tokens             | Which settings produce suitable answers for the workload.         |
| Configuration | Runtime settings used to load and run the model | Which settings meet the workload's quality and performance needs. |

#### 13.10.5 Playground Sessions and History

Basic, Sampling, and Configuration use server-side playground sessions.
Without overrides, a session can share a loaded model. Custom settings can
require a separate instance and additional memory. They apply only to the
test session and do not edit the server configuration file.

Closing the browser tab does not explicitly delete a session. Use **Unload
Model** when finished. Active requests can delay unloading, and another
session sharing the model can keep it loaded. Otherwise the normal server
eviction policy applies. Restarting the server ends active sessions.

Open **History** in Sampling or Configuration to review saved runs. Use
**Export** and **Import** to transfer results as JSON. Basic runs do not
produce sweep history. Restoring saved results does not resume a running test.

### 13.11 Documentation

**Docs** includes an offline snapshot for the installed Kronk release. If
the latest online documentation describes controls or options you cannot
find, check the bundled reference for your version.

| Page    | Use it for                                               |
| ------- | -------------------------------------------------------- |
| Manual  | User-facing behavior, configuration, and troubleshooting |
| SDK     | Programming interfaces and examples                      |
| CLI     | Commands, options, and usage                             |
| Web API | Inference and management endpoints and request formats   |

### 13.12 State, Persistence, and Restarts

**Refreshing the page, reloading a model, and restarting the server have
different effects.** Choose the action that matches what changed.

| Change                                  | When it takes effect                                         |
| --------------------------------------- | ------------------------------------------------------------ |
| Chat sampling controls                  | Subsequent chat requests                                     |
| Playground runtime settings             | Load a test session with the new settings.                   |
| Updated model files                     | Unload and reload the running model.                         |
| Persistent `model_config.yaml` settings | Restart the server. Reloading a model alone is insufficient. |
| Different library bundle                | Select the bundle path and restart the server.               |

| Data                                                    | Where it lives          | Survives a model server restart?                                    |
| ------------------------------------------------------- | ----------------------- | ------------------------------------------------------------------- |
| Current chat, saved history, and interface preferences  | Browser                 | Yes, while retained locally                                         |
| Saved sweep results                                     | Browser                 | Yes, while retained locally                                         |
| Installed models, libraries, catalog, and configuration | Server storage          | Yes, with the same persistent data directory and configuration file |
| Loaded models, generation slots, and in-memory caches   | Running server          | No                                                                  |
| Active playground sessions                              | Running server          | No                                                                  |
| Signing keys and quota counters                         | Authentication provider | Yes, with persistent storage and subject to quota resets            |

Clearing site data can erase local conversations, preferences, and test
history. It does not remove models or change server configuration. Export
any sweep results you want to keep before clearing browser data.

---

Next: [Chapter 14: Client Integration](https://www.kronkai.com/manual#chapter-14-client-integration)
