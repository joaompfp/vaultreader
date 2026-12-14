// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ─── Test helpers ─────────────────────────────────────────────────────────────

func mcpTestKey(t *testing.T, s *server, name string, vaults ...string) string {
	t.Helper()
	_, key, err := s.mcp.create(name, vaults, "tester")
	if err != nil {
		t.Fatalf("create mcp key: %v", err)
	}
	return key
}

// mcpRPC posts one JSON-RPC message and returns the recorder.
func mcpRPC(t *testing.T, h http.Handler, key, method string, params any) *httptest.ResponseRecorder {
	t.Helper()
	msg := map[string]any{"jsonrpc": "2.0", "id": 1, "method": method}
	if params != nil {
		msg["params"] = params
	}
	body, err := json.Marshal(msg)
	if err != nil {
		t.Fatal(err)
	}
	headers := map[string]string{"Content-Type": "application/json"}
	if key != "" {
		headers["Authorization"] = "Bearer " + key
	}
	return do(t, h, "POST", "/mcp", string(body), headers)
}

// callTool decodes a tools/call response, failing on protocol errors.
func callTool(t *testing.T, h http.Handler, key, tool string, args map[string]any) mcpToolResult {
	t.Helper()
	rec := mcpRPC(t, h, key, "tools/call", map[string]any{"name": tool, "arguments": args})
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: status %d, body %s", tool, rec.Code, rec.Body.String())
	}
	var resp struct {
		Result json.RawMessage `json:"result"`
		Error  *rpcError       `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("%s: decode response: %v (%s)", tool, err, rec.Body.String())
	}
	if resp.Error != nil {
		t.Fatalf("%s: rpc error %d: %s", tool, resp.Error.Code, resp.Error.Message)
	}
	var out mcpToolResult
	if err := json.Unmarshal(resp.Result, &out); err != nil {
		t.Fatalf("%s: decode result: %v", tool, err)
	}
	return out
}

func structured(t *testing.T, r mcpToolResult) map[string]any {
	t.Helper()
	m, ok := r.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structuredContent is %T, want an object", r.StructuredContent)
	}
	return m
}

// ─── Transport and auth ───────────────────────────────────────────────────────

func TestMCPRequiresKey(t *testing.T) {
	s := newTestServer(t, AdminConfig{})
	h := s.handler()
	body := `{"jsonrpc":"2.0","id":1,"method":"ping"}`

	rec := do(t, h, "POST", "/mcp", body, map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no key = %d, want 401", rec.Code)
	}
	if got := rec.Header().Get("WWW-Authenticate"); !strings.Contains(got, "Bearer") {
		t.Fatalf("WWW-Authenticate = %q", got)
	}

	rec = do(t, h, "POST", "/mcp", body, map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer vrmcp_deadbeef",
	})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unknown key = %d, want 401", rec.Code)
	}
}

func TestMCPRejectsBrowserRequests(t *testing.T) {
	s := newTestServer(t, AdminConfig{})
	key := mcpTestKey(t, s, "agent")
	h := s.handler()
	body := `{"jsonrpc":"2.0","id":1,"method":"ping"}`

	// A page must not be able to spend a key, even a valid one.
	rec := do(t, h, "POST", "/mcp", body, map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + key,
		"Origin":        "https://evil.example",
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("with Origin = %d, want 403", rec.Code)
	}

	// Form posts and text/plain are the other browser-reachable shapes.
	rec = do(t, h, "POST", "/mcp", body, map[string]string{
		"Content-Type":  "text/plain",
		"Authorization": "Bearer " + key,
	})
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain = %d, want 415", rec.Code)
	}
}

func TestMCPInitializeAndToolsList(t *testing.T) {
	s := newTestServer(t, AdminConfig{})
	key := mcpTestKey(t, s, "agent")
	h := s.handler()

	rec := mcpRPC(t, h, key, "initialize", map[string]any{"protocolVersion": "2025-03-26"})
	if rec.Code != http.StatusOK {
		t.Fatalf("initialize = %d, body %s", rec.Code, rec.Body.String())
	}
	var init struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
			Capabilities    struct {
				Tools any `json:"tools"`
			} `json:"capabilities"`
			ServerInfo struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &init); err != nil {
		t.Fatal(err)
	}
	if init.Result.ProtocolVersion != "2025-03-26" {
		t.Fatalf("protocolVersion = %q, want the version the client asked for", init.Result.ProtocolVersion)
	}
	if init.Result.ServerInfo.Name != "vaultreader" {
		t.Fatalf("serverInfo.name = %q", init.Result.ServerInfo.Name)
	}
	if init.Result.Capabilities.Tools == nil {
		t.Fatal("capabilities.tools missing")
	}

	rec = mcpRPC(t, h, key, "tools/list", nil)
	var list struct {
		Result struct {
			Tools []mcpTool `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	want := []string{"list_vaults", "search_notes", "read_note", "get_backlinks", "resolve_note", "list_recent", "list_tags"}
	have := map[string]bool{}
	for _, tool := range list.Result.Tools {
		have[tool.Name] = true
		if tool.Description == "" || tool.InputSchema == nil {
			t.Fatalf("tool %q is missing a description or schema", tool.Name)
		}
	}
	for _, w := range want {
		if !have[w] {
			t.Fatalf("tools/list is missing %q (got %v)", w, have)
		}
	}
}

