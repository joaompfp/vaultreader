// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// ─── MCP clients ──────────────────────────────────────────────────────────────
//
// An MCP key belongs to one client (an agent, a script, an editor plugin) and
// is the only credential /mcp accepts: those requests never carry a browser
// session. Only the SHA-256 of the key is stored, so a copy of appdata/ does
// not hand someone a working key; a lost key is replaced, not recovered.

const (
	mcpKeyPrefix = "vrmcp_"
	mcpKeyBytes  = 16 // 128 bits of randomness, hex-encoded
	mcpMaxName   = 64
	mcpMaxVaults = 32
	// LastUsed is persisted at most once per this many seconds per client, so
	// a busy key does not rewrite the file on every request.
	mcpLastUsedFlush = 300
)

// mcpClientRecord is one entry of appdata/mcp_clients.json.
type mcpClientRecord struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	KeyHash   string   `json:"key_hash"`
	Vaults    []string `json:"vaults,omitempty"` // empty = every vault
	CreatedAt int64    `json:"created_at"`
	CreatedBy string   `json:"created_by,omitempty"`
	LastUsed  int64    `json:"last_used,omitempty"`

	lastSaved int64 // LastUsed value already on disk (memory only)
}

// MCPClientView is what the admin API returns: never a key, never a hash.
type MCPClientView struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Vaults    []string `json:"vaults,omitempty"`
	CreatedAt int64    `json:"created_at"`
	CreatedBy string   `json:"created_by,omitempty"`
	LastUsed  int64    `json:"last_used,omitempty"`
}

func (r *mcpClientRecord) view() MCPClientView {
	return MCPClientView{
		ID:        r.ID,
		Name:      r.Name,
		Vaults:    append([]string{}, r.Vaults...),
		CreatedAt: r.CreatedAt,
		CreatedBy: r.CreatedBy,
		LastUsed:  r.LastUsed,
	}
}

// allows reports whether this key may read vault. No vault list = all vaults.
func (v MCPClientView) allows(vault string) bool {
	if len(v.Vaults) == 0 {
		return true
	}
	for _, x := range v.Vaults {
		if x == vault {
			return true
		}
	}
	return false
}

type mcpStore struct {
	mu      sync.Mutex
	byHash  map[string]*mcpClientRecord
	path    string
	limiter mcpLimiter
}

func newMCPStore(appdataDir string) *mcpStore {
	st := &mcpStore{
		byHash: make(map[string]*mcpClientRecord),
		path:   filepath.Join(appdataDir, "mcp_clients.json"),
	}
	st.load()
	return st
}

func (st *mcpStore) load() {
	data, err := os.ReadFile(st.path)
	if err != nil {
		return // no file yet: no keys
	}
	var recs []*mcpClientRecord
	if err := json.Unmarshal(data, &recs); err != nil {
		// A corrupt store must not take the instance down, but silently
		// ignoring it would hide every key. Say so once at startup.
		log.Printf("mcp: %s is not valid json: %v (no MCP keys loaded)", st.path, err)
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, rec := range recs {
		if rec == nil || rec.KeyHash == "" || rec.ID == "" {
			continue
		}
		rec.lastSaved = rec.LastUsed
		st.byHash[rec.KeyHash] = rec
	}
}

// saveLocked writes the store atomically (tmp + rename) with 0600, because it
// holds the only copy of every key hash.
func (st *mcpStore) saveLocked() error {
	recs := make([]*mcpClientRecord, 0, len(st.byHash))
	for _, rec := range st.byHash {
		recs = append(recs, rec)
	}
	sort.Slice(recs, func(i, j int) bool { return recs[i].CreatedAt < recs[j].CreatedAt })
	data, err := json.MarshalIndent(recs, "", "  ")
	if err != nil {
		return err
	}
	tmp := st.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, st.path)
}

