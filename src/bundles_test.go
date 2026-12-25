package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// asOwner sends a request with the owner's Basic Auth.
func asOwner(s *Server, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.SetBasicAuth("admin", "secret")
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, req)
	return rec
}

func anon(s *Server, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.routes().ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func uploadOne(t *testing.T, s *Server, name, content string, fields map[string]string) string {
	t.Helper()
	code, resp := upload(t, s, fields, testFile{name: name, content: content})
	if code != http.StatusOK {
		t.Fatalf("upload %s: status %d", name, code)
	}
	return resp.Files[0].Hash
}

func bundleBody(title string, hashes ...string) string {
	b, _ := json.Marshal(map[string]any{"title": title, "hashes": hashes})
	return string(b)
}

func makeBundle(t *testing.T, s *Server, title string, hashes ...string) string {
	t.Helper()
	rec := asOwner(s, http.MethodPost, "/api/bundles", bundleBody(title, hashes...))
	var resp struct {
		Success bool
		Bundle  struct {
			ID, URL   string
			FileCount int `json:"file_count"`
		}
	}
	json.Unmarshal(rec.Body.Bytes(), &resp)
	if rec.Code != http.StatusOK || !resp.Success || resp.Bundle.URL != "http://example.com/b/"+resp.Bundle.ID {
		t.Fatalf("create bundle: status %d, %s", rec.Code, rec.Body)
	}
	return resp.Bundle.ID
}

func views(t *testing.T, s *Server, hash string) int {
	t.Helper()
	rec, ok := s.files.get(hash)
	if !ok {
		t.Fatalf("file %s is gone", hash)
	}
	return rec.Views
}

func readZip(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]string)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		got[f.Name] = string(b)
	}
	return got
}

func TestBundleAPI(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	a, b := uploadOne(t, s, "a.txt", "aaa", nil), uploadOne(t, s, "b.txt", "bb", nil)
	id := makeBundle(t, s, " Trip ", a, b, a)
	if len(id) < defaultHashLength {
		t.Errorf("short bundle ID %q", id)
	}

	rec := asOwner(s, http.MethodGet, "/api/bundles", "")
	var list struct{ Bundles []bundleInfo }
	json.Unmarshal(rec.Body.Bytes(), &list)
	if len(list.Bundles) != 1 {
		t.Fatalf("list: %s", rec.Body)
	}
	if got := list.Bundles[0]; got.Title != "Trip" || got.URL != "/b/"+id || got.FileCount != 2 || got.Size != 5 || got.CreatedTime.IsZero() {
		t.Errorf("list entry %+v", got)
	}

	if rec := asOwner(s, http.MethodDelete, "/api/bundles/"+id, ""); rec.Code != http.StatusOK {
		t.Errorf("delete: status %d", rec.Code)
	}
	if rec := asOwner(s, http.MethodDelete, "/api/bundles/"+id, ""); rec.Code != http.StatusNotFound {
		t.Errorf("second delete: status %d", rec.Code)
	}
	if rec := anon(s, http.MethodGet, "/b/"+id); rec.Code != http.StatusNotFound {
		t.Errorf("deleted bundle page: status %d", rec.Code)
	}
	if !s.files.has(a) || !s.files.has(b) {
		t.Error("deleting the bundle deleted its files")
	}
	if rec := asOwner(s, http.MethodGet, "/api/bundles", ""); !strings.Contains(rec.Body.String(), `"bundles":[]`) {
		t.Errorf("empty list: %s", rec.Body)
	}
}

