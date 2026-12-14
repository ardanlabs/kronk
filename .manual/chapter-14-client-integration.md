# Chapter 14: Client Integration

## Table of Contents

- [14.1 Connection Settings](#141-connection-settings)
- [14.2 OpenCode](#142-opencode)
- [14.3 Open WebUI](#143-open-webui)
- [14.4 Python OpenAI SDK](#144-python-openai-sdk)
- [14.5 curl and Other HTTP Clients](#145-curl-and-other-http-clients)
- [14.6 LangChain](#146-langchain)
- [14.7 Client and Model Compatibility](#147-client-and-model-compatibility)
- [14.8 Connection Troubleshooting](#148-connection-troubleshooting)

---

Kronk serves models through an OpenAI-compatible API. To connect a client,
choose an API address the client can reach, a credential, and an installed
model that supports the operation. Start with [model discovery](#1412-model-discovery-and-selection)
and [a direct chat request](#145-curl-and-other-http-clients) before adding
client-specific settings.

### 14.1 Connection Settings

#### 14.1.1 API Address and Credentials

For a client running on the same machine as Kronk, use these settings:

| Setting                    | Value                                                                                                                         |
| -------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| OpenAI-compatible base URL | `http://localhost:11435/v1`                                                                                                   |
| API key                    | A Kronk application token for protected inference. For public inference, use `kronk` if the client requires a nonempty value. |
| Model                      | An exact `id` from `GET /v1/models`                                                                                           |
| Operation                  | For example, Chat Completions for a conversational model                                                                      |

Clients that append `/chat/completions` need a base URL ending in `/v1`.
If a client asks for the complete endpoint instead, supply
`http://localhost:11435/v1/chat/completions`. Include `/v1` only once.

The server's authorization mode determines when an application needs a
token. The following assumes the authentication provider enforces token checks.

| Mode             | Model discovery | Inference                                                                    |
| ---------------- | --------------- | ---------------------------------------------------------------------------- |
| `open`           | Public          | Public                                                                       |
| `management`     | Public          | Public                                                                       |
| `authenticated`  | Valid token     | Valid token                                                                  |
| `full-protected` | Valid token     | User token with the operation's grant and available quota, or an admin token |

Give each application its own user token. Never use the master admin token
as a client API key. In an API key field, enter the token alone. For direct
HTTP requests, send `Authorization: Bearer <token>`. The shell examples use
`KRONK_TOKEN` for the application token. Leave it unset for public inference.

| Operation                     | User grant in `full-protected` |
| ----------------------------- | ------------------------------ |
| Model discovery               | No grant beyond authentication |
| Chat Completions              | `chat-completions`             |
| Responses                     | `responses`                    |
| Anthropic Messages            | `messages`                     |
| Embeddings                    | `embeddings`                   |
| Speech synthesis              | `speech`                       |
| Transcription and translation | `transcriptions`               |
| Image generation and editing  | `image-generations`            |

A client can use more than one endpoint. For example, a chat application
that also requests embeddings needs both grants. See
[Chapter 12 §12.4](https://www.kronkai.com/manual#124-endpoint-grants-and-rate-limits)
for all grants and quota rules.

#### 14.1.2 Model Discovery and Selection

On a public server, list the available IDs with:

```shell
curl --fail-with-body http://localhost:11435/v1/models
```

For protected discovery, set `KRONK_TOKEN` in your client shell and run:

```shell
curl --fail-with-body http://localhost:11435/v1/models \
  -H "Authorization: Bearer $KRONK_TOKEN"
```

Choose an `id` from the response's `data` array. A catalog listing alone
does not install a model. Configured profiles can appear as separate IDs
when their base model is installed. Keep the provider name, capitalization,
and any profile suffix exactly as returned.

**Discovery confirms availability, not inference permission or capability.**
A listed model might not support chat, and a token that lists models might
not have the chat grant. Models need not be in memory to appear in the list.
The first request can take longer while Kronk loads the model. Check
**System → Running** in the BUI to see which models are resident.

#### 14.1.3 Host and Container Networking

Choose the address from the perspective of the process sending requests.
For a web application, that can be its server rather than your browser.

| Client location    | Kronk location                                   | Example API base URL                   |
| ------------------ | ------------------------------------------------ | -------------------------------------- |
| Native application | Same host                                        | `http://localhost:11435/v1`            |
| Container          | Native host with a reachable listener            | `http://host.docker.internal:11435/v1` |
| Container          | Service named `kronk` on the same Docker network | `http://kronk:11435/v1`                |
| Remote machine     | Behind an HTTPS reverse proxy                    | `https://kronk.example.com/v1`         |

Inside a container, `localhost` refers to that container. Resolving
`host.docker.internal` does not guarantee access to a server listening only
on `127.0.0.1`, especially on Linux. Use a private shared network or a
listener reachable only by intended clients. Before allowing remote access,
review [Chapter 8](https://www.kronkai.com/manual#chapter-8-model-server) and
[Chapter 12 §12.9](https://www.kronkai.com/manual#129-production-hardening).

### 14.2 OpenCode

#### 14.2.1 Choosing a Launch Mode

Use `kronk launch opencode` to try one model without replacing your OpenCode
settings. Install the repository's OpenCode v2 bundle to work in your own
project with reusable settings. Both workflows need a running Kronk server
and installed models.

| Behavior              | Isolated launch                                              | Persistent bundle                                       |
| --------------------- | ------------------------------------------------------------ | ------------------------------------------------------- |
| Kronk source checkout | Unnecessary                                                  | Required for the Make target                            |
| Workspace             | Temporary directory                                          | Your working directory                                  |
| OpenCode settings     | Temporary, independent of existing user and project settings | Installed user settings and applicable project settings |
| Kronk models          | Only the requested model                                     | Models registered in the provider configuration         |
| Conversation titles   | Selected model                                               | Separately configured title model                       |
| Session data          | Removed on normal exit                                       | Managed by OpenCode                                     |
| Kronk MCP             | Not connected                                                | Configured by default                                   |
| Local gopls MCP       | Configured                                                   | Configured                                              |
| Inference credential  | `KRONK_TOKEN` when set                                       | Provider credential                                     |

**Temporary settings do not provide a security sandbox.** OpenCode can still
use tools and access resources permitted to it. Save any work you want to
keep outside the temporary workspace before exiting.

#### 14.2.2 Launching an Isolated Session

In the first terminal, install a coding model and start Kronk in the foreground:

```shell
kronk model pull mradermacher/Qwopus3.5-4B-Coder.Q8_0 --local
kronk server start
```

Leave that terminal running. In a second terminal, verify that the exact ID
appears in [model discovery](#1412-model-discovery-and-selection), then launch:

```shell
kronk launch opencode mradermacher/Qwopus3.5-4B-Coder.Q8_0
```

The launcher checks the server and model before opening OpenCode. It does
not start the server, download missing models, or resolve a short name that
is absent from the list. Do not prepend `kronk/` to the discovered ID. For
protected inference, export `KRONK_TOKEN` in the launch terminal first.

The default launch address is `localhost:11435`. Unlike an OpenAI base URL,
`--host` requires an explicit port and accepts no API path. Without a scheme
it uses HTTP. For an HTTPS proxy listening on port 443, use:

```shell
kronk launch opencode mradermacher/Qwopus3.5-4B-Coder.Q8_0 \
  --host https://kronk.example.com:443
```

Kronk prints the temporary location. In an interactive terminal, press Enter
when prompted. The screen can briefly appear blank while OpenCode starts.
Arguments after `--` go to OpenCode, for example:

```shell
kronk launch opencode mradermacher/Qwopus3.5-4B-Coder.Q8_0 -- --help
```

On normal exit Kronk removes the temporary environment. The server and its
installed models remain available to other clients.

#### 14.2.3 Installing and Removing OpenCode

If OpenCode is missing, an interactive launch shows the installation command
and asks for confirmation. A noninteractive launch reports the required
steps instead. To install manually on macOS or Linux, use curl and Bash:

```shell
curl -fsSL https://opencode.ai/install | bash
```

On Windows, use npm:

```shell
npm install -g opencode-ai@latest
```

Verify installation with `opencode --version`. See the
[OpenCode download page](https://opencode.ai/download) for alternatives.
To uninstall OpenCode itself, review the proposed removals and confirm only
if you want to proceed:

```shell
kronk launch opencode uninstall
```

You do not need to uninstall OpenCode to clean up a temporary session.

#### 14.2.4 Installing the Persistent Configuration

**Back up your existing OpenCode configuration first.** Every run replaces
`opencode.jsonc`, `tui.jsonc`, `auth.json`, `AGENTS.md`, and the entire
`skills/` directory under `~/.config/opencode/`. This includes any credentials
and customizations you saved there. To preserve an existing setup, merge the
desired settings manually instead.

From a Kronk source checkout, install the bundle with:

```shell
make agents-default-opencode
```

The bundle sets the Kronk provider URL to `http://127.0.0.1:11435/v1` and
includes model registrations, agent instructions, terminal preferences,
MCP connections, and the `kronk-mcp` and `use-modern-go` skills. It does not
install OpenCode, `gopls`, or the models. Install `gopls` separately if you
use the configured Go tools.

Check both model roles before running `opencode` in your project:

| Role                                       | Shipped OpenCode selection                     |
| ------------------------------------------ | ---------------------------------------------- |
| Coding (`model`)                           | `kronk/unsloth/Qwen4-35B-A3B-UD-Q8_K_XL/AGENT` |
| Conversation titles (`agents.title.model`) | `kronk/ornith-ai/Ornith-1.5-9B-Q4_K_M/AGENT`   |

If only the coding model is available, chat can work while title generation
fails. You can point both roles at the same model as shown below.

#### 14.2.5 Configuring and Changing Models

`/AGENT` is a profile name used by the bundle. OpenCode can also use a
discovered base model directly. A profile reuses the base model's files
with different server settings.

| Where the name appears                           | Example                                            |
| ------------------------------------------------ | -------------------------------------------------- |
| Installed base model                             | `mradermacher/Qwopus3.5-4B-Coder.Q8_0`             |
| Kronk profile and OpenCode provider model ID     | `mradermacher/Qwopus3.5-4B-Coder.Q8_0/AGENT`       |
| OpenCode selection including the provider prefix | `kronk/mradermacher/Qwopus3.5-4B-Coder.Q8_0/AGENT` |

To use this profile, install the base model from §14.2.2. Merge the entry
under `models` in the server's active configuration file. The default is
`~/.kronk/models/model_config.yaml`. The development target `make kronk-server`
uses `zarf/kms/model_config.yaml`, which already includes this profile.

```yaml
version: 2
models:
  mradermacher/Qwopus3.5-4B-Coder.Q8_0/AGENT:
    context-window: 65536
    sampling-parameters:
      max_tokens: 8192
      temperature: 1
      top_k: 20
      top_p: 0.95
```

Restart Kronk after editing the file. Confirm the profile appears in
`GET /v1/models`. In `~/.config/opencode/opencode.jsonc`, merge these
settings into the existing OpenCode v2 configuration. Keep the other models,
permissions, MCP servers, and preferences you want to use.

```json
{
  "model": "kronk/mradermacher/Qwopus3.5-4B-Coder.Q8_0/AGENT",
  "providers": {
    "kronk": {
      "package": "@opencode/ai/providers/openai-compatible",
      "name": "Kronk (local)",
      "settings": { "baseURL": "http://127.0.0.1:11435/v1" },
      "models": {
        "mradermacher/Qwopus3.5-4B-Coder.Q8_0/AGENT": {
          "name": "Qwopus3.5 4B-Coder Q8_0",
          "capabilities": {
            "tools": true,
            "input": ["text", "image"],
            "output": ["text"]
          },
          "limit": { "context": 65536, "output": 8192 }
        }
      }
    }
  },
  "agents": {
    "title": {
      "model": "kronk/mradermacher/Qwopus3.5-4B-Coder.Q8_0/AGENT",
      "disabled": false
    }
  }
}
```

For another model, use its discovered ID under `providers.kronk.models`,
match its capabilities and limits, then select it with the `kronk/` prefix.
Restart OpenCode to use the edited configuration.

Client limits do not expand the server context. In this example, reserving
8,192 tokens for output leaves at most 57,344 for the formatted input,
including tools, prior messages, and tool results. Larger contexts and more
concurrent sequences can require more memory. See
[Chapter 3](https://www.kronkai.com/manual#chapter-3-model-configuration) and
[Chapter 4](https://www.kronkai.com/manual#chapter-4-batch-processing).

#### 14.2.6 Authentication and MCP Services

The bundle's `~/.config/opencode/auth.json` uses `kronk` as a placeholder
API key. For protected inference, replace the `key` under `kronk` with a
user token that permits the operations OpenCode calls. Protect that file
and keep credentials out of source control.

| Connection | Default destination         | Access requirement                                             |
| ---------- | --------------------------- | -------------------------------------------------------------- |
| Inference  | `http://127.0.0.1:11435/v1` | Application token when inference is protected                  |
| Kronk MCP  | `http://localhost:9000/mcp` | Separate admin bearer token when MCP authentication is enabled |
| gopls MCP  | Local `gopls mcp` command   | The executable must be available to OpenCode                   |

Changing `providers.kronk.settings.baseURL` does not change the MCP address.
Configure MCP separately under `mcp.servers` in the persistent bundle. An
inference grant does not authorize protected MCP calls. If you do not want
to give the client admin access, leave protected Kronk MCP disconnected.
The `web_search` tool also needs a Brave Search API key on the MCP server;
`fuzzy_edit` does not. See [Chapter 16](https://www.kronkai.com/manual#chapter-16-mcp-service).

### 14.3 Open WebUI

Open WebUI manages its own users, settings, and conversations. Kronk handles
model discovery and inference. Open WebUI history is independent of Kronk's
browser history and server-side message caching.

#### 14.3.1 Connecting to a Native Server

When both applications run directly on the same host, configure an OpenAI
connection in Open WebUI with URL `http://localhost:11435/v1` and the API
key from [§14.1.1](#1411-api-address-and-credentials). Select a discovered
chat model and send a short message. If discovery works but chat fails,
check the `chat-completions` grant and the model's capabilities.

#### 14.3.2 Running Open WebUI in Docker

The repository's `openwebui` service is intended for local use. It disables
Open WebUI login, enables offline mode, and stores application data under
`zarf/docker/openwebui/`. Anyone who can access this interface can use its
configured inference connection. Keep it on a trusted machine. Kronk's own
authentication policy still applies.

**The supplied port mapping does not match the pinned image.** `make owu-up`
publishes host port `8081` to container port `11435`, but Open WebUI v0.11.1
listens on `8080`. Port `11435` is Kronk's API port. Use the one-off command
below instead of `make owu-up` to publish the correct port on loopback
without editing the Compose file.

From the repository root, pull the image first. The service does not
automatically pull a missing image:

```shell
docker pull ghcr.io/open-webui/open-webui:v0.11.1
```

For native Kronk, the container uses `http://host.docker.internal:11435/v1`
by default. Check [host reachability](#1413-host-and-container-networking)
first. For containerized Kronk, set the address in §14.3.3 before continuing.
Use an application token for protected inference. For public inference, leave
`KRONK_TOKEN` unset so the example uses a placeholder.

```shell
OPENAI_API_KEY="${KRONK_TOKEN:-kronk}" docker compose -f zarf/docker/compose.yaml \
  run --rm --publish 127.0.0.1:8081:8080 --env OPENAI_API_KEY openwebui
```

Leave the command running. Open `http://localhost:8081/` or run
`make owu-browse` in another terminal. Stop the foreground container with
Ctrl+C. Removing this container leaves the mounted application data in place.
`make owu-down` applies to the regular `make owu-up` workflow.

#### 14.3.3 Connecting to a Containerized Server

If Kronk runs in the repository's [container setup](https://www.kronkai.com/manual#23-container-quick-start),
both services use the `kronk-net` network. In the terminal that will start
Open WebUI, set the service address before running the command in §14.3.2:

```shell
export KRONK_OWU_API_URL=http://kronk:11435/v1
```

The browser still connects to `http://localhost:8081/`. Only the address
Open WebUI uses to reach Kronk changes. To return to the native host default,
stop Open WebUI, run `unset KRONK_OWU_API_URL`, and start it again.

### 14.4 Python OpenAI SDK

Install the [OpenAI Python SDK](https://github.com/openai/openai-python):

```shell
pip install openai
```

Use the [connection settings](#141-connection-settings) for the SDK's base
URL, API key, and model. Choose Chat Completions for the examples in this
chapter. `KRONK_TOKEN` is the shell variable used here; supply its value to
the client as the API key rather than assuming the SDK reads it automatically.

Without streaming, the client receives one completed response. With
streaming, it receives incremental results. Visible text, reasoning, tool
calls, and optional usage totals can arrive separately. A chunk with no
visible text does not necessarily mean the answer has finished. Check for
errors even after the stream starts.

For tool calls, the application decides whether to execute the requested
tool and sends the result back with the conversation. See
[Chapter 9 §9.3](https://www.kronkai.com/manual#93-chat-completions-and-tool-calls)
for the message and response formats.

### 14.5 curl and Other HTTP Clients

First [list the available models](#1412-model-discovery-and-selection).
Replace `<chat-model-id>` in both requests with the same discovered chat
model ID. These examples use a placeholder key if `KRONK_TOKEN` is unset.
For public inference you can also omit the authorization header.

#### Request one completed answer

```shell
curl --fail-with-body http://localhost:11435/v1/chat/completions \
  -H "Authorization: Bearer ${KRONK_TOKEN:-kronk}" \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "<chat-model-id>",
    "messages": [{"role": "user", "content": "Hello"}],
    "stream": false
  }'
```

Expect one JSON response. Read the answer from `choices[0].message.content`
and check `choices[0].finish_reason` for a normal stop, an output limit,
or a tool call.

#### Receive the answer incrementally

```shell
curl --fail-with-body -N http://localhost:11435/v1/chat/completions \
  -H "Authorization: Bearer ${KRONK_TOKEN:-kronk}" \
  -H 'Content-Type: application/json' \
  -d '{
    "model": "<chat-model-id>",
    "messages": [{"role": "user", "content": "Hello"}],
    "stream": true
  }'
```

`-N` disables curl's output buffering. Expect Server-Sent Events with
`data:` lines. Visible answer fragments appear in `choices[0].delta.content`.
If you request usage with `stream_options.include_usage`, the final usage
chunk has an empty `choices` array.

`data: [DONE]` marks the end of a Chat Completions stream. An error can
precede it, so check for error records as well as the finish reason.
`--fail-with-body` reports HTTP failures but does not detect errors inside
a stream that started successfully.

### 14.6 LangChain

Install the [LangChain OpenAI integration](https://docs.langchain.com/oss/python/integrations/chat/openai):

```shell
pip install langchain-openai
```

Select an OpenAI-compatible chat integration. Set the Kronk `/v1` base URL,
application API key, and discovered chat model ID. Ensure the operation the
integration selects matches the token's grants. Chat Completions and Responses
use separate grants in `full-protected` mode.

Choose how your application receives the answer. A client can receive a
stream from Kronk, assemble it, and display only the completed message.
To show text as it arrives, consume incremental results in the application.
Keep the conversation history your workload needs and enable tools only
when both the client and the model support them.

### 14.7 Client and Model Compatibility

An OpenAI-compatible connection does not guarantee every platform feature.
Check the [supported endpoints](https://www.kronkai.com/manual#92-endpoint-overview)
and the capabilities of the selected model.

| Feature              | Requirements                                                                                                                                      |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------- |
| Text chat            | A chat-capable model and an endpoint the client supports                                                                                          |
| Streaming            | A streaming endpoint and a client that consumes events. If you use a proxy, it must forward events promptly.                                      |
| Tool calling         | A compatible model and request format, plus a client that handles tool calls and results                                                          |
| Reasoning display    | A model that returns reasoning and a client that displays it separately from answer text                                                          |
| Image or audio input | A compatible model and projector, plus the correct [media format](https://www.kronkai.com/manual#112-supported-inputs) for the endpoint           |
| Structured output    | A supported request format and compatible generation constraints. See [Chapter 10](https://www.kronkai.com/manual#chapter-10-request-parameters). |
| Embeddings           | An embedding model and access to the embeddings endpoint                                                                                          |
| Context size         | The server's effective context window and any smaller limits the client imposes                                                                   |

For Chat Completions, send the required conversation on every turn,
including prior assistant replies, tool calls, results, and media. Kronk
enables Incremental Message Caching by default for ordinary generation
models. Reusing a matching prefix can shorten the wait for the next answer,
but the cache cannot supply omitted history. See [Chapter 5](https://www.kronkai.com/manual#chapter-5-message-caching).

### 14.8 Connection Troubleshooting

Test discovery and a direct chat request from the same network as the
client. If both work, compare the client's URL, credential, model ID, and
operation with the successful requests. If only streaming fails, compare
the two examples in [§14.5](#145-curl-and-other-http-clients).

| Symptom                                     | What to check                                                                                                             |
| ------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------- |
| Connection refused                          | Verify the server is running and listening on an address and port reachable by the client.                                |
| No models listed                            | Check `/v1/models`, the credential, and whether models are installed rather than only listed in the catalog.              |
| Model not found or OpenCode launch rejected | Copy the exact discovered ID, including the profile suffix. Use the `kronk/` prefix only for OpenCode provider selection. |
| OpenCode chat works but titles fail         | Check `agents.title.model` against the registered and installed models.                                                   |
| OpenCode tools missing                      | Check the launch mode, MCP address, separate MCP credentials, and local `gopls` installation.                             |
| Open WebUI does not open                    | Check the host publication to container port `8080` in [§14.3.2](#1432-running-open-webui-in-docker).                     |
| Open WebUI opens but cannot reach Kronk     | Check the API URL from inside the container, host listener, and shared Docker network.                                    |
| `401 Unauthorized`                          | Check for a missing, expired, or invalid token. A placeholder cannot authorize protected requests.                        |
| `403 Forbidden`                             | Check the grant for the actual endpoint or whether the operation requires admin privileges.                               |
| `429 Too Many Requests`                     | Check the response for an exhausted quota or server capacity limit before retrying.                                       |
| Slow first request                          | Check whether the model is loading and whether the server has available resources.                                        |
| All text appears at once                    | Check client consumption and proxy buffering. Compare direct streaming with `curl -N`.                                    |
| Reasoning but little visible text           | Check the client's reasoning display and whether the output budget was exhausted before the answer.                       |
| Context overflow                            | Reduce history, tool results, or requested output. Compare client limits with the active server configuration.            |

---

Next: [Chapter 15: Observability](https://www.kronkai.com/manual#chapter-15-observability)
