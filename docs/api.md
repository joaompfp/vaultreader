# API reference

Every HTTP endpoint, in route-registration order. Auth notes apply to all endpoints unless overridden.

**Auth:** writes are gated by `isWritable(vault, path)` against `appdata/config.json` → `rw_paths`. Admin endpoints (`/api/admin/*`) require an `X-Admin-Token` header matching `appdata/config.json` → `admin_token`. Everything else is open (typically protected by a reverse proxy + forward auth like Authelia). The `Remote-User` header set by that proxy is recorded as the actor in `audit.jsonl`; on instances with `require_user: true` its absence yields `401` (except `/share/*` and `/health`). Routes switched off via `features.*` in `config.json` answer `404`.

**Conventions:**
- All paths are vault-relative unless noted.
- All `vault` query params use the vault directory name, not its display label.
- Request/response bodies are JSON unless stated otherwise.
- All errors come back as `{"error": "<msg>"}` with the appropriate status code.

---

## Health & meta

### `GET /health`
Liveness check. Exempt from `require_user`.
**Response:** `200 OK` with `{"status": "ok", "version": "<git sha>"}`. `version` is stamped at build time via `-ldflags "-X main.version=<sha>"` (`dev` for an unstamped build); compare it across instances to detect drift.

### `GET /api/instance`
Everything the SPA needs to adapt to the instance it is talking to.
**Response:**
```json
{
  "version": "1f7fadf",
  "site_name": "VaultReader",
  "user": "alice",
  "features": {"shares": true, "share_writable": false, "webdav": false, "sync_status": false, "trash_empty": false},
  "rw_paths": ["team"],
  "share_base_url": "https://team.example.com/share/",
  "base_path": "",
  "default_note": "",
  "demo_mode": false
}
```
`user` is the `Remote-User` header, or `"unknown"` if absent. `share_base_url` is the configured value or, when unset, `<scheme>://<host><base_path>/share/` derived from the request. All five feature keys are always present (missing in config = `true`). See [configuration.md](configuration.md).

### `GET /api/stats`
Vault stats — note counts.
**Response:**
```json
{
  "totalNotes": 1623,
  "vaults": [
    {"name": "personal", "noteCount": 581},
    {"name": "work", "noteCount": 720}
  ]
}
```

### `GET /api/sync-status`
Proxies the configured Syncthing `/rest/db/completion` endpoint.
**Response:**
```json
{"available": true, "state": "synced", "message": "Up to date"}
```
States: `synced` / `syncing` / `error` / `unknown`.

---

## Vault discovery

### `GET /api/vaults`
List vault directory names: config `vault_order` first, then alphabetical.
**Response:** `["personal", "work", "archive", …]`

### `GET /api/tree?vault=<vault>`
Full directory tree for a vault. Skips `.trash/`, `.obsidian/`, hidden dirs.
**Response:**
```json
[
  {"name": "agents", "path": "agents", "isDir": true, "children": [...]},
  {"name": "foo.md", "path": "foo.md", "isDir": false, "mtime": 1777411898, "size": 1234}
]
```

### `GET /api/vault-icon?vault=<name>`
Serves the vault's icon file from `appdata/icons/<vault>.<ext>`. Extension lookup order: `.png`, `.svg`, `.jpg`, `.webp` — first match wins. Returns `image/*`. 204 No Content if missing — frontend falls back to a generic SVG.

---

## Notes

### `GET /api/note?vault=<vault>&path=<path>`
Read a note.
**Response:**
```json
{
  "raw": "---\ntitle: Foo\n---\n# Body",
  "html": "<h1>Body</h1>",
  "frontmatter": {"title": "Foo"},
  "backlinks": [{"vault": "personal", "path": "other.md", "title": "Other", "excerpt": "…"}],
  "mtime": 1777411898,
  "size": 234
}
```
Errors: `400 invalid vault/path`, `404 note not found`.

**Metadata only:** add `&meta=1` to get just `{"mtime": 1777411898, "size": 234}` with no rendering (`404` if the note is missing or is a directory). The SPA polls this every 60 s and on tab focus to notice edits made outside the app.

### `POST /api/note?vault=<vault>&path=<path>`
Create a new note. Won't overwrite — returns `409 note already exists` if the path exists.
**Body:** `{"raw": "initial content"}`
**Response:** `201 Created` with `{"path": "foo.md", "status": "created"}`.

### `PUT /api/note?vault=<vault>&path=<path>[&ifMTime=<unix>]`
Save an existing note.
**Body:** raw markdown (`Content-Type: text/plain; charset=utf-8`)
**Response:** `200 OK` with `{"mtime": <new_unix>}` so the client stays in sync.

