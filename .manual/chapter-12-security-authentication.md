# Chapter 12: Security and Authentication

## Table of Contents

- [12.1 Authorization Modes](#121-authorization-modes)
- [12.2 Initial Credentials](#122-initial-credentials)
- [12.3 Admin and User Tokens](#123-admin-and-user-tokens)
- [12.4 Endpoint Grants and Rate Limits](#124-endpoint-grants-and-rate-limits)
- [12.5 Using a Token](#125-using-a-token)
- [12.6 Key Rotation and Revocation](#126-key-rotation-and-revocation)
- [12.7 Embedded and Standalone Authentication](#127-embedded-and-standalone-authentication)
- [12.8 Browser Authentication and Sessions](#128-browser-authentication-and-sessions)
- [12.9 Production Hardening](#129-production-hardening)

---

Kronk defaults to `open`. Anyone who can reach the API can run inference
and manage the server. Choose `full-protected` to restrict applications to
specific inference endpoints and request quotas.

Three rules determine whether a protected request can proceed:

- **Authentication** verifies the caller's signed bearer token (JWT).
- **Authorization** checks whether the caller has the required administrator
  privileges or endpoint grant.
- **Rate limiting** checks whether the caller has requests left in the
  current quota window.

### 12.1 Authorization Modes

`KRONK_AUTHORIZATION_MODE` selects the API access policy. The table assumes
the authentication provider enforces token checks. Admin tokens bypass
endpoint grants and quotas in every mode.

| Operation or requirement                 | `open` | `management` | `authenticated` | `full-protected`                        |
| ---------------------------------------- | ------ | ------------ | --------------- | --------------------------------------- |
| Model discovery                          | Public | Public       | Valid token     | Valid token                             |
| Inference                                | Public | Public       | Valid token     | Admin or user token with matching grant |
| Management                               | Public | Admin        | Admin           | Admin                                   |
| Browser login when the BUI is enabled    | No     | Required     | Required        | Required                                |
| User endpoint grants and quotas enforced | No     | No           | No              | Yes                                     |
| Health checks                            | Public | Public       | Public          | Public                                  |

Model discovery consists of
`GET /v1/models` and `GET /v1/models/{model}`. Native Kronk model, integrity,
catalog, device, diagnostic, pool, playground, and security endpoints are
management APIs.

For example, to require grants for user inference and disable the browser
interface, start the server with:

```shell
export KRONK_AUTHORIZATION_MODE=full-protected
export KRONK_WEB_ADMIN_ENABLED=false
kronk server start
```

**External authentication requires separate configuration.** `KRONK_AUTH_HOST`
selects an external provider. The standalone auth service defaults to
`AUTH_AUTH_ENABLED=false`, which bypasses token validation; set it to `true`
before relying on a protected Kronk mode. Selecting a protected mode on Kronk
alone cannot make a disabled external provider enforce tokens.
See [§12.7](#127-embedded-and-standalone-authentication) before switching providers.

Disabling the [BUI](#128-browser-authentication-and-sessions) leaves management
APIs available under the selected policy. Embedded MCP has a separate setting:
set `KRONK_MCP_AUTH_ENABLED=true` to require an admin bearer token. Even
`full-protected` leaves embedded MCP public if that setting is `false`.

### 12.2 Initial Credentials

When the embedded provider starts with no signing keys, it creates the
following credentials under `keys/` in the Kronk data directory, even in
`open` mode. The default directory is `~/.kronk/keys/`.

| File         | Purpose                                            | What someone with a copy can do                                  |
| ------------ | -------------------------------------------------- | ---------------------------------------------------------------- |
| `master.pem` | RSA private key that signs the initial admin token | Issue tokens, including admin tokens                             |
| `master.jwt` | Initial admin bearer token, valid for ten years    | Administer the server until the token expires or becomes invalid |
| `<uuid>.pem` | RSA private key for subsequent tokens              | Issue tokens, including admin tokens                             |

Kronk sets the key directory to `0700` and creates private keys and the master
token with `0600` permissions. Back up the entire directory securely. Give
applications only their own user tokens.

**Restarting does not replace missing master credentials while other signing
keys remain.** Changing the configured issuer also makes existing tokens,
including `master.jwt`, fail validation under the new issuer. Plan how you
will retain admin access before changing it.

### 12.3 Admin and User Tokens

| Capability      | Admin token   | User token                                        |
| --------------- | ------------- | ------------------------------------------------- |
| Model discovery | Allowed       | Allowed                                           |
| Inference       | All endpoints | Matching grants required only in `full-protected` |
| Management      | Allowed       | Only when management is public                    |
| Request quotas  | Exempt        | Enforced only in `full-protected`                 |
| Expiration      | Applies       | Applies                                           |

Load the initial admin token for CLI administration:

```shell
set +x
export KRONK_TOKEN=$(cat ~/.kronk/keys/master.jwt)
```

The security CLI requires `KRONK_TOKEN` for key and token commands even in
`open` mode. Protected management requires a valid admin token. The CLI
creates user tokens. To issue another admin token in the BUI, choose
**Security → Create Token** and select **Admin privileges**.

Create a short-lived application token with exact endpoint grants:

```shell
kronk security token create \
  --duration 24h \
  --endpoints chat-completions,responses,messages
```

Use the value printed after `TOKEN:` as the application credential. The
command does not change `KRONK_TOKEN` in your shell.

`--duration` is required. Use seconds, minutes, or hours, such as `30m`,
`1h30m`, or `24h`. For 30 days use `720h`; `d` is not a supported unit.
`--endpoints` is optional. A user token without grants can run inference in
`authenticated` mode. In `full-protected` it can discover models but cannot
run inference. Grants restrict operations, not individual models.

Each token has its own expiration and quota counters. Issuing a replacement
starts new counters and leaves the previous token valid until it expires or
its signing key is revoked.

### 12.4 Endpoint Grants and Rate Limits

Endpoint grants and quotas are enforced only in `full-protected` mode; admin
tokens bypass both. In `authenticated` mode a valid user token can call
inference without endpoint grants, and its endpoint quotas are not counted.

All operations in the same row share one grant and one quota per user token.

| Grant               | Endpoint                                                                        |
| ------------------- | ------------------------------------------------------------------------------- |
| `chat-completions`  | `POST /v1/chat/completions`                                                     |
| `decision`          | `POST /v1/systemone` and `/v1/decide`                                           |
| `responses`         | `POST /v1/responses`                                                            |
| `messages`          | `POST /v1/messages`                                                             |
| `embeddings`        | `POST /v1/embeddings`                                                           |
| `rerank`            | `POST /v1/rerank` and `/v1/reranking`                                           |
| `tokenize`          | `POST /v1/tokenize`                                                             |
| `speech`            | `POST /v1/audio/speech`                                                         |
| `transcriptions`    | `POST /v1/audio/transcriptions`, `POST /v1/audio/translations`                  |
| `image-generations` | `POST /v1/images/generations`, `POST /v1/images/edits`, `GET /v1/images/events` |

Grant names are not validated when a token is created. Use the names above
exactly; a typo produces a valid token with an unusable grant.

For example, transcription and translation share `transcriptions`, while
speech synthesis requires `speech`. Opening an image event stream uses one
`image-generations` request from the same quota as generating or editing an
image. Individual events do not count as additional requests.

Each `--endpoints` entry has one of these forms:

```text
endpoint
endpoint:unlimited
endpoint:limit/window
```

An entry without a suffix is unlimited. A zero or negative limit with a
calendar window permits **no requests**. For example, `speech:0/day` blocks
speech requests, while `speech:unlimited` permits them without a quota.

To combine daily, monthly, and unlimited access in one token:

```shell
kronk security token create \
  --duration 720h \
  --endpoints "chat-completions:1000/day,embeddings:500/month,responses:unlimited"
```

| Window  | Quota resets at                                 |
| ------- | ----------------------------------------------- |
| `day`   | Midnight UTC each day                           |
| `month` | Midnight UTC on the first day of the next month |
| `year`  | Midnight UTC on January 1 of the next year      |

For example, a token that uses its last daily request at 23:59 UTC gets a
fresh quota one minute later if it is still valid. A reset never extends a
token's lifetime. Counters survive authentication service restarts when the
provider keeps the same data directory.

Kronk counts a request as soon as it passes the grant and quota checks.
Later validation or inference failures still consume quota. The number of
input tokens, output tokens, generated images, and seconds of processing
does not affect the count.

For a speech-only token allowing 100 requests per UTC day:

```shell
kronk security token create --duration 24h --endpoints "speech:100/day"
```

Alternatively, in the BUI choose **Security → Create Token**, enable
`/v1/audio/speech`, select **Per Day**, and set **Max Requests** to `100`.
Select **Unlimited** to disable its quota.

### 12.5 Using a Token

In a separate client shell, set `KRONK_TOKEN` to the application token.
Check access without loading a model:

```shell
curl -i http://localhost:11435/v1/models \
  -H "Authorization: Bearer $KRONK_TOKEN"
```

With an enforcing provider in `authenticated` or `full-protected` mode,
`200 OK` confirms token acceptance. Discovery is public in the other modes,
so success there tells you nothing about the token. Discovery never tests
an inference grant.

To test chat access, use an installed model ID and send the same bearer token:

```shell
curl http://localhost:11435/v1/chat/completions \
  -H "Authorization: Bearer $KRONK_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "unsloth/Qwen3-1.7B-UD-Q8_K_XL",
    "messages": [{"role": "user", "content": "Hello"}]
  }'
```

For authentication failures, use the status and response message together:

| HTTP status                 | Meaning                           | Action                                                                      |
| --------------------------- | --------------------------------- | --------------------------------------------------------------------------- |
| `401 Unauthorized`          | Missing or invalid credential     | Check the `Bearer ` prefix, signature, issuer, expiration, and signing key. |
| `403 Forbidden`             | Missing grant or admin privileges | Obtain a token with the required permission.                                |
| `429 Too Many Requests`     | Endpoint quota exhausted          | Wait for the next UTC reset.                                                |
| `500 Internal Server Error` | Internal authentication failure   | Check the provider logs.                                                    |
| `503 Service Unavailable`   | Provider unavailable              | Check service availability and connectivity.                                |
| `504 Gateway Timeout`       | Authentication timed out          | Check provider response times.                                              |

Inference can also return `429` when the server cannot accept more work.
Waiting for a quota reset will not resolve a concurrency limit. See
[Chapter 9](https://www.kronkai.com/manual#chapter-9-api-endpoints) for other API errors.

### 12.6 Key Rotation and Revocation

Security commands use the running server by default. With an admin token in
`KRONK_TOKEN`, list the existing key IDs before creating a new signing key:

```shell
kronk security key list
kronk security key create
```

`key create` generates a UUID-named private key. Kronk signs new tokens with
the key whose file has the most recent modification time. Preserve these
times when restoring backups. Creating a new key leaves existing tokens valid.

**Revocation applies to a whole key.** You cannot revoke just one token.
Deleting a key invalidates every token and browser session it signed the
next time Kronk checks the credential. Do not rely on revocation to stop
requests already in progress.

```diagram
Credential                         After deleting key A
Key A (old)
    ├── Application token A        Invalid
    ├── Application token B        Invalid
    └── Admin session A            Invalid
Key B (current)
    ├── Application token C        Still valid
    └── Application token D        Still valid
```

After creating the new key, issue replacement tokens and switch clients to
them. Verify that you still have admin access with a credential signed by a
different key. Wait for old credentials to expire or confirm that nobody
still needs them. Only then set `KEY_ID` to the old key's ID and run:

```shell
kronk security key delete --keyid "$KEY_ID"
```

The master key cannot be deleted through the security API. Keep it as the
administrative recovery key.

Add `--local` to operate directly on the local key store without the server:

```shell
kronk security key list --local
```

Local mode still requires `KRONK_TOKEN` containing a valid local admin token.
Stop any service using that security store first. Local commands need
exclusive access and use the fixed issuer `kronk project`. For a custom
issuer, use server-backed commands with the matching provider instead.

### 12.7 Embedded and Standalone Authentication

Use the embedded provider for a self-contained server. Choose a standalone
provider to manage credentials and quotas independently of the model server.

| Setting or behavior                | Embedded (default)             | Standalone                                                                             |
| ---------------------------------- | ------------------------------ | -------------------------------------------------------------------------------------- |
| Startup                            | Starts with Kronk              | Runs as a separate service                                                             |
| Signing keys and quota counters    | In the local data directory    | Managed by the external provider                                                       |
| API token enforcement              | Follows the authorization mode | Requires `AUTH_AUTH_ENABLED=true` at the provider as well as a protected mode on Kronk |
| Protected browser login            | Supported                      | Unsupported                                                                            |
| TLS between Kronk and the provider | No network connection needed   | Configurable separately from HTTPS for API clients                                     |

**With an external provider and any mode other than `open`, set
`KRONK_WEB_ADMIN_ENABLED=false`.** Otherwise Kronk refuses to start because
browser password login requires the embedded provider.

Configure the model server with these settings:

| Flag                     | Environment variable         | Purpose                                                                                |
| ------------------------ | ---------------------------- | -------------------------------------------------------------------------------------- |
| `--authorization-mode`   | `KRONK_AUTHORIZATION_MODE`   | Select `open`, `management`, `authenticated`, or `full-protected`. Defaults to `open`. |
| `--auth-issuer`          | `KRONK_AUTH_LOCAL_ISSUER`    | Set the embedded JWT issuer. Defaults to `kronk project`.                              |
| `--auth-host`            | `KRONK_AUTH_HOST`            | Connect to an external auth service instead.                                           |
| `--auth-tls-enabled`     | `KRONK_AUTH_TLS_ENABLED`     | Use TLS for an external auth connection.                                               |
| `--auth-tls-ca-file`     | `KRONK_AUTH_TLS_CA_FILE`     | Trust the certificates in this PEM CA file instead of the system roots.                |
| `--auth-tls-server-name` | `KRONK_AUTH_TLS_SERVER_NAME` | Override the TLS certificate server name.                                              |

Setting `KRONK_AUTH_HOST` skips embedded auth startup. The standalone `auth`
service uses `AUTH_AUTH_HOST` (default `0.0.0.0:6000`), `AUTH_AUTH_ISSUER`
(default `kronk project`), and `AUTH_AUTH_ENABLED` (default `false`). Its separate
debug listener defaults to `0.0.0.0:6010`. Bind both listeners explicitly to
loopback for local use with `AUTH_AUTH_HOST=127.0.0.1:6000` and
`AUTH_WEB_DEBUG_HOST=127.0.0.1:6010`, or restrict both through network policy.
Enable `AUTH_AUTH_ENABLED=true` for token enforcement. Set
`AUTH_AUTH_TLS_ENABLED=true`, `AUTH_AUTH_TLS_CERT_FILE`, and
`AUTH_AUTH_TLS_KEY_FILE` to serve TLS. Configure token issuance and validation
consistently at the provider and configure Kronk's connection for the same
transport security. Kronk warns at startup when it connects to an external
provider without TLS.

The standalone MCP service uses `MCP_AUTH_TLS_ENABLED`,
`MCP_AUTH_TLS_CA_FILE`, and `MCP_AUTH_TLS_SERVER_NAME` for its connection to the
auth service.

CLI web mode reads `KRONK_WEB_API_HOST`, which defaults to
`localhost:11435`.

### 12.8 Browser Authentication and Sessions

In `open` mode, anyone who can reach the enabled BUI at `/admin/` can use
it without logging in. Setting a password alone does not change this. In
`management`, `authenticated`, and `full-protected` modes, the BUI requires
an administrator login.

| Environment variable               | Default         | Purpose                                                         |
| ---------------------------------- | --------------- | --------------------------------------------------------------- |
| `KRONK_WEB_ADMIN_ENABLED`          | `true`          | Serve the browser interface.                                    |
| `KRONK_WEB_ADMIN_PASSWORD_SHA_256` | Built-in digest | Set the password's SHA-256 digest as 64 hexadecimal characters. |
| `KRONK_WEB_ADMIN_SESSION_DURATION` | `12h`           | Set the session lifetime. The minimum is `1s`.                  |

For example, in Bash with `shasum` installed, use the embedded provider and
prompt for a private password without recording it in shell history. Run
this before starting the server:

```shell
set +x
export KRONK_AUTHORIZATION_MODE=full-protected
export KRONK_WEB_ADMIN_ENABLED=true
export KRONK_WEB_ADMIN_SESSION_DURATION=2h
IFS= read -r -s -p 'New browser password: ' password
printf '\n'
if [[ -n $password ]]; then
  KRONK_WEB_ADMIN_PASSWORD_SHA_256=$(printf '%s' "$password" | shasum -a 256 | awk '{print $1}')
  unset password
  export KRONK_WEB_ADMIN_PASSWORD_SHA_256
  kronk server start
else
  echo 'Password required. Server not started.'
fi
```

Enter the original password at login. A successful login sets an HTTP-only
cookie that grants admin access for the session lifetime. External API
clients should use their own bearer tokens. Logging out clears the cookie
in that browser. Changing the password affects future logins and does not
revoke existing sessions or API tokens.

Login attempts have their own limits: 20 per remote address and 100 across
the server in a rolling minute. Further attempts return `429`. If several
users connect through one proxy, they can share its address limit.

Behind a trusted HTTPS reverse proxy, preserve the public `Host` including
any nonstandard port, pass the browser's `Origin`, and set
`X-Forwarded-Proto` to `https`. Kronk checks that the origin host matches
the request host and uses the protocol to select a secure session cookie.

### 12.9 Production Hardening

Kronk listens on `127.0.0.1:11435` and serves plain HTTP by default. Before
binding Kronk to another interface or allowing traffic outside a trusted host:

- select `management`, `authenticated`, or `full-protected` authorization as
  appropriate; `management` leaves inference public, and only `full-protected`
  enforces user endpoint grants and quotas;
- replace the built-in browser password and choose a session lifetime, or disable the BUI;
- require admin access to embedded MCP with `KRONK_MCP_AUTH_ENABLED=true`
  or disable it with `KRONK_MCP_ENABLED=false`;
- keep the debug listener (`127.0.0.1:11445` by default) private, including
  metrics and profiling endpoints;
- enable token enforcement at an external auth service before relying on it;
- terminate TLS at a trusted reverse proxy and do not expose the API port
  directly to the public internet;
- enable auth TLS whenever the auth service is reached across an untrusted
  network, or use an authenticated encrypted service mesh;
- restrict network access with host or cloud firewall rules;
- restrict `KRONK_WEB_CORS_ALLOWED_ORIGINS` instead of retaining `*`.
  CORS controls browser access and cannot authenticate callers;
- issue separate, short-lived, least-privilege tokens for each application;
- set quotas based on the workload and monitor authentication failures;
- when an application forwards untrusted media, validate request size, media
  count, payload size, and decoded image dimensions before forwarding it;
- back up every signing key and `master.jwt` securely, preserving file modification times; and
- rotate non-master signing keys deliberately, accounting for all tokens that
  a deletion will revoke.

#### Verify the access policy

Before allowing remote traffic, check `full-protected` with an enforcing
provider. Use a client without a browser session and otherwise valid
requests. For revocation checks, use a disposable test key in an isolated
environment.

| Request                                               | Expected result         |
| ----------------------------------------------------- | ----------------------- |
| Model discovery without a token                       | `401 Unauthorized`      |
| Model discovery with a valid user token and no grants | `200 OK`                |
| Inference without the required grant                  | `403 Forbidden`         |
| Management with a user token                          | `403 Forbidden`         |
| Another request after exhausting the grant's quota    | `429 Too Many Requests` |
| Model discovery with an expired token                 | `401 Unauthorized`      |
| Model discovery with a token signed by a deleted key  | `401 Unauthorized`      |

---

_Next: [Chapter 13: Browser UI (BUI)](https://www.kronkai.com/manual#chapter-13-browser-ui-bui)_
