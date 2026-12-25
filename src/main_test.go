package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

type testFile struct {
	field, name, content string
}

func testConfig() Config {
	cfg := defaultConfig()
	cfg.Username = "admin"
	cfg.Password = "secret"
	return cfg
}

func newTestServer(t *testing.T, cfg Config) *Server {
	t.Helper()
	uploadDir := filepath.Join(t.TempDir(), "uploads")
	if err := os.Mkdir(uploadDir, 0755); err != nil {
		t.Fatal(err)
	}
	s, err := NewServer(uploadDir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func multipartBody(t *testing.T, fields map[string]string, files ...testFile) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	for _, f := range files {
		field := f.field
		if field == "" {
			field = "file"
		}
		w, err := mw.CreateFormFile(field, f.name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(f.content))
	}
	mw.Close()
	return &body, mw.FormDataContentType()
}

type uploadResponse struct {
	Success bool   `json:"success"`
	Error   string `json:"error"`
	Files   []struct {
		Hash      string `json:"hash"`
		Extension string `json:"extension"`
	} `json:"files"`
	Errors []struct {
		Filename string `json:"filename"`
		Error    string `json:"error"`
	} `json:"errors"`
}

func upload(t *testing.T, s *Server, fields map[string]string, files ...testFile) (int, uploadResponse) {
	t.Helper()
	body, contentType := multipartBody(t, fields, files...)
	req := httptest.NewRequest(http.MethodPost, "/upload", body)
	req.Header.Set("Content-Type", contentType)
	req.SetBasicAuth(s.cfg.Username, s.cfg.Password)
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	var resp uploadResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decoding upload response %q: %v", rec.Body.String(), err)
	}
	return rec.Code, resp
}

func TestDownloadHeaders(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	tests := []struct {
		name, content, disposition string
	}{
		{"x.svg", `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`, "attachment"},
		{"x.html", `<script>alert(1)</script>`, "attachment"},
		{`pic "1".png`, "\x89PNG\r\n\x1a\n", "inline"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			code, resp := upload(t, s, nil, testFile{name: tc.name, content: tc.content})
			if code != http.StatusOK || len(resp.Files) != 1 {
				t.Fatalf("upload: status %d, %+v", code, resp)
			}
			f := resp.Files[0]
			rec := httptest.NewRecorder()
			s.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/"+f.Hash+f.Extension, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("download status %d", rec.Code)
			}
			h := rec.Header()
			disposition, params, err := mime.ParseMediaType(h.Get("Content-Disposition"))
			if err != nil || disposition != tc.disposition || params["filename"] != tc.name {
				t.Errorf("Content-Disposition %q: got %q %v (err %v)", h.Get("Content-Disposition"), disposition, params, err)
			}
			if got := h.Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q", got)
			}
			if got := h.Get("Content-Security-Policy"); !strings.HasPrefix(got, "sandbox;") {
				t.Errorf("Content-Security-Policy = %q", got)
			}
		})
	}
}

func TestBasicAuth(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	try := func(user, pass string) int {
		body, contentType := multipartBody(t, nil, testFile{name: "a.txt", content: "a"})
		req := httptest.NewRequest(http.MethodPost, "/upload", body)
		req.Header.Set("Content-Type", contentType)
		req.SetBasicAuth(user, pass)
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, req)
		return rec.Code
	}

	if code := try("admin", "wrong"); code != http.StatusUnauthorized {
		t.Errorf("wrong password: status %d", code)
	}
	if code := try("wrong", "secret"); code != http.StatusUnauthorized {
		t.Errorf("wrong username: status %d", code)
	}
	if code := try("admin", "secret"); code != http.StatusOK {
		t.Errorf("correct credentials: status %d", code)
	}

	// Temporary curl credentials work until they expire.
	req := httptest.NewRequest(http.MethodPost, "/api/curl-credentials", nil)
	req.SetBasicAuth("admin", "secret")
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	var temp struct{ Username, Password string }
	json.Unmarshal(rec.Body.Bytes(), &temp)
	if code := try(temp.Username, temp.Password); code != http.StatusOK {
		t.Errorf("temporary credentials: status %d", code)
	}
	if code := try(temp.Username, temp.Password+"x"); code != http.StatusUnauthorized {
		t.Errorf("wrong temporary password: status %d", code)
	}
	// They only upload: a leaked one can't list, delete or mint more.
	for _, target := range []struct{ method, path string }{
		{http.MethodPost, "/api/curl-credentials"},
		{http.MethodGet, "/api/files"},
		{http.MethodPost, "/shorten"},
	} {
		req := httptest.NewRequest(target.method, target.path, nil)
		req.SetBasicAuth(temp.Username, temp.Password)
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("temporary credentials on %s: status %d", target.path, rec.Code)
		}
	}
	s.sessionsMu.Lock()
	s.tempAuth[temp.Username] = tempCredential{password: temp.Password, expires: time.Now().Add(-time.Second)}
	s.sessionsMu.Unlock()
	if code := try(temp.Username, temp.Password); code != http.StatusUnauthorized {
		t.Errorf("expired temporary credentials: status %d", code)
	}
}

func TestLogin(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	login := func(user, pass string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"username": user, "password": pass})
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/login", bytes.NewReader(body)))
		return rec
	}
	if rec := login("admin", "nope"); rec.Code != http.StatusUnauthorized || len(rec.Result().Cookies()) != 0 {
		t.Errorf("wrong password: status %d, cookies %v", rec.Code, rec.Result().Cookies())
	}
	if rec := login("admin", "secret"); rec.Code != http.StatusOK || len(rec.Result().Cookies()) != 1 {
		t.Errorf("correct login: status %d, cookies %v", rec.Code, rec.Result().Cookies())
	}
}

// Concurrent writers must not overwrite each other's records.
func TestConcurrentURLWrites(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	shorten := func(code string) int {
		body, _ := json.Marshal(map[string]string{"url": "https://example.com/", "custom_code": code})
		req := httptest.NewRequest(http.MethodPost, "/shorten", bytes.NewReader(body))
		req.SetBasicAuth("admin", "secret")
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, req)
		return rec.Code
	}
	for i := range 10 {
		if code := shorten(fmt.Sprintf("old%d", i)); code != http.StatusOK {
			t.Fatalf("seed shorten: status %d", code)
		}
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	sameCodeOK := 0
	for i := range 10 {
		wg.Add(3)
		go func() { defer wg.Done(); shorten(fmt.Sprintf("new%d", i)) }()
		go func() {
			defer wg.Done()
			if shorten("same") == http.StatusOK {
				mu.Lock()
				sameCodeOK++
				mu.Unlock()
			}
		}()
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodDelete, fmt.Sprintf("/api/urls/old%d", i), nil)
			req.SetBasicAuth("admin", "secret")
			s.routes().ServeHTTP(httptest.NewRecorder(), req)
		}()
	}
	wg.Wait()

	if sameCodeOK != 1 {
		t.Errorf("same custom code stored %d times", sameCodeOK)
	}
	urls := s.urls.list()
	var codes []string
	for _, u := range urls {
		codes = append(codes, u.ShortCode)
	}
	if len(urls) != 11 {
		t.Errorf("want the 10 new codes and one \"same\", got %v", codes)
	}
}

