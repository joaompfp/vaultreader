// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"unicode/utf8"
)

// ─── MCP tools ────────────────────────────────────────────────────────────────
//
// Read-only, and every tool answers from the in-memory index except read_note,
// which reads the one file it was asked for. Writes stay behind the SPA's
// safePath + isWritable + audit path; no tool can change a note, a folder or
// the config.

type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type mcpContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// mcpToolResult is a tools/call result. content is what every client shows the
// model; structuredContent carries the same data for clients that parse it.
type mcpToolResult struct {
	Content           []mcpContent `json:"content"`
	StructuredContent any          `json:"structuredContent,omitempty"`
	IsError           bool         `json:"isError,omitempty"`
}

func mcpJSONResult(v any) mcpToolResult {
	b, err := json.Marshal(v)
	if err != nil {
		return mcpToolError("encoding result: " + err.Error())
	}
	return mcpToolResult{
		Content:           []mcpContent{{Type: "text", Text: string(b)}},
		StructuredContent: v,
	}
}

func mcpToolError(msg string) mcpToolResult {
	return mcpToolResult{Content: []mcpContent{{Type: "text", Text: msg}}, IsError: true}
}

func mcpSchema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func mcpStringProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func mcpIntProp(desc string, minimum, maximum int) map[string]any {
	return map[string]any{"type": "integer", "description": desc, "minimum": minimum, "maximum": maximum}
}

const mcpVaultProp = "Vault name, one of list_vaults. Omit to search every vault this key can read."

func (s *server) mcpTools() []mcpTool {
	return []mcpTool{
		{
			Name: "list_vaults",
			Description: "List the vaults this key can read. A vault is a top-level folder of notes; " +
				"every other tool takes one of these names as its vault.",
			InputSchema: mcpSchema(map[string]any{}),
		},
		{
			Name: "search_notes",
			Description: "Search notes and image attachments by text. Accepts the web app's operators: " +
				"tag:foo, path:folder, title:word, modified:>7d or modified:<2026-01-01. " +
				"Returns vault, path, title and an excerpt, best matches first, at most 20 per vault.",
			InputSchema: mcpSchema(map[string]any{
				"query": mcpStringProp("Free text plus optional operators, e.g. \"tag:lis10 riba4\"."),
				"vault": mcpStringProp(mcpVaultProp),
				"limit": mcpIntProp("Maximum results across all vaults (default 20).", 1, 50),
			}, "query"),
		},
		{
			Name: "read_note",
			Description: "Read one note exactly as stored: YAML frontmatter plus Markdown body, its metadata " +
				"and the notes that link to it. Paths are vault-relative, e.g. \"Projects/alpha.md\". " +
				"Long notes are truncated at max_bytes.",
			InputSchema: mcpSchema(map[string]any{
				"vault":     mcpStringProp("Vault name, one of list_vaults."),
				"path":      mcpStringProp("Vault-relative path, e.g. \"Projects/alpha.md\"."),
				"max_bytes": mcpIntProp("Byte cap for the body (default 262144, hard maximum 1048576).", 1, mcpMaxContent),
			}, "vault", "path"),
		},
		{
			Name: "get_backlinks",
			Description: "List the notes that link to a note with [[wikilinks]], resolved with the same rules " +
				"as the app's renderer (name, folder path, alias and heading forms all count).",
			InputSchema: mcpSchema(map[string]any{
				"vault": mcpStringProp("Vault name, one of list_vaults."),
				"path":  mcpStringProp("Vault-relative path of the target note."),
			}, "vault", "path"),
		},
		{
			Name: "resolve_note",
			Description: "Resolve a wikilink target to a vault and path: \"alpha\", \"alpha.md\", " +
				"\"Projects/alpha\" and \"Projects/alpha#Heading\" all work. Use it when you have a link " +
				"target but not a path.",
			InputSchema: mcpSchema(map[string]any{
				"name":  mcpStringProp("Wikilink target, with or without .md, folder or #heading."),
				"vault": mcpStringProp("Vault to prefer when several notes share the name."),
			}, "name"),
		},
		{
			Name: "list_recent",
			Description: "List the most recently modified notes across the vaults this key can read, newest first.",
			InputSchema: mcpSchema(map[string]any{
				"limit": mcpIntProp("Maximum notes to return (default 20).", 1, 100),
			}),
		},
		{
			Name: "list_tags",
			Description: "List frontmatter tags (lower-cased) with the number of notes carrying each, " +
				"most used first. Inline #tags in note bodies are not included.",
			InputSchema: mcpSchema(map[string]any{
				"vault": mcpStringProp(mcpVaultProp),
			}),
		},
	}
}

// mcpCallTool runs one tool. ok is false when the name is unknown.
func (s *server) mcpCallTool(c MCPClientView, name string, args json.RawMessage) (mcpToolResult, bool) {
	switch name {
	case "list_vaults":
		return s.mcpListVaults(c), true
	case "search_notes":
		return s.mcpSearchNotes(c, args), true
	case "read_note":
		return s.mcpReadNote(c, args), true
	case "get_backlinks":
		return s.mcpGetBacklinks(c, args), true
	case "resolve_note":
		return s.mcpResolveNote(c, args), true
	case "list_recent":
		return s.mcpListRecent(c, args), true
	case "list_tags":
		return s.mcpListTags(c, args), true
	}
	return mcpToolResult{}, false
}