func TestMCPNotificationsAndBatch(t *testing.T) {
	s := newTestServer(t, AdminConfig{})
	key := mcpTestKey(t, s, "agent")
	h := s.handler()
	headers := map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + key,
	}

	// A notification has no id and expects no body.
	rec := do(t, h, "POST", "/mcp", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, headers)
	if rec.Code != http.StatusAccepted || rec.Body.Len() != 0 {
		t.Fatalf("notification = %d %q, want 202 with no body", rec.Code, rec.Body.String())
	}

	// A batch answers only the messages that carry an id.
	batch := `[{"jsonrpc":"2.0","method":"notifications/initialized"},
		{"jsonrpc":"2.0","id":7,"method":"ping"}]`
	rec = do(t, h, "POST", "/mcp", batch, headers)
	if rec.Code != http.StatusOK {
		t.Fatalf("batch = %d", rec.Code)
	}
	var out []struct {
		ID     any             `json:"id"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Result == nil {
		t.Fatalf("batch answer = %s, want one ping response", rec.Body.String())
	}
}

func TestMCPUnknownMethodAndTool(t *testing.T) {
	s := newTestServer(t, AdminConfig{})
	key := mcpTestKey(t, s, "agent")
	h := s.handler()

	rec := mcpRPC(t, h, key, "resources/list", nil)
	var env struct {
		Error *rpcError `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Error == nil || env.Error.Code != -32601 {
		t.Fatalf("resources/list = %s, want -32601", rec.Body.String())
	}

	rec = mcpRPC(t, h, key, "tools/call", map[string]any{"name": "drop_tables"})
	env.Error = nil
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	if env.Error == nil || env.Error.Code != -32602 {
		t.Fatalf("unknown tool = %s, want -32602", rec.Body.String())
	}
}

func TestMCPFeatureOffAnswers404(t *testing.T) {
	s := newTestServer(t, AdminConfig{Features: map[string]bool{"mcp": false}})
	key := mcpTestKey(t, s, "agent")
	h := s.handler()
	if rec := mcpRPC(t, h, key, "ping", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("disabled feature = %d, want 404", rec.Code)
	}
}

// ─── Tools ────────────────────────────────────────────────────────────────────

// mcpSeedNotes writes two linked notes into the "team" vault and indexes them.
func mcpSeedNotes(t *testing.T, s *server) {
	t.Helper()
	writeFile(t, filepath.Join(s.vaultsDir, "team", "Projects", "alpha.md"),
		"---\ntags: [lis10, riba4]\n---\n# Alpha\n\nThe cooling loop was signed off.\n")
	writeFile(t, filepath.Join(s.vaultsDir, "team", "Projects", "beta.md"),
		"# Beta\n\nSee [[Alpha]] for the details.\n")
	writeFile(t, filepath.Join(s.vaultsDir, "team", ".obsidian", "app.json"), `{"legacyEditor":false}`)
	s.idx.buildAll(s.vaultsDir)
}