func TestRandomIDs(t *testing.T) {
	t.Parallel()
	for _, length := range []int{minHashLength, 7, defaultHashLength, shortCodeLength, maxHashLength} {
		re := regexp.MustCompile(fmt.Sprintf(`^[a-z2-7]{%d}$`, length))
		seen := make(map[string]bool)
		for range 10000 {
			id := randomID(length)
			if !re.MatchString(id) {
				t.Fatalf("id %q does not match %s", id, re)
			}
			// Short IDs collide by the birthday bound; only check wide ones.
			if length >= defaultHashLength && seen[id] {
				t.Fatalf("duplicate id %q", id)
			}
			seen[id] = true
		}
	}
}

func getCapabilities(t *testing.T, s *Server) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/capabilities", nil))
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "max-age=60" {
		t.Fatalf("status %d, Cache-Control %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
	var caps map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &caps); err != nil {
		t.Fatal(err)
	}
	return caps
}

func TestCapabilities(t *testing.T) {
	t.Parallel()
	t.Run("defaults", func(t *testing.T) {
		caps := getCapabilities(t, newTestServer(t, testConfig()))
		want := map[string]any{
			"apiVersion":         1.0,
			"maxFileSizeBytes":   104857600.0,
			"maxFilesPerRequest": 20.0,
			"defaultTtlSeconds":  10800.0,
			"maxTtlSeconds":      nil,
			"permanentAllowed":   true,
			"uploadFields":       []any{"file", "files"},
			"maxStorageBytes":    nil,
			"maxViewsLimit":      1000.0,
		}
		gotJSON, _ := json.Marshal(caps)
		wantJSON, _ := json.Marshal(want)
		if !bytes.Equal(gotJSON, wantJSON) {
			t.Errorf("got %s, want %s", gotJSON, wantJSON)
		}
	})

	t.Run("from .env", func(t *testing.T) {
		env := filepath.Join(t.TempDir(), ".env")
		os.WriteFile(env, []byte("USERNAME=a\nPASSWORD=b\nMAX_FILE_SIZE_MB=5\nDEFAULT_TTL_HOURS=1.5\nMAX_TTL_HOURS=24\nALLOW_PERMANENT=false\nMAX_FILES_PER_REQUEST=3\nHASH_LENGTH=8\nMAX_STORAGE_MB=50\n"), 0644)
		cfg, err := loadConfig(env)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.HashLength != 8 {
			t.Errorf("HashLength = %d, want 8", cfg.HashLength)
		}
		caps := getCapabilities(t, newTestServer(t, cfg))
		if caps["maxFileSizeBytes"] != float64(5<<20) || caps["maxFilesPerRequest"] != 3.0 ||
			caps["defaultTtlSeconds"] != 5400.0 || caps["maxTtlSeconds"] != 86400.0 || caps["permanentAllowed"] != false ||
			caps["maxStorageBytes"] != float64(50<<20) {
			t.Errorf("unexpected capabilities %v", caps)
		}
	})

	t.Run("invalid .env", func(t *testing.T) {
		for _, extra := range []string{"MAX_FILES_PER_REQUEST=0", "DEFAULT_TTL_HOURS=abc", "ALLOW_PERMANENT=maybe", "DEFAULT_TTL_HOURS=5\nMAX_TTL_HOURS=2", "HASH_LENGTH=3", "HASH_LENGTH=65", "MAX_STORAGE_MB=0", "MAX_STORAGE_MB=-5"} {
			env := filepath.Join(t.TempDir(), ".env")
			os.WriteFile(env, []byte("USERNAME=a\nPASSWORD=b\n"+extra+"\n"), 0644)
			if _, err := loadConfig(env); err == nil {
				t.Errorf("%q: expected error", extra)
			}
		}
	})
}

func TestUploadLimits(t *testing.T) {
	t.Parallel()
	cfg := testConfig()
	cfg.MaxFilesPerRequest = 2
	cfg.MaxTTL = time.Hour
	cfg.AllowPermanent = false
	cfg.MaxFileSize = 1 << 10
	s := newTestServer(t, cfg)

	f := func(name string) testFile { return testFile{name: name, content: "x"} }

	// "file" and "files" fields count together.
	code, resp := upload(t, s, nil, f("a.txt"), testFile{field: "files", name: "b.txt", content: "x"}, f("c.txt"))
	if code != http.StatusBadRequest || resp.Success {
		t.Errorf("too many files: status %d, %+v", code, resp)
	}

	code, resp = upload(t, s, map[string]string{"permanent": "true"}, f("a.txt"))
	if code != http.StatusBadRequest || resp.Success {
		t.Errorf("permanent not allowed: status %d, %+v", code, resp)
	}

	code, resp = upload(t, s, nil, testFile{name: "big.txt", content: strings.Repeat("x", 2<<10)})
	if code != http.StatusBadRequest || resp.Success || len(resp.Errors) != 1 {
		t.Errorf("only oversized file: status %d, %+v", code, resp)
	}

	if files := s.files.list(); len(files) != 0 {
		t.Fatalf("rejected uploads stored %d records", len(files))
	}

	code, resp = upload(t, s, map[string]string{"ttl_seconds": "7200"}, f("a.txt"))
	if code != http.StatusOK || !resp.Success {
		t.Fatalf("ttl upload: status %d, %+v", code, resp)
	}
	files := s.files.list()
	if len(files) != 1 || files[0].TTLSeconds != 3600 {
		t.Errorf("ttl not capped: %+v", files)
	}
}

func TestUploadRecordSaveFailure(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	// A directory in place of files.json makes every save fail.
	filesJSON := filepath.Join(s.uploadDir, "files.json")
	if err := os.Remove(filesJSON); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filesJSON, 0755); err != nil {
		t.Fatal(err)
	}

	code, resp := upload(t, s, nil, testFile{name: "a.txt", content: "a"}, testFile{name: "b.txt", content: "b"})
	if code != http.StatusInternalServerError || resp.Success {
		t.Errorf("status %d, %+v", code, resp)
	}
	if len(resp.Errors) != 2 || resp.Errors[0].Filename != "a.txt" || resp.Errors[0].Error != "Failed to store file" {
		t.Errorf("errors = %+v", resp.Errors)
	}
	entries, _ := os.ReadDir(s.uploadDir)
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			t.Errorf("orphaned upload %s left on disk", e.Name())
		}
	}
	if s.usedBytes != 0 {
		t.Errorf("failed uploads still count %d bytes against the storage cap", s.usedBytes)
	}
}