func TestBundleValidation(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	a := uploadOne(t, s, "a.txt", "a", nil)
	paste := asOwner(s, http.MethodPut, "/paste?encrypted=true", "AAAA")
	if paste.Code != http.StatusOK {
		t.Fatalf("paste: %d %s", paste.Code, paste.Body)
	}
	secret := strings.TrimSpace(paste.Body.String()[strings.LastIndex(paste.Body.String(), "/")+1:])
	many := make([]string, maxBundleFiles+1)
	for i := range many {
		many[i] = fmt.Sprint("h", i)
	}
	for name, c := range map[string]struct {
		body string
		want int
	}{
		"not JSON":        {"nope", 400},
		"no hashes":       {`{}`, 400},
		"too many":        {bundleBody("", many...), 400},
		"missing":         {bundleBody("", a, "missing"), 404},
		"encrypted paste": {bundleBody("", a, secret), 400},
		"long title":      {bundleBody(strings.Repeat("ä", maxBundleTitle+1), a), 400},
	} {
		if rec := asOwner(s, http.MethodPost, "/api/bundles", c.body); rec.Code != c.want {
			t.Errorf("%s: status %d, want %d", name, rec.Code, c.want)
		}
	}
	if n := len(s.bundles.list()); n != 0 {
		t.Errorf("%d bundles were stored", n)
	}
	for _, c := range []struct{ method, path string }{
		{http.MethodPut, "/api/bundles"}, {http.MethodGet, "/api/bundles/x"}, {http.MethodPost, "/b/x"}, {http.MethodPost, "/b/x/zip"},
	} {
		if rec := asOwner(s, c.method, c.path, ""); rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") == "" {
			t.Errorf("%s %s: status %d", c.method, c.path, rec.Code)
		}
	}
}

// Upload keys may bundle what they uploaded, and nothing else about
// bundles or other files.
func TestBundleAccess(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	_, up := createTestKey(t, s, `{"name":"up"}`)
	_, other := createTestKey(t, s, `{"name":"other"}`)
	_, full := createTestKey(t, s, `{"name":"full","scope":"full"}`)
	paste := func(token string) string {
		out := withKey(t, s, token, http.MethodPut, "/paste/a.txt", "hi").Body.String()
		return strings.TrimSpace(out[strings.LastIndex(out, "/")+1:])
	}
	mine, theirs, owners := paste(up), paste(other), uploadOne(t, s, "a.txt", "a", nil)

	for _, c := range []struct {
		name, token, method, path, body string
		want                            int
	}{
		{"anonymous create", "", "POST", "/api/bundles", bundleBody("", mine), 401},
		{"anonymous list", "", "GET", "/api/bundles", "", 401},
		{"own file", up, "POST", "/api/bundles", bundleBody("", mine), 200},
		{"other key's file", up, "POST", "/api/bundles", bundleBody("", mine, theirs), 404},
		{"owner's file", up, "POST", "/api/bundles", bundleBody("", owners), 404},
		{"list", up, "GET", "/api/bundles", "", 403},
		{"delete", up, "DELETE", "/api/bundles/x", "", 403},
		{"full key, any file", full, "POST", "/api/bundles", bundleBody("", mine, theirs, owners), 200},
		{"full key list", full, "GET", "/api/bundles", "", 200},
	} {
		if rec := withKey(t, s, c.token, c.method, c.path, c.body); rec.Code != c.want {
			t.Errorf("%s: status %d, want %d (%s)", c.name, rec.Code, c.want, rec.Body)
		}
	}
	// A foreign file and a missing one are answered alike.
	foreign := withKey(t, s, up, "POST", "/api/bundles", bundleBody("", owners)).Body.String()
	missing := withKey(t, s, up, "POST", "/api/bundles", bundleBody("", "nope")).Body.String()
	if strings.ReplaceAll(foreign, owners, "nope") != missing {
		t.Errorf("answers differ: %s / %s", foreign, missing)
	}
}