// mcpDecodeArgs decodes a tool's arguments object. Absent arguments are an
// empty object, not an error.
func mcpDecodeArgs(raw json.RawMessage, v any) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	return json.Unmarshal(raw, v)
}

// ─── Tools ────────────────────────────────────────────────────────────────────

func (s *server) mcpListVaults(c MCPClientView) mcpToolResult {
	names := []string{}
	for _, v := range s.vaultNames() {
		if c.allows(v) {
			names = append(names, v)
		}
	}
	return mcpJSONResult(map[string]any{"vaults": names})
}

func (s *server) mcpSearchNotes(c MCPClientView, raw json.RawMessage) mcpToolResult {
	var args struct {
		Query string `json:"query"`
		Vault string `json:"vault"`
		Limit int    `json:"limit"`
	}
	if err := mcpDecodeArgs(raw, &args); err != nil {
		return mcpToolError("invalid arguments: " + err.Error())
	}
	q := strings.TrimSpace(args.Query)
	if q == "" {
		return mcpToolError("query is required")
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}

	var out []SearchResult
	if args.Vault != "" {
		if !c.allows(args.Vault) {
			return mcpToolError(fmt.Sprintf("vault %q is not in this key's scope", args.Vault))
		}
		vp, ok := s.vaultPath(args.Vault)
		if !ok {
			return mcpToolError(fmt.Sprintf("unknown vault %q", args.Vault))
		}
		out = searchVault(s.idx, vp, args.Vault, q)
	} else {
		for _, v := range s.vaultNames() {
			if !c.allows(v) {
				continue
			}
			vp, ok := s.vaultPath(v)
			if !ok {
				continue
			}
			out = append(out, searchVault(s.idx, vp, v, q)...)
			if len(out) >= limit {
				break
			}
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	if out == nil {
		out = []SearchResult{}
	}
	return mcpJSONResult(map[string]any{"query": q, "count": len(out), "results": out})
}

func (s *server) mcpReadNote(c MCPClientView, raw json.RawMessage) mcpToolResult {
	var args struct {
		Vault    string `json:"vault"`
		Path     string `json:"path"`
		MaxBytes int    `json:"max_bytes"`
	}
	if err := mcpDecodeArgs(raw, &args); err != nil {
		return mcpToolError("invalid arguments: " + err.Error())
	}
	if args.Vault == "" || args.Path == "" {
		return mcpToolError("vault and path are required")
	}
	if !c.allows(args.Vault) {
		return mcpToolError(fmt.Sprintf("vault %q is not in this key's scope", args.Vault))
	}
	vp, ok := s.vaultPath(args.Vault)
	if !ok {
		return mcpToolError(fmt.Sprintf("unknown vault %q", args.Vault))
	}
	rel, ok := cleanRel(args.Path)
	if !ok {
		return mcpToolError("invalid path")
	}
	if hasDotSegment(rel) {
		return mcpToolError("hidden paths are not readable over MCP")
	}
	full, ok := s.safePath(vp, rel)
	if !ok {
		return mcpToolError("invalid path")
	}

	limit := args.MaxBytes
	if limit <= 0 {
		limit = mcpDefaultContent
	}
	if limit > mcpMaxContent {
		limit = mcpMaxContent
	}

	f, err := os.Open(full)
	if err != nil {
		return mcpToolError("note not found: " + rel)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return mcpToolError("note not found: " + rel)
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return mcpToolError("reading note: " + err.Error())
	}
	truncated := len(data) > limit
	if truncated {
		data = data[:limit]
	}
	content := string(data)
	// A cut mid-rune would make the JSON invalid; drop the partial rune.
	if truncated {
		for len(content) > 0 && !utf8.ValidString(content) {
			content = content[:len(content)-1]
		}
	}

	fm, body := parseFrontmatter(content)
	if fm == nil {
		fm = map[string]any{}
	}
	backlinks := s.idx.getBacklinks(args.Vault, rel)
	if backlinks == nil {
		backlinks = []BacklinkRef{}
	}

	// The text channel is the note itself, not its JSON: that is what a model
	// reads. Everything else travels in structuredContent.
	text := content
	if truncated {
		text += fmt.Sprintf("\n\n[truncated: showing %d of %d bytes]", len(content), info.Size())
	}
	return mcpToolResult{
		Content: []mcpContent{{Type: "text", Text: text}},
		StructuredContent: map[string]any{
			"vault":       args.Vault,
			"path":        rel,
			"title":       extractTitle(body, rel),
			"mtime":       info.ModTime().Unix(),
			"size":        info.Size(),
			"truncated":   truncated,
			"frontmatter": fm,
			"content":     content,
			"backlinks":   backlinks,
		},
	}
}

func (s *server) mcpGetBacklinks(c MCPClientView, raw json.RawMessage) mcpToolResult {
	var args struct {
		Vault string `json:"vault"`
		Path  string `json:"path"`
	}
	if err := mcpDecodeArgs(raw, &args); err != nil {
		return mcpToolError("invalid arguments: " + err.Error())
	}
	if args.Vault == "" || args.Path == "" {
		return mcpToolError("vault and path are required")
	}
	if !c.allows(args.Vault) {
		return mcpToolError(fmt.Sprintf("vault %q is not in this key's scope", args.Vault))
	}
	vp, ok := s.vaultPath(args.Vault)
	if !ok {
		return mcpToolError(fmt.Sprintf("unknown vault %q", args.Vault))
	}
	rel, ok := cleanRel(args.Path)
	if !ok {
		return mcpToolError("invalid path")
	}
	if _, ok := s.safePath(vp, rel); !ok {
		return mcpToolError("invalid path")
	}
	backlinks := s.idx.getBacklinks(args.Vault, rel)
	if backlinks == nil {
		backlinks = []BacklinkRef{}
	}
	return mcpJSONResult(map[string]any{
		"vault":     args.Vault,
		"path":      rel,
		"count":     len(backlinks),
		"backlinks": backlinks,
	})
}

func (s *server) mcpResolveNote(c MCPClientView, raw json.RawMessage) mcpToolResult {
	var args struct {
		Name  string `json:"name"`
		Vault string `json:"vault"`
	}
	if err := mcpDecodeArgs(raw, &args); err != nil {
		return mcpToolError("invalid arguments: " + err.Error())
	}
	if strings.TrimSpace(args.Name) == "" {
		return mcpToolError("name is required")
	}
	if args.Vault != "" && !c.allows(args.Vault) {
		return mcpToolError(fmt.Sprintf("vault %q is not in this key's scope", args.Vault))
	}
	v, p, ok := s.idx.resolve(args.Name, args.Vault, "")
	// A scoped key must not learn about a note outside its vaults, so an
	// out-of-scope resolution reads exactly like a miss.
	if !ok || !c.allows(v) {
		return mcpToolError("no note matches " + args.Name)
	}
	return mcpJSONResult(map[string]any{"vault": v, "path": p})
}

func (s *server) mcpListRecent(c MCPClientView, raw json.RawMessage) mcpToolResult {
	var args struct {
		Limit int `json:"limit"`
	}
	if err := mcpDecodeArgs(raw, &args); err != nil {
		return mcpToolError("invalid arguments: " + err.Error())
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}
	// Filter after collecting: idx.recent truncates, and a key scoped to one
	// vault would otherwise get fewer rows than it asked for.
	out := []RecentNote{}
	for _, n := range s.idx.recent(maxRecentLimit) {
		if !c.allows(n.Vault) {
			continue
		}
		out = append(out, n)
		if len(out) >= limit {
			break
		}
	}
	return mcpJSONResult(map[string]any{"count": len(out), "notes": out})
}

func (s *server) mcpListTags(c MCPClientView, raw json.RawMessage) mcpToolResult {
	var args struct {
		Vault string `json:"vault"`
	}
	if err := mcpDecodeArgs(raw, &args); err != nil {
		return mcpToolError("invalid arguments: " + err.Error())
	}
	if args.Vault != "" {
		if !c.allows(args.Vault) {
			return mcpToolError(fmt.Sprintf("vault %q is not in this key's scope", args.Vault))
		}
		if _, ok := s.vaultPath(args.Vault); !ok {
			return mcpToolError(fmt.Sprintf("unknown vault %q", args.Vault))
		}
	}

	// Aggregated from the index, not a filesystem walk: the tags are already
	// lower-cased there for search.
	type agg struct {
		count  int
		vaults map[string]bool
	}
	counts := map[string]*agg{}
	s.idx.mu.RLock()
	for v, entries := range s.idx.searchByVault {
		if !c.allows(v) || (args.Vault != "" && v != args.Vault) {
			continue
		}
		for _, e := range entries {
			for _, t := range e.tagsLower {
				a := counts[t]
				if a == nil {
					a = &agg{vaults: map[string]bool{}}
					counts[t] = a
				}
				a.count++
				a.vaults[v] = true
			}
		}
	}
	s.idx.mu.RUnlock()

	type tagEntry struct {
		Tag    string   `json:"tag"`
		Count  int      `json:"count"`
		Vaults []string `json:"vaults"`
	}
	tags := make([]tagEntry, 0, len(counts))
	for tag, a := range counts {
		vs := make([]string, 0, len(a.vaults))
		for v := range a.vaults {
			vs = append(vs, v)
		}
		sort.Strings(vs)
		tags = append(tags, tagEntry{Tag: tag, Count: a.count, Vaults: vs})
	}
	sort.SliceStable(tags, func(i, j int) bool {
		if tags[i].Count != tags[j].Count {
			return tags[i].Count > tags[j].Count
		}
		return tags[i].Tag < tags[j].Tag
	})
	total := len(tags)
	if total > 500 {
		tags = tags[:500]
	}
	return mcpJSONResult(map[string]any{"total": total, "tags": tags})
}
