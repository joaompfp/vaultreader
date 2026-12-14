# Changelog

All notable changes to VaultReader. Most-recent first.

## Unreleased

**Fixed**
- **Unsaved edits are no longer lost when you leave a note.** Opening another note or file, browser Back/Forward, or a legacy `#vault/path` link within the 1.5 s autosave window used to drop the edits silently; with a slow load the pending save could also fire against the *next* note and raise a false "Note changed on disk" dialog over it. Leaving now first writes the edits. If they cannot be written (the disk copy changed, or the save failed) the note stays open with its edits, and a conflict or "Not saved" dialog says why. The autosave timer also only ever writes the note it was armed for.

**Changed**
- **`POST /api/admin/config` is a partial update**: only the keys in the body (`admin_token`, `rw_paths`, `site_name`) change. Before, a body without `rw_paths` cleared them.
- **Source layout.** Go code moved from the repo root into `internal/server/` (one `package server`, same files); `cmd/vaultreader/main.go` only parses flags and calls `server.Run`; the SPA moved to `web/static/`, embedded by `web/embed.go`. Build with `go build ./cmd/vaultreader`. Behaviour, flags and the `-X main.version` stamp are unchanged.

**Added**
- **MCP endpoint for agents.** `/mcp` serves a read-only [Model Context Protocol](docs/mcp.md) endpoint over the existing index: `list_vaults`, `search_notes`, `read_note`, `get_backlinks`, `resolve_note`, `list_recent` and `list_tags`. Keys are minted with the admin token (`POST /api/mcp/clients`), optionally scoped to a set of vaults, stored as SHA-256 only in `appdata/mcp_clients.json`, rate-limited per key and revoked without a restart. The endpoint is stateless Streamable HTTP (no SSE stream, no session header), refuses any `Origin` header, authenticates itself rather than trusting `Remote-User`, and cannot write. New `mcp` feature flag: on by default, off in the team-instance example.
- **New logo**: a notebook with a red bookmark ribbon replaces the vault-dial mark. `logo.svg` is the favicon (light/dark via `prefers-color-scheme`); the sidebar draws the same `#mark` with `<use>`, coloured by the theme's `--text` and `--accent`, so it follows the in-app theme toggle and is two-tone instead of a one-colour mask.
- **About tab header** with the logo at 72 px, the app name and a one-line description. The version row now shows the running build (`/api/instance` `version`) instead of a hard-coded `v1.8.0`.
- **Recent notes in the sidebar.** A **Folders | Recent** switch in the sidebar header; **Recent** lists the 100 most recently modified notes across all vaults, newest first, with their age and folder, and refreshes after each save and every 30 s while shown. The choice is remembered per browser. Backed by the new `GET /api/recent[?limit=N]`, served from the in-memory index.
- **`site_name` config option**, editable in **Settings → Admin**: the browser tab title (default `VaultReader`), rendered into the shell's `<title>` and reported by `/api/instance`. The Admin tab has an admin-token field (kept in the browser's `localStorage`) and now sends it as `X-Admin-Token`; before, its admin calls (including **Restart container**) always got `403`.
- **`analytics` config option** (Umami): `{"umami_script": "/js/u/script.js", "umami_website_id": "<uuid>"}` adds a deferred Umami tag to the SPA shell's `<head>`. A leading-`/` script is site-root and is not given the `base_path` prefix; an `https://` script adds its origin to the shell CSP's `script-src` and `connect-src`. Both keys are required and validated at startup (UUID id; site-root path or https URL). Share pages never get the tag.

## v0.1.1 — 2026-10-09

Security fix release. Upgrade if teammates or share links can write to your vaults.

**Security**
- **Writes to hidden (dot) paths are refused.** Any write whose cleaned vault-relative path has a segment starting with `.` (`.git`, `.obsidian`, `.trash`, …) now gets `403` ("hidden paths … are not writable"), whatever `rw_paths` say. Before, a user allowed to write a folder could write `.git/hooks/…`, `.git/config` or `.obsidian/plugins/…/main.js` inside it, code that a host-side git script or Obsidian desktop then runs. The check sits in the writable-path test used by every write: note create/save/delete, move (both ends), folder create/delete/rename, image upload (note path and written file), attachment delete, trash restore (destination), editable share creation and share-link saves. The trash keeps working: VaultReader's own delete, restore and empty code writes `.trash`. Reads are unchanged.