func TestMCPSearchReadAndBacklinks(t *testing.T) {
	s := newTestServer(t, AdminConfig{})
	mcpSeedNotes(t, s)
	key := mcpTestKey(t, s, "agent")
	h := s.handler()

	res := callTool(t, h, key, "search_notes", map[string]any{"query": "cooling"})
	m := structured(t, res)
	results, _ := m["results"].([]any)
	if len(results) != 1 {
		t.Fatalf("search results = %v, want one", m["results"])
	}
	hit, _ := results[0].(map[string]any)
	if hit["path"] != "Projects/alpha.md" {
		t.Fatalf("search hit path = %v", hit["path"])
	}

	res = callTool(t, h, key, "read_note", map[string]any{"vault": "team", "path": "Projects/alpha.md"})
	if res.IsError {
		t.Fatalf("read_note error: %s", res.Content[0].Text)
	}
	if !strings.Contains(res.Content[0].Text, "The cooling loop was signed off.") {
		t.Fatalf("read_note text = %q, want the raw note", res.Content[0].Text)
	}
	m = structured(t, res)
	if m["title"] != "Alpha" || m["truncated"] != false {
		t.Fatalf("read_note metadata = %v", m)
	}
	links, _ := m["backlinks"].([]any)
	if len(links) != 1 {
		t.Fatalf("read_note backlinks = %v, want one", m["backlinks"])
	}

	res = callTool(t, h, key, "get_backlinks", map[string]any{"vault": "team", "path": "Projects/alpha.md"})
	m = structured(t, res)
	if m["count"] != float64(1) {
		t.Fatalf("get_backlinks count = %v", m["count"])
	}

	res = callTool(t, h, key, "resolve_note", map[string]any{"name": "alpha"})
	m = structured(t, res)
	if m["vault"] != "team" || m["path"] != "Projects/alpha.md" {
		t.Fatalf("resolve_note = %v", m)
	}

	res = callTool(t, h, key, "list_tags", map[string]any{})
	m = structured(t, res)
	tags, _ := m["tags"].([]any)
	if len(tags) != 2 {
		t.Fatalf("list_tags = %v, want lis10 and riba4", m["tags"])
	}

	res = callTool(t, h, key, "list_recent", map[string]any{})
	m = structured(t, res)
	notes, _ := m["notes"].([]any)
	if len(notes) != 2 {
		t.Fatalf("list_recent = %v, want two notes", m["notes"])
	}

	// Hidden paths are refused even though the web UI can read them.
	res = callTool(t, h, key, "read_note", map[string]any{"vault": "team", "path": ".obsidian/app.json"})
	if !res.IsError {
		t.Fatal("read_note on a dot path should fail")
	}
}

func TestMCPReadNoteTruncates(t *testing.T) {
	s := newTestServer(t, AdminConfig{})
	writeFile(t, filepath.Join(s.vaultsDir, "team", "long.md"), "# Long\n\n"+strings.Repeat("abcdefghij", 500)+"\n")
	s.idx.buildAll(s.vaultsDir)
	key := mcpTestKey(t, s, "agent")
	h := s.handler()

	res := callTool(t, h, key, "read_note", map[string]any{"vault": "team", "path": "long.md", "max_bytes": 100})
	if res.IsError {
		t.Fatalf("read_note error: %s", res.Content[0].Text)
	}
	m := structured(t, res)
	if m["truncated"] != true {
		t.Fatalf("truncated = %v, want true", m["truncated"])
	}
	if got := len(m["content"].(string)); got != 100 {
		t.Fatalf("content is %d bytes, want 100", got)
	}
	if !strings.Contains(res.Content[0].Text, "[truncated: showing 100 of") {
		t.Fatalf("text = %q, want a truncation note", res.Content[0].Text)
	}
}