func TestBundlePage(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	img := uploadOne(t, s, "cat.png", "png", nil)
	evil := uploadOne(t, s, `<b>"x".svg`, "<svg/>", nil)
	once := uploadOne(t, s, "once.png", "png", map[string]string{"burn": "true"})
	enc := uploadOne(t, s, "encrypted.bin", "TCF1", nil)
	s.files.update(enc, func(f *FileRecord) { f.Encrypted = true })
	perm := uploadOne(t, s, "p.txt", "p", map[string]string{"permanent": "true"})
	s.files.update(perm, func(f *FileRecord) { f.Paste = true })
	id := makeBundle(t, s, "<script>alert(1)</script>", img, evil, once, enc, perm)

	rec := anon(s, http.MethodGet, "/b/"+id)
	page := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	for _, want := range []string{
		"&lt;script&gt;alert(1)", "&lt;b&gt;", "5 files", `href="/f/` + img, `href="/p/` + perm, `href="/f/` + once,
		`src="/b/` + id + "/thumb/" + img + `"`, "1 view left", "Never expires", "Expires in 2 hours",
		"1 view-limited file and 1 encrypted file", "Download all (3 files)", `href="/b/` + id + `/zip"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	if n := strings.Count(page, `<img src="/b/`); n != 1 {
		t.Errorf("%d thumbnails, want 1", n)
	}
	if strings.Contains(page, "<b>") || strings.Contains(page, "<script>alert") {
		t.Error("unescaped name or title")
	}
	h := rec.Header()
	csp := h.Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "script-src 'self';", "frame-ancestors 'none'", "form-action 'self'", "base-uri 'none'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP %q lacks %q", csp, want)
		}
	}
	if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "no-referrer" || h.Get("Cache-Control") != "no-store" {
		t.Errorf("headers %v", h)
	}

	// Thumbnails: only for the plain image, only through its own bundle.
	other := makeBundle(t, s, "", evil)
	for path, want := range map[string]int{
		"/b/" + id + "/thumb/" + img:     200,
		"/b/" + id + "/thumb/" + evil:    404,
		"/b/" + id + "/thumb/" + once:    404,
		"/b/" + id + "/thumb/" + enc:     404,
		"/b/" + id + "/thumb/" + perm:    404,
		"/b/" + other + "/thumb/" + img:  404,
		"/b/missing/thumb/" + img:        404,
		"/b/" + id + "/thumb/nosuchfile": 404,
	} {
		rec := anon(s, http.MethodGet, path)
		if rec.Code != want {
			t.Errorf("GET %s: status %d, want %d", path, rec.Code, want)
		}
		if want == 200 && (rec.Body.String() != "png" || rec.Header().Get("Content-Type") != "image/png" ||
			rec.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" || rec.Header().Get("Content-Security-Policy") != downloadCSP) {
			t.Errorf("thumbnail: %q %v", rec.Body, rec.Header())
		}
	}
	for _, hash := range []string{img, evil, once, enc, perm} {
		if n := views(t, s, hash); n != 0 {
			t.Errorf("%s has %d views after browsing the gallery", hash, n)
		}
	}
}

func TestBundleZip(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	big := strings.Repeat("compress me ", 10000)
	a := uploadOne(t, s, "a.txt", big, nil)
	b := uploadOne(t, s, "A.TXT", "second", nil)
	png := uploadOne(t, s, "x.png", "png", nil)
	evil := uploadOne(t, s, "x.txt", "evil", nil)
	s.files.update(evil, func(f *FileRecord) { f.Filename = `..\..\../../etc/pass:wd` })
	once := uploadOne(t, s, "once.txt", "once", map[string]string{"max_views": "2"})
	enc := uploadOne(t, s, "encrypted.bin", "TCF1", nil)
	s.files.update(enc, func(f *FileRecord) { f.Encrypted = true })
	id := makeBundle(t, s, "Trip/../Söul", a, b, png, evil, once, enc)

	if rec := anon(s, http.MethodHead, "/b/"+id+"/zip"); rec.Code != http.StatusOK || rec.Body.Len() != 0 || views(t, s, a) != 0 {
		t.Errorf("HEAD: status %d, %d bytes, %d views", rec.Code, rec.Body.Len(), views(t, s, a))
	}
	rec := anon(s, http.MethodGet, "/b/"+id+"/zip")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/zip" ||
		!strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment; filename") || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("status %d, headers %v", rec.Code, rec.Header())
	}
	if rec.Body.Len() > len(big)/2 {
		t.Errorf("text was not compressed: %d bytes", rec.Body.Len())
	}
	got := readZip(t, rec.Body.Bytes())
	want := map[string]string{"a.txt": big, "A (2).TXT": "second", "x.png": "png", "pass_wd": "evil"}
	if len(got) != len(want) {
		t.Errorf("%d entries, want %d", len(got), len(want))
	}
	for name, content := range want {
		if got[name] != content {
			t.Errorf("entry %q is missing or wrong", name)
		}
	}
	for hash, want := range map[string]int{a: 1, b: 1, png: 1, evil: 1, once: 0, enc: 0} {
		if n := views(t, s, hash); n != want {
			t.Errorf("%s has %d views, want %d", hash, n, want)
		}
	}
	asOwner(s, http.MethodGet, "/b/"+id+"/zip", "")
	if n := views(t, s, a); n != 1 {
		t.Errorf("owner's download counted: %d views", n)
	}

	// Nothing to zip: no button, and the route has nothing either.
	id = makeBundle(t, s, "", once, enc)
	if page := anon(s, http.MethodGet, "/b/"+id).Body.String(); strings.Contains(page, "/zip") || !strings.Contains(page, "individually") {
		t.Error("page offers a zip or lacks the note")
	}
	if rec := anon(s, http.MethodGet, "/b/"+id+"/zip"); rec.Code != http.StatusNotFound {
		t.Errorf("empty zip: status %d", rec.Code)
	}
}

