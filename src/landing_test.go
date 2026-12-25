package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

func get(s *Server, target string) *httptest.ResponseRecorder {
	return serve(s, httptest.NewRequest(http.MethodGet, target, nil))
}

// uploadOne uploads one file and returns its entry from the response.
func uploadLandingFile(t *testing.T, s *Server, fields map[string]string, f testFile) map[string]any {
	t.Helper()
	body, contentType := multipartBody(t, fields, f)
	req := authed(http.MethodPost, "/upload", body)
	req.Header.Set("Content-Type", contentType)
	rec := serve(s, req)
	var resp struct{ Files []map[string]any }
	json.Unmarshal(rec.Body.Bytes(), &resp)
	if rec.Code != http.StatusOK || len(resp.Files) != 1 {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	return resp.Files[0]
}

func TestLandingPage(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	limited := map[string]string{"max_views": "3"}
	for _, tc := range []struct {
		name, content string
		fields        map[string]string
		want, not     []string
	}{
		{"shot.png", "png", nil,
			[]string{`<img src="/HASH.png" alt="shot.png">`, `property="og:image" content="http://example.com/HASH.png"`, `twitter:card`, "PNG image", `href="/HASH.png?dl=1"`, "expires in 3h"},
			[]string{"views left", "filecrypt.js"}},
		{"clip.mp4", "mp4", nil, []string{`<video src="/HASH.mp4"`}, []string{"og:"}},
		{"song.mp3", "mp3", nil, []string{`<audio src="/HASH.mp3"`}, []string{"og:"}},
		{"notes.txt", "hi", nil, []string{`id="text"`}, []string{"og:"}},
		{"main.go", "package main", nil, []string{`id="text"`, "GO file"}, nil},
		{"big.txt", strings.Repeat("x", maxTextPreview+1), nil, []string{"?dl=1"}, []string{`id="preview"`}},
		{"x.svg", "<svg/>", nil, []string{"?dl=1"}, []string{`id="preview"`, "og:", "<object", "<iframe"}},
		{"x.html", "<b>hi</b>", nil, []string{"?dl=1"}, []string{`id="preview"`, "og:", "<object", "<iframe"}},
		{"doc.pdf", "%PDF", nil, []string{"PDF file"}, []string{`id="preview"`}},
		{`"><b onclick=x>.png`, "png", nil, []string{"&lt;b onclick"}, []string{"<b onclick"}},
		{"secret.png", "png", limited,
			[]string{"3 views left", "one of its 3 remaining views", `<form method="post" action="/HASH.png">`, `action="/HASH.png?dl=1"`},
			[]string{`id="preview"`, "<img src=\"/HASH", "og:", "twitter:"}},
		{"secret.zip", "zip", limited, []string{`action="/HASH.zip?dl=1"`}, []string{"Open file"}},
		{"Makefile", "all:", nil, []string{`href="/HASH?dl=1"`}, nil},
		{"odd.c#", "x", nil, []string{`href="/HASH.c%23?dl=1"`}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hash := fmt.Sprint(uploadLandingFile(t, s, tc.fields, testFile{name: tc.name, content: tc.content})["hash"])
			rec := get(s, "/f/"+hash)
			body := rec.Body.String()
			if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("status %d, headers %v", rec.Code, rec.Header())
			}
			for _, want := range tc.want {
				if want = strings.ReplaceAll(want, "HASH", hash); !strings.Contains(body, want) {
					t.Errorf("page lacks %q:\n%s", want, body)
				}
			}
			for _, not := range tc.not {
				if not = strings.ReplaceAll(not, "HASH", hash); strings.Contains(body, not) {
					t.Errorf("page contains %q", not)
				}
			}
			if got := fileViews(s, hash); got != 0 {
				t.Errorf("page load counted %d views", got)
			}
			// The page's own link works, whatever the extension.
			if m := regexp.MustCompile(`href="(/[^"]*)\?dl=1"`).FindStringSubmatch(body); m != nil {
				if rec := get(s, m[1]); rec.Code != http.StatusOK || rec.Body.String() != tc.content {
					t.Errorf("GET %s: status %d", m[1], rec.Code)
				}
				if got := fileViews(s, hash); got != 1 {
					t.Errorf("fetching the file counted %d views, want 1", got)
				}
			}
		})
	}

	if rec := get(s, "/f/nope"); rec.Code != http.StatusNotFound {
		t.Errorf("unknown file: status %d", rec.Code)
	}
	if rec := serve(s, httptest.NewRequest(http.MethodPost, "/f/nope", nil)); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: status %d", rec.Code)
	}
	_, resp := createPaste(t, s, url.Values{"content": {"x"}})
	hash := fmt.Sprint(resp["hash"])
	if rec := get(s, "/f/"+hash); rec.Code != http.StatusFound || rec.Header().Get("Location") != "/p/"+hash {
		t.Errorf("paste: status %d, Location %q", rec.Code, rec.Header().Get("Location"))
	}
}