func TestUploadBodyTooLarge(t *testing.T) {
	t.Parallel()
	cfg := testConfig()
	cfg.MaxFileSize = 1 << 10
	cfg.MaxFilesPerRequest = 1
	s := newTestServer(t, cfg)

	code, resp := upload(t, s, nil, testFile{name: "big.bin", content: strings.Repeat("x", 2<<20)})
	if code != http.StatusRequestEntityTooLarge || resp.Success {
		t.Errorf("status %d, %+v", code, resp)
	}
}

func TestChibisafeUpload(t *testing.T) {
	t.Parallel()
	cfg := testConfig()
	cfg.APIKey = "key"
	cfg.MaxFileSize = 1 << 10
	s := newTestServer(t, cfg)

	type chibiResponse struct {
		StatusCode      int
		Name, UUID, URL string
		Error, Message  string
	}
	post := func(apiKey string, headers map[string]string, files ...testFile) (int, chibiResponse) {
		t.Helper()
		body, contentType := multipartBody(t, nil, files...)
		req := httptest.NewRequest(http.MethodPost, "/api/upload", body)
		req.Header.Set("Content-Type", contentType)
		if apiKey != "" {
			req.Header.Set("x-api-key", apiKey)
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		s.routes().ServeHTTP(rec, req)
		var resp chibiResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decoding response %q: %v", rec.Body.String(), err)
		}
		return rec.Code, resp
	}
	shot := testFile{field: "file[]", name: "shot.png", content: "png"}

	code, resp := post("key", nil, shot)
	if code != http.StatusOK || resp.Name != resp.UUID+".png" || resp.URL != "http://example.com/"+resp.Name {
		t.Fatalf("upload: status %d, %+v", code, resp)
	}
	dl := httptest.NewRecorder()
	s.routes().ServeHTTP(dl, httptest.NewRequest(http.MethodGet, "/"+resp.Name, nil))
	if dl.Code != http.StatusOK || dl.Body.String() != "png" {
		t.Errorf("download: status %d, body %q", dl.Code, dl.Body.String())
	}

	failures := []struct {
		name    string
		apiKey  string
		headers map[string]string
		files   []testFile
		status  int
	}{
		{"wrong key", "nope", nil, []testFile{shot}, http.StatusUnauthorized},
		{"no key", "", nil, []testFile{shot}, http.StatusUnauthorized},
		{"chunked", "key", map[string]string{"chibi-uuid": "u", "chibi-chunk-number": "0", "chibi-chunks-total": "2"}, []testFile{shot}, http.StatusBadRequest},
		{"two files", "key", nil, []testFile{shot, shot}, http.StatusBadRequest},
		{"oversized", "key", nil, []testFile{{field: "file[]", name: "big.bin", content: strings.Repeat("x", 2<<10)}}, http.StatusRequestEntityTooLarge},
	}
	for _, tc := range failures {
		code, resp := post(tc.apiKey, tc.headers, tc.files...)
		if code != tc.status || resp.StatusCode != tc.status || resp.Error != http.StatusText(tc.status) || resp.Message == "" {
			t.Errorf("%s: status %d, %+v", tc.name, code, resp)
		}
	}
	if files := s.files.list(); len(files) != 1 {
		t.Errorf("rejected uploads stored records: %+v", files)
	}

	// Without API_KEY configured, x-api-key never authenticates.
	s.cfg.APIKey = ""
	if code, _ := post("", map[string]string{"x-api-key": ""}, shot); code != http.StatusUnauthorized {
		t.Errorf("empty configured key: status %d", code)
	}
}

func serve(s *Server, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	return rec
}

func authed(method, target string, body io.Reader) *http.Request {
	req := httptest.NewRequest(method, target, body)
	req.SetBasicAuth("admin", "secret")
	return req
}

func shortenURL(t *testing.T, s *Server, body map[string]any) map[string]any {
	t.Helper()
	b, _ := json.Marshal(body)
	rec := serve(s, authed(http.MethodPost, "/shorten", bytes.NewReader(b)))
	var resp map[string]any
	json.Unmarshal(rec.Body.Bytes(), &resp)
	if rec.Code != http.StatusOK {
		t.Fatalf("shorten: status %d, %s", rec.Code, rec.Body)
	}
	return resp
}

func TestURLExpiry(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())

	resp := shortenURL(t, s, map[string]any{"url": "https://example.com/", "custom_code": "forever"})
	if _, ok := resp["expires_at"]; ok {
		t.Errorf("links must be permanent by default: %v", resp)
	}
	resp = shortenURL(t, s, map[string]any{"url": "https://example.com/", "custom_code": "brief", "ttl_seconds": 3600})
	expires, err := time.Parse(time.RFC3339, fmt.Sprint(resp["expires_at"]))
	if err != nil || time.Until(expires) < 59*time.Minute || time.Until(expires) > time.Hour {
		t.Fatalf("expires_at = %v", resp["expires_at"])
	}
	if rec := serve(s, httptest.NewRequest(http.MethodGet, "/s/brief", nil)); rec.Code != http.StatusFound {
		t.Fatalf("redirect before expiry: status %d", rec.Code)
	}

	// Pull the expiry into the past; the timer removes the link.
	s.urls.update("brief", func(u *URLRecord) { u.ExpiresAt = time.Now().Add(-time.Second) })
	if rec := serve(s, httptest.NewRequest(http.MethodGet, "/s/brief", nil)); rec.Code != http.StatusNotFound {
		t.Errorf("redirect after expiry: status %d", rec.Code)
	}
	deadline := time.Now().Add(time.Second)
	for s.urls.has("brief") && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if s.urls.has("brief") {
		t.Error("expired link still stored")
	}

	// Both the permanent link and the removal survive a restart.
	s2, err := NewServer(s.uploadDir, s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !s2.urls.has("forever") || s2.urls.has("brief") {
		t.Errorf("after reload: %+v", s2.urls.list())
	}
}

func patchFile(s *Server, hash string, body string) *httptest.ResponseRecorder {
	return serve(s, authed(http.MethodPatch, "/api/files/"+hash, strings.NewReader(body)))
}

