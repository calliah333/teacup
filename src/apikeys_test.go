package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// createTestKey makes a delegated key through the API as the owner.
func createTestKey(t *testing.T, s *Server, body string) (apiKeyInfo, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/keys", strings.NewReader(body))
	req.SetBasicAuth("admin", "secret")
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("create key %s: status %d, %s", body, rec.Code, rec.Body)
	}
	var resp struct {
		Key   apiKeyInfo
		Token string
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	return resp.Key, resp.Token
}

func withKey(t *testing.T, s *Server, token, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("X-Api-Key", token)
	}
	if strings.HasPrefix(body, "{") {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	return rec
}

func TestAPIKeyScopes(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	upKey, upToken := createTestKey(t, s, `{"name":"raycast"}`)
	_, fullToken := createTestKey(t, s, `{"name":"script","scope":"full"}`)
	if upKey.Scope != scopeUpload || !strings.HasPrefix(upToken, upKey.Prefix+"_") {
		t.Fatalf("key %+v, token %q", upKey, upToken)
	}

	shorten := `{"url":"https://example.com"}`
	cases := []struct {
		token, method, path, body string
		want                      int
	}{
		{upToken, http.MethodPut, "/paste/a.txt", "hi", http.StatusOK},
		{upToken, http.MethodPost, "/shorten", shorten, http.StatusOK},
		{upToken, http.MethodGet, "/api/files", "", http.StatusForbidden},
		{upToken, http.MethodGet, "/api/keys", "", http.StatusForbidden},
		{upToken, http.MethodPost, "/api/curl-credentials", "", http.StatusForbidden},
		{fullToken, http.MethodGet, "/api/files", "", http.StatusOK},
		{fullToken, http.MethodGet, "/api/stats", "", http.StatusOK},
		{fullToken, http.MethodPost, "/api/keys", `{"name":"more"}`, http.StatusForbidden},
		{upToken + "x", http.MethodPut, "/paste/a.txt", "hi", http.StatusUnauthorized},
		{"tcup_nope_nope", http.MethodPut, "/paste/a.txt", "hi", http.StatusUnauthorized},
	}
	for _, c := range cases {
		if rec := withKey(t, s, c.token, c.method, c.path, c.body); rec.Code != c.want {
			t.Errorf("%s %s with %.12s…: status %d, want %d", c.method, c.path, c.token, rec.Code, c.want)
		}
	}

}

func TestAPIKeyLifecycle(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	key, token := createTestKey(t, s, `{"name":"temp","ttl_seconds":3600}`)
	if key.ExpiresAt.IsZero() {
		t.Error("ttl key has no expiry")
	}

	// Listing never shows the hash or the token.
	rec := withKey(t, s, "", http.MethodGet, "/api/keys", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous list: status %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/keys", nil)
	req.SetBasicAuth("admin", "secret")
	rec = httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), token) || strings.Contains(rec.Body.String(), "sha256") || !strings.Contains(rec.Body.String(), key.ID) {
		t.Errorf("list: %s", rec.Body)
	}

	// The token is only stored hashed.
	if stored, _ := s.apiKeys.get(key.ID); stored.TokenHash == token || stored.TokenHash != hashAPIKey(token) {
		t.Errorf("stored %+v", stored)
	}

	if rec := withKey(t, s, token, http.MethodPut, "/paste/a.txt", "hi"); rec.Code != http.StatusOK {
		t.Fatalf("use key: status %d", rec.Code)
	}
	s.apiKeys.flush()
	if stored, _ := s.apiKeys.get(key.ID); stored.LastUsed.IsZero() {
		t.Error("last_used not recorded")
	}

	// Expired keys stop working.
	s.apiKeys.update(key.ID, func(k *APIKeyRecord) { k.ExpiresAt = time.Now().Add(-time.Second) })
	if rec := withKey(t, s, token, http.MethodPut, "/paste/a.txt", "hi"); rec.Code != http.StatusUnauthorized {
		t.Errorf("expired key: status %d", rec.Code)
	}

	// Revoked keys stop working.
	_, token2 := createTestKey(t, s, `{"name":"other"}`)
	id2 := strings.Split(strings.TrimPrefix(token2, apiKeyPrefix), "_")[0]
	req = httptest.NewRequest(http.MethodDelete, "/api/keys/"+id2, nil)
	req.SetBasicAuth("admin", "secret")
	rec = httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke: status %d", rec.Code)
	}
	if rec := withKey(t, s, token2, http.MethodPut, "/paste/a.txt", "hi"); rec.Code != http.StatusUnauthorized {
		t.Errorf("revoked key: status %d", rec.Code)
	}
}

func TestAPIKeyValidation(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	for _, body := range []string{`{"name":""}`, `{"name":"x","scope":"admin"}`, `{"name":"x","ttl_seconds":-1}`, `{"name":"` + strings.Repeat("a", 65) + `"}`} {
		req := httptest.NewRequest(http.MethodPost, "/api/keys", strings.NewReader(body))
		req.SetBasicAuth("admin", "secret")
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d", body, rec.Code)
		}
	}
}

// An expiry timer that fired just before Close but ran after it used to
// rewrite keys.json while the upload directory was being removed.
func TestClosedStoreMakesNoChanges(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	key, _ := createTestKey(t, s, `{"name":"temp","ttl_seconds":3600}`)
	s.apiKeys.mu.Lock()
	rec := s.apiKeys.items[key.ID]
	rec.ExpiresAt = time.Now().Add(-time.Second)
	s.apiKeys.items[key.ID] = rec
	s.apiKeys.mu.Unlock()
	s.Close()

	s.apiKeys.expire(key.ID)
	if !s.apiKeys.has(key.ID) {
		t.Error("closed store still expired a key")
	}
}
