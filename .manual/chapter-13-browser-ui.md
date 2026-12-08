# Chapter 13: Browser UI (BUI)

## Table of Contents

- [13.1 Accessing the BUI](#131-accessing-the-bui)
- [13.2 Capabilities](#132-capabilities)
  - [Apps](#apps)
  - [System](#system)
  - [Kronk](#kronk)
  - [Bucky](#bucky)
  - [Security](#security)
  - [Testing](#testing)
  - [Docs](#docs)
- [13.3 Authentication](#133-authentication)
- [13.4 Operational Notes](#134-operational-notes)

---

Kronk includes a Browser UI (BUI) for managing a local server and trying
models interactively. It is bundled in the `kronk` binary, served from the
same port as the Web API, and uses the server's `/v1` endpoints for server
operations. Chat history and some preferences are stored locally in the
browser; they do not automatically follow you to another browser or machine.

This chapter describes the main areas of the BUI without cataloging every
control. The CLI remains useful for scripting and headless administration;
the BUI is not intended to duplicate every CLI command.

### 13.1 Accessing the BUI

The BUI is enabled by default. Start the server and open:

```
http://localhost:11435/admin/
```

The address comes from `KRONK_WEB_API_HOST`, whose default is
`127.0.0.1:11435`. The server root and `/admin` redirect to `/admin/` while
the BUI is enabled.

For a headless deployment, disable it with either form:

```shell
export KRONK_WEB_ADMIN_ENABLED=false
kronk server start
```

```shell
kronk server start --web-admin-enabled=false
```

### 13.2 Capabilities

The sidebar groups related operations by subsystem.

#### Apps

- **Chat** provides multi-turn conversations, model selection, system prompts,
  chat history, and sampling controls.
- **Decision** runs a customer-support example against a decision model from
  the catalog. The model selector shows download readiness and disables
  evaluation until the selected model is downloaded and validated. Edit the
  shared customer state, inspect the fixed choice, score, and Noul questions,
  then review typed answers, probability distributions, token usage, and the
  raw `/v1/decide` response.
- **VRAM Calculator** estimates model memory requirements from a HuggingFace
  model without downloading the entire model. A calculator is also available
  in local model and catalog details. Set the intended context, sequence slots,
  KV precision and placement, layer/expert offload, devices, and tensor split
  before comparing the result with available memory. Estimates do not reserve
  memory or guarantee that a model will load.
- **Translator** records or uploads audio for transcription through Bucky.
  You can select a whisper model, language, and response format and inspect
  timestamped segments. See
  [Chapter 18 §18.5](https://www.kronkai.com/manual#185-browser-ui).
- **Image Generator** creates an image from a text prompt or transforms an
  uploaded PNG or JPEG with an installed Malina model. Generation settings
  include negative prompt, output size, steps, CFG scale, seed, and
  image-to-image strength. The result includes a download action and image
  dimensions. Request-local progress shows workflow stages and sampling progress;
  Cancel generation requests cooperative cancellation. MOSS supports image mode
  only; Qwen Image 2.1 and Klein Base use reference-image editing without a
  strength control. See
  [Chapter 19](https://www.kronkai.com/manual#chapter-19-malina-image-generation).

#### System

- **Info** reports server, host, device, library, and model diagnostics.
- **Running** shows models that are loading or resident in the pool, along
  with the current resource budget. Models can also be unloaded here.
- **Slots** shows live generation slots, request age, prefill/generation status,
  and progress for diagnosing concurrent workloads. Embedding and reranking
  models do not have generation slots and are omitted.
- **IMC Sessions** has separate tabs for bounded working sessions and
  model-owned, reusable System prompt caches.

#### Kronk

- **Models** lists local GGUF models and their metadata, effective
  configuration, sampling defaults, chat templates, and estimated VRAM.
  Select an installed model and open **Update → Check for Updates** to check
  its selected upstream revision and download changed files. The tab shows file
  details, download progress, results, and cancellation. Configuration profiles
  update their underlying model files. Unchanged files are reused; commit-pinned
  files remain pinned. Unload and reload a running model to use updated files.
  Ordinary pulls reuse complete installed files without checking upstream;
  updating is an explicit action.
  Models can be pulled from HuggingFace, copied from another Kronk Model
  Server (KMS), or removed. Persistent configuration is read from
  `~/.kronk/models/model_config.yaml`; configuration details are read-only. A pull
  source that includes `owner/repo/file.gguf` pins that exact Hugging Face
  repository and file; a repository-only source opens its GGUF file list for
  selection.
- **Catalog** browses the personal catalog at
  `~/.kronk/catalog/catalog.yaml`. You can refresh its on-disk state, inspect
  entries, pull their files, and remove entries. See Chapter 8 for how the
  catalog is populated and resolved.
- **Libs** downloads and removes llama.cpp bundles for supported operating
  system, architecture, and processor combinations. Bundles are stored below
  `~/.kronk/libraries/`.

Selecting a model, configuration profile, or catalog entry opens **Summary**
before **Model Card**. It brings together trained and configured context,
Dense/MoE parameter activation, independent sequence processing (such as
Hybrid), media capabilities, MTP source and speculation mode, parameter count,
layer count, quantization, file size, and core sampling values. Sampling compares GGUF
recommendations with effective defaults, including configuration overrides and
Kronk baselines. Missing recommendations are **Not specified**; unavailable
facts are **Unknown**, not an assertion that a feature is unsupported.

MTP sources are declarations, not proof that usable head weights and runtime
support are present.
Undownloaded catalog entries do not report effective configuration or sampling
defaults. YaRN shows configured extension rather than an inferred maximum.
Tool-calling and reasoning badges use Kronk's chat-template-based capability
classification, not a guarantee of model-specific behavior. Existing detail tabs
remain available.

#### Bucky

Bucky has separate pages for downloading and removing whisper models and
managing whisper.cpp library bundles under `~/.kronk/bucky-libraries/`.
See [Chapter 18](https://www.kronkai.com/manual#chapter-18-bucky-audio-transcription) for installation and transcription
details.

#### Security

Security pages list, create, and delete signing keys and create user tokens.
Token controls include duration, endpoint grants, and rate limits. The
**Session** page reports whether browser administration authentication is
enabled and whether the browser has an authenticated admin session.

In **Security → Create Token**, `/v1/audio/speech` grants text-to-speech
access separately from transcription/translation. Enable it and choose
**Unlimited**, **Per Day**, **Per Month**, or **Per Year**; finite windows also
require **Max Requests**. Leaving it unchecked omits the speech grant.
Endpoint grants and quotas are enforced in `full-protected` mode, not merely
by enabling a browser admin session. See
[§9.15](https://www.kronkai.com/manual#915-text-to-speech) for speech requests;
there is no BUI speech-generation playground.

These tools remain available in open mode. This lets you prepare keys and
tokens before enabling authentication, but anyone who can reach an open
server can also use its management APIs. See Chapter 12 before exposing the
server beyond a trusted machine or network.

#### Testing

Testing provides several model evaluation workflows:

- **Accuracy** compares a model's reproduction of source functions with the
  actual source, individually, in batches, or across models.
- **Efficiency** compares generation throughput across selected models.
- **Basic** exercises chat, prompt rendering, and tool calling against a
  model loaded with a chosen runtime configuration.
- **Sampling** runs automated sampling-parameter sweeps.
- **Configuration** runs automated runtime-configuration sweeps.

The Basic, Sampling, and Configuration tools create server-side playground
sessions. Their configuration applies to that test session; it does not edit
the persistent model configuration file.

In the playground's setup, **Prefill Batch Size While Generating** optionally
limits text prefill and text-only IMC preparation chunks while another slot
generates. Leave it blank to inherit the model's setting (which follows
**Prefill Batch Size** when not configured). For example, use `512` alongside
a `2048` prefill size to experiment with streaming responsiveness versus time
to first token. It does not resize logical or physical native batches. See
[Chapter 3 §3.5](https://www.kronkai.com/manual#35-concurrency-and-batching)
for its constraints and limitations.

The VRAM calculator's SWA control follows runtime precedence. An explicit
calculator value wins; for an installed model, its `swa-full` model setting is
next; otherwise the calculator uses the llama.cpp default shipped with the
Kronk release. Leaving the control unset therefore does not mean compact SWA.
The result separates model weights, KV or recurrent state, compute buffers, and
CPU/GPU placement. It is an estimate rather than a reservation guarantee, so
retain operating headroom and use the same settings that will load the model.

#### Docs

The binary includes an offline documentation snapshot built with that Kronk
release:

- **Manual** — this manual, with chapter navigation
- **SDK** — SDK and model API references with examples
- **CLI** — command reference
- **Web API** — inference and management endpoint reference

### 13.3 Authentication

By default, the BUI and management APIs do not require a login. To protect
browser administration, select a mode that protects management and configure
the SHA-256 digest of the password:

```shell
export KRONK_AUTHORIZATION_MODE=management
export KRONK_WEB_ADMIN_PASSWORD_SHA_256="$(printf '%s' 'choose-a-password' | shasum -a 256 | awk '{print $1}')"
kronk server start
```

Login creates a 12-hour admin token in an HttpOnly, SameSite cookie by default. The
browser cannot read the token, and the server uses it to authenticate the
BUI's same-origin `/v1` requests. Sign out from the sidebar to end the browser
session.

Behind a trusted reverse proxy, preserve the public Host and set or overwrite
`X-Forwarded-Proto` to reflect HTTPS. Login and unsafe cookie-authenticated
requests require a matching Origin host. Keep the backend private so clients
cannot bypass the proxy or spoof its forwarding headers. Signing out clears
the browser cookie; it does not revoke the token itself.

Set `kms.web.admin.session-duration` in `model_config.yaml`,
`KRONK_WEB_ADMIN_SESSION_DURATION`, or the server start flag
`--web-admin-session-duration` to override the lifetime (for example, `24h`).
The duration must be at least one second and applies to both the token and cookie.
It is an absolute lifetime from login, not an inactivity timeout; activity does
not renew it. Changes apply to new logins, not existing sessions. A longer lifetime
reduces interruptions during test sweeps but does not preserve an unfinished run
across a page refresh or session expiry.

Chapter 12 explains the `open`, `management`, `authenticated`, and
`full-protected` modes, including TLS and reverse proxy considerations.

### 13.4 Operational Notes

- Downloading a library bundle does not switch the libraries used by the
  running process. Set `KRONK_LIB_PATH` or `KRONK_BUCKY_LIB_PATH` to the
  selected bundle and restart the server.
- Model details display the effective configuration but do not persist model
  overrides. Catalog details display catalog metadata, files, templates, and
  VRAM estimates; Summary also displays resolved defaults for downloaded models.
  Playground settings, including load mode, apply only to that test session. Edit
  `~/.kronk/models/model_config.yaml` and reload the model when changing
  persistent configuration; see Chapter 3.
- Closing a browser tab does not explicitly delete its playground session.
  Use **Unload Model** when finished. Otherwise, the model remains subject to
  the server pool's normal eviction policy and is removed on server restart.

---

_Next: [Chapter 14: Client Integration](https://www.kronkai.com/manual#chapter-14-client-integration)_
