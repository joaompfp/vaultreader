# MCP access for agents

VaultReader serves a read-only [Model Context Protocol](https://modelcontextprotocol.io) endpoint at `/mcp`, over the same in-memory index the web app reads. An agent (Claude Code, Codex, Cursor, a script of your own) can search your notes, read them, follow wikilinks and list tags without being given a browser session, a vault mount or shell access to the vault directory.

It is off until you mint a key. Keys are per client, can be limited to a set of vaults, and can be revoked without a restart.

## Minting a key

Admin token required (`admin_token` in `config.json`). `vaults` is optional: leave it out for every vault, or list the vault names the key may read.

```bash
curl -sS -X POST https://notes.example.com/api/mcp/clients \
  -H "X-Admin-Token: $ADMIN_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"name":"laptop-agent","vaults":["personal"]}'
```

`201` with the key in the body, once:

```json
{
  "client": {
    "id": "mc_1a2b3c4d5e6f",
    "name": "laptop-agent",
    "vaults": ["personal"],
    "created_at": 1770000000,
    "created_by": "alice"
  },
  "key": "vrmcp_9f2c…"
}
```

Only the SHA-256 of the key is stored, in `appdata/mcp_clients.json`. There is no way to read a key back: if it is lost, revoke the client and mint another. Behind a proxy that adds `base_path`, the URL is `<base>/mcp` like every other route.

## Connecting a client

Claude Code:

```bash
claude mcp add --transport http vaultreader https://notes.example.com/mcp \
  --header "Authorization: Bearer vrmcp_9f2c…"
```

Any client that reads the common JSON shape (Cursor, Codex, VS Code, most SDKs):

```json
{
  "mcpServers": {
    "vaultreader": {
      "type": "http",
      "url": "https://notes.example.com/mcp",
      "headers": { "Authorization": "Bearer vrmcp_9f2c…" }
    }
  }
}
```

Smoke test without a client:

```bash
curl -sS https://notes.example.com/mcp \
  -H "Authorization: Bearer vrmcp_9f2c…" \
  -H 'Content-Type: application/json' \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_notes","arguments":{"query":"riba4"}}}'
```

The transport is Streamable HTTP, stateless: one `POST` carries a JSON-RPC message or a batch, and the answer is one `application/json` body. There is no SSE stream (`GET /mcp` and `DELETE /mcp` answer `405`) and no `Mcp-Session-Id`, so a client that insists on `text/event-stream` will not connect. Protocol versions `2025-06-18`, `2025-03-26` and `2024-11-05` are accepted.

## Tools

| Tool | Arguments | Returns |
|---|---|---|
| `list_vaults` | none | `vaults`: the names this key may read |
| `search_notes` | `query` (required), `vault`, `limit` | `results`: `vault`, `path`, `title`, `excerpt`, `kind`. Same operators as the search box: `tag:`, `path:`, `title:`, `modified:>7d` |
| `read_note` | `vault`, `path` (required), `max_bytes` | the note as stored (frontmatter and Markdown) in `content`, plus `title`, `mtime`, `size`, `truncated`, `backlinks` |
| `get_backlinks` | `vault`, `path` | `backlinks`: notes linking here with `[[wikilinks]]` |
| `resolve_note` | `name` (required), `vault` | the `vault` and `path` a wikilink target points at |
| `list_recent` | `limit` | `notes`, newest first, across the vaults the key may read |
| `list_tags` | `vault` | `tags` with a count per tag, most used first |

`read_note` puts the raw note in the text channel, which is what a model reads, and the metadata in `structuredContent`. Everything else returns its payload as JSON in both.

Search returns at most 20 hits per vault, and image attachments are included (as `kind: "image"`) when the query has free text. `list_tags` sees frontmatter tags only, lower-cased; inline `#tags` in bodies are not counted.

## Limits and scope

- **Read-only.** No tool creates, edits, moves or deletes anything. Writes stay in the web app, behind `rw_paths`, `safePath`, `isWritable` and the audit log.
- **Per-key vault scope.** A key minted with `vaults: ["personal"]` gets `list_vaults` with one name, and every other tool answers as if the other vaults did not exist, including `resolve_note`, which reports "no note matches" rather than leaking a path.
- **Rate limit.** 240 requests per minute per key, `429` with `Retry-After` above that. The per-IP limiter applies as well.
- **Size caps.** `read_note` returns 256 KiB by default and 1 MiB at most; request bodies are capped at 1 MiB.
- **Hidden paths.** A path with a dot segment (`.git`, `.obsidian`, `.trash`) is refused even though the web UI can read it, because no agent has a reason to.
- Reads do not appear in `audit.jsonl`; that log records writes.

## Managing keys

```bash
# list clients (no keys, no hashes)
curl -sS https://notes.example.com/api/mcp/clients -H "X-Admin-Token: $ADMIN_TOKEN"

# revoke one
curl -sS -X POST https://notes.example.com/api/mcp/clients/revoke \
  -H "X-Admin-Token: $ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"id":"mc_1a2b3c4d5e6f"}'

# revoke every key
curl -sS -X POST https://notes.example.com/api/mcp/clients/revoke \
  -H "X-Admin-Token: $ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"id":"*"}'
```

Revocation takes effect on the next request. Deleting `appdata/mcp_clients.json` and restarting clears every key, at the cost of losing the `last_used` history.

## Security notes

A key is a bearer credential that grants read access to the vaults behind it, so treat it like a password: keep it out of the repository and out of `config.json`, and mint one per client so a single revocation is enough.

`/mcp` is stricter than the rest of the app in three ways, and all three exist because the endpoint accepts no browser session:

- Any request with an `Origin` header is refused with `403`, and no CORS headers are ever sent, so a web page cannot spend a key it cannot read.
- `Content-Type: application/json` is required (`415` otherwise), which also forces a preflight for anything browser-based.
- Keys are compared as SHA-256 digests, so timing reveals nothing about the stored value.

On an instance with `require_user: true`, `/mcp` is exempt from the `Remote-User` check, because an agent has no forward-auth session. The key is the only gate there: do not mint keys on an instance whose vaults a key should not reach.

## Disabling it

MCP is a normal feature flag, on unless switched off:

```json
{ "features": { "mcp": false } }
```

With the flag off, `/mcp` and `/api/mcp/clients*` answer `404` and existing keys are ignored (they are kept for when you turn it back on).
