package main

import (
	"context"
	"log"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

// Delegated API keys are created in the web UI and handed to clients such
// as ShareX or Raycast instead of the owner's credentials. Each has a scope,
// an optional expiry and can be revoked on its own. Only a SHA-256 of the
// token is stored; the token is shown once, when the key is created.

const (
	apiKeyPrefix   = "tcup_"
	apiKeyIDLength = 10
	maxAPIKeys     = 100
	maxAPIKeyName  = 64
	// lastUsed is saved at most this often per key.
	apiKeyUsageResolution = time.Minute
)

type apiKeyScope string

const (
	// scopeUpload allows uploads, pastes and short links.
	scopeUpload apiKeyScope = "upload"
	// scopeFull also allows listing, changing and deleting files and links.
	scopeFull apiKeyScope = "full"
)

func (sc apiKeyScope) access() access {
	switch sc {
	case scopeUpload:
		return accessUpload
	case scopeFull:
		return accessFull
	}
	return accessNone
}

type APIKeyRecord struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Scope       apiKeyScope `json:"scope"`
	TokenHash   string      `json:"token_sha256"`
	CreatedTime time.Time   `json:"created_time"`
	// ExpiresAt is zero for keys that never expire.
	ExpiresAt time.Time `json:"expires_at,omitzero"`
	LastUsed  time.Time `json:"last_used,omitzero"`
	// Uploads and BytesUploaded count every file and paste stored with the
	// key, including ones that are gone by now.
	Uploads       int64 `json:"uploads,omitempty"`
	BytesUploaded int64 `json:"bytes_uploaded,omitempty"`
}

func (k APIKeyRecord) key() string        { return k.ID }
func (k APIKeyRecord) created() time.Time { return k.CreatedTime }
func (k APIKeyRecord) expiry() time.Time  { return k.ExpiresAt }

// apiKeyInfo is a key as the API shows it: never the hash.
type apiKeyInfo struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Scope       apiKeyScope `json:"scope"`
	Prefix      string      `json:"prefix"`
	CreatedTime time.Time   `json:"created_time"`
	ExpiresAt   time.Time   `json:"expires_at,omitzero"`
	LastUsed    time.Time   `json:"last_used,omitzero"`
	// Cumulative; see APIKeyRecord.
	Uploads       int64 `json:"uploads"`
	BytesUploaded int64 `json:"bytes_uploaded"`
}

func newAPIKeyInfo(k APIKeyRecord) apiKeyInfo {
	return apiKeyInfo{
		ID:            k.ID,
		Name:          k.Name,
		Scope:         k.Scope,
		Prefix:        apiKeyPrefix + k.ID,
		CreatedTime:   k.CreatedTime,
		ExpiresAt:     k.ExpiresAt,
		LastUsed:      k.LastUsed,
		Uploads:       k.Uploads,
		BytesUploaded: k.BytesUploaded,
	}
}

// newAPIKeyToken returns a token of the form tcup_<id>_<secret>. The id
// finds the record without scanning; the secret carries 260 bits.
func newAPIKeyToken(id string) string {
	return apiKeyPrefix + id + "_" + randomID(52)
}

// lookupAPIKey returns the unexpired delegated key matching token.
func (s *Server) lookupAPIKey(token string) (APIKeyRecord, bool) {
	rest, ok := strings.CutPrefix(token, apiKeyPrefix)
	if !ok {
		return APIKeyRecord{}, false
	}
	id, _, ok := strings.Cut(rest, "_")
	if !ok {
		return APIKeyRecord{}, false
	}
	rec, ok := s.apiKeys.get(id)
	if !ok || !equal(tokenHash(token), rec.TokenHash) {
		return APIKeyRecord{}, false
	}
	if now := time.Now(); now.Sub(rec.LastUsed) >= apiKeyUsageResolution {
		s.apiKeys.updateDeferred(id, func(k *APIKeyRecord) { k.LastUsed = now })
	}
	return rec, true
}

type keyIDContextKey struct{}

// withKeyID notes on r which delegated key authenticated it. Uploads take
// their attribution from here rather than checking the header again, so one
// whose key is revoked or expires midway still isn't put down to the owner.
func withKeyID(r *http.Request, id string) *http.Request {
	if id == "" {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), keyIDContextKey{}, id))
}

// requestKeyID returns the ID of the delegated key r was authenticated
// with, or "" for the owner and temporary curl credentials.
func requestKeyID(r *http.Request) string {
	id, _ := r.Context().Value(keyIDContextKey{}).(string)
	return id
}

// countKeyUpload adds one stored file to a key's totals. It does nothing
// when the key was revoked in the meantime.
func (s *Server) countKeyUpload(id string, size int64) {
	if id == "" {
		return
	}
	s.apiKeys.updateDeferred(id, func(k *APIKeyRecord) {
		k.Uploads++
		k.BytesUploaded += size
	})
}

func (s *Server) apiKeysHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		keys := s.apiKeys.list()
		infos := make([]apiKeyInfo, 0, len(keys))
		for _, k := range keys {
			infos = append(infos, newAPIKeyInfo(k))
		}
		writeJSON(w, http.StatusOK, map[string]any{"success": true, "keys": infos})
	case http.MethodPost:
		s.createAPIKey(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) createAPIKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name       string      `json:"name"`
		Scope      apiKeyScope `json:"scope"`
		TTLSeconds int64       `json:"ttl_seconds,omitempty"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "Name is required")
		return
	}
	if utf8.RuneCountInString(name) > maxAPIKeyName {
		writeError(w, http.StatusBadRequest, "Name must be at most 64 characters")
		return
	}
	if req.Scope == "" {
		req.Scope = scopeUpload
	}
	if req.Scope.access() == accessNone {
		writeError(w, http.StatusBadRequest, `Scope must be "upload" or "full"`)
		return
	}
	if req.TTLSeconds < 0 {
		writeError(w, http.StatusBadRequest, "ttl_seconds must not be negative")
		return
	}
	s.apiKeysMu.Lock()
	defer s.apiKeysMu.Unlock()
	if len(s.apiKeys.list()) >= maxAPIKeys {
		writeError(w, http.StatusBadRequest, "Too many API keys: revoke one first")
		return
	}

	rec := APIKeyRecord{Name: name, Scope: req.Scope, CreatedTime: time.Now()}
	if req.TTLSeconds > 0 {
		rec.ExpiresAt = rec.CreatedTime.Add(time.Duration(min(req.TTLSeconds, math.MaxInt64/int64(time.Second))) * time.Second)
	}
	var token string
	rec, err := s.apiKeys.addNew(apiKeyIDLength, func(id string) APIKeyRecord {
		token = newAPIKeyToken(id)
		rec.ID, rec.TokenHash = id, tokenHash(token)
		return rec
	})
	if err != nil {
		log.Printf("Error saving API key: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to save key")
		return
	}
	log.Printf("Created API key %q (%s, scope %s)", rec.Name, rec.ID, rec.Scope)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "key": newAPIKeyInfo(rec), "token": token})
}

func (s *Server) apiKeyHandler(w http.ResponseWriter, r *http.Request) {
	rec, ok := takeRecord(w, r, s.apiKeys, "id", "Failed to revoke key", "Key not found")
	if !ok {
		return
	}
	log.Printf("Revoked API key %q (%s)", rec.Name, rec.ID)
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}
