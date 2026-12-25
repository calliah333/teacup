package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Every link the server hands out must work, whatever the extension holds.
func TestLinksWithOddExtensions(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	follow := func(link, want string) {
		t.Helper()
		u, err := url.Parse(link)
		if err != nil {
			t.Errorf("link %q: %v", link, err)
			return
		}
		if rec := get(s, u.RequestURI()); rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Errorf("GET %s: status %d", link, rec.Code)
		}
	}
	for _, ext := range []string{".b#c", ".?q", ".x%41", ".50%", ".a b", ".é"} {
		up := uploadLandingFile(t, s, nil, testFile{name: "a" + ext, content: "file"})
		follow(fmt.Sprint(up["url"]), "file")

		_, paste := createPaste(t, s, url.Values{"content": {"paste"}, "filename": {"p" + ext}})
		follow(fmt.Sprint(paste["raw_url"]), "paste")
		raw, _ := url.Parse(fmt.Sprint(paste["raw_url"]))
		if page := get(s, fmt.Sprint("/p/", paste["hash"])).Body.String(); !strings.Contains(page, raw.EscapedPath()+"?dl=1") {
			t.Errorf("%s: paste page lacks a working download link", ext)
		}
	}
	var listed struct{ Files []struct{ URL string } }
	json.Unmarshal(asOwner(s, http.MethodGet, "/api/files", "").Body.Bytes(), &listed)
	if len(listed.Files) != 12 {
		t.Fatalf("%d files listed, want 12", len(listed.Files))
	}
	for _, f := range listed.Files {
		if u, err := url.Parse(f.URL); err != nil || get(s, u.RequestURI()).Code != http.StatusOK {
			t.Errorf("listed link %q doesn't work", f.URL)
		}
	}
	follow(fmt.Sprint(uploadLandingFile(t, s, nil, testFile{name: "a." + strings.Repeat("x", 250), content: "long"})["url"]), "long")
}

func TestBasicAuthRateLimit(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	try := func(ip, pass string) int {
		req := httptest.NewRequest(http.MethodGet, "/api/files", nil)
		req.RemoteAddr = ip + ":1"
		req.SetBasicAuth("admin", pass)
		return serve(s, req).Code
	}
	// A client that keeps sending one stale password isn't guessing.
	for range 3 * loginRateLimitMax {
		try("203.0.113.1", "stale")
	}
	if code := try("203.0.113.1", "secret"); code != http.StatusOK {
		t.Errorf("after one repeated wrong password: status %d", code)
	}
	for i := range loginRateLimitMax {
		try("203.0.113.1", fmt.Sprint("guess", i))
	}
	if code := try("203.0.113.1", "secret"); code != http.StatusTooManyRequests {
		t.Errorf("right password after %d guesses: status %d, want 429", loginRateLimitMax, code)
	}
	if rec := login(s, "admin", "secret", "203.0.113.1:2"); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("/login: status %d, headers %v", rec.Code, rec.Header())
	}
	if code := try("203.0.113.2", "secret"); code != http.StatusOK {
		t.Errorf("another address: status %d", code)
	}
}