func TestChangeFileExpiry(t *testing.T) {
	t.Parallel()
	cfg := testConfig()
	cfg.MaxTTL = 2 * time.Hour
	s := newTestServer(t, cfg)

	upOne := func(ttl string) (string, string) {
		t.Helper()
		code, resp := upload(t, s, map[string]string{"ttl_seconds": ttl}, testFile{name: "a.txt", content: "a"})
		if code != http.StatusOK {
			t.Fatalf("upload: %d %+v", code, resp)
		}
		return resp.Files[0].Hash, resp.Files[0].Extension
	}

	timer := func(hash string) *time.Timer {
		s.files.mu.RLock()
		defer s.files.mu.RUnlock()
		return s.files.timers[hash]
	}

	// Extending replaces the original timer instead of racing it.
	extended, ext := upOne("60")
	original := timer(extended)
	if rec := patchFile(s, extended, `{"ttl_seconds": 999999}`); rec.Code != http.StatusOK {
		t.Fatalf("extend: status %d %s", rec.Code, rec.Body)
	}
	rec, _ := s.files.get(extended)
	if left := time.Until(rec.expiry()); left < 2*time.Hour-time.Minute || left > 2*time.Hour {
		t.Errorf("extension not capped at MAX_TTL: %v left", left)
	}
	// Stop reports whether the timer was still armed. It can't have fired
	// within its minute, so false means the extension stopped it.
	if original == nil || original.Stop() {
		t.Error("extension left the original timer armed")
	}
	if timer(extended) == original {
		t.Error("extension didn't schedule a new timer")
	}

	// Shortening schedules an earlier deletion. Expiry is kept in whole
	// seconds after upload and rounded down, so moving the upload time
	// back 950ms makes {"ttl_seconds": 1} expire within ~50ms of the
	// request instead of a full second later.
	shortened, _ := upOne("3600")
	s.files.update(shortened, func(f *FileRecord) { f.UploadTime = f.UploadTime.Add(-950 * time.Millisecond) })
	if rec := patchFile(s, shortened, `{"ttl_seconds": 1}`); rec.Code != http.StatusOK {
		t.Fatalf("shorten: status %d %s", rec.Code, rec.Body)
	}
	if rec, _ := s.files.get(shortened); time.Until(rec.expiry()) > time.Second {
		t.Fatalf("shortened file expires in %v", time.Until(rec.expiry()))
	}
	onDisk := func() bool {
		_, err := os.Stat(filepath.Join(s.uploadDir, shortened+ext))
		return !os.IsNotExist(err)
	}
	for deadline := time.Now().Add(5 * time.Second); (s.files.has(shortened) || onDisk()) && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	if s.files.has(shortened) {
		t.Error("shortened file not deleted")
	}
	if onDisk() {
		t.Error("shortened file still on disk")
	}
	if !s.files.has(extended) {
		t.Error("extended file deleted by its original timer")
	}

	if rec := patchFile(s, extended, `{"permanent": true}`); rec.Code != http.StatusOK {
		t.Errorf("permanent: status %d", rec.Code)
	}
	if rec, _ := s.files.get(extended); !rec.expiry().IsZero() {
		t.Errorf("permanent file still expires at %v", rec.expiry())
	}
	s.cfg.AllowPermanent = false
	for body, want := range map[string]int{`{"permanent": true}`: 400, `{}`: 400, `{"ttl_seconds": -5}`: 400, `nope`: 400} {
		if rec := patchFile(s, extended, body); rec.Code != want {
			t.Errorf("%s: status %d, want %d", body, rec.Code, want)
		}
	}
	if rec := patchFile(s, "missing", `{"ttl_seconds": 60}`); rec.Code != http.StatusNotFound {
		t.Errorf("unknown hash: status %d", rec.Code)
	}
}

func TestViewLimit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		fields   map[string]string
		maxViews int
	}{
		{"burn=true means one view", map[string]string{"burn": "true"}, 1},
		{"max_views=2", map[string]string{"max_views": "2"}, 2},
		{"max_views wins over burn", map[string]string{"burn": "true", "max_views": "3"}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newTestServer(t, testConfig())
			code, resp := upload(t, s, tc.fields, testFile{name: "secret.png", content: "png"})
			if code != http.StatusOK {
				t.Fatalf("upload: %d %+v", code, resp)
			}
			hash := resp.Files[0].Hash
			path := "/" + hash + resp.Files[0].Extension
			open := func() *httptest.ResponseRecorder {
				req := httptest.NewRequest(http.MethodPost, path, nil)
				// A view serves the whole file, not one chunk of it.
				req.Header.Set("Range", "bytes=0-0")
				return serve(s, req)
			}
			confirm := func(left int) {
				t.Helper()
				// GET (link previews, prefetchers) only shows a confirmation page.
				for range 2 {
					rec := serve(s, httptest.NewRequest(http.MethodGet, path, nil))
					body := rec.Body.String()
					if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") || !strings.Contains(body, `<form method="post"`) {
						t.Fatalf("GET: status %d %q", rec.Code, body)
					}
					if left > 1 && !strings.Contains(body, fmt.Sprintf("%d more times", left)) {
						t.Errorf("confirmation doesn't say %d views are left: %s", left, body)
					}
				}
				if rec, _ := s.files.get(hash); rec.Views != tc.maxViews-left {
					t.Errorf("GETs used views: %d used, want %d", rec.Views, tc.maxViews-left)
				}
			}

			// Every view but the last serves the file and keeps it.
			for used := range tc.maxViews - 1 {
				confirm(tc.maxViews - used)
				if rec := open(); rec.Code != http.StatusOK || rec.Body.String() != "png" || rec.Header().Get("Cache-Control") != "no-store" {
					t.Fatalf("view %d: status %d %q %v", used+1, rec.Code, rec.Body, rec.Header())
				}
			}
			confirm(1)

			// Concurrent opens serve the last view exactly once, then it's gone.
			var wg sync.WaitGroup
			var mu sync.Mutex
			served := 0
			for range 8 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					rec := open()
					if rec.Code == http.StatusOK {
						mu.Lock()
						served++
						mu.Unlock()
						if rec.Body.String() != "png" {
							t.Errorf("served body %q", rec.Body)
						}
					} else if rec.Code != http.StatusNotFound {
						t.Errorf("POST: status %d", rec.Code)
					}
				}()
			}
			wg.Wait()
			if served != 1 {
				t.Errorf("last view served %d times", served)
			}
			if s.files.has(hash) {
				t.Error("record kept after the last view")
			}
			if _, err := os.Stat(filepath.Join(s.uploadDir, path)); !os.IsNotExist(err) {
				t.Errorf("file kept on disk: %v", err)
			}
			if s.usedBytes != 0 {
				t.Errorf("deleted file still counts %d bytes", s.usedBytes)
			}
		})
	}
}

func TestInvalidMaxViews(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	for _, v := range []string{"0", "-1", "1001", "two", "1.5"} {
		code, resp := upload(t, s, map[string]string{"max_views": v}, testFile{name: "a.txt", content: "a"})
		if code != http.StatusBadRequest || resp.Success {
			t.Errorf("max_views=%s: status %d %+v", v, code, resp)
		}
	}
	if code, resp := upload(t, s, map[string]string{"max_views": "1000"}, testFile{name: "a.txt", content: "a"}); code != http.StatusOK {
		t.Errorf("max_views=1000: status %d %+v", code, resp)
	}
}