func TestPageURL(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	up := uploadLandingFile(t, s, nil, testFile{name: "a.png", content: "a"})
	hash := fmt.Sprint(up["hash"])
	if up["page_url"] != "http://example.com/f/"+hash || up["url"] != "http://example.com/"+hash+".png" {
		t.Errorf("upload: %v", up)
	}
	_, paste := createPaste(t, s, url.Values{"content": {"x"}})
	var list struct{ Files []map[string]any }
	json.Unmarshal(serve(s, authed(http.MethodGet, "/api/files", nil)).Body.Bytes(), &list)
	want := map[any]string{up["hash"]: "/f/" + hash, paste["hash"]: fmt.Sprint("/p/", paste["hash"])}
	for _, f := range list.Files {
		if f["page_url"] != want[f["hash"]] {
			t.Errorf("/api/files page_url = %v, want %v", f["page_url"], want[f["hash"]])
		}
	}
	if len(list.Files) != 2 || list.Files[0]["view_url"] != "/"+hash+".png" {
		t.Errorf("/api/files %v", list.Files)
	}
}

func TestEncryptedUpload(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	const ciphertext = "TCF1 pretend ciphertext"
	encrypted := map[string]string{"encrypted": "true"}

	for _, content := range []string{"", "TCF", "plain text"} {
		// One bad file rejects the request.
		code, resp := upload(t, s, encrypted, testFile{name: "ok", content: ciphertext}, testFile{name: "bad", content: content})
		if code != http.StatusBadRequest || resp.Success {
			t.Errorf("%q: %d %+v", content, code, resp)
		}
	}
	if n := len(s.files.list()); n != 0 {
		t.Fatalf("%d files stored from rejected requests", n)
	}

	up := uploadLandingFile(t, s, encrypted, testFile{name: "payroll.xlsx", content: ciphertext})
	hash := fmt.Sprint(up["hash"])
	if rec, _ := s.files.get(hash); !rec.Encrypted || rec.Paste || rec.Filename != "encrypted.bin" || up["filename"] != "encrypted.bin" {
		t.Errorf("stored %+v, response %v", rec, up)
	}
	rec := get(s, "/f/"+hash)
	page := rec.Body.String()
	for _, want := range []string{"/static/filecrypt.js", `id="password"`, "data-encrypted", "Encrypted file"} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for _, not := range []string{"og:", "payroll", `name="password"`, "encrypted.bin"} {
		if strings.Contains(page, not) {
			t.Errorf("page contains %q", not)
		}
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "blob:") {
		t.Errorf("CSP %q can't show decrypted media", csp)
	}
	if rec := get(s, "/"+hash+".bin"); rec.Body.String() != ciphertext {
		t.Errorf("raw: %d %q", rec.Code, rec.Body)
	}

	// With a view limit only a POST gets the ciphertext; a GET leads to the
	// page that can decrypt it.
	encrypted["max_views"] = "1"
	hash = fmt.Sprint(uploadLandingFile(t, s, encrypted, testFile{name: "x", content: ciphertext})["hash"])
	if rec := get(s, "/"+hash+".bin"); rec.Code != http.StatusFound || rec.Header().Get("Location") != "/f/"+hash {
		t.Errorf("limited raw GET: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	if rec := get(s, "/f/"+hash); !strings.Contains(rec.Body.String(), "uses its last view") || !s.files.has(hash) {
		t.Error("limited page should warn and keep the file")
	}
	post := serve(s, httptest.NewRequest(http.MethodPost, "/"+hash+".bin", nil))
	if post.Body.String() != ciphertext || post.Header().Get("X-Views-Left") != "0" || s.files.has(hash) {
		t.Errorf("limited POST: %d %v", post.Code, post.Header())
	}
}

func TestFileStatus(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	status := func(hash string) (int, map[string]any) {
		rec := get(s, "/f/"+hash+"/status")
		var got map[string]any
		json.Unmarshal(rec.Body.Bytes(), &got)
		return rec.Code, got
	}
	hash := fmt.Sprint(uploadLandingFile(t, s, map[string]string{"ttl_seconds": "600", "max_views": "2"}, testFile{name: "a.txt", content: "a"})["hash"])
	code, got := status(hash)
	if code != http.StatusOK || got["views_left"] != 2.0 || got["expires_at"] == nil || got["expires_in"].(float64) < 590 || got["expires_in"].(float64) > 600 {
		t.Errorf("limited: %d %v", code, got)
	}
	if rec, _ := s.files.get(hash); rec.Views != 0 {
		t.Error("status used a view")
	}
	serve(s, httptest.NewRequest(http.MethodPost, "/"+hash+".txt", nil))
	if _, got := status(hash); got["views_left"] != 1.0 {
		t.Errorf("after a view: %v", got)
	}

	_, paste := createPaste(t, s, url.Values{"content": {"x"}, "permanent": {"true"}})
	if code, got := status(fmt.Sprint(paste["hash"])); code != http.StatusOK || got["expires_at"] != nil || got["views_left"] != nil {
		t.Errorf("permanent paste: %d %v", code, got)
	}
	if code, _ := status("nope"); code != http.StatusNotFound {
		t.Errorf("unknown: %d", code)
	}
}

func TestExpiresIn(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for left, want := range map[time.Duration]string{
		-time.Second:                 "expired",
		500 * time.Millisecond:       "expires in 1s",
		time.Minute:                  "expires in 60s",
		90 * time.Second:             "expires in 2m",
		3*time.Hour - time.Second:    "expires in 3h",
		135 * time.Minute:            "expires in 2h 15m",
		24 * time.Hour:               "expires in 1d",
		75*time.Hour + 5*time.Minute: "expires in 3d 3h",
	} {
		if got := expiresIn(now.Add(left), now); got != want {
			t.Errorf("%v: %q, want %q", left, got, want)
		}
	}
	if got := expiresIn(time.Time{}, now); got != "never expires" {
		t.Errorf("permanent: %q", got)
	}
}

// Every public page has the shared header, runs only scripts its CSP
// allows, and leaves none of its assets missing.
func TestPublicPageShell(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	png := uploadLandingFile(t, s, nil, testFile{name: "a.png", content: "a"})
	burn := uploadLandingFile(t, s, map[string]string{"burn": "true"}, testFile{name: "a.png", content: "a"})
	_, paste := createPaste(t, s, url.Values{"content": {"# hi"}, "filename": {"a.md"}})
	_, secret := createPaste(t, s, url.Values{"content": {"abcd"}, "encrypted": {"true"}})
	deletion, _ := url.Parse(fmt.Sprint(png["deletion_url"]))
	scriptTag := regexp.MustCompile(`<script[^>]*>`)
	asset := regexp.MustCompile(`(?:src|href)="(/static/[^"]+)"`)
	for name, target := range map[string]string{
		"landing":   fmt.Sprint("/f/", png["hash"]),
		"confirm":   fmt.Sprint("/", burn["hash"], ".png"),
		"delete":    deletion.RequestURI(),
		"not found": "/p/nope",
		"paste":     fmt.Sprint("/p/", paste["hash"]),
		"encrypted": fmt.Sprint("/p/", secret["hash"]),
	} {
		t.Run(name, func(t *testing.T) {
			rec := get(s, target)
			page, csp := rec.Body.String(), rec.Header().Get("Content-Security-Policy")
			if !strings.Contains(page, `class="mark"`) || !strings.Contains(page, `id="theme"`) {
				t.Error("no shared header")
			}
			if theme := strings.Index(page, "/static/theme.js"); theme < 0 || theme > strings.Index(page, "<body>") {
				t.Error("the theme must be applied in <head>")
			}
			if strings.Contains(csp, "script-src 'unsafe") || !strings.Contains(csp, "default-src 'none'") {
				t.Errorf("CSP %q", csp)
			}
			nonce := regexp.MustCompile(`script-src 'nonce-(\w+)';`).FindStringSubmatch(csp)
			for _, tag := range scriptTag.FindAllString(page, -1) {
				switch {
				case strings.Contains(tag, "application/json"):
				case nonce != nil && strings.Contains(tag, `nonce="`+nonce[1]+`"`):
				case nonce == nil && strings.Contains(csp, "script-src 'self';") && strings.Contains(tag, `src="/static/`):
				default:
					t.Errorf("%s is blocked by %q", tag, csp)
				}
			}
			for _, m := range asset.FindAllStringSubmatch(page, -1) {
				if rec := get(s, m[1]); rec.Code != http.StatusOK {
					t.Errorf("%s: status %d", m[1], rec.Code)
				}
			}
		})
	}
}

func TestPasteStatus(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	_, resp := createPaste(t, s, url.Values{"content": {"x"}, "max_views": {"2"}, "ttl_seconds": {"7200"}})
	path := fmt.Sprint("/p/", resp["hash"])
	open := func() string {
		body, _ := io.ReadAll(serve(s, httptest.NewRequest(http.MethodPost, path, nil)).Body)
		return string(body)
	}
	if page := open(); !strings.Contains(page, "expires in 2h") || !strings.Contains(page, "1 view left") || !strings.Contains(page, "data-status=") {
		t.Errorf("first view:\n%s", page)
	}
	// The last view leaves nothing to keep watching.
	if page := open(); !strings.Contains(page, "deleted from the server</span>") || strings.Contains(page, "data-status=") {
		t.Errorf("last view:\n%s", page)
	}
	_, resp = createPaste(t, s, url.Values{"content": {"abcd"}, "encrypted": {"true"}, "max_views": {"3"}})
	if page := get(s, fmt.Sprint("/p/", resp["hash"])).Body.String(); !strings.Contains(page, "3 views left") || !strings.Contains(page, "expires in 3h") {
		t.Errorf("encrypted:\n%s", page)
	}
}

// ?dl=1 survives the confirmation page of a view-limited file.
func TestConfirmationKeepsDownload(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	up := uploadLandingFile(t, s, map[string]string{"burn": "true"}, testFile{name: "a.png", content: "a"})
	path := fmt.Sprint("/", up["hash"], ".png")
	if page := get(s, path+"?dl=1").Body.String(); !strings.Contains(page, `action="`+path+`?dl=1"`) {
		t.Errorf("confirmation:\n%s", page)
	}
	rec := serve(s, httptest.NewRequest(http.MethodPost, path+"?dl=1", nil))
	if !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Errorf("Content-Disposition %q", rec.Header().Get("Content-Disposition"))
	}
}