If `ifMTime` is supplied and the on-disk mtime differs from it (exact match — both values come from this server's responses), returns `409 Conflict` with body:
```json
{
  "error": "file changed on disk",
  "diskMtime": 1777411900,
  "diskRaw": "<current file content>"
}
```
The client uses this to render the conflict-resolution modal.

### `DELETE /api/note?vault=<vault>&path=<path>`
Move to `<vault>/.trash/` using the `VRTRASH_<base64url(originalPath)>_<unix><ext>` naming scheme. Soft delete, recoverable via `/api/trash/restore`.
**Response:** `{"status": "deleted", "movedTo": ".trash/VRTRASH_…<unix>.md"}`. The `movedTo` value is what to pass to `/api/trash/restore` to undo (used by the undo-toast flow).

### `POST /api/upload`
Image upload. Multipart form. Cap: 10MB.
**Form fields:** `vault`, `notePath` (the *containing note*), `file`.
**Validation:** `Content-Type` must start with `image/`; ext inferred from MIME (`png`/`jpg`/`gif`/`webp`/`svg`).
**Side effect:** writes to `<note-dir>/attachments/<note-base>-<unix>.<ext>` (creating `attachments/` if missing).
**Response:** `{"path": "attachments/<filename>"}` (relative to the note's dir, ready to embed as `![[…]]`).

### `POST /api/move`
Rename or move a note/folder.
**Body:** `{"vault": "...", "fromPath": "...", "toPath": "..."}`
**Response:** `204 No Content`.

### `POST /api/folder`
Create folder.
**Body:** `{"vault": "...", "path": "..."}`
**Response:** `201 Created`.

### `DELETE /api/folder?vault=<vault>&path=<path>`
Move folder to trash. Same `VRTRASH_<base64>_<unix>` naming as note delete.
**Response:** `{"status": "deleted", "movedTo": ".trash/VRTRASH_…<unix>"}`.

---

## Search & resolution

### `GET /api/search?vault=<vault>&q=<query>[&allVaults=true]`
Search over notes + image attachments in the vault. Results scored and sorted; capped at 20 per vault.

**Query language:**

Plain text (`my note`) does substring matching against filename + title + body. Add operators to filter:

| Operator | Behavior |
|---|---|
| `tag:foo` | Frontmatter tags contain `foo` (substring + hierarchical match) |
| `path:bar` | Vault-relative path contains `bar` |
| `title:baz` | First-H1 title contains `baz` |
| `modified:>7d` | Modified within last N days/weeks/months/years (`d`/`w`/`m`/`y`) |
| `modified:<2026-01-01` | Modified before this absolute date |
| `modified:>2026-01-01` | Modified after this absolute date |
| `modified:=2026-04-29` | Modified on this date |

Operators AND together. Plain text after operators acts as the body substring filter. Operator-only queries (`tag:work modified:>7d`) return everything matching, sorted by recency.

**Scoring** for note hits (kind="note" or omitted):
- exact title equals query: +20
- title substring: +10
- filename substring: +5
- per body occurrence (capped 5): +1
- recency (linear over 30 days): +0–3

**Image attachment hits** (kind="image"): scored at 3 base + 1 if filename starts with the query + recency boost. Strictly lower than note matches so notes rank first when the query matches both.

**Response:**
```json
[
  {"vault": "personal", "path": "reading/Caffeine.md", "title": "Caffeine", "excerpt": "…"},
  {"vault": "personal", "path": "misc/screenshot-x.png", "title": "screenshot-x.png", "excerpt": "", "kind": "image"},
  …
]
```

The `kind` field is only set for image results; notes omit it (or set it to `"note"`).

### `GET /api/resolve?vault=<vault>&name=<wikilink-target>`
Resolve a wikilink target to `{vault, path}`.
**Response:**
```json
{"vault": "personal", "path": "reading/Caffeine.md"}
```
404 if no match.

### `GET /api/backlinks?vault=<vault>&path=<path>`
Backlinks for a single note. Reads the in-memory inverted index — no disk read of the note itself, much cheaper than a full `GET /api/note` when you only need the link list (used by the rename-warning flow).
**Response:**
```json
{
  "backlinks": [
    {"vault": "personal", "path": "reading/Coffee.md", "title": "Coffee", "excerpt": "…"}
  ]
}
```

### `GET /api/recent[?limit=<N>]`
Most recently modified notes across all vaults, newest first (the sidebar's **Recent** view). `limit` defaults to 50, capped at 200; `0`, negative or non-numeric → `400`.
**Response:** `[{"vault", "path", "title", "mtime"}]`. `mtime` (unix seconds) comes from the in-memory index: the file's mtime at startup, then the time the server saw the change (its own writes and moves, or the 30 s rescan).

### `GET /api/templates?vault=<vault>`
List `.md` files under `<vault>/templates/` for the "From template…" picker.
**Response:**
```json
{
  "templates": [
    {"path": "templates/Meeting.md", "name": "Meeting", "body": "---\\ndate: {{date}}\\n---\\n\\n# {{title}}\\n"}
  ]
}
```
Empty array if the templates folder doesn't exist.

### `GET /api/file?vault=<vault>&path=<path>`
Serves any file in the vault verbatim. Used by image embeds — the renderer rewrites `![[image.png]]` to `<img src="/api/file?vault=…&path=…">`. Always sends `X-Content-Type-Options: nosniff`; `.html .htm .xhtml .svg .xml` also get `Content-Security-Policy: sandbox` (same for `/share/<token>/file` and direct file shares).

---

## Tags & graph

### `GET /api/tags[?vault=<vault>]`
Aggregate every frontmatter `tags:` / `tag:` value across all notes.
**Response:**
```json
{
  "tags": [
    {"tag": "AI-Processed", "count": 1080, "vaults": ["archive", "community", "personal", "projects", "work"]},
    {"tag": "client-a", "count": 346, "vaults": ["work"]}
  ],
  "total": 463
}
```
Sorted by count desc, then tag asc.

### `GET /api/graph[?vault=<v>][&folder=<f>][&center=<vault:path>][&depth=<N>]`
Wikilink graph. Three scopes (mutually exclusive — `center` wins):

| Mode | Query | Meaning |
|---|---|---|
| All vaults | `(no params)` | Every note across every vault |
| Vault | `?vault=personal` | Just that vault |
| Folder | `?vault=personal&folder=daily` | Only notes under `daily/` |
| Ego | `?center=personal:foo.md&depth=1` | `foo.md` plus everyone within N hops via outbound + inbound |

**Response:**
```json
{
  "nodes": [
    {"id": "personal:reading/Caffeine.md", "label": "Caffeine", "vault": "personal", "path": "reading/Caffeine.md", "refs": 3, "isCenter": true}
  ],
  "edges": [
    {"id": "personal:reading/Caffeine.md->personal:reading/Tea.md",
     "source": "personal:reading/Caffeine.md",
     "target": "personal:reading/Tea.md"}
  ],
  "vault": "personal",
  "folder": "",
  "center": "personal:reading/Caffeine.md",
  "depth": 1
}
```

`refs` is the count of incoming edges *within the current scope*. `isCenter` is set on the center node for ego graphs only. Depth is clamped to `[0, 5]`.

---

## Sharing

### `POST /api/shares/create`
Mint a new share token.
**Body:** `{"vault": "...", "path": "...", "writable": false, "ttl": 3600, "label": "..."}`
TTL is in seconds; `0` = never expires.
**Response:** `{"token": "94a75c66...", "url": "/share/94a75c66..."}`.

### `GET /api/shares`
List all active (non-expired) shares.
**Response:** array of `ShareEntry { token, vault, path, writable, created_at, expires_at, label, created_by }`. `created_by` is the `Remote-User` of the creator (empty for shares made before it existed; `unknown` when the header was absent). Shares are shared by the whole instance: anyone can revoke any share.

On an instance with `features.share_writable: false`, `create` with `"writable": true` returns `403`. With `features.shares: false`, all `/api/shares*` and `/share/*` routes return `404`.

> `/api/shares*` perform no authentication of their own — they rely on the proxy (open follow-up, see [security.md](security.md)).

### `DELETE /api/shares/revoke?token=<token>`
Delete a single share.
**Response:** `{"status": "revoked"}`.

### `DELETE /api/shares/revoke-all`
Bulk-revoke every active share in one call. Returns `{"revoked": <count>}`. Avoids the rate-limit cliff that a per-token loop would hit on 100+ shares.

### `GET /share/<token>`
Public share-link page. Returns the rendered note with no editor, no sidebar, no navigation. If the token is expired or revoked → 404. Includes:
- Inline image embeds (rewritten to `/share/<token>/file?…` URLs).
- Mermaid diagrams + KaTeX math, lazy-loaded from `/share/<token>/asset?…` only when the page actually contains them.

If `writable: true`, the page also includes a CodeMirror editor with autosave (uses `PUT /share/<token>` with the share token as auth).

### `GET /share/<token>/file?path=<path>`
Serves a file inside the shared note's vault. Used by image embeds; the URL rewrite happens server-side in `handleShareView`. Strict checks: `safePath` against the share's vault, **file-extension allowlist** (images / PDF / common audio + video). Anything else returns 403 / 404 — a leaked token cannot be used to read arbitrary `.md` files.

### `GET /share/<token>/asset?name=<name>`
Serves a bundled static asset for the share-page renderer. Strict allowlist:
- `mermaid.min.js`
- `katex.min.js`, `katex.min.css`, `katex-auto-render.min.js`
- `fonts/<KaTeX font>.woff2|woff|ttf`

The KaTeX CSS is post-processed at-serve-time to rewrite relative `url(fonts/…)` to absolute `/share/<token>/asset?name=fonts/…` so fonts load under the same auth context. Anything outside the allowlist → 404, even if it exists in the embedded static bundle.

---

## Trash

### `GET /api/trash?vault=<vault>`
List trash entries for a single vault.
**Response:** `{"items": [{"name": "<original-path>", "path": ".trash/VRTRASH_<b64>_<unix>.md", "isDir": "false"}]}`.

The `name` field is the decoded original vault-relative path (display-friendly). The `path` field is the actual trash entry (use this for restore / delete).

### `POST /api/trash/restore?vault=<vault>&path=<path>`
Move a trash item back to its original location, decoded from the `VRTRASH_<base64>_<unix>` filename. Falls back to the legacy `__→/` decoder for entries created before that scheme existed.
`path` must be exactly `.trash/<name>` (a direct child of the vault's trash) — anything else is `400`. The decoded destination must pass `safePath` (`400`) and be writable per `rw_paths` (`403`).
**Response:** `204 No Content`. `409` (`a note already exists at the original path`) when something now exists at the destination — restore never overwrites.

### `DELETE /api/trash/empty?vault=<vault>[&path=<path>]`
With `path` → permanently delete one item.
Without `path` → empty the entire vault's `.trash/`.
**Response:** `204 No Content`. `404` when `features.trash_empty` is `false` (team instance: trash is never purged from the UI).

---

## Attachments

### `GET /api/attachments?vault=<vault>`
Walk the vault, return every image with metadata + reference count from a scan of all `.md` files.
**Response:**
```json
{
  "items": [
    {"vault": "personal", "path": "misc/foo.png", "name": "foo.png", "size": 12345, "mtime": 1777411898, "ext": ".png", "refCount": 0}
  ],
  "total": 73,
  "orphan": 1
}
```
Sorted: orphans first, then mtime desc.

### `DELETE /api/attachments?vault=<vault>&path=<path>`
Soft-delete to `<vault>/.trash/`. Same convention as note delete.
**Response:** `204 No Content`.

---

## Admin (require `X-Admin-Token` header)

### `GET /api/admin/config`
**Response:** the full config object, `admin_token` included.

### `POST /api/admin/config`
**Body:** partial update, any of `{"admin_token", "rw_paths", "site_name"}`; absent keys stay unchanged (an empty `admin_token` is ignored). Any other key → `400`; an `rw_paths` entry with `..` or an absolute path, or an invalid `site_name` → `400`. Atomic write to `appdata/config.json`.
**Response:** the updated config object.

### `POST /api/admin/restart`
Re-execs the binary in place via `syscall.Exec`. Container orchestrator brings it back up automatically (or it just restarts in-process).
**Response:** `204 No Content`.

When `admin_token` is empty, all admin endpoints return `403 admin not configured`.

---

## WebDAV

### `* /webdav/<vault>/<path>`
Read-only WebDAV mount over the entire vaults dir. Method allowlist:
- `GET`, `HEAD` — fetch a file or list a collection
- `OPTIONS` — capabilities (advertises `Dav: 1, 2`)
- `PROPFIND` — enumerate

Mutating verbs (`PUT`, `DELETE`, `MKCOL`, `COPY`, `MOVE`, `LOCK`, `PROPPATCH`, `UNLOCK`) return `405 Method Not Allowed`.

Use case: point Obsidian Mobile, GoodReader, Files.app, or any generic WebDAV client at `https://notes.example.com/webdav/<vault>/`.

The endpoint exposes everything under the vaults dir, including `.obsidian/`, `.trash/`, `.smart-env/`. Filter at your reverse proxy if you want to hide them.

---

## MCP

Read-only Model Context Protocol endpoint for agents, over the same index the SPA reads. Full guide: [mcp.md](mcp.md).

**Auth:** `Authorization: Bearer <key>`, where the key was minted by `POST /api/mcp/clients`. Never `Remote-User`: `/mcp` is exempt from `require_user` and authenticates itself. A request with any `Origin` header gets `403`; a missing or unknown key gets `401` with `WWW-Authenticate: Bearer realm="vaultreader"`; `Content-Type` must be `application/json` (`415` otherwise); 240 requests/minute per key gets `429`.

### `POST /mcp`
One JSON-RPC 2.0 message, or an array of them. Methods: `initialize`, `ping`, `tools/list`, `tools/call`. Notifications (no `id`) get `202` with no body, as does a batch made only of notifications.

**Response:** `200` with the JSON-RPC object (or array). Errors use the standard codes: `-32700` parse, `-32600` invalid request, `-32601` unknown method, `-32602` unknown tool or bad `tools/call` params. A tool that fails (unknown vault, note not found, out-of-scope vault) answers `200` with `isError: true` in the result instead of a JSON-RPC error.

`GET /mcp` and `DELETE /mcp` return `405`: the transport is stateless and offers no SSE stream.

Tools: `list_vaults`, `search_notes`, `read_note`, `get_backlinks`, `resolve_note`, `list_recent`, `list_tags`. None of them writes.

### `GET /api/mcp/clients`
**Response:** `{"clients": [{"id", "name", "vaults", "created_at", "created_by", "last_used"}]}`. No keys, no hashes.

### `POST /api/mcp/clients`
**Body:** `{"name": "laptop-agent", "vaults": ["personal"]}`. `name` required (≤ 64 characters); `vaults` optional, empty or absent means every vault, and each name must exist.

**Response:** `201` with `{"client": {...}, "key": "vrmcp_…"}`. The key is returned here and nowhere else; only its SHA-256 is stored.

### `POST /api/mcp/clients/revoke`
**Body:** `{"id": "mc_…"}`, or `{"id": "*"}` to revoke every key.
**Response:** `{"revoked": 1}`; `404` when the id is unknown.

`/mcp` and `/api/mcp/clients*` answer `404` when `features.mcp` is `false`.

---

## Static assets

Anything not matched by the routes above falls through to `http.FileServer(http.FS(staticFiles))`:

- `/index.html`, `/style.css` — the SPA shell
- `/codemirror.bundle.js`, `/mermaid.min.js`, `/katex.min.js`, `/katex-auto-render.min.js`, `/cytoscape.min.js`, `/alpine.min.js` — third-party libs
- `/katex.min.css`, `/fonts/*.woff2|.woff|.ttf` — KaTeX styling
- `/logo.svg` — app logo / fallback vault icon

Served straight from the embedded FS — no disk read, no network.

---

## Headers honored

- `X-Real-IP`, `X-Forwarded-For` — used by the rate limiter to identify the real client behind a proxy.
- `X-Admin-Token` — admin auth.
- `Remote-User` — actor for `audit.jsonl` / `created_by`; mandatory when `require_user` is on.
- `Content-Type` — required on uploads (must start with `image/`).
- `If-Match`, `If-None-Match` — **not** honored. Conflict detection uses `?ifMTime=` query param instead.

## Headers emitted

- `Content-Type: application/json` for all JSON responses.
- `Content-Type: text/html; charset=utf-8` for the SPA shell.
- `Content-Type: <inferred>` for `/api/file` and `/api/vault-icon`.
- `X-Content-Type-Options: nosniff` on every raw vault file; `Content-Security-Policy: sandbox` on raw `.html/.htm/.xhtml/.svg/.xml`.
- Share page: `Content-Security-Policy: script-src 'nonce-…'; object-src 'none'; base-uri 'self'; form-action 'none'`.
- Gzip is applied transparently by the `gzipMiddleware` when the request advertises `Accept-Encoding: gzip`.

## Status codes used

| Code | When |
|---|---|
| 200 | Successful GET / PUT |
| 201 | Successful note/folder create |
| 204 | Successful destructive op (delete, restore, etc.) |
| 400 | Invalid vault/path/body shape |
| 401 | `require_user` is on and `Remote-User` is missing |
| 403 | Admin auth failure, write to a non-RW path, or writable share on an instance that disables it |
| 404 | Note / share / file not found, or the route's feature is disabled on this instance |
| 405 | Wrong HTTP method on a method-restricted endpoint |
| 409 | Conflict (note already exists, or file changed on disk) |
| 500 | Server error (rare; usually fs problems) |