// Guesses sent at once must not all be judged before the first is counted.
func TestLoginRateLimitParallel(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	const parallel = 5 * loginRateLimitMax
	var arrived, done sync.WaitGroup
	release := make(chan struct{})
	arrived.Add(parallel)
	done.Add(parallel)
	for range parallel {
		go func() {
			defer done.Done()
			body := io.MultiReader(readerFunc(func([]byte) (int, error) {
				arrived.Done()
				<-release
				return 0, io.EOF
			}), strings.NewReader(`{"username":"admin","password":"wrong"}`))
			serve(s, httptest.NewRequest(http.MethodPost, "/login", body))
		}()
	}
	arrived.Wait()
	close(release)
	done.Wait()
	s.loginLimit.mu.Lock()
	defer s.loginLimit.mu.Unlock()
	for _, attempts := range s.loginLimit.attempts {
		if len(attempts) != loginRateLimitMax {
			t.Errorf("%d guesses judged, want %d", len(attempts), loginRateLimitMax)
		}
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestTrustProxy(t *testing.T) {
	t.Parallel()
	for _, trust := range []bool{true, false} {
		cfg := testConfig()
		cfg.TrustProxy = trust
		s := newTestServer(t, cfg)
		login := func(forwarded, pass string) int {
			req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"username":"admin","password":"`+pass+`"}`))
			req.Header.Set("X-Forwarded-For", forwarded)
			return serve(s, req).Code
		}
		// The proxy adds the last entry; the attacker makes up the others.
		for i := range loginRateLimitMax {
			login(fmt.Sprintf("198.51.100.%d, 203.0.113.1", i), "wrong")
		}
		if code := login("198.51.100.99, 203.0.113.1", "secret"); code != http.StatusTooManyRequests {
			t.Errorf("trust %v: attacker got %d, want 429", trust, code)
		}
		want := http.StatusTooManyRequests
		if trust {
			want = http.StatusOK
		}
		if code := login("203.0.113.2", "secret"); code != want {
			t.Errorf("trust %v: another visitor got %d, want %d", trust, code, want)
		}
	}
}

func TestSessionLifecycle(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	if rec := login(s, "admin", "nope", "192.0.2.1:1"); rec.Code != http.StatusUnauthorized || len(rec.Result().Cookies()) != 0 {
		t.Errorf("wrong password: status %d, cookies %v", rec.Code, rec.Result().Cookies())
	}
	rec := login(s, "admin", "secret", "192.0.2.1:1")
	cookies := rec.Result().Cookies()
	if rec.Code != http.StatusOK || len(cookies) != 1 {
		t.Fatalf("login: status %d, cookies %v", rec.Code, cookies)
	}
	with := func(method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		req.AddCookie(cookies[0])
		return serve(s, req)
	}
	if rec := with(http.MethodGet, "/api/files"); rec.Code != http.StatusOK {
		t.Errorf("signed in: status %d", rec.Code)
	}
	if rec := with(http.MethodGet, "/logout"); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /logout: status %d", rec.Code)
	}
	if out := with(http.MethodPost, "/logout").Result().Cookies(); len(out) != 1 || out[0].MaxAge >= 0 {
		t.Errorf("logout cookies %v", out)
	}
	if rec := with(http.MethodGet, "/api/files"); rec.Code != http.StatusUnauthorized {
		t.Errorf("signed out: status %d", rec.Code)
	}
}

// Files without a record are left alone: files.json may have been lost.
func TestUnknownUploads(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{"orphan.png", "files.json.1.tmp", ".hidden", "urls.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	names, err := uploadsIn(dir)
	if err != nil || len(names) != 1 || !names["orphan.png"] {
		t.Errorf("uploadsIn = %v, %v", names, err)
	}
	s, err := NewServer(dir, testConfig())
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := os.Stat(filepath.Join(dir, "orphan.png")); err != nil {
		t.Error(err)
	}
}

// Records written before sizes were stored get them on load.
func TestOldRecordWithoutSize(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "old.png")
	record := fmt.Sprintf(`[{"hash":"old","filename":"old.png","upload_time":%q,"file_path":%q}]`, time.Now().Format(time.RFC3339), path)
	for name, content := range map[string]string{path: "png", filepath.Join(dir, "files.json"): record} {
		if err := os.WriteFile(name, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := NewServer(dir, testConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	rec, ok := s.files.get("old")
	if !ok || rec.Size != 3 || rec.TTLSeconds != int64(defaultConfig().DefaultTTL/time.Second) || s.usedBytes != 3 {
		t.Errorf("record %+v, %d bytes used", rec, s.usedBytes)
	}
}

func TestPasteMultipartCase(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	body, contentType := multipartBody(t, map[string]string{"content": "hi"})
	req := authed(http.MethodPost, "/paste", body)
	req.Header.Set("Content-Type", strings.Replace(contentType, "multipart/form-data", "Multipart/Form-Data", 1))
	if rec := serve(s, req); rec.Code != http.StatusOK {
		t.Errorf("status %d %s", rec.Code, rec.Body)
	}
}

func TestWriteChunksStream(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("é<", 100_000) // cut mid-character by the read buffer
	var many strings.Builder
	for range pasteChunkLines + 1 {
		many.WriteString("x\n")
	}
	for in, want := range map[string]string{
		"":            `<div class="chunk"></div>`,
		"a\nb":        "<div class=\"chunk\">a\nb</div>",
		long:          `<div class="chunk">` + strings.ReplaceAll(long, "<", "&lt;") + `</div>`,
		many.String(): `<div class="chunk">` + strings.Repeat("x\n", pasteChunkLines) + `</div><div class="chunk">` + "x\n</div>",
	} {
		var out bytes.Buffer
		if err := writeChunksStream(&out, strings.NewReader(in)); err != nil || out.String() != want {
			t.Errorf("%d bytes in: %d bytes out, want %d (%v)", len(in), out.Len(), len(want), err)
		}
	}
}

func TestBundleLimits(t *testing.T) {
	t.Parallel()
	cfg := testConfig()
	cfg.HashLength = minHashLength
	s := newTestServer(t, cfg)
	file := uploadOne(t, s, "a.txt", "a", nil)
	// The limit counts characters, not bytes, and bundle IDs stay long
	// whatever HASH_LENGTH says.
	if id := makeBundle(t, s, strings.Repeat("ä", maxBundleTitle), file); len(id) < defaultHashLength {
		t.Errorf("short bundle ID %q", id)
	}
	id := makeBundle(t, s, "Trip/../Söul", file)
	disposition := anon(s, http.MethodGet, "/b/"+id+"/zip").Header().Get("Content-Disposition")
	if !strings.Contains(disposition, "S%C3%B6ul.zip") {
		t.Errorf("zip is named by %q", disposition)
	}
	if name := zipEntryName(strings.Repeat("x", maxZipName-1) + ". tail without an extension that is short"); strings.TrimRight(name, ". ") != name {
		t.Errorf("zip entry %q ends in a dot or space", name)
	}
}

func TestAPIKeyLimitParallel(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	var wg sync.WaitGroup
	for range maxAPIKeys + 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			asOwner(s, http.MethodPost, "/api/keys", `{"name":"k"}`)
		}()
	}
	wg.Wait()
	if n := len(s.apiKeys.list()); n != maxAPIKeys {
		t.Errorf("%d keys, want %d", n, maxAPIKeys)
	}
}