// Records from before view limits keep burning after reading.
func TestLegacyBurnMigration(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	filePath := filepath.Join(s.uploadDir, "old.png")
	if err := os.WriteFile(filePath, []byte("png"), 0644); err != nil {
		t.Fatal(err)
	}
	filesJSON := filepath.Join(s.uploadDir, "files.json")
	legacy := fmt.Sprintf(`[{"hash": "old", "filename": "old.png", "upload_time": %q, "file_path": %q, "permanent": true, "burn": true}]`,
		time.Now().Format(time.RFC3339), filePath)
	if err := os.WriteFile(filesJSON, []byte(legacy), 0644); err != nil {
		t.Fatal(err)
	}

	s2, err := NewServer(s.uploadDir, s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	rec, ok := s2.files.get("old")
	if !ok || rec.MaxViews != 1 || rec.LegacyBurn || rec.Size != 3 {
		t.Fatalf("migrated record %+v", rec)
	}
	saved, _ := os.ReadFile(filesJSON)
	if strings.Contains(string(saved), `"burn"`) || !strings.Contains(string(saved), `"max_views": 1`) {
		t.Errorf("files.json not migrated:\n%s", saved)
	}
	if got := serve(s2, httptest.NewRequest(http.MethodGet, "/old.png", nil)); !strings.Contains(got.Body.String(), `<form method="post"`) {
		t.Errorf("GET: status %d %q", got.Code, got.Body)
	}
	if got := serve(s2, httptest.NewRequest(http.MethodPost, "/old.png", nil)); got.Body.String() != "png" {
		t.Errorf("POST: status %d %q", got.Code, got.Body)
	}
	if s2.files.has("old") {
		t.Error("migrated burn file kept after viewing")
	}
}

func fileViews(s *Server, hash string) int {
	rec, _ := s.files.get(hash)
	return rec.Views
}

func TestViewCounting(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	_, up := upload(t, s, nil, testFile{name: "a.txt", content: "hello"})
	hash := up.Files[0].Hash
	_, paste := createPaste(t, s, url.Values{"content": {"hi"}})
	pasteHash := fmt.Sprint(paste["hash"])

	withRange := func(r *http.Request, rng string) *http.Request {
		r.Header.Set("Range", rng)
		return r
	}
	steps := []struct {
		name    string
		req     *http.Request
		hash    string
		counted bool
	}{
		{"GET", httptest.NewRequest(http.MethodGet, "/"+hash+".txt", nil), hash, true},
		{"HEAD", httptest.NewRequest(http.MethodHead, "/"+hash+".txt", nil), hash, false},
		{"owner GET", authed(http.MethodGet, "/"+hash+".txt", nil), hash, false},
		{"later range", withRange(httptest.NewRequest(http.MethodGet, "/"+hash+".txt", nil), "bytes=2-"), hash, false},
		{"first range", withRange(httptest.NewRequest(http.MethodGet, "/"+hash+".txt", nil), "bytes=0-1"), hash, true},
		{"paste page", httptest.NewRequest(http.MethodGet, "/p/"+pasteHash, nil), pasteHash, true},
		{"owner paste page", authed(http.MethodGet, "/p/"+pasteHash, nil), pasteHash, false},
	}
	for _, step := range steps {
		before := fileViews(s, step.hash)
		if rec := serve(s, step.req); rec.Code != http.StatusOK && rec.Code != http.StatusPartialContent {
			t.Fatalf("%s: status %d", step.name, rec.Code)
		}
		if counted := fileViews(s, step.hash) > before; counted != step.counted {
			t.Errorf("%s: counted %v, want %v", step.name, counted, step.counted)
		}
	}

	var list struct{ Files []map[string]any }
	json.Unmarshal(serve(s, authed(http.MethodGet, "/api/files", nil)).Body.Bytes(), &list)
	for _, f := range list.Files {
		if f["hash"] != hash {
			continue
		}
		if f["views"] != 2.0 || f["size"] != 5.0 || f["max_views"] != 0.0 || f["encrypted"] != false {
			t.Errorf("/api/files entry %v", f)
		}
		if _, ok := f["burn"]; ok {
			t.Errorf("/api/files still reports burn: %v", f)
		}
	}

	// Counts survive a graceful restart.
	s.Close()
	s2, err := NewServer(s.uploadDir, s.cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s2.Close)
	if got := fileViews(s2, hash); got != 2 {
		t.Errorf("views after reload = %d, want 2", got)
	}
}

func TestClickCounting(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	shortenURL(t, s, map[string]any{"url": "https://example.com/", "custom_code": "busy"})
	shortenURL(t, s, map[string]any{"url": "https://example.com/", "custom_code": "quiet"})
	for _, req := range []*http.Request{
		httptest.NewRequest(http.MethodGet, "/s/busy", nil),
		httptest.NewRequest(http.MethodGet, "/s/busy", nil),
		httptest.NewRequest(http.MethodHead, "/s/busy", nil),
		authed(http.MethodGet, "/s/busy", nil),
	} {
		if rec := serve(s, req); rec.Code != http.StatusFound {
			t.Fatalf("%s %s: status %d", req.Method, req.URL, rec.Code)
		}
	}
	var list struct{ URLs []map[string]any }
	json.Unmarshal(serve(s, authed(http.MethodGet, "/api/urls", nil)).Body.Bytes(), &list)
	clicks := map[any]any{}
	for _, u := range list.URLs {
		clicks[u["short_code"]] = u["clicks"]
	}
	if clicks["busy"] != 2.0 || clicks["quiet"] != 0.0 {
		t.Errorf("clicks = %v, want busy 2 and quiet 0", clicks)
	}
}

func TestStorageLimit(t *testing.T) {
	t.Parallel()
	cfg := testConfig()
	cfg.MaxStorage = 10
	s := newTestServer(t, cfg)
	six := testFile{name: "a.txt", content: "123456"}

	code, first := upload(t, s, nil, six)
	if code != http.StatusOK {
		t.Fatalf("first upload: %d %+v", code, first)
	}
	code, resp := upload(t, s, nil, six)
	if code != http.StatusInsufficientStorage || len(resp.Errors) != 1 || resp.Errors[0].Error != "Storage is full" {
		t.Errorf("upload over the cap: status %d %+v", code, resp)
	}
	if code, resp := createPaste(t, s, url.Values{"content": {"12345"}}); code != http.StatusInsufficientStorage || resp["error"] != "Storage is full" {
		t.Errorf("paste over the cap: status %d %v", code, resp)
	}

	// A restart counts the files already stored.
	s2, err := NewServer(s.uploadDir, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if code, resp := upload(t, s2, nil, six); code != http.StatusInsufficientStorage {
		t.Errorf("after reload: status %d %+v", code, resp)
	}

	// Deleting frees the space.
	if rec := serve(s, authed(http.MethodDelete, "/api/files/"+first.Files[0].Hash, nil)); rec.Code != http.StatusOK {
		t.Fatalf("delete: status %d", rec.Code)
	}
	if code, resp := upload(t, s, nil, six); code != http.StatusOK {
		t.Errorf("upload after delete: status %d %+v", code, resp)
	}
}

// Uploads running at once can't overshoot the cap together.
func TestStorageLimitConcurrent(t *testing.T) {
	t.Parallel()
	cfg := testConfig()
	cfg.MaxStorage = 10
	s := newTestServer(t, cfg)
	var wg sync.WaitGroup
	for range 10 {
		body, contentType := multipartBody(t, nil, testFile{name: "a.txt", content: "123"})
		req := authed(http.MethodPost, "/upload", body)
		req.Header.Set("Content-Type", contentType)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if rec := serve(s, req); rec.Code != http.StatusOK && rec.Code != http.StatusInsufficientStorage {
				t.Errorf("status %d %s", rec.Code, rec.Body)
			}
		}()
	}
	wg.Wait()
	if files := s.files.list(); len(files) != 3 {
		t.Errorf("stored %d 3-byte files under a 10-byte cap", len(files))
	}
}

func getStats(t *testing.T, s *Server) map[string]any {
	t.Helper()
	rec := serve(s, authed(http.MethodGet, "/api/stats", nil))
	var stats map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("stats: status %d %q", rec.Code, rec.Body)
	}
	return stats
}

