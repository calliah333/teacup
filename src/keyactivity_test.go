package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func keyTotals(t *testing.T, s *Server, id string) (uploads, size int64) {
	t.Helper()
	var resp struct{ Keys []apiKeyInfo }
	json.Unmarshal(asOwner(s, http.MethodGet, "/api/keys", "").Body.Bytes(), &resp)
	for _, k := range resp.Keys {
		if k.ID == id {
			return k.Uploads, k.BytesUploaded
		}
	}
	t.Fatalf("key %s isn't listed", id)
	return
}

func TestKeyActivity(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	s, err := NewServer(dir, testConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { s.Close() }()
	key, token := createTestKey(t, s, `{"name":"sharex"}`)
	if n, size := keyTotals(t, s, key.ID); n != 0 || size != 0 {
		t.Errorf("new key: %d uploads, %d bytes", n, size)
	}

	send := func(path string, files ...testFile) {
		t.Helper()
		body, ct := multipartBody(t, nil, files...)
		req := httptest.NewRequest(http.MethodPost, path, body)
		req.Header.Set("Content-Type", ct)
		req.Header.Set("X-Api-Key", token)
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d, %s", path, rec.Code, rec.Body)
		}
	}
	send("/upload", testFile{name: "a.txt", content: "1"}, testFile{name: "b.txt", content: "22"})
	send("/api/upload", testFile{name: "c.txt", content: "333"})
	withKey(t, s, token, http.MethodPut, "/paste/d.txt", "4444")
	withKey(t, s, token, http.MethodPost, "/shorten", `{"url":"https://example.com/key"}`)
	uploadOne(t, s, "owner.txt", "x", nil)
	asOwner(s, http.MethodPost, "/shorten", `{"url":"https://example.com/owner"}`)

	check := func() {
		t.Helper()
		var files struct{ Files []map[string]any }
		json.Unmarshal(asOwner(s, http.MethodGet, "/api/files", "").Body.Bytes(), &files)
		if len(files.Files) != 5 {
			t.Errorf("%d files", len(files.Files))
		}
		for _, f := range files.Files {
			id, present := f["key_id"]
			if owner := f["filename"] == "owner.txt"; owner == present || !owner && id != key.ID {
				t.Errorf("file %v has key_id %v", f["filename"], id)
			}
		}
		var urls struct{ URLs []map[string]any }
		json.Unmarshal(asOwner(s, http.MethodGet, "/api/urls", "").Body.Bytes(), &urls)
		if len(urls.URLs) != 2 {
			t.Errorf("%d urls", len(urls.URLs))
		}
		for _, u := range urls.URLs {
			id, present := u["key_id"]
			if owner := u["original_url"] == "https://example.com/owner"; owner == present || !owner && id != key.ID {
				t.Errorf("link %v has key_id %v", u["original_url"], id)
			}
		}
	}
	check()
	if n, size := keyTotals(t, s, key.ID); n != 4 || size != 10 {
		t.Errorf("%d uploads, %d bytes, want 4 and 10", n, size)
	}

	// Attribution and totals survive a restart, and totals the files.
	s.Close()
	if s, err = NewServer(dir, testConfig()); err != nil {
		t.Fatal(err)
	}
	check()
	for _, f := range s.files.list() {
		if f.Filename == "a.txt" {
			asOwner(s, http.MethodDelete, "/api/files/"+f.Hash, "")
		}
	}
	if n, size := keyTotals(t, s, key.ID); n != 4 || size != 10 {
		t.Errorf("after deleting a file: %d uploads, %d bytes", n, size)
	}

	// Revoking the key leaves its files and their attribution.
	uploadOne(t, s, "a.txt", "1", nil)
	asOwner(s, http.MethodDelete, "/api/keys/"+key.ID, "")
	attributed := 0
	for _, f := range s.files.list() {
		if f.KeyID == key.ID {
			attributed++
		}
	}
	if attributed != 3 {
		t.Errorf("%d files attributed after revocation, want 3", attributed)
	}
}

// An upload whose key is revoked before the body has arrived finishes and
// still belongs to the key.
func TestKeyRevokedDuringUpload(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	key, token := createTestKey(t, s, `{"name":"slow"}`)
	pr, pw := io.Pipe()
	req := httptest.NewRequest(http.MethodPut, "/paste/a.txt", pr)
	req.Header.Set("X-Api-Key", token)
	done := make(chan int)
	go func() {
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, req)
		done <- rec.Code
	}()
	io.Copy(pw, strings.NewReader("hello")) // returns once the handler reads
	asOwner(s, http.MethodDelete, "/api/keys/"+key.ID, "")
	pw.Close()
	if code := <-done; code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if files := s.files.list(); len(files) != 1 || files[0].KeyID != key.ID {
		t.Errorf("files %+v", files)
	}
}
