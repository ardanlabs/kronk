---
name: kronk-mcp
description: Searches the web through Kronk MCP and Brave Search. Use for web research in OpenCode, Kilo or Pi.
---

# Kronk MCP (default config)

Kronk MCP is registered directly with the host (server name `kronk`
or `Kronk`). No rote layer.

## Hard rules

- **Never** call `http://localhost:9000/mcp` directly via curl/wget.
- If a tool returns `is_error: true`, **stop and report**. Do not
  retry blindly or improvise an alternative transport.

## Tool names per host

- OpenCode, Kilo: `kronk_web_search`.
- Pi (`directTools: true`): `web_search`.

If unsure, list the host's available tools and match by suffix.

## `web_search` schema

| Field   | Meaning                                |
| ------- | -------------------------------------- |
| `query` | Search query string.                   |
| `count` | Optional result count.                 |

Returns formatted text (title / URL / description). For full page
contents, follow up with the host's web-page reader against a
specific URL.