func TestMCPVaultScope(t *testing.T) {
	s := newTestServer(t, AdminConfig{})
	mcpSeedNotes(t, s)
	writeFile(t, filepath.Join(s.vaultsDir, "other", "gamma.md"), "# Gamma\n\nNothing to do with cooling.\n")
	s.idx.buildAll(s.vaultsDir)

	key := mcpTestKey(t, s, "scoped", "other")
	h := s.handler()

	res := callTool(t, h, key, "list_vaults", nil)
	m := structured(t, res)
	vaults, _ := m["vaults"].([]any)
	if len(vaults) != 1 || vaults[0] != "other" {
		t.Fatalf("list_vaults = %v, want [other]", m["vaults"])
	}

	// Reading into another vault is a tool error, not a silent empty answer.
	res = callTool(t, h, key, "read_note", map[string]any{"vault": "team", "path": "Projects/alpha.md"})
	if !res.IsError {
		t.Fatal("read_note outside the key's scope should fail")
	}

	// A search with no vault only sees the key's vaults.
	res = callTool(t, h, key, "search_notes", map[string]any{"query": "cooling"})
	m = structured(t, res)
	results, _ := m["results"].([]any)
	for _, r := range results {
		if hit, _ := r.(map[string]any); hit["vault"] == "team" {
			t.Fatalf("search leaked a note outside the scope: %v", hit)
		}
	}

	// resolve must not name a note in a vault the key cannot read.
	res = callTool(t, h, key, "resolve_note", map[string]any{"name": "alpha"})
	if !res.IsError {
		t.Fatal("resolve_note outside the key's scope should fail")
	}
}

// ─── Key management ───────────────────────────────────────────────────────────

func TestMCPAdminLifecycle(t *testing.T) {
	s := newTestServer(t, AdminConfig{AdminToken: "tok"})
	mcpSeedNotes(t, s)
	h := s.handler()

	// Without the admin token nothing can be minted.
	rec := do(t, h, "POST", "/api/mcp/clients", `{"name":"agent"}`, map[string]string{"Content-Type": "application/json"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("create without admin token = %d, want 403", rec.Code)
	}

	rec = do(t, h, "POST", "/api/mcp/clients", `{"name":"agent","vaults":["team"]}`, map[string]string{
		"Content-Type":  "application/json",
		"X-Admin-Token": "tok",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d, body %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Client MCPClientView `json:"client"`
		Key    string        `json:"key"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Key == "" || !strings.HasPrefix(created.Key, mcpKeyPrefix) {
		t.Fatalf("key = %q", created.Key)
	}
	if created.Client.ID == "" || created.Client.Name != "agent" {
		t.Fatalf("client = %+v", created.Client)
	}

	// The key works, and the store keeps only its hash.
	if rec := mcpRPC(t, h, created.Key, "ping", nil); rec.Code != http.StatusOK {
		t.Fatalf("ping with a fresh key = %d", rec.Code)
	}
	data, err := os.ReadFile(filepath.Join(s.appdataDir, "mcp_clients.json"))
	if err != nil {
		t.Fatalf("read store: %v", err)
	}
	if strings.Contains(string(data), created.Key) {
		t.Fatal("the plaintext key is on disk")
	}
	if !strings.Contains(string(data), hashMCPKey(created.Key)) {
		t.Fatal("the key hash is not on disk")
	}

	// The listing never carries the key.
	rec = do(t, h, "GET", "/api/mcp/clients", "", map[string]string{"X-Admin-Token": "tok"})
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), created.Key) || strings.Contains(rec.Body.String(), hashMCPKey(created.Key)) {
		t.Fatalf("list leaks key material: %s", rec.Body.String())
	}

	// Revoking kills the key on the next request.
	body := `{"id":"` + created.Client.ID + `"}`
	rec = do(t, h, "POST", "/api/mcp/clients/revoke", body, map[string]string{
		"Content-Type":  "application/json",
		"X-Admin-Token": "tok",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke = %d, body %s", rec.Code, rec.Body.String())
	}
	if rec := mcpRPC(t, h, created.Key, "ping", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked key = %d, want 401", rec.Code)
	}
}

func TestMCPRateLimitIsPerKey(t *testing.T) {
	s := newTestServer(t, AdminConfig{})
	l := &s.mcp.limiter
	for i := 0; i < 3; i++ {
		if !l.allow("mc_a", 3, mcpRateWindow) {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	if l.allow("mc_a", 3, mcpRateWindow) {
		t.Fatal("the fourth request in the window should be refused")
	}
	if !l.allow("mc_b", 3, mcpRateWindow) {
		t.Fatal("another key must have its own bucket")
	}
}