func TestStats(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	if rec := serve(s, httptest.NewRequest(http.MethodGet, "/api/stats", nil)); rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated: status %d", rec.Code)
	}
	empty := getStats(t, s)
	if empty["files"] != 0.0 || empty["bytes_used"] != 0.0 || empty["max_storage_bytes"] != nil || empty["next_expiry"] != nil {
		t.Errorf("empty server: %v", empty)
	}

	s.cfg.MaxStorage = 1 << 20
	upload(t, s, nil, testFile{name: "a.txt", content: "abc"}, testFile{name: "b.txt", content: "defg"})
	createPaste(t, s, url.Values{"content": {"hello"}, "permanent": {"true"}})
	shortenURL(t, s, map[string]any{"url": "https://example.com/", "custom_code": "forever"})
	brief := shortenURL(t, s, map[string]any{"url": "https://example.com/", "custom_code": "brief", "ttl_seconds": 60})

	stats := getStats(t, s)
	if stats["files"] != 2.0 || stats["pastes"] != 1.0 || stats["urls"] != 2.0 || stats["bytes_used"] != 12.0 || stats["max_storage_bytes"] != float64(1<<20) {
		t.Errorf("stats %v", stats)
	}
	next, err1 := time.Parse(time.RFC3339, fmt.Sprint(stats["next_expiry"]))
	want, err2 := time.Parse(time.RFC3339, fmt.Sprint(brief["expires_at"]))
	if err1 != nil || err2 != nil || !next.Equal(want) {
		t.Errorf("next_expiry = %v, want the link's %v", stats["next_expiry"], brief["expires_at"])
	}
}