**Changed**
- **DOCX cover placeholders match fewer style names.** On a title page, a paragraph style starting with `CoverTitle` gets the note title and one starting with `Date` (other than Word's built-in `Date`) gets today's date. A content control tagged exactly `Title`, or starting with `CoverTitle`, gets the title, and one tagged exactly `Date` gets the date. Other `Title…` keys such as `TitlePageBackground` or `title-logo` are no longer overwritten, and tags such as `DateFormat` are left alone.
- The container image ships `LICENSE` and `THIRD_PARTY_NOTICES.md` in `/usr/share/doc/vaultreader/`.
- Docs: `docs/team-instance.md` warns against host git scripts, Obsidian plugins and agent instruction files (`CLAUDE.md`, `AGENTS.md`) in folders teammates can write. `SECURITY.md` no longer claims share links are signed; they are bearer tokens. Copyright line added to README and third-party notices.

## v0.1.0 — 2026-10-09

First public release of VaultReader: a self-hosted, read/write web app for Obsidian-style markdown vaults, published as a multi-arch image at `ghcr.io/joaompfp/vaultreader`. The entries below summarise what changed on the way to this release.

**Added**
- **`demo_mode`** config option: `/api/instance` reports it and the UI shows a dismissible "Public demo — changes are reset every hour" banner.
- Community files: `CONTRIBUTING.md`, `SECURITY.md`, issue and pull-request templates.
- **`export_docx` feature**: DOCX export (and its template listing) is on only when `officecli` is on PATH at runtime and not switched off in `features`; otherwise both routes 404 and the UI hides the export entries.
- **Docs**: rewritten README (quick start, team-instance summary, dated comparison table), new `docs/team-instance.md` (second container, forward-auth with Authelia or oauth2-proxy, audit log format, per-author git history recipe), README images in `docs/img/` generated by `make screenshots` (`scripts/screenshots.mjs`, Playwright against the demo vault). The demo vault gains a small `Projects/` folder.
- **Multi-arch image** (linux/amd64 + linux/arm64) with a SHA-256-verified officecli download, a `Makefile`, GitHub Actions CI and a tag-triggered release workflow publishing to `ghcr.io/joaompfp/vaultreader`.

**Security**
- **Writable-path check judges the cleaned path**: `rw/../ro` no longer passes as being under `rw`.
- **Folder rename checks writable paths** on both the source and the destination, as move already did.
- **Editable shares honour writable paths**: a writable share can only be created for a writable path, and each save through it re-checks the path.
- **Emptying the trash checks writable paths**: only entries whose original path is writable are deleted, for a single entry and for empty-all.
- **Upload checks the written path**: the image lands in `<note dir>/attachments/`, and that path must be writable, not only the note path.
- **Share-link saves ignore `Remote-User`**: `/share/` routes run without forward-auth, so a client could put any name into the audit log with a forged header. Changes made through a writable share link are now recorded as user `share`.
- **Raw vault files are never content-sniffed**: `/api/file`, share files and WebDAV send a server-chosen `Content-Type` with `nosniff`, and sandbox everything but media and PDF.
- **Note HTML is sanitised with DOMPurify** before it reaches the page (fails closed).
- **The SPA shell sends a Content-Security-Policy**, plus `nosniff` and `Referrer-Policy: same-origin`.

**Fixed**
- **Path-style wikilinks count as backlinks** and graph edges (`[[folder/note]]`, not only `[[note]]`).
- **Mermaid edge labels** render with their text instead of as empty boxes.
- Callouts written the usual Obsidian way (`> [!info] Title` with the body on the next `>` line, or `> [!warning]` with no title) now render as callouts; before, only a title followed by a blank `>` line worked, and the untitled form used the body as its title.
- Closing the graph while it is still animating no longer throws `Cannot read properties of null (reading 'zoom'/'animate')`: pending layout/label timers are cancelled on close.
- Proxy peers are parsed with `net.SplitHostPort`/`netip`, so IPv6 (`[::1]:port`, ULA) peers are trusted correctly in the rate limiter and share-URL derivation.
- `base_path` rewriting is limited to `<head>` and the editor bundle tag (inline JS is never touched) and is computed once at startup; the WebDAV handler is built once.
- Release workflow: exact changelog heading match (v1.0.1 vs v1.0.10), pre-release tags (`-`) do not move `latest` and are marked as pre-releases, re-runs are idempotent.

**Changed**
- **`share_base_url` is derived when unset**: `<scheme>://<host><base_path>/share/` from the request (scheme from `X-Forwarded-Proto` when the peer is a trusted proxy, else the connection's TLS state). `/api/instance` returns the derived value. Previously the default was a hardcoded host; set `share_base_url` explicitly to keep a public alias such as `https://example.com/notes/`.
- **DOCX title pages are template-generic**: any template with a `<w:titlePg/>` title page keeps it; a title-page paragraph whose style ID or content-control tag (case-insensitive) equals or starts with `CoverTitle`/`Title` gets the note title, one starting with `Date` gets today's date. Word's built-in `Title`/`Date` paragraph styles are not placeholders (exact style IDs are skipped; content-control tags with those values still count). Templates without a title page get no substitution. Previously this only applied to templates under a specific folder with specific style names.
- **Vault order is configurable**: new optional `vault_order` (vault names listed first, the rest alphabetically). The built-in order list is gone; without `vault_order` vaults are alphabetical.
- Share page footer links to the project repository.
- Go module path is `github.com/joaompfp/vaultreader`.
- Tests, docs and examples use neutral names (`team`, `alice`/`bob`, `*.example.com`).

## 2026-10-09 — CSP on the SPA shell + outline crash fix

**Security**
- `/` and `/n/*` now send a `Content-Security-Policy` (`connect-src 'self'`, `object-src 'none'`, `base-uri 'self'`, `form-action 'self'`, `frame-ancestors 'self'`; scripts still need `'unsafe-inline'`/`'unsafe-eval'`), plus `X-Content-Type-Options: nosniff` and `Referrer-Policy: same-origin`. Second layer behind DOMPurify. See `docs/security.md`.

**Fixed**
- **Team instance: no more `/api/sync-status` 404 + `stats:` console error on load.** `refreshStats()` fetched sync status unconditionally (and its 404 made the whole stats load fail, so the note count stayed 0); sync status is now only fetched via `refreshSyncStatus()` when `feat('sync_status')`.
- **Rate limiter no longer breaks image-heavy notes.** GET/HEAD of `/api/file`, `/api/vault-icon` and embedded static assets skip the 240 req/min/IP limiter (read-only, cacheable); a note with ~150 embeds used to 429 its own images and then the app's API calls. Mutating `/api/*`, `/share/*`, `/webdav/` and the shell stay limited.
- **Red "Cannot read properties of undefined (reading 'after')" banner** when opening notes whose raw-HTML `<h1>`–`<h3>` headings repeat (e.g. pasted tables with repeated section headers). Goldmark gives raw HTML headings no id, so the outline's `id:text` x-for key collided, and Alpine 3.14's x-for crashed on the duplicate key — then kept erroring on later navigation (Back/Forward). The outline is now keyed by position.
- **Outline works for raw-HTML headings.** Id-less `<h1>`–`<h3>` get a positional `h-<index>` id in the rendered preview (and in the outline), so clicking them scrolls and scroll-spy highlights them; no row is marked active before the first scroll-spy hit.

## 2026-10-09 — Team instance

A colleague can now edit one shared folder (e.g. `work/team`) collaboratively without seeing anything else. Model: **a second container on the same image** with a physically isolated mount, not per-user ACLs.

**New**
- **Per-instance config** (`config.go`): `require_user`, `share_base_url`, `default_note`, `features.{shares,share_writable,webdav,sync_status,trash_empty}`. Defaults reproduce the old behaviour; a disabled feature's route returns 404; an unknown feature key fails startup. Replaces the hardcoded share prefix and the hardcoded default note in `index.html`.
- **Identity** (`identity.go`): `Remote-User` is read for attribution; with `require_user: true` requests without it get 401 (`/share/*` and `/health` exempt). Unauthenticated on the main instance (attribution only).
- **`GET /api/instance`** (version, user, features, rw_paths, share base URL, default note); the SPA hides disabled UI and shows user + build in the footer. `/health` now returns `{"status":"ok","version":"<sha>"}`.
- **Audit log** (`audit.go`): append-only `appdata/audit.jsonl` (save/create/upload/move/delete/restore/share/revoke). Share entries record `created_by`. In the reference deployment a host-side timer (every 5 min) turns the logs into per-author `vr(<user>)` git commits; remaining changes are committed as the fallback author. It stages only files `git status --porcelain -z` reports, so vanished or ignored paths cannot wedge a run.
- **30 s stat rescan** (`rescan.go`): edits made outside the app (Obsidian, Syncthing, the other instance) reach search/backlinks without a restart.
- **Open-note freshness** in the UI: `GET /api/note?...&meta=1` returns `{mtime,size}`; the page re-checks on focus and every 60 s, reloads a clean preview silently, and warns (never overwrites the buffer) when you are editing.
- **Single deploy entry point** (in the reference deployment): a script stamps the git SHA, builds once and recreates both containers. `go test` runs in the Docker builder stage. A health check alerts (never deploys) on image drift between the two containers (`/health` reports the version).
- **Infra**: the team container sits on its own Docker bridge (off the shared proxy network); Authelia rules for the team group, a public `/share/` bypass for the team site, and a `deny` wall for the `external` group on every other host of the domain. See `docs/authelia.md`.

**Fixed (security)**
- **Trash restore** accepted arbitrary paths: it now only takes `.trash/<name>`, validates the decoded destination with `safePath` and requires it to be writable.
- **DOCX template listing** scanned ancestors outside the vault for `path=../..`; ancestors are now confined with `safePath`.
- **`.trash` search leak**: the index and rescanner skip every dot-directory, so soft-deleted notes no longer appear in search, graph or backlinks.

**Fixed (final review)**
- **Stored XSS via note HTML** (critical): note HTML reached `x-html` unsanitised, so a note written on the team instance could run script on the main instance. Every vault-derived HTML sink now goes through vendored DOMPurify (`static/purify.min.js`, fails closed); Mermaid runs `securityLevel: 'strict'` and shows parse errors as text; raw `.html/.htm/.xhtml/.svg/.xml` files are served with `Content-Security-Policy: sandbox` and every raw file with `nosniff`; the share page gets a nonce-only `script-src` CSP and an escaped title.
- **Trash restore** no longer overwrites a note recreated at the original path: `409 a note already exists at the original path`.
- **Conflict detection** is exact: PUT `/api/note` 409s whenever `ifMTime` differs from the on-disk mtime (the 1-second slop let a concurrent write be overwritten), and the open-note freshness check treats any mtime difference as a change.
- **Committer**: resets its offset when `audit.jsonl` shrinks (rotation/truncation), runs `git reset -q` before each window so pre-staged files are not swept into an author's commit, and uses `GIT_LITERAL_PATHSPECS=1`. `work/.gitignore` ignores Syncthing and `*.tmp-vaultreader` temp files.
- **Config**: `config.json` is decoded strictly — an unknown key (e.g. `require_usr`) fails startup.
- **Shares**: the share popover and Settings → Shared list show `by <user>` (`created_by`); the share page says "Editable" only when the share is writable *and* `share_writable` is enabled.
- **Tests** pin `require_user` edge cases (`//api/vaults` 401, `/share/../api/vaults` 301, POST without user 401).
- **Infra**: the team container runs with `no-new-privileges`; its `/share/` router uses a public rate-limited middleware chain (rate limit + public headers).
- **Rescan**: the rescanner snapshots before the startup index build, so files edited during the build are re-read on the first pass.
- **Raw-file content sniffing** (XSS): `/api/file`, `/share/<token>/file` and direct file shares now always set their own `Content-Type` (hardcoded media/PDF map; text-like files as `text/plain`, the rest `application/octet-stream`) and sandbox everything except media and PDF, so a `.md` or extensionless file starting with `<!--`/`<div` can no longer be sniffed into same-origin HTML; the share page CSP adds `frame-src 'none'; child-src 'none'`.
- **WebDAV sniffing**: `/webdav/` GET/HEAD use the same server-chosen `Content-Type` as `/api/file`, and every WebDAV response carries `nosniff` + `Content-Security-Policy: sandbox`; vault-icon responses send `nosniff`.

**Changed**
- Index now follows symlinked files (symlinked directories are still not followed) and keeps a note in the index on a transient read failure instead of evicting it.
- The walker prunes `node_modules` and `.sync-conflict` directories.
- Docs: `security.md` (team model, audit log), `configuration.md`, `api.md`, `authelia.md` (team instance), `CLAUDE.md` refreshed (file map, deploy, image, tests).

## 2026-05-27 — fix(mobile): teleport share popover to body

The share/export popover was invisible on Android Chrome and iOS Safari — the popover rendered at the right viewport coordinates but its painting layer got clipped to `#toolbar`'s content box. The toolbar combines `overflow-x:auto; overflow-y:hidden` with `-webkit-mask-image` on mobile, and that combo defeats `position:fixed` escape on WebKit/Blink in spite of what the spec says.

Fix: wrap `.share-pop` in `<template x-teleport="body">` so Alpine moves it out of the toolbar at runtime. The popover keeps the same Alpine scope (`sharePopoverOpen`, `noteShares()`, `@click.outside`) but is now a direct child of body, with no overflow/mask ancestor to clip it.

## 2026-04-30 — Stage 1: backend modularization

`main.go` (3,588 lines, single file) split into 18 focused `package main` siblings — pure organisational change, runtime byte-identical (Go's package scope concatenates files at compile time, so the resulting binary is the same):

```
main.go           139  (was 3,588 — flag setup + mux + main() only)
data.go           100  shared types, regexes, goldmark init, embed.FS
http.go            98  gzip middleware, JSON helpers, rate limiter
admin.go          180  server struct, AdminConfig, config persistence, admin endpoints
markdown.go       339  rendering, embeds, wikilinks, callouts, frontmatter
index.go          206  NoteIndex methods + helpers (buildAll, resolve, getBacklinks)
search.go         370  query operators, parseSearchQuery, searchVault
notes.go          764  note + folder CRUD, save, upload, search HTTP, resolve, templates, backlinks
files.go          184  buildTree, handleFile, handleVaultIcon, vaultPath, safePath
vaults.go          68  vaultOrder, handleVaults, handleTree, handleIndex
shares.go         461  ShareEntry, ShareStore, share handlers + share-page renderer
trash.go          191  trash naming, list/restore/empty
attachments.go    194  AttachmentItem/Ref, handleAttachments, refcount
stats.go           71  VaultStat, StatsResponse, handleStats
sync.go            69  Syncthing status (TLS-insecure for self-signed)
tags.go           118  tag aggregation across all vaults
graph.go          175  handleGraph (vault/folder/ego scopes for cytoscape)
webdav.go          37  read-only WebDAV mount with method allowlist
```

**Driver:** future feature velocity. Each file now answers one question (where does sharing live? `shares.go`. Where's wikilink resolution? `markdown.go`). Adding a feature touches one focused file ≤500 lines instead of scrolling through `main.go`.

**Verification:** every endpoint smoke-tested after every commit; final integrated smoke test exercises all 14 module surfaces (vaults, writable-paths, stats, note, search, graph, tags, attachments, trash, templates, sync-status, shares, file/icon, traversal-block, webdav, /, /health) — all passing. Baseline `/api/vaults` byte-identical at every commit.

**Stage 2 (frontend modularization) was attempted and abandoned 2026-04-30.** The progressive-override / ES-modules approach raced Alpine 3.x's auto-bootstrap — by the time the mixin module graph finished loading, Alpine had already constructed the component from the (now-incomplete) inline factory. Sidebar broke (file icons rendered as literal "undefined"). All Stage 2 commits were reverted before reaching `main`; the broken `refactor/frontend-modules` branch was deleted. The inline `vaultApp()` factory remains in `static/index.html`, organized into ~50 well-named sections via comment dividers.

## 2026-04-29 — Per-kind icons + toolbar gating for non-md items

- **Per-kind icons in the sidebar** so a folder of mixed types is scannable at a glance. `.fl-kind-image` (blue picture-frame icon), `.fl-kind-pdf` (red doc-with-lines), `.fl-kind-code` (green `</>`), `.fl-kind-media` (amber play triangle), `.fl-kind-file` (neutral generic doc), `.fl-kind-note` (default doc — same as before). Dark-mode palette tuned for legibility on dark backgrounds.
- **Toolbar adapts when a non-md viewer is active.** Hides the buttons that don't apply to binary files: edit/preview toggle, copy-body, paste-append, backlinks, "Editable share" option in the share popover. Keeps the ones that still make sense: copy-wikilink, copy-path, share, settings.
- **Share-page handler now serves non-md files as raw bytes** instead of running goldmark over binary content. Sharing a PNG / PDF / audio file via `/share/<token>` now serves the file directly with the right `Content-Type` — the browser renders it natively (image, PDF viewer, download). Markdown rendering path is unchanged for `.md` shares.

## 2026-04-29 — Sidebar lists non-md files; inline image/PDF/text viewer

- **`buildTree` no longer filters by `.md`** — every non-skipped file appears in the sidebar with an extension chip on the right (e.g. "PNG", "PDF", "PY"). Note rows look as before (basename without `.md`); non-note rows show the full filename + chip.
- **Inline file viewer** for non-`.md` items. Click an image/PDF/text file in the sidebar (or hit a deep URL like `/n/<vault>/path/to/img.png`) and the main pane swaps from markdown preview to a viewer panel with: file path + size header, an "Open" button to pop out, and the appropriate inline element. Supported: images (`png/jpg/gif/webp/svg/bmp/avif`), PDFs (browser-native via `<iframe>`), plaintext / source code (`txt/json/yaml/csv/log/ini/conf/toml/sh/py/js/ts/go/rs/css/html/xml/sql/env`), audio (`mp3/wav/ogg/flac/m4a/aac/opus`), video (`mp4/webm/mkv/mov/avi`).
- **Unknown extensions** open in a new tab (`/api/file?…`) so the browser decides what to do — keeps the viewer palette small without cutting off less-common formats.
- **`TreeNode` gains an `Ext` field** — empty for `.md` so existing frontend code paths keying on "no ext means note" stay correct without churn.
- **Routing** (`_routePath`) now dispatches by extension: `.md` → `openNote`, supported types → `openViewer`, fallthrough → `openNote` (which 404s gracefully). Reload, back/forward, deep links, and bookmarks all work for non-md files too.

## 2026-04-29 — Copy/paste flows for agent workflows

- **Copy button on every rendered code block** (top-right of each `<pre>`, fades in on hover). Click → copies the code text to clipboard with a brief tick. Idempotent: works after every render, plays nicely with the Mermaid replacement pass (skipped for mermaid blocks since they're swapped to SVG).
- **"Copy note body" toolbar button** — copies the active note's markdown without the YAML frontmatter to the clipboard. Different from the existing "Copy wikilink" button (which copies just `[[name]]`). For pasting note content into agent conversations cleanly.
- **"Paste-append to note" toolbar button** — reads the OS clipboard and appends it to the end of the active note (with one blank-line separator), autosaves, and shows a 6.5-second undo toast. Click Undo → reverts the file to its pre-paste state via a regular conflict-aware PUT. Disabled (greyed out) when the path isn't writable.
- **New public endpoint `GET /api/writable-paths`** — returns just the `rw_paths` array (no admin token needed). The full `/api/admin/config` is still gated. Lets the SPA gate write-related UI (paste-append, future flows) without requiring the admin token. Knowing which paths are writable isn't sensitive — the writes themselves are gated server-side.
- **Generic action-toast factory (`showActionToast`)** — undo-toast pattern was previously hardcoded for trash-restore. Now any flow can pass a custom undo callback (`_undoFn`) to `undoToast`; falls back to the trash-restore behaviour when absent. Used by the paste-append undo.

## 2026-04-29 — Copy-path button on the breadcrumb row

- **Small copy button on the breadcrumb row** (left of the frontmatter toggle, right edge of the row). Click → copies `vault/path/to/note.md` to the clipboard for pasting into agent conversations or scripts. When no note is open, copies the active vault + current folder (`vault/path/to/folder`). Tick + crimson confirmation for 2s. Doesn't touch the breadcrumb segment click handlers — those still navigate.

## 2026-04-29 — `examples/` scaffold for first-clone experience

- **`examples/vaults/demo/`** — a 9-note sample vault that ships in the repo. Includes a Welcome page, a syntax showcase covering every renderer feature, a wikilinks-in-tables demo (regression cover for the alias-pipe fix), a daily note, four cross-linked notes for the graph view, a meeting template, two SVG image assets, and a vault icon. Notes are intentionally Obsidian-compatible — drop them into Obsidian and they'll render the same.
- **`examples/appdata/`** — seed `config.json` (empty admin token + `rw_paths: ["demo"]`), empty `shares.json`, and `icons/demo.svg`. Lets a fresh clone boot to a working install with a single `docker run` (bind-mount `examples/vaults` and `examples/appdata`).
- **`examples/README.md`** — what's there, how to use it, how to pivot to your own vaults. Top-level README's Quick Start now points at the demo seed.
- **Compatibility fix:** `renderWikilinks` and `renderWikilinksPlain` now strip a trailing `\` from the wikilink name. Obsidian's manual `\|` escape inside table cells (used by some users to work around the alias-pipe collision) was leaving `name\` as the lookup key, breaking resolution. The escape is no longer necessary (the `protectWikilinkPipes` pre-pass handles it) but is now backwards-compatible.
- Synced docs: `docs/features.md` (toolbar share button + popover entry), `docs/syntax.md` (wikilinks-in-tables explainer), `docs/configuration.md` + `docs/api.md` (corrected `/api/vault-icon` query param: `?vault=` not `?name=`), README.md (Quick Start, share-button bullet, callouts bullet).

## 2026-04-29 — Share-from-toolbar + wikilink/table fix

- **Share button on the main toolbar** (next to copy-wikilink) with a per-note popover. When the active note has any active share, the button turns crimson and shows a small badge with the count; the popover lists each link with one-click Copy / Open / Revoke. When unshared, the popover offers three quick-share options (read-only · no expiry / read-only · 7 days / editable · no expiry) plus a "More options…" link to the full create-share modal. No more digging through Settings → Shared to find out which open note is shared.
- **Fix: wikilink with alias inside a markdown table** (`[[name|alias]]` in a table cell) — previously the `|` was eaten by goldmark's table parser as a column boundary, splitting the link across two cells (rendering as raw `[[name`). Added a pre-pass (`protectWikilinkPipes`) that swaps the alias pipe for a sentinel before goldmark sees it, restored after rendering. Applies to both internal preview and shared notes.

## 2026-04-29 — Callouts + parity polish

- **Obsidian callouts (`> [!type] Title`) now render as styled blocks** in both the internal preview and shared notes. Eight type families with Obsidian-compatible color codes (info/tip/success/warning/failure/question/quote + generic), light + dark palettes, fold-marker (`-` suffix) accepted. Unknown types render as a generic `.callout`. Implemented as a regex post-pass over the goldmark blockquote output (`renderCallouts`) — no goldmark extension dependency.
- **Wikilinks now render in shared notes** as plain styled spans (`renderWikilinksPlain`) — visible as the alias text, no clickable navigation off the share. Previously wikilinks rendered as raw `[[name|alias]]`.
- Synced docs: `docs/syntax.md` now documents callouts (was previously listed under "not handled").

## 2026-04-29 — Shared-note image rendering

- **Fix: images broken in shared notes accessed via `/notas/<token>` proxy alias.** The rewriter was emitting absolute `/share/<token>/file?…` URLs; on the public apex host (e.g. `example.com`) the `/share/*` path has no Traefik route, so every embed 404'd. Switched to path-relative URLs (`file?path=…` + `asset?name=…`) anchored to a `<base href="<token>/">` tag. Works under both `/share/<token>` and `/notas/<token>` without the server needing to know the proxy prefix.
- **Plain markdown images now resolved against the note directory.** Previously only Obsidian wikilink embeds (`![[img.png]]`) reached the share-file route — `![alt](sub/img.png)` syntax leaked the literal `sub/img.png` href, which the browser tried against `/notas/...` and 404'd. Now both forms route through `file?path=…`. Fixes embeds in notes that use vanilla markdown image syntax (e.g. converted-from-PDF reports).

## 2026-04-29/30 — Polish wave (Tiers 1–4)

A second wave of work driven by daily-use feedback. Twenty-plus features and fixes across a single user session, mostly small and ergonomic. Rolled out in four "tiers" (the planning rationale is captured in commit messages).

### Graph view — visual + interaction overhaul
- **Switched layout from `cose` (compute-then-place) to `cola` (live force simulation)** via `cytoscape-cola`. The graph now visibly settles from chaos over a few seconds; dragging a node ripples through the rest of the graph in real time. Bundle: +78KB cola + 22KB cytoscape-cola.
- **Live reflow on drag** — `grab`/`free` events restart cola for 1.5s, so the graph keeps wobbling for a couple of seconds after you let go. Inertia, basically.
- **Moebio-inspired visual polish**: smaller nodes (5–14px) with text-opacity hidden by default, curved bezier edges that are visible against dark backgrounds, hover-to-light-up-neighborhood with rest-fade-to-0.12, center node rendered as an outlined accent ring instead of a solid red blob.
- **Three scope modes** with a clickable scope-breadcrumb: all-vaults, single-vault, **folder-scoped** (`?folder=…`), **ego graph** (`?center=vault:path&depth=N`, 1–5 hops via outbound + inbound). Toolbar graph icon picks the smallest meaningful scope based on what's open.
- **Per-graph depth ± controls** when in ego mode. Shift-click any node to re-center the graph there; Cmd/Ctrl-click opens the note in a new tab.
- **Zoom-aware label visibility** — labels hidden until rendered font ≥ ~14px so default-zoom views are geometry-only, hover/lit nodes always show labels.
- **Smaller fonts (8/11) + longer simulation** (7–9s initial, 3.5s post-drag) for a weighty feel.

### Editor UX (Tier 1)
- **Search ranking** — title-match (×20) > filename-match (×5) > body-occurrence (×1, capped 5), plus 0–3 recency boost over 30 days. Top 20 by score per vault. Old behavior kept the first 20 in filesystem order; recently touched notes used to sink under stale archives.
- **Alt+← / Alt+→** for back/forward through visited notes (wraps `window.history.back/forward`). Skipped in text inputs / editor.
- **Paste/drop image in preview mode** — uploads + appends `![[…]]` at end of note + saves with conflict detection + re-renders. No edit-mode switch needed. Honors `isWritable`.
- **Rename warning** — new `/api/backlinks` endpoint; `promptRenameNote` checks before showing the rename input. If any notes link to it, surface a danger modal listing up to 5 affected titles + "Rename anyway".

### Editor UX (Tier 2)
- **Right-click on `[[wikilink]]`** in preview → context menu: Open · Open in new tab · Reveal in sidebar · Copy wikilink · Copy URL. Missing-link spans get "Create" + "Copy as text" instead.
- **Reveal in sidebar** via `Ctrl+Shift+L` or context menu. Switches to the note's vault, navigates `cwd` to its parent folder, smooth-scrolls the row into view.
- **Daily note opens in edit mode** with cursor at EOF when freshly created (existing dailies open in preview as before).
- **Whitespace normalization on save** — backend `saveNote` strips trailing space/tab per line and ensures exactly one trailing newline. Reduces git-diff noise when the same vault is edited from multiple tools.
- **Drag-and-drop sidebar items** to move into folders. File rows + folder rows are draggable; folder rows + the `..↑` row are drop targets with a dashed-accent outline on hover.

### Editor UX (Tier 3)
- **Undo toast for delete** — bottom-right toast for 6.5s after soft-delete. Click Undo → restores from `.trash/`. Bulk-aware (one combined toast for the whole batch).
- **Search across attachment names** — `/api/search` includes image filenames as `kind: "image"` results, scored lower than note matches. UI shows 🖼 prefix; click opens in a new tab.
- **Bulk select + bulk ops** — Cmd/Ctrl-click toggles, Shift-click range-selects, Esc clears. Bulk Move (reuses tree picker) + Bulk Delete (one combined toast). Selection clears on folder change.
- **Note templates** — `<vault>/templates/*.md` enumerated via new `/api/templates`. "+ New" → "From template…" picker. Placeholders `{{date}}`, `{{date:FMT}}` (custom YYYY/MM/DD/HH/mm/ss), `{{time}}`, `{{title}}` expand on creation. Drops user into edit mode at end of file.

### Editor UX (Tier 4)
- **Search operators**: `tag:foo` / `path:foo` / `title:foo` / `modified:>7d` / `modified:<2026-01-01`. AND together. Plain text after operators acts as the body substring filter as before. Operator-only queries (e.g. `tag:work modified:>7d`) return everything matching, sorted by recency.
- **Mermaid + KaTeX in shared notes** — both were previously not rendered at all (handleShareView didn't load the libs, AND Authelia would have blocked `/static/` even if it had). Fixed via new `/share/<token>/asset?name=…` route under the existing share-bypass; conditional script-tag injection (only if the page actually contains `language-mermaid` or math delimiters); KaTeX CSS font URLs rewritten to absolute share-asset URLs. Strict allowlist + extension check prevents leaked tokens from fetching arbitrary static files.
- **Skipped**: auto-link suggestions while typing (needs a clearer spec); WebDAV write-mode (Syncthing/Obsidian Sync handle this better); folder reorder (alphabetical only).

### Layout / look
- **Two-row toolbar** — buttons on row 1, full breadcrumb on row 2. Long paths now legible (segment max-width 240px, note-title max-width 480px).
- **Frontmatter toggle moved to right edge of breadcrumb row** with the count badge. Stats strip moved into the collapsible content. The dedicated stats row is gone.
- **Sidebar breadcrumb wraps over multiple lines** with a smaller, denser font (11px) and the last segment bolded — current location reads at a glance even on deep paths.
- **Properties strip back-references** — for non-orphan attachments, the Attachments tab shows up to 8 referencing notes as clickable chips (with H1-extracted titles).
- **Subtle CSS animations** — pop-in scale on modal/overlay/settings boxes (140ms), max-height transition on frontmatter expand (220ms), gentle 250ms fade on save-status indicator, CSS spinner replacing "Loading…" text in async tabs (attachments, graph, tags).

### Settings
- **Drop "Read-write paths" admin UI**, replace with a Vaults overview list. Each row shows icon, name, note count, and a "writable" tag if any rw_paths cover it. The hint at the bottom points at `appdata/config.json` for power users. `isWritable` and config gating remain unchanged at the backend.
- **Attachments tab gains a folder/name filter** — substring match, client-side.
- **Properties strip is now collapsible** — hidden by default behind the fm-toggle icon. Frees up vertical reading space.
- **Compact props row** — toggle is an icon with a count badge instead of "frontmatter (8 fields)" eating a whole row.

### Bugfixes
- **Trash naming overhaul (`VRTRASH_<base64>_<unix>` scheme)** — legacy `__→/` round-trip corrupted any file whose original basename contained `__` or started with `_`. New scheme encodes the full vault-relative path in base64-url, eliminating the entire class of round-trip bugs. Legacy entries keep working via `legacyDecodeTrashName` fallback.
- **Modal z-index 500 → 1100**, was rendering behind settings (`800`), making the "Revoke all share links?" confirm invisible.
- **`revokeAllShares` had `confirmOnly: false`** so the input box was visible on a pure-confirm danger modal — tab-to-confirm enforced "Name cannot be empty". Set to `confirmOnly: true`.
- **Bulk revoke** was using `POST` against a `DELETE`-only handler; replaced with batch endpoint `DELETE /api/shares/revoke-all` (no per-token rate-limit hits either).
- **Misleading "all vaults are read-only"** copy when `rw_paths` was empty — replaced with a hint that suggests what to add.
- **Goldmark HTML-escapes `&` to `&amp;`** in attribute values, breaking the regex that rewrote `/api/file?…` URLs to `/share/…/file?…` for share images. Now decodes the entity before parsing.
- **Tag-operator strict matching** — `tag:london` initially didn't catch `london-2026`; relaxed to substring match (still respects exact + hierarchical descendant rules first).
- **Outline class binding** rendered `[object Object]` because Alpine's `:class="[a, {b: c}]"` array+object form silently degrades in this Alpine version. Switched to string concat.
- **Frontmatter chip click race** — clicking a chip set `searchQuery` then opened the overlay, but the `$watch('searchOpen', …)` reset `searchQuery = ''` on open. Reordered: open first, set query in `$nextTick`.
- **Wikilink popup label visibility** in the cola layout regressed because `min-zoomed-font-size` was unreliable post-cola; switched to a JS zoom-event handler.

### Documentation
This entry. Plus refresh of README, ROADMAP, and the existing `docs/`.

## 2026-04-29 — Big feature wave

A two-day burst that took VaultReader from "polished reader with basic edits" to "Obsidian-flavored web client". Sequenced one feature at a time with browser smoke-tests after each commit.

### Added
- **Frontmatter chips.** Array values (`tags: [foo, bar]`) and known tag-like scalar keys (`tags`, `aliases`, `category`, `status`, `topic`, `project`, etc.) render as clickable rounded chips. Click a chip → opens search overlay pre-populated with that value.
- **Settings pane redesign with tabs**: General · Shared · Trash · Attachments · Admin · About. Each tab lazy-loads its data on activation. Live count badges on Shared and Trash tabs. The trash UI works for the first time — its `openTrash()` entry point was a dangling reference for ~5 days.
- **Outline / table-of-contents** right rail with scroll-spy. Toggleable per-browser. Smooth-scroll to clicked heading. Mobile becomes an overlay; auto-closes on click.
- **Note properties strip** — size, modified time (relative + absolute on hover), word count (strips frontmatter + code blocks), outgoing wikilink count, backlink count.
- **Pinned notes** via `pinned: true` frontmatter. Float to top of recents with 📌. Backed by a separate per-vault `vr-pinned-<vault>` localStorage key, so they survive recents-list churn.
- **Daily-note shortcut.** `Ctrl/⌘+D` opens or creates `daily/YYYY-MM-DD.md` with a minimal template. Idempotent.
- **KaTeX math.** `$$…$$` block, `\(…\)` inline. Bare `$…$` deliberately not consumed (currency conflicts: `$5 and $10` would false-match). KaTeX 0.16.11 bundled (~1.5MB total: JS + CSS + 60 fonts).
- **Conflict-aware writes.** PUT `/api/note?ifMTime=<unix>` returns 409 with the disk version's content if the file changed since the client's last GET. Resolution modal: Cancel · Take theirs · Keep mine (overwrite).
- **Attachment manager tab.** Walks every image in a vault and counts references via path-suffix scan over all `.md` files. Filter All / Orphans only. Per-image and bulk "Delete all orphans" (move to trash).
- **Graph view via Cytoscape 3.30.** Three scopes:
  - All vaults / single vault — whole-graph view.
  - Folder-scoped — pass `?folder=<vault-relative-path>`.
  - Ego-graph — pass `?center=<vault:path>&depth=N` (1-5 hops via outbound + inbound).
  Toolbar icon is context-aware: opens ego-graph rooted at the current note if any, folder-scoped otherwise. Header has a clickable scope breadcrumb and depth ± controls. Click a node = open the note; shift-click = re-center the graph; Cmd/Ctrl-click = open in a new tab. Center node renders larger and bolder.
- **Tag pane.** Toolbar tag-icon → 600px overlay with filter input + tag cloud. Aggregates frontmatter `tags`/`tag` across all vaults (463 unique in the author's main vault). Click any tag → search.
- **Saved searches.** `★ Save` button in search overlay → modal asks for a name. Up to 30 saved (LIFO; deduped). Empty-state of search shows the saved list with click-to-run.
- **WebDAV-out (read-only).** Mounted at `/webdav/`. Method allowlist: GET / HEAD / OPTIONS / PROPFIND. All mutating verbs return 405. Backed by `golang.org/x/net/webdav`.

### Changed
- **Mermaid v10.9 → v11.14.0.** Required for `block` diagram support (used in the new editor toolbar's mermaid-starter dropdown). Backwards-compatible with the existing flowchart / sequence / gantt / pie diagrams.
- **Modal overlay z-index 500 → 1100.** Was rendering behind the settings pane (z-index 800), making confirms invisible until you closed settings.
- **Toolbar graph icon now context-aware** (was always "all vaults"). Opens the smallest meaningful scope based on what's currently visible.
- **`PUT /api/note`** now returns `200 OK` with `{"mtime": <new>}` instead of `204 No Content`. Old clients ignoring the body still work.
- **Settings tabs** unified: previously separate `#admin-panel` and `#trash-overlay` are gone; both are now tabs. The toolbar gear icon opens settings on the Admin tab.
- **Editor toolbar** added 14 buttons (B, I, ~~, H, list, numbered, task, quote, inline code, code block, table, link, wikilink, mermaid-dropdown). Hidden under 700px.
- **Wikilink autocomplete** in the editor: type `[[` → popup with up to 8 results from `/api/search`; arrow keys + Enter to insert. Hand-rolled popup since the bundled CodeMirror lacks `@codemirror/autocomplete`.
- **Paste/drop image upload** to `<note-dir>/attachments/<note-base>-<unix>.<ext>` via new `POST /api/upload`. Reuses `isWritable` + `safePath` from note PUT.
- **CodeMirror toolbar shortcuts**: `Ctrl/⌘+B / I / E / K / L` for bold / italic / inline code / link / wikilink (when focus is in the editor).

### Fixed
- **Trash UI was completely non-functional** since 2026-04-24. The settings pane called `openTrash()` which was never defined; trash methods (`restoreTrashItem`, `permanentlyDeleteTrashItem`, `emptyTrash`) were called from the HTML but missing from the Alpine state. Reimplemented and wired up under the new Trash tab. Fixed `/api/trash/empty` endpoint mismatch (frontend was calling `DELETE /api/trash` which returns 405; now correctly hits `/api/trash/empty`).
- **Rate limiter shared one bucket** behind Traefik because every request had the same source IP (the Docker bridge). Now reads `X-Real-IP` / `X-Forwarded-For` (left-most hop) for real per-user buckets. Bumped baseline 120 → 240/min now that buckets are per-user.
- **Outline class binding** rendered `[object Object]` literally because Alpine's `:class="[a, {b: c}]"` array+object form silently degraded in this Alpine version. Replaced with string concat.
- **Frontmatter chip click race** — clicking a chip set `searchQuery` then opened the overlay, but the `$watch('searchOpen', …)` reset `searchQuery = ''` on open. Reordered: open first, set query in `$nextTick`.
- **Attachment refcount** caught only basename + vault-relative paths, missing Obsidian's note-relative `![[subdir/foo.png]]` form. Yielded 72/73 false orphans on real data. Now matches every path suffix; correctly down to 1/73.
- **Math currency false-match.** `$E=mc^2$ … costs $5 and pays $10` previously rendered `5 and pays $10` as math. Disabled bare `$…$` delimiter.
- **`revokeAllShares` modal** showed a name input ("Name cannot be empty") on a pure-confirm danger modal because `confirmOnly: false`. Set to `true`.
- **"No RW paths — all vaults are read-only"** copy was misleading (vaults are typically writable in deployment). Replaced with a hint of what to add.
- **Sidebar resize** — the right edge is now a draggable handle (180–600px range). Width persists per-browser; double-click resets. Hidden on mobile.
- **Multiple stale `council/*` worktrees** from a 2026-04-01 multi-agent design council session removed. `.worktrees/` was already in `.gitignore`.

### Docs
- `README.md` rewritten — full feature list, doc index, repository structure.
- `docs/features.md` — every feature in detail.
- `docs/configuration.md` — flags, env vars, admin token, RW paths, reverse-proxy, custom share URL prefix.
- `docs/architecture.md` — backend/frontend tour, persistence model, perf notes, "where to look for X".
- `docs/api.md` — every endpoint with request/response shapes.
- `docs/syntax.md` — wikilinks, embeds, frontmatter, mermaid, math, what's NOT supported (callouts, footnotes, inline `#tag`).
- `docs/security.md` — threat model, auth surfaces, what's deliberately weak.
- `docs/authelia.md` — Traefik + Authelia full example with `/share/` path exemption.
- `docs/theming.md` — CSS variables, vault icons, dark mode, custom CodeMirror themes.
- This `CHANGELOG.md`.

## 2026-04-27

- **Focus trap** for all modals + overlays (a11y).
- **`isWritable` correctness fix** — earlier "robustness" pass had introduced double-join and broken `EvalSymlinks` paths; reverted to clean form.

## 2026-04-24

- **Security pass:** admin token bypass closed, `subtle.ConstantTimeCompare` for token comparison, body-size limits on admin POST.
- **Trash UI** — *added but never wired up*; this was the bug that the 2026-04-29 settings refactor finally fixed.
- **Per-vault sort, shortcuts modal, recents** improvements.
- **`/health` endpoint, rate limiter, atomic config write.**
- **Error feedback on delete** — 403 writable errors used to silently fail; now surface a modal.

## 2026-04-20

- **Mermaid v10** + URL hash navigation persistence.
- **Wider note text area** (860px), LR org chart redesign.
- **Sidebar collapsed state** survives page reload.
- **Image embeds** rendered as inline images.
- **Clean URLs** + working wikilinks with context-aware resolution.

## 2026-04-19

- **Mermaid v9** initial integration.

## 2026-04-06

- **Admin panel** (RW paths + restart container).
- **Move to…** in context menu + folder move support.
- **Visual tree picker modal** for moves.
- **Shareable notes** — read-only public links with expiration, share modal, active-shares in admin panel, `/share/TOKEN` page, share URL prefix `notas/`.

## 2026-04-02

- Initial public-ish state. Multiple vaults, basic CRUD, search, backlinks, sync indicator, dark mode, mobile-friendly layout.

---

Earlier history is in `git log` but not summarized here.
