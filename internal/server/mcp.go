// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ─── MCP server ───────────────────────────────────────────────────────────────
//
// A read-only Model Context Protocol endpoint over the same in-memory index
// the SPA reads. Hand-rolled on purpose: five methods and seven tools do not
// justify the official Go SDK's dependency tree.
//
// The transport is Streamable HTTP, stateless. One POST carries a single
// JSON-RPC message or a batch, and the answer is always one application/json
// body: no SSE stream (GET and DELETE answer 405), no Mcp-Session-Id, so
// nothing is kept per client between requests.
//
// Auth is one bearer key per client, see mcp_store.go. Keys can be limited to
// a set of vaults, and every tool honours that limit.

const (
	mcpPath           = "/mcp"
	mcpNewestProtocol = "2025-06-18"
	mcpMaxRequest     = 1 << 20  // 1 MiB per request body
	mcpDefaultContent = 256 << 10 // read_note default cap
	mcpMaxContent     = 1 << 20  // read_note hard cap (max_bytes)
	mcpRateLimit      = 240      // requests per window per key
	mcpRateWindow     = time.Minute
)

// mcpProtocolVersions, newest first. A client asking for one of these gets it
// back; anything else is answered with the newest, per the spec's negotiation.
var mcpProtocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

// ─── JSON-RPC types ───────────────────────────────────────────────────────────

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func mcpError(id json.RawMessage, code int, msg string) *rpcResponse {
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	return &rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: code, Message: msg}}
}

// ─── Transport ────────────────────────────────────────────────────────────────

func (s *server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		errResponse(w, http.StatusMethodNotAllowed, "MCP accepts POST only")
		return
	}
	// A browser puts Origin on every cross-site request; an MCP client never
	// does. Refusing any Origin, and never sending CORS headers, means a web
	// page cannot spend a key it is not allowed to read.
	if r.Header.Get("Origin") != "" {
		errResponse(w, http.StatusForbidden, "cross-origin requests are not accepted")
		return
	}
	// Requiring JSON also forces a CORS preflight for anything browser-based.
	if mediaType(r.Header.Get("Content-Type")) != "application/json" {
		errResponse(w, http.StatusUnsupportedMediaType, "Content-Type must be application/json")
		return
	}
	key := bearerToken(r.Header.Get("Authorization"))
	if key == "" {
		w.Header().Set("WWW-Authenticate", `Bearer realm="vaultreader"`)
		errResponse(w, http.StatusUnauthorized, "bearer key required")
		return
	}
	client, ok := s.mcp.authenticate(key)
	if !ok {
		w.Header().Set("WWW-Authenticate", `Bearer realm="vaultreader"`)
		errResponse(w, http.StatusUnauthorized, "invalid or revoked key")
		return
	}
	if !s.mcp.limiter.allow(client.ID, mcpRateLimit, mcpRateWindow) {
		w.Header().Set("Retry-After", "60")
		errResponse(w, http.StatusTooManyRequests, "rate limit exceeded")
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, mcpMaxRequest))
	if err != nil {
		errResponse(w, http.StatusRequestEntityTooLarge, "request body too large or unreadable")
		return
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		writeMCPJSON(w, http.StatusOK, mcpError(nil, -32600, "empty request body"))
		return
	}

	// Batch: an array of messages, answered with an array of the responses
	// that had ids. A batch of notifications alone gets 202 and no body.
	if trimmed[0] == '[' {
		var batch []json.RawMessage
		if err := json.Unmarshal(trimmed, &batch); err != nil {
			writeMCPJSON(w, http.StatusOK, mcpError(nil, -32700, "parse error"))
			return
		}
		if len(batch) == 0 {
			writeMCPJSON(w, http.StatusOK, mcpError(nil, -32600, "empty batch"))
			return
		}
		out := make([]rpcResponse, 0, len(batch))
		for _, raw := range batch {
			if resp := s.mcpDispatch(client, raw); resp != nil {
				out = append(out, *resp)
			}
		}
		if len(out) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		writeMCPJSON(w, http.StatusOK, out)
		return
	}

	resp := s.mcpDispatch(client, trimmed)
	if resp == nil {
		// Notification: accepted, nothing to say.
		w.WriteHeader(http.StatusAccepted)
		return
	}
	writeMCPJSON(w, http.StatusOK, resp)
}

func writeMCPJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		log.Printf("mcp: encode response: %v", err)
	}
}

func mediaType(ct string) string {
	if i := strings.IndexByte(ct, ';'); i >= 0 {
		ct = ct[:i]
	}
	return strings.ToLower(strings.TrimSpace(ct))
}

func bearerToken(header string) string {
	const prefix = "bearer "
	if len(header) < len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return ""
	}
	return strings.TrimSpace(header[len(prefix):])
}

// ─── Dispatch ─────────────────────────────────────────────────────────────────

// mcpDispatch handles one JSON-RPC message. A nil response means "nothing to
// send back": a notification, or a method a notification cannot answer.
func (s *server) mcpDispatch(c MCPClientView, raw json.RawMessage) *rpcResponse {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return mcpError(nil, -32700, "parse error")
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		return mcpError(req.ID, -32600, "invalid request: expected a JSON-RPC 2.0 object with a method")
	}
	// Notifications carry no id. The spec's initialized/cancelled messages and
	// anything else under notifications/ are accepted and ignored.
	if len(req.ID) == 0 || string(req.ID) == "null" {
		return nil
	}
	if strings.HasPrefix(req.Method, "notifications/") {
		return nil
	}

	result, rerr := s.mcpCall(c, req.Method, req.Params)
	if rerr != nil {
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: rerr}
	}
	return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result}
}

func (s *server) mcpCall(c MCPClientView, method string, params json.RawMessage) (any, *rpcError) {
	switch method {
	case "initialize":
		return s.mcpInitialize(params), nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": s.mcpTools()}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(params, &p); err != nil || p.Name == "" {
			return nil, &rpcError{Code: -32602, Message: "tools/call needs a tool name"}
		}
		res, ok := s.mcpCallTool(c, p.Name, p.Arguments)
		if !ok {
			return nil, &rpcError{Code: -32602, Message: "unknown tool: " + p.Name}
		}
		return res, nil
	default:
		return nil, &rpcError{Code: -32601, Message: "method not found: " + method}
	}
}

func (s *server) mcpInitialize(params json.RawMessage) map[string]any {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p)
	pv := mcpNewestProtocol
	for _, v := range mcpProtocolVersions {
		if v == p.ProtocolVersion {
			pv = v
			break
		}
	}
	return map[string]any{
		"protocolVersion": pv,
		"capabilities": map[string]any{
			"tools": map[string]any{"listChanged": false},
		},
		"serverInfo": map[string]any{"name": "vaultreader", "version": version},
		"instructions": "Read-only access to Obsidian-style markdown vaults. " +
			"Search first, then read the note the search returns. " +
			"Paths are vault-relative (\"Projects/alpha.md\"). " +
			"Nothing here writes: edits belong to the web app.",
	}
}

// ─── Per-key rate limiter ─────────────────────────────────────────────────────

// mcpLimiter is a sliding window per client id. Keys are client ids, so the
// map is bounded by how many keys exist.
type mcpLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

func (l *mcpLimiter) allow(key string, limit int, window time.Duration) bool {
	now := time.Now()
	cutoff := now.Add(-window)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.hits == nil {
		l.hits = make(map[string][]time.Time)
	}
	kept := l.hits[key][:0:0]
	for _, t := range l.hits[key] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= limit {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	return true
}