func TestDeletionURL(t *testing.T) {
	t.Parallel()
	cfg := testConfig()
	cfg.APIKey = "key"
	s := newTestServer(t, cfg)
	body, contentType := multipartBody(t, nil, testFile{field: "file[]", name: "shot.png", content: "png"})
	req := httptest.NewRequest(http.MethodPost, "/api/upload", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("x-api-key", "key")
	var resp struct {
		UUID        string
		DeletionURL string `json:"deletion_url"`
	}
	json.Unmarshal(serve(s, req).Body.Bytes(), &resp)
	u, err := url.Parse(resp.DeletionURL)
	if err != nil || u.Path != "/d/"+resp.UUID || u.Query().Get("token") == "" {
		t.Fatalf("deletion_url = %q", resp.DeletionURL)
	}
	token := u.Query().Get("token")

	post := func(token string) int {
		req := httptest.NewRequest(http.MethodPost, u.Path, strings.NewReader(url.Values{"token": {token}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return serve(s, req).Code
	}
	if code := post(token + "x"); code != http.StatusNotFound || !s.files.has(resp.UUID) {
		t.Errorf("wrong token: status %d", code)
	}
	if rec := serve(s, httptest.NewRequest(http.MethodGet, resp.DeletionURL, nil)); rec.Code != http.StatusOK || !s.files.has(resp.UUID) {
		t.Errorf("GET must only confirm: status %d, stored %v", rec.Code, s.files.has(resp.UUID))
	}
	if code := post(token); code != http.StatusOK || s.files.has(resp.UUID) {
		t.Errorf("delete: status %d, stored %v", code, s.files.has(resp.UUID))
	}
	if code := post(token); code != http.StatusNotFound {
		t.Errorf("second delete: status %d", code)
	}
}

func createPaste(t *testing.T, s *Server, form url.Values) (int, map[string]any) {
	t.Helper()
	req := authed(http.MethodPost, "/paste", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := serve(s, req)
	var resp map[string]any
	json.Unmarshal(rec.Body.Bytes(), &resp)
	return rec.Code, resp
}

func TestPaste(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	content := "<script>alert(1)</script>\nline two\n"
	code, resp := createPaste(t, s, url.Values{"content": {content}, "filename": {"../evil/main.go"}})
	if code != http.StatusOK || resp["filename"] != "main.go" {
		t.Fatalf("create: %d %v", code, resp)
	}
	view, _ := url.Parse(fmt.Sprint(resp["url"]))
	raw, _ := url.Parse(fmt.Sprint(resp["raw_url"]))
	if !strings.HasSuffix(raw.Path, ".go") {
		t.Errorf("raw_url %q", raw)
	}

	rec := serve(s, httptest.NewRequest(http.MethodGet, view.Path, nil))
	page := rec.Body.String()
	if rec.Code != http.StatusOK || strings.Contains(page, "<script>alert") || !strings.Contains(page, "&lt;script&gt;alert(1)") || !strings.Contains(page, `"fromName":"go"`) {
		t.Errorf("view: status %d\n%s", rec.Code, page)
	}
	if !strings.Contains(page, `"lines":2`) {
		t.Error("page should count exactly two lines")
	}

	// Raw pastes render as text whatever their extension.
	rec = serve(s, httptest.NewRequest(http.MethodGet, raw.Path, nil))
	if rec.Body.String() != content || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" || !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "inline") {
		t.Errorf("raw: %q %v", rec.Body, rec.Header())
	}
	// Uploaded files aren't pastes.
	_, up := upload(t, s, nil, testFile{name: "a.txt", content: "a"})
	if rec := serve(s, httptest.NewRequest(http.MethodGet, "/p/"+up.Files[0].Hash, nil)); rec.Code != http.StatusNotFound {
		t.Errorf("upload via /p/: status %d", rec.Code)
	}

	for name, form := range map[string]url.Values{
		"empty":    {"content": {""}},
		"not utf8": {"content": {"\xff\xfe"}},
	} {
		if code, _ := createPaste(t, s, form); code != http.StatusBadRequest {
			t.Errorf("%s: status %d", name, code)
		}
	}
	if _, resp := createPaste(t, s, url.Values{"content": {"x"}}); resp["filename"] != "paste.txt" {
		t.Errorf("default filename %v", resp["filename"])
	}

	// A paste with two views renders on POST only, twice.
	const secret = "s3cret-paste-body"
	_, resp = createPaste(t, s, url.Values{"content": {secret}, "max_views": {"2"}})
	hash := fmt.Sprint(resp["hash"])
	if rec := serve(s, httptest.NewRequest(http.MethodGet, "/p/"+hash, nil)); strings.Contains(rec.Body.String(), secret) {
		t.Error("GET revealed a view-limited paste")
	}
	for view := 1; view <= 2; view++ {
		rec := serve(s, httptest.NewRequest(http.MethodPost, "/p/"+hash, nil))
		if !strings.Contains(rec.Body.String(), secret) || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("view %d: %d %s", view, rec.Code, rec.Body)
		}
		if kept := s.files.has(hash); kept != (view < 2) {
			t.Errorf("after view %d: stored %v", view, kept)
		}
	}
	if rec := serve(s, httptest.NewRequest(http.MethodPost, "/p/"+hash, nil)); rec.Code != http.StatusNotFound {
		t.Errorf("third view: status %d", rec.Code)
	}
}

func sendPaste(s *Server, method, target, body string, header map[string]string) *httptest.ResponseRecorder {
	req := authed(method, target, strings.NewReader(body))
	for k, v := range header {
		req.Header.Set(k, v)
	}
	return serve(s, req)
}

// CLI clients send the paste as the request body.
func TestRawPaste(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	viewURL := regexp.MustCompile(`^http://example\.com/p/([a-z2-7]+)\n$`)
	stored := func(t *testing.T, rec *httptest.ResponseRecorder) FileRecord {
		t.Helper()
		m := viewURL.FindStringSubmatch(rec.Body.String())
		if rec.Code != http.StatusOK || m == nil || rec.Header().Get("Content-Type") != "text/plain; charset=utf-8" {
			t.Fatalf("status %d, %v %q", rec.Code, rec.Header(), rec.Body)
		}
		if del := rec.Header().Get("X-Deletion-URL"); !strings.HasPrefix(del, "http://example.com/d/"+m[1]+"?token=") {
			t.Errorf("X-Deletion-URL %q", del)
		}
		f, ok := s.files.get(m[1])
		if !ok {
			t.Fatalf("paste %s not stored", m[1])
		}
		return f
	}

	t.Run("curl -T -", func(t *testing.T) {
		f := stored(t, sendPaste(s, http.MethodPut, "/paste", "hi\n", nil))
		data, _ := os.ReadFile(f.FilePath)
		if f.Filename != "paste.txt" || !f.Paste || string(data) != "hi\n" {
			t.Errorf("stored %+v %q", f, data)
		}
	})
	t.Run("filename in path, options in query", func(t *testing.T) {
		f := stored(t, sendPaste(s, http.MethodPut, "/paste/main.go?max_views=2&permanent=true", "package main\n", nil))
		if f.Filename != "main.go" || f.MaxViews != 2 || !f.Permanent {
			t.Errorf("stored %+v", f)
		}
		if f := stored(t, sendPaste(s, http.MethodPut, "/paste/", "x", nil)); f.Filename != "paste.txt" {
			t.Errorf("empty path name: %q", f.Filename)
		}
	})
	t.Run("POST without a form type", func(t *testing.T) {
		f := stored(t, sendPaste(s, http.MethodPost, "/paste?filename=notes.md", "# notes", map[string]string{"Content-Type": "text/markdown"}))
		if f.Filename != "notes.md" {
			t.Errorf("stored %+v", f)
		}
		stored(t, sendPaste(s, http.MethodPost, "/paste", "no content type", nil))
	})
	t.Run("JSON when accepted", func(t *testing.T) {
		rec := sendPaste(s, http.MethodPut, "/paste/x.py", "print(1)", map[string]string{"Accept": "application/json"})
		var resp map[string]any
		json.Unmarshal(rec.Body.Bytes(), &resp)
		if rec.Code != http.StatusOK || resp["success"] != true || resp["filename"] != "x.py" ||
			!strings.HasPrefix(fmt.Sprint(resp["url"]), "http://example.com/p/") || resp["raw_url"] == nil || resp["deletion_url"] == nil {
			t.Errorf("status %d %s", rec.Code, rec.Body)
		}
	})
	t.Run("errors", func(t *testing.T) {
		for _, tc := range []struct {
			target, body string
			status       int
		}{
			{"/paste", "", http.StatusBadRequest},
			{"/paste?max_views=0", "x", http.StatusBadRequest},
			{"/paste", "\xff", http.StatusBadRequest},
		} {
			rec := sendPaste(s, http.MethodPut, tc.target, tc.body, nil)
			if rec.Code != tc.status || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/plain") {
				t.Errorf("PUT %s %q: status %d %v", tc.target, tc.body, rec.Code, rec.Header())
			}
		}
		rec := sendPaste(s, http.MethodPut, "/paste", "", map[string]string{"Accept": "application/json"})
		var resp map[string]any
		if json.Unmarshal(rec.Body.Bytes(), &resp) != nil || resp["success"] != false {
			t.Errorf("JSON error: %s", rec.Body)
		}
		s.cfg.MaxFileSize = 8
		defer func() { s.cfg.MaxFileSize = defaultConfig().MaxFileSize }()
		if rec := sendPaste(s, http.MethodPut, "/paste", "123456789", nil); rec.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("oversized: status %d", rec.Code)
		}
	})
	t.Run("temporary credentials", func(t *testing.T) {
		var temp struct{ Username, Password string }
		json.Unmarshal(serve(s, authed(http.MethodPost, "/api/curl-credentials", nil)).Body.Bytes(), &temp)
		req := httptest.NewRequest(http.MethodPut, "/paste/a.go", strings.NewReader("package a"))
		req.SetBasicAuth(temp.Username, temp.Password)
		stored(t, serve(s, req))
	})
}

func TestEncryptedPaste(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	const ciphertext = "q83vEjRWeJC-_0123456789abcdefABCDEFxyz"
	code, resp := createPaste(t, s, url.Values{"content": {ciphertext}, "encrypted": {"true"}, "filename": {"secret.go"}})
	if code != http.StatusOK || resp["filename"] != "encrypted.txt" {
		t.Fatalf("create: %d %v", code, resp)
	}
	hash := fmt.Sprint(resp["hash"])
	raw, _ := url.Parse(fmt.Sprint(resp["raw_url"]))
	if rec, _ := s.files.get(hash); !rec.Encrypted || rec.Filename != "encrypted.txt" {
		t.Errorf("stored %+v", rec)
	}
	var list struct{ Files []map[string]any }
	json.Unmarshal(serve(s, authed(http.MethodGet, "/api/files", nil)).Body.Bytes(), &list)
	if len(list.Files) != 1 || list.Files[0]["encrypted"] != true {
		t.Errorf("/api/files %v", list.Files)
	}

	// The viewer page doesn't count; its script's fetch of the raw paste does.
	if rec := serve(s, httptest.NewRequest(http.MethodGet, "/p/"+hash, nil)); rec.Code != http.StatusOK {
		t.Errorf("page: status %d", rec.Code)
	}
	if got := fileViews(s, hash); got != 0 {
		t.Errorf("page counted as a view: %d", got)
	}
	if rec := serve(s, httptest.NewRequest(http.MethodGet, raw.Path, nil)); rec.Body.String() != ciphertext {
		t.Errorf("raw: %d %q", rec.Code, rec.Body)
	}
	if got := fileViews(s, hash); got != 1 {
		t.Errorf("raw fetch counted %d views, want 1", got)
	}

	// With a view limit the page uses none; POSTing the raw URL uses one.
	_, resp = createPaste(t, s, url.Values{"content": {ciphertext}, "encrypted": {"true"}, "max_views": {"1"}})
	hash = fmt.Sprint(resp["hash"])
	raw, _ = url.Parse(fmt.Sprint(resp["raw_url"]))
	for range 2 {
		if rec := serve(s, httptest.NewRequest(http.MethodGet, "/p/"+hash, nil)); rec.Code != http.StatusOK || !s.files.has(hash) {
			t.Fatalf("limited page: status %d, stored %v", rec.Code, s.files.has(hash))
		}
	}
	if rec := serve(s, httptest.NewRequest(http.MethodPost, raw.Path, nil)); rec.Body.String() != ciphertext || s.files.has(hash) {
		t.Errorf("limited raw POST: %d %q, stored %v", rec.Code, rec.Body, s.files.has(hash))
	}

	for _, content := range []string{"abc=", "a b", "abc\n", "a+b/c", "é"} {
		if code, resp := createPaste(t, s, url.Values{"content": {content}, "encrypted": {"true"}}); code != http.StatusBadRequest {
			t.Errorf("%q: status %d %v", content, code, resp)
		}
	}
}

func TestEnvConfig(t *testing.T) {
	t.Run("env only without .env file", func(t *testing.T) {
		t.Setenv("USERNAME", "envuser")
		t.Setenv("PASSWORD", "envpass")
		t.Setenv("PORT", "9090")
		t.Setenv("MAX_FILE_SIZE_MB", "42")

		cfg, err := loadConfig(filepath.Join(t.TempDir(), "missing.env"))
		if err != nil {
			t.Fatalf("loadConfig: %v", err)
		}
		if cfg.Username != "envuser" || cfg.Password != "envpass" || cfg.Port != ":9090" || cfg.MaxFileSize != 42<<20 {
			t.Errorf("unexpected config: %+v", cfg)
		}
	})

	t.Run("env overrides .env file", func(t *testing.T) {
		envPath := filepath.Join(t.TempDir(), ".env")
		if err := os.WriteFile(envPath, []byte("USERNAME=fileuser\nPASSWORD=filepass\nPORT=8080\n"), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PORT", "7070")

		cfg, err := loadConfig(envPath)
		if err != nil {
			t.Fatalf("loadConfig: %v", err)
		}
		if cfg.Username != "fileuser" || cfg.Port != ":7070" {
			t.Errorf("unexpected config: %+v", cfg)
		}
	})
}

func TestHealthz(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())

	if rec := serve(s, httptest.NewRequest(http.MethodGet, "/healthz", nil)); rec.Code != http.StatusOK || rec.Body.String() != "ok\n" {
		t.Errorf("GET /healthz: status %d, body %q", rec.Code, rec.Body.String())
	}
	if rec := serve(s, httptest.NewRequest(http.MethodHead, "/healthz", nil)); rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Errorf("HEAD /healthz: status %d, body %q", rec.Code, rec.Body.String())
	}
	if rec := serve(s, httptest.NewRequest(http.MethodPost, "/healthz", nil)); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /healthz: status %d, want 405", rec.Code)
	}
}