// hashMCPKey is the at-rest form of a bearer key.
func hashMCPKey(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// create mints a key and returns it in plain text exactly once, along with the
// stored record's view.
func (st *mcpStore) create(name string, vaults []string, createdBy string) (MCPClientView, string, error) {
	keyBytes := make([]byte, mcpKeyBytes)
	if _, err := rand.Read(keyBytes); err != nil {
		return MCPClientView{}, "", err
	}
	idBytes := make([]byte, 6)
	if _, err := rand.Read(idBytes); err != nil {
		return MCPClientView{}, "", err
	}
	key := mcpKeyPrefix + hex.EncodeToString(keyBytes)
	rec := &mcpClientRecord{
		ID:        "mc_" + hex.EncodeToString(idBytes),
		Name:      name,
		KeyHash:   hashMCPKey(key),
		Vaults:    append([]string{}, vaults...),
		CreatedAt: time.Now().Unix(),
		CreatedBy: createdBy,
	}
	rec.lastSaved = rec.LastUsed

	st.mu.Lock()
	defer st.mu.Unlock()
	for st.byHash[rec.KeyHash] != nil { // astronomically unlikely; still
		b := make([]byte, mcpKeyBytes)
		if _, err := rand.Read(b); err != nil {
			return MCPClientView{}, "", err
		}
		key = mcpKeyPrefix + hex.EncodeToString(b)
		rec.KeyHash = hashMCPKey(key)
	}
	// IDs are what revoke takes, so they must be unique too.
	for _, other := range st.byHash {
		if other.ID == rec.ID {
			b := make([]byte, 6)
			if _, err := rand.Read(b); err != nil {
				return MCPClientView{}, "", err
			}
			rec.ID = "mc_" + hex.EncodeToString(b)
			break
		}
	}
	st.byHash[rec.KeyHash] = rec
	if err := st.saveLocked(); err != nil {
		delete(st.byHash, rec.KeyHash)
		return MCPClientView{}, "", err
	}
	return rec.view(), key, nil
}

// authenticate resolves a presented key to its client and records the use. The
// lookup is by SHA-256, so the comparison never gives an attacker a useful
// timing signal about the stored secret.
func (st *mcpStore) authenticate(key string) (MCPClientView, bool) {
	h := hashMCPKey(key)
	st.mu.Lock()
	defer st.mu.Unlock()
	rec, ok := st.byHash[h]
	if !ok {
		return MCPClientView{}, false
	}
	now := time.Now().Unix()
	rec.LastUsed = now
	if now-rec.lastSaved >= mcpLastUsedFlush {
		rec.lastSaved = now
		if err := st.saveLocked(); err != nil {
			log.Printf("mcp: save last_used: %v", err)
		}
	}
	return rec.view(), true
}

func (st *mcpStore) list() []MCPClientView {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := make([]MCPClientView, 0, len(st.byHash))
	for _, rec := range st.byHash {
		out = append(out, rec.view())
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt < out[j].CreatedAt
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// revoke removes one client by id. ok is false when no such client exists.
func (st *mcpStore) revoke(id string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	for h, rec := range st.byHash {
		if rec.ID == id {
			delete(st.byHash, h)
			if err := st.saveLocked(); err != nil {
				log.Printf("mcp: save after revoke: %v", err)
			}
			return true
		}
	}
	return false
}

func (st *mcpStore) revokeAll() int {
	st.mu.Lock()
	defer st.mu.Unlock()
	n := len(st.byHash)
	if n == 0 {
		return 0
	}
	st.byHash = make(map[string]*mcpClientRecord)
	if err := st.saveLocked(); err != nil {
		log.Printf("mcp: save after revoke-all: %v", err)
	}
	return n
}

// ─── Admin handlers ───────────────────────────────────────────────────────────

// handleMCPClients lists and creates keys. Admin token only: minting a key is
// granting read access to the vaults behind it.
func (s *server) handleMCPClients(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdminToken(w, r) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		jsonResponse(w, map[string]any{"clients": s.mcp.list()})
	case http.MethodPost:
		s.handleMCPClientCreate(w, r)
	default:
		errResponse(w, 405, "method not allowed")
	}
}

func (s *server) handleMCPClientCreate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var req struct {
		Name   string   `json:"name"`
		Vaults []string `json:"vaults"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		errResponse(w, 400, "invalid json")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		errResponse(w, 400, "name is required")
		return
	}
	if utf8.RuneCountInString(name) > mcpMaxName {
		errResponse(w, 400, "name is longer than 64 characters")
		return
	}
	for _, c := range name {
		if unicode.IsControl(c) {
			errResponse(w, 400, "name must not contain control characters")
			return
		}
	}

	// Every listed vault must exist right now, so a typo cannot mint a key
	// that silently reads nothing.
	var vaults []string
	seen := map[string]bool{}
	for _, v := range req.Vaults {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		if _, ok := s.vaultPath(v); !ok {
			errResponse(w, 400, "unknown vault: "+v)
			return
		}
		seen[v] = true
		vaults = append(vaults, v)
	}
	if len(vaults) > mcpMaxVaults {
		errResponse(w, 400, "too many vaults")
		return
	}

	view, key, err := s.mcp.create(name, vaults, userFrom(r))
	if err != nil {
		log.Printf("mcp: create client: %v", err)
		errResponse(w, 500, "could not store the key")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	// The key is in this response and nowhere else.
	_ = json.NewEncoder(w).Encode(map[string]any{"client": view, "key": key})
}

// handleMCPClientRevoke removes one key, or every key when id is "*".
func (s *server) handleMCPClientRevoke(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdminToken(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		errResponse(w, 405, "method not allowed")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	var req struct {
		ID string `json:"id"`
	}
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		errResponse(w, 400, "invalid json")
		return
	}
	if req.ID == "" {
		errResponse(w, 400, "id is required (use \"*\" for every key)")
		return
	}
	if req.ID == "*" {
		jsonResponse(w, map[string]any{"revoked": s.mcp.revokeAll()})
		return
	}
	if !s.mcp.revoke(req.ID) {
		errResponse(w, 404, "no such client")
		return
	}
	jsonResponse(w, map[string]any{"revoked": 1})
}
