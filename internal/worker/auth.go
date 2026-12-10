package worker

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/ZiyuZ/Tarmac/internal/model"
)

type ownerContextKey struct{}

func withCallerOwner(ctx context.Context, owner string) context.Context {
	return context.WithValue(ctx, ownerContextKey{}, owner)
}

func callerOwner(ctx context.Context) string {
	v, _ := ctx.Value(ownerContextKey{}).(string)
	return v
}

func canAccess(caller, resourceOwner string) bool {
	return caller == "" || caller == resourceOwner
}

type enrolledClient struct {
	Owner     string `json:"owner"`
	Token     string `json:"token"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

type clientStore struct {
	mu      sync.RWMutex
	path    string
	clients map[string]*enrolledClient // owner -> client
}

func newClientStore(dataDir string) *clientStore {
	cs := &clientStore{
		path:    filepath.Join(dataDir, "clients.json"),
		clients: make(map[string]*enrolledClient),
	}
	cs.load()
	return cs
}

func (cs *clientStore) load() {
	data, err := os.ReadFile(cs.path)
	if err != nil {
		return
	}
	var list []*enrolledClient
	if err := json.Unmarshal(data, &list); err != nil {
		return
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	for _, c := range list {
		if c != nil && c.Owner != "" && c.Token != "" {
			cs.clients[c.Owner] = c
		}
	}
}

func (cs *clientStore) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(cs.path), 0o755); err != nil {
		return err
	}
	list := make([]*enrolledClient, 0, len(cs.clients))
	for _, c := range cs.clients {
		list = append(list, c)
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(cs.path, data, 0o600)
}

func (cs *clientStore) lookupToken(token string) (string, bool) {
	cs.mu.RLock()
	defer cs.mu.RUnlock()
	for _, c := range cs.clients {
		if subtle.ConstantTimeCompare([]byte(token), []byte(c.Token)) == 1 {
			return c.Owner, true
		}
	}
	return "", false
}

func (cs *clientStore) enroll(owner string, rotate bool) (*enrolledClient, error) {
	cs.mu.Lock()
	defer cs.mu.Unlock()

	now := model.NowUnix()
	if existing, ok := cs.clients[owner]; ok && !rotate {
		cp := *existing
		return &cp, nil
	}

	tok, err := generateRandomToken()
	if err != nil {
		return nil, err
	}
	c, ok := cs.clients[owner]
	if ok {
		c.Token = tok
		c.UpdatedAt = now
	} else {
		c = &enrolledClient{
			Owner:     owner,
			Token:     tok,
			CreatedAt: now,
			UpdatedAt: now,
		}
		cs.clients[owner] = c
	}
	if err := cs.saveLocked(); err != nil {
		return nil, err
	}
	cp := *c
	return &cp, nil
}

func generateRandomToken() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func sanitizeOwnerID(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
		if b.Len() >= 64 {
			break
		}
	}
	out := strings.Trim(b.String(), ".-")
	if out == "" || out == "." || out == ".." {
		return ""
	}
	return out
}

func (s *Server) handleEnroll(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Password == "" {
		writeJSONError(w, http.StatusForbidden, "password enrollment is not enabled on this worker")
		return
	}
	var req model.WorkerEnrollRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("invalid json: %v", err))
		return
	}
	if subtle.ConstantTimeCompare([]byte(req.Password), []byte(s.cfg.Password)) != 1 {
		writeJSONError(w, http.StatusUnauthorized, "invalid worker password")
		return
	}
	owner := sanitizeOwnerID(req.ClientID)
	if owner == "" {
		writeJSONError(w, http.StatusBadRequest, "client_id is required")
		return
	}
	client, err := s.clients.enroll(owner, req.Rotate)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, fmt.Sprintf("enroll client: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, model.WorkerEnrollResponse{
		Owner: client.Owner,
		Token: client.Token,
	})
}

func (s *Server) resolveWorkerPath(owner, rawPath string) (string, error) {
	p := strings.TrimSpace(rawPath)
	if p == "" {
		return "", nil
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				p = home
			} else {
				p = filepath.Join(home, p[2:])
			}
		}
	}
	if filepath.IsAbs(p) {
		return filepath.Clean(p), nil
	}
	if owner != "" {
		ownerRoot := filepath.Join(s.cfg.DataDir, "owners", owner)
		if absRoot, err := filepath.Abs(ownerRoot); err == nil {
			ownerRoot = absRoot
		}
		ownerRoot = filepath.Clean(ownerRoot)
		resolved := filepath.Clean(filepath.Join(ownerRoot, p))
		rel, err := filepath.Rel(ownerRoot, resolved)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("relative path %q escapes owner workspace", rawPath)
		}
		return resolved, nil
	}
	return filepath.Clean(filepath.Join(s.cfg.DataDir, p)), nil
}