func TestIndexSecurityHeaders(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	rec := serve(s, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /: status %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", got)
	}
	if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q", got)
	}
}

func TestLoginRateLimit(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	badBody := `{"username":"admin","password":"wrong"}`

	for i := range loginRateLimitMax {
		req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(badBody))
		req.RemoteAddr = "203.0.113.10:12345"
		if rec := serve(s, req); rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: status %d, want 401", i+1, rec.Code)
		}
	}

	// Next attempt from the same IP is rate-limited.
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(badBody))
	req.RemoteAddr = "203.0.113.10:54321"
	rec := serve(s, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("rate-limited status = %d, want 429", rec.Code)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Errorf("missing Retry-After header")
	}

	// A different IP can still log in.
	goodReq := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(`{"username":"admin","password":"secret"}`))
	goodReq.RemoteAddr = "203.0.113.11:12345"
	if rec := serve(s, goodReq); rec.Code != http.StatusOK {
		t.Errorf("other IP login status = %d, want 200", rec.Code)
	}
}

func TestLogoutRequiresPost(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	if rec := serve(s, httptest.NewRequest(http.MethodGet, "/logout", nil)); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /logout: status %d, want 405", rec.Code)
	}
	if rec := serve(s, httptest.NewRequest(http.MethodPost, "/logout", nil)); rec.Code != http.StatusOK {
		t.Errorf("POST /logout: status %d, want 200", rec.Code)
	}
}

func TestViewLimitHeader(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	_, resp := createPaste(t, s, url.Values{"content": {"YWJjZGVmZ2hpamtsbW5vcHFyc3R1dnd4eXo"}, "encrypted": {"true"}, "max_views": {"2"}})
	raw, _ := url.Parse(fmt.Sprint(resp["raw_url"]))

	rec1 := serve(s, httptest.NewRequest(http.MethodPost, raw.Path, nil))
	if rec1.Code != http.StatusOK || rec1.Header().Get("X-Views-Left") != "1" {
		t.Errorf("first reveal: status %d, X-Views-Left=%q", rec1.Code, rec1.Header().Get("X-Views-Left"))
	}
	rec2 := serve(s, httptest.NewRequest(http.MethodPost, raw.Path, nil))
	if rec2.Code != http.StatusOK || rec2.Header().Get("X-Views-Left") != "0" {
		t.Errorf("second reveal: status %d, X-Views-Left=%q", rec2.Code, rec2.Header().Get("X-Views-Left"))
	}
}