// failingWriter breaks after n bytes, like a client that went away.
type failingWriter struct {
	*httptest.ResponseRecorder
	n int
}

func (f *failingWriter) Write(p []byte) (int, error) {
	if f.n -= len(p); f.n < 0 {
		return 0, io.ErrClosedPipe
	}
	return f.ResponseRecorder.Write(p)
}

// A zip that can't be finished must abort the response, not end it cleanly.
func TestBundleZipAborts(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	id := makeBundle(t, s, "", uploadOne(t, s, "a.png", strings.Repeat("x", 1<<20), nil))
	defer func() {
		if got := recover(); got != http.ErrAbortHandler {
			t.Errorf("recovered %v", got)
		}
	}()
	s.routes().ServeHTTP(&failingWriter{httptest.NewRecorder(), 1000}, httptest.NewRequest(http.MethodGet, "/b/"+id+"/zip", nil))
}

func TestZipEntryName(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"a.txt":              "a.txt",
		"../../etc/passwd":   "passwd",
		`C:\Windows\win.ini`: "win.ini",
		"/abs":               "abs",
		"..":                 "file",
		".":                  "file",
		"":                   "file",
		"dir/":               "file",
		"a\x00b\n.txt":       "ab.txt",
		"C:evil":             "C_evil",
		"nul.txt":            "_nul.txt",
		"com1":               "_com1",
		"community.txt":      "community.txt",
		".bashrc":            ".bashrc",
		"dots...":            "dots",
		"gpj\u202etxt.exe":   "gpjtxt.exe",
		"bad\xff.txt":        "bad_.txt",
		"日本語.txt":            "日本語.txt",
	} {
		if got := zipEntryName(in); got != want {
			t.Errorf("zipEntryName(%q) = %q, want %q", in, got, want)
		}
	}
	long := zipEntryName(strings.Repeat("日", 100) + ".jpeg")
	if len(long) > maxZipName || !strings.HasSuffix(long, "日.jpeg") {
		t.Errorf("long name became %q", long)
	}
	used := make(map[string]bool)
	var got []string
	for _, n := range []string{"a.txt", "a (2).txt", "A.txt", "a.txt", ".env", ".env"} {
		got = append(got, uniqueName(n, used))
	}
	if want := []string{"a.txt", "a (2).txt", "A (3).txt", "a (4).txt", ".env", ".env (2)"}; !slices.Equal(got, want) {
		t.Errorf("uniqueName: %q, want %q", got, want)
	}
}

