# Chapter 16: MCP Service

## Table of Contents

- [16.1 Service Modes and Security](#161-service-modes-and-security)
- [16.2 Prerequisites](#162-prerequisites)
- [16.3 Configuration](#163-configuration)
  - [16.3.1 Embedded MCP](#1631-embedded-mcp)
  - [16.3.2 Standalone MCP](#1632-standalone-mcp)
  - [16.3.3 Authentication and Transport Security](#1633-authentication-and-transport-security)
- [16.4 Available Tools](#164-available-tools)
  - [16.4.1 Web Search](#1641-web-search)
  - [16.4.2 Fuzzy Edit](#1642-fuzzy-edit)
- [16.5 Client Configuration](#165-client-configuration)
  - [16.5.1 OpenCode](#1651-opencode)
- [16.6 Testing with curl](#166-testing-with-curl)
  - [16.6.1 Initialize a Session](#1661-initialize-a-session)
  - [16.6.2 Complete Initialization](#1662-complete-initialization)
  - [16.6.3 Discover Tools](#1663-discover-tools)
  - [16.6.4 Call a Tool](#1664-call-a-tool)
  - [16.6.5 Close a Session](#1665-close-a-session)
- [16.7 Troubleshooting](#167-troubleshooting)

---

Kronk includes a [Model Context Protocol (MCP)](https://modelcontextprotocol.io/)
service with two tools:

- `web_search` searches the web through the
  [Brave Search API](https://brave.com/search/api/).
- `fuzzy_edit` replaces a uniquely matching block of text in a file on the MCP server.

MCP clients discover and invoke these tools through Streamable HTTP. The
repository includes a ready-to-use OpenCode configuration, described in
Chapter 14.

### 16.1 Service Modes and Security

MCP works independently of inference. Neither tool requires a loaded model.

```text
MCP client ── Streamable HTTP ──▶ /mcp (embedded or standalone)
                                  ├── web_search ──▶ Brave Search
                                  └── fuzzy_edit ──▶ Server filesystem
```

The service can run in either of these modes:

- **Embedded (default):** `kronk server start` listens on
  `localhost:9000` when `KRONK_MCP_ENABLED` is true and
  `KRONK_MCP_HOST` is empty.
- **Standalone:** `make mcp-server` runs the MCP service without the model
  server. It listens on `localhost:9000` and starts a debug server on
  `localhost:9010` by default.

The embedded address is fixed. If another service already occupies that address,
the model server can fail to start. Disable embedded MCP before starting both
services on the same host, or choose a different standalone address.

**Anyone with MCP access can request file edits.** Kronk does not restrict
edits to a project directory. Run the service with only the permissions it
needs. In a container, paths must exist inside that container, including any
mounted directories. Keep MCP and debug endpoints bound to loopback by
default. MCP bearer authentication can be enabled as described below, but it
does not provide TLS or protect the separate debug endpoint. If remote access
is required, also use TLS, firewall the listeners, and keep debug endpoints
private.

A restart invalidates existing sessions. If a request with an old session ID
returns HTTP 404, initialize again without that ID. Reconnect manually if
your client does not do this automatically.

### 16.2 Prerequisites

| Requirement | `web_search` | `fuzzy_edit` |
| ----------- | ------------ | ------------ |
| Running MCP service | Yes | Yes |
| Loaded model | No | No |
| Internet access and a [Brave Search API key](https://brave.com/search/api/) on the server | Yes | No |
| Access to the target file | None | Read and write |
| Admin bearer token | If MCP authentication is enabled | If MCP authentication is enabled |

Discovery lists both tools even without a Brave key. A successful listing
confirms connectivity, not that a search or an edit will succeed.
Kronk logs search queries and file paths. Brave receives the query and search
filters. Keep sensitive information out of queries and restrict access to logs.

### 16.3 Configuration

#### 16.3.1 Embedded MCP

Use `kronk server start` flags, environment variables or the corresponding
keys under `kms.mcp` in the server configuration.

| Flag | Variable | YAML key | Default |
| ---- | -------- | -------- | ------- |
| `--mcp-enabled` | `KRONK_MCP_ENABLED` | `enabled` | `true` |
| `--mcp-auth-enabled` | `KRONK_MCP_AUTH_ENABLED` | `auth-enabled` | `false` |
| `--mcp-brave-api-key` | `KRONK_MCP_BRAVE_API_KEY` | `brave-api-key` | Unset |
| `--mcp-host` | `KRONK_MCP_HOST` | `host` | Unset |

Start the model server with embedded MCP:

```shell
export KRONK_MCP_BRAVE_API_KEY="<your-brave-api-key>"
kronk server start
```

To run without embedded MCP:

```shell
kronk server start --mcp-enabled=false
```

A nonempty `KRONK_MCP_HOST` or `--mcp-host` also disables embedded MCP.
It does not change the listening address or make Kronk connect or proxy to
another service. Configure the client to reach that service directly.

Protect embedded MCP with the existing Kronk JWT system:

```shell
kronk server start --mcp-auth-enabled --authorization-mode=management --web-admin-enabled=false
```

`--mcp-auth-enabled` requires an admin bearer token on every MCP request; it
does not protect REST administration or the BUI. The example separately selects
`management` authorization and disables the BUI. Inference remains public in
that mode; use `full-protected` for endpoint grants and quotas. Configure the MCP
client to send `Authorization: Bearer <admin-token>`. Application tokens with
inference endpoint grants are not sufficient for MCP access.

#### 16.3.2 Standalone MCP

| Variable | Purpose | Default |
| -------- | ------- | ------- |
| `MCP_MCP_HOST` | MCP listen address | `localhost:9000` |
| `MCP_WEB_DEBUG_HOST` | Separate debug listener | `localhost:9010` |
| `MCP_MCP_BRAVE_API_KEY` | Brave Search credential | Unset |
| `MCP_MCP_AUTH_ENABLED` | Require an admin bearer token | `false` |
| `MCP_AUTH_HOST` | External authentication service address | Unset |
| `MCP_AUTH_TLS_ENABLED` | Use TLS to reach the authentication service | `false` |
| `MCP_AUTH_TLS_CA_FILE` | Trusted CA certificate file for that connection | System roots |
| `MCP_AUTH_TLS_SERVER_NAME` | Override the certificate server name | Unset |

From the repository root with Go and Make installed, run:

```shell
export MCP_MCP_BRAVE_API_KEY="<your-brave-api-key>"
make mcp-server
```

To protect a standalone MCP listener, connect it to an auth service that has
authentication enabled:

```shell
export MCP_MCP_AUTH_ENABLED=true
export MCP_AUTH_HOST=localhost:6000
make mcp-server
```

The standalone MCP service then requires an admin token issued by that auth
service. Startup fails if MCP authentication is enabled without
`MCP_AUTH_HOST`. The example assumes a local authentication service on port
6000 with `AUTH_AUTH_ENABLED=true`.

#### 16.3.3 Authentication and Transport Security

**Enable MCP authentication separately**, even in `full-protected` mode.
Use a separate admin credential only with clients you trust. See
[Chapter 12](https://www.kronkai.com/manual#123-admin-and-user-tokens) for token
setup. Protect browser administration separately with a private password and
a protected mode, or disable it. See [Chapter 13](https://www.kronkai.com/manual#133-authentication).

The `MCP_AUTH_TLS_*` settings protect only the standalone service's connection
to the authentication provider. They do not enable HTTPS on `/mcp`. For remote
clients, terminate HTTPS at a trusted proxy and restrict direct access to MCP.

### 16.4 Available Tools

#### 16.4.1 Web Search

`web_search` returns titles, URLs and descriptions as plain text. It does
not retrieve the full contents of the pages. Kronk forwards optional country,
freshness and safe search filters to Brave.

| Parameter | Type | Required | Description |
| --------- | ---- | -------- | ----------- |
| `query` | string | Yes | Nonempty search query |
| `count` | int | No | Requested maximum. Omitted or zero requests 10. Values above 20 request 20. Fewer results may be available. |
| `country` | string | No | Search country code, such as `US`, `GB`, or `DE` |
| `freshness` | string | No | `pd`, `pw`, `pm`, or `py` for the past day, week, month, or year |
| `safesearch` | string | No | `off`, `moderate`, or `strict`; Brave defaults to `moderate` |

Example arguments:

```json
{"query":"Model Context Protocol specification","count":1}
```

Example result format:

```text
Result 1:
Title: Model Context Protocol
URL: https://modelcontextprotocol.io/
Description: Documentation for the Model Context Protocol.
```

`No results found.` is a successful response. An empty query, a rejected
search or a timeout produces a tool error. The outbound search times out
after 30 seconds.

#### 16.4.2 Fuzzy Edit

`fuzzy_edit` replaces one occurrence of `old_string` with `new_string` in an existing file.
Use it as a fallback when the client's normal exact-match edit fails because
of whitespace or line-ending differences.

The first comparison that identifies exactly one match wins:

1. Exact text.
2. Text after normalizing CRLF and LF line endings.
3. Consecutive whole lines compared without leading and trailing whitespace.
   Spaces inside each line still matter.

An ambiguous substring can still identify a unique whole line. If no comparison
finds one match, the file stays unchanged. If any comparison found multiple
matches, including overlapping ones, the tool reports `old_string is ambiguous`.
Include more surrounding text and retry. If none found a match, the tool
reports `old_string not found in file`.

| Parameter | Type | Required | Description |
| --------- | ---- | -------- | ----------- |
| `file_path` | string | Yes | Use an absolute path on the server. Relative paths depend on the service's working directory. |
| `old_string` | string | Yes | Nonempty text to replace |
| `new_string` | string | Yes | Replacement including desired indentation. An empty string is allowed. |

Examples below use JSON strings so spaces and newlines are visible.

| File before | `old_string` | `new_string` | Result |
| ----------- | ------------ | ------------ | ------ |
| `"color: red"` | `"red"` | `"blue"` | `"color: blue"` |
| `"  color: red\n"` | `"    color: red"` | `"  color: blue"` | `"  color: blue\n"` |
| `"redder\nred\r\n"` | `"red"` | `"blue"` | `"redder\nblue\r\n"` |
| `"red\nred\n"` | `"red"` | `"blue"` | No edit. Include enough neighboring text to distinguish the intended occurrence. |

Bytes outside the matched block stay unchanged, even in files that mix LF and
CRLF. If the second comparison wins and the matched block contains CRLF, the
tool converts LF in `new_string` to CRLF unless it already contains CRLF.
Whole-line replacement keeps the last matched line's ending unless `new_string`
supplies its own. An empty replacement can therefore leave a blank line.

Success returns `Successfully edited` followed by the path. Avoid simultaneous
edits and reread the file to verify the result.

### 16.5 Client Configuration

Configure an MCP-compatible client to use the Streamable HTTP endpoint:

```text
http://localhost:9000/mcp
```

`localhost` means the client's machine or container. Configure the MCP URL
separately from the inference URL. A client on a different host needs a
reachable, protected endpoint. For protected MCP, configure the client to
send an admin bearer token on every request, including session deletion.

#### 16.5.1 OpenCode

The [OpenCode v2 setup](https://www.kronkai.com/manual#142-opencode) in
Chapter 14 covers installation and which files the bundle replaces. The
persistent bundle includes the following entry in `~/.config/opencode/opencode.jsonc`:

```jsonc
{
  "mcp": {
    "servers": {
      "kronk": {
        "type": "remote",
        "url": "http://localhost:9000/mcp"
      }
    }
  }
}
```

With the shipped `kronk` server key, OpenCode exposes the tools as
`kronk_web_search` and `kronk_fuzzy_edit`. Direct MCP calls use `web_search`
and `fuzzy_edit`. The example has no credentials. Leave the connection disabled
if the service requires authentication and you cannot grant the client admin access.

### 16.6 Testing with curl

Run the following steps in the same terminal. These examples assume MCP
authentication is enabled and `KRONK_TOKEN` contains an admin token. For an
unprotected local listener, omit the Authorization header from every command.

#### 16.6.1 Initialize a Session

Start without a session ID. The client proposes a protocol version:

```shell
curl -i http://localhost:9000/mcp \
  -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' \
  -H "Authorization: Bearer $KRONK_TOKEN" \
  -d '{
    "jsonrpc": "2.0", "id": 1, "method": "initialize",
    "params": {
      "protocolVersion": "2025-03-26",
      "capabilities": {},
      "clientInfo": {"name": "curl-client", "version": "1.0.0"}
    }
  }'
```

Expect `200 OK`. Copy the `Mcp-Session-Id` response header and the negotiated
`result.protocolVersion` from the JSON-RPC response. With an event stream,
look for the JSON on a `data:` line.

#### 16.6.2 Complete Initialization

Replace both placeholders with the values returned above. Send the required
notification without a JSON-RPC request ID:

```shell
SESSIONID="<session-id-from-response>"
PROTOCOL="<protocol-version-from-response>"
curl -i http://localhost:9000/mcp \
  -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' \
  -H "MCP-Protocol-Version: $PROTOCOL" \
  -H "Authorization: Bearer $KRONK_TOKEN" \
  -H "Mcp-Session-Id: $SESSIONID" \
  -d '{"jsonrpc":"2.0","method":"notifications/initialized"}'
```

Expect `202 Accepted` with no JSON-RPC result.

#### 16.6.3 Discover Tools

```shell
curl -i http://localhost:9000/mcp \
  -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' \
  -H "MCP-Protocol-Version: $PROTOCOL" \
  -H "Authorization: Bearer $KRONK_TOKEN" \
  -H "Mcp-Session-Id: $SESSIONID" \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}'
```

Expect `200 OK` and entries for both tools under `result.tools`, including
their input schemas. You can stop here and close the session to check
connectivity without sending anything to Brave or modifying a file.

#### 16.6.4 Call a Tool

This example sends a search to Brave using the server's subscription:

```shell
curl -i http://localhost:9000/mcp \
  -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' \
  -H "MCP-Protocol-Version: $PROTOCOL" \
  -H "Authorization: Bearer $KRONK_TOKEN" \
  -H "Mcp-Session-Id: $SESSIONID" \
  -d '{
    "jsonrpc": "2.0", "id": 3, "method": "tools/call",
    "params": {
      "name": "web_search",
      "arguments": {"query": "what is the Model Context Protocol", "count": 5}
    }
  }'
```

**HTTP 200 alone does not indicate tool success.** Check the response in order:

1. Check the HTTP status for transport, authentication or session problems.
2. A top-level JSON-RPC `error` means the request failed, for example because
   the method or arguments were invalid.
3. If `result.isError` is `true`, read the tool's error in `result.content`.
4. Otherwise, read the returned text in `result.content`. An empty search
   result is a successful call.

#### 16.6.5 Close a Session

```shell
curl -i -X DELETE http://localhost:9000/mcp \
  -H "MCP-Protocol-Version: $PROTOCOL" \
  -H "Authorization: Bearer $KRONK_TOKEN" \
  -H "Mcp-Session-Id: $SESSIONID"
```

Expect `204 No Content`. Start a new session before making further calls.

### 16.7 Troubleshooting

| Symptom | What to check |
| ------- | ------------- |
| Connection refused | Check that MCP is enabled and the client can reach its host and port. The model API port does not serve `/mcp`. |
| Model server fails to bind port 9000 | Check for an existing standalone MCP service. Disable embedded MCP or move the standalone listener. |
| HTTP 401 | Check that every request carries a valid bearer token. |
| HTTP 403 | Verify admin access with the configured authentication provider. |
| HTTP 404 with a previously valid session | Initialize again without the old session ID. |
| Discovery works but search fails | Check the key for the active service mode, outbound connectivity and the provider error. |
| File exists on the client but editing fails | Check the server's path, mounts and permissions. |
| Replacement cannot find the text | Reread the file and include unique surrounding lines. Check whitespace within lines. |
| OpenCode shows no Kronk tools | Check the launch mode, `mcp.servers` configuration, URL and MCP credentials. |

---

Next: [Chapter 17: Troubleshooting](https://www.kronkai.com/manual#chapter-17-troubleshooting)