// Every way a file can go away takes it out of its bundles, and the last
// one takes the bundle along.
func TestBundleCleanup(t *testing.T) {
	t.Parallel()
	remove := map[string]func(t *testing.T, s *Server, hash string){
		"API delete": func(t *testing.T, s *Server, hash string) {
			asOwner(s, http.MethodDelete, "/api/files/"+hash, "")
		},
		"deletion URL": func(t *testing.T, s *Server, hash string) {
			s.files.update(hash, func(f *FileRecord) { f.DeleteTokenHash = tokenHash("tok") })
			anon(s, http.MethodPost, "/d/"+hash+"?token=tok")
		},
		"view limit": func(t *testing.T, s *Server, hash string) {
			s.files.update(hash, func(f *FileRecord) { f.MaxViews = 1 })
			anon(s, http.MethodPost, "/"+hash+".txt")
		},
		"expiry": func(t *testing.T, s *Server, hash string) {
			s.files.update(hash, func(f *FileRecord) { f.UploadTime = time.Now().Add(-24 * time.Hour) })
		},
		"gone from disk": func(t *testing.T, s *Server, hash string) {
			rec, _ := s.files.get(hash)
			os.Remove(rec.FilePath)
			anon(s, http.MethodGet, "/"+hash+".txt")
		},
	}
	for name, fn := range remove {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newTestServer(t, testConfig())
			a, b := uploadOne(t, s, "a.txt", "a", nil), uploadOne(t, s, "b.txt", "b", nil)
			both, single := makeBundle(t, s, "", a, b), makeBundle(t, s, "", a)
			waitFor := func(what string, ok func() bool) {
				t.Helper()
				for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatalf("timed out: %s", what)
					}
				}
			}
			fn(t, s, a)
			waitFor("the single-file bundle to go", func() bool { return !s.bundles.has(single) })
			waitFor("the file to leave the other bundle", func() bool {
				rec, _ := s.bundles.get(both)
				return slices.Equal(rec.Hashes, []string{b})
			})
			fn(t, s, b)
			waitFor("the other bundle to go", func() bool { return !s.bundles.has(both) })
		})
	}
}

func TestBundlePersistence(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	open := func() *Server {
		s, err := NewServer(dir, testConfig())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(s.Close)
		return s
	}
	s := open()
	keep := uploadOne(t, s, "keep.txt", "k", nil)
	lost := uploadOne(t, s, "lost.txt", "l", nil)
	old := uploadOne(t, s, "old.txt", "o", nil)
	mixed, onlyLost, onlyOld := makeBundle(t, s, "Mixed", keep, lost, old), makeBundle(t, s, "", lost), makeBundle(t, s, "", old)
	lostRec, _ := s.files.get(lost)
	s.Close()

	// One file vanishes and one expires while the server is down.
	os.Remove(lostRec.FilePath)
	path := filepath.Join(dir, "files.json")
	data, _ := os.ReadFile(path)
	var recs []FileRecord
	json.Unmarshal(data, &recs)
	for i := range recs {
		if recs[i].Hash == old {
			recs[i].UploadTime = time.Now().Add(-24 * time.Hour)
		}
	}
	data, _ = json.Marshal(recs)
	os.WriteFile(path, data, 0644)

	s = open()
	if s.bundles.has(onlyLost) {
		t.Error("bundle of a missing file was loaded")
	}
	for deadline := time.Now().Add(5 * time.Second); s.bundles.has(onlyOld); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("bundle of an expired file was kept")
		}
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		rec, _ := s.bundles.get(mixed)
		if rec.Title == "Mixed" && slices.Equal(rec.Hashes, []string{keep}) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("mixed bundle: %+v", rec)
		}
	}
}

// Creating bundles, viewing them and removing their files at once must
// neither deadlock nor leave a bundle without files behind.
func TestBundleConcurrency(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	var hashes []string
	for i := range 12 {
		hashes = append(hashes, uploadOne(t, s, fmt.Sprintf("%d.txt", i), "x", nil))
	}
	first := makeBundle(t, s, "", hashes...)
	var wg sync.WaitGroup
	for i, h := range hashes {
		wg.Add(3)
		go func() {
			defer wg.Done()
			asOwner(s, http.MethodPost, "/api/bundles", bundleBody("", h, hashes[(i+1)%len(hashes)]))
		}()
		go func() { defer wg.Done(); asOwner(s, http.MethodDelete, "/api/files/"+h, "") }()
		go func() {
			defer wg.Done()
			anon(s, http.MethodGet, "/b/"+first)
			anon(s, http.MethodGet, "/b/"+first+"/zip")
			asOwner(s, http.MethodGet, "/api/bundles", "")
		}()
	}
	wg.Wait()
	if left := s.bundles.list(); len(left) != 0 {
		t.Errorf("bundles left without files: %+v", left)
	}
}
