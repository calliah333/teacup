package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestParseLanguage(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"": "", "auto": "", "Go": "go", "py": "python", " YAML ": "yaml", "C#": "csharp",
		"plaintext": "plaintext", "Plain text": "plaintext", "txt": "plaintext", "r": "r",
	} {
		if got, ok := parseLanguage(in); !ok || got != want {
			t.Errorf("parseLanguage(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	if _, ok := parseLanguage("<script>"); ok {
		t.Error("unknown language accepted")
	}
	exts := make(map[string]string)
	for _, l := range languages {
		if len(l.Exts) == 0 {
			t.Errorf("%s has no extension", l.Name)
		}
		for _, ext := range l.Exts {
			if other := exts[ext]; other != "" {
				t.Errorf("%s belongs to both %s and %s", ext, other, l.Name)
			}
			exts[ext] = l.Name
		}
	}
	for ext, want := range map[string]string{".txt": "", "": "", ".GO": "go", ".log": "plaintext", ".xyz": "plaintext"} {
		if got := languageFromName(ext); got != want {
			t.Errorf("languageFromName(%q) = %q, want %q", ext, got, want)
		}
	}
}

func TestPasteLanguage(t *testing.T) {
	t.Parallel()
	s := newTestServer(t, testConfig())
	do := func(method, path, body string, auth bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if method == http.MethodPost {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		if auth {
			r.SetBasicAuth(s.cfg.Username, s.cfg.Password)
		}
		w := httptest.NewRecorder()
		s.routes().ServeHTTP(w, r)
		return w
	}
	create := func(form url.Values) (int, string) {
		w := do(http.MethodPost, "/paste", form.Encode(), true)
		var res struct{ Hash string }
		json.Unmarshal(w.Body.Bytes(), &res)
		return w.Code, res.Hash
	}
	stored := func(hash string) string {
		rec, _ := s.files.get(hash)
		return rec.Language
	}

	code, hash := create(url.Values{"content": {"SELECT 1"}, "language": {"txt"}})
	if code != http.StatusOK || stored(hash) != "plaintext" {
		t.Fatalf("status %d, language %q", code, stored(hash))
	}
	if page := do(http.MethodGet, "/p/"+hash, "", false).Body.String(); !strings.Contains(page, `"language":"plaintext"`) {
		t.Error("viewer isn't told the chosen language")
	}
	if code, _ := create(url.Values{"content": {"x"}, "language": {"klingon"}}); code != http.StatusBadRequest {
		t.Errorf("unknown language: status %d", code)
	}
	if code, _ := create(url.Values{"content": {"abcd"}, "encrypted": {"true"}, "language": {"go"}}); code != http.StatusBadRequest {
		t.Errorf("language on an encrypted paste: status %d", code)
	}
	w := do(http.MethodPut, "/paste/x.log?language=yaml", "a: 1", true)
	if raw := strings.TrimSpace(w.Body.String()); stored(raw[strings.LastIndex(raw, "/")+1:]) != "yaml" {
		t.Errorf("raw paste: %s", raw)
	}

	before, _ := s.files.get(hash)
	path := "/api/files/" + hash
	if w := do(http.MethodPatch, path, `{"language":"sql"}`, false); w.Code != http.StatusUnauthorized {
		t.Errorf("signed out change: status %d", w.Code)
	}
	if w := do(http.MethodPatch, path, `{"language":"sql"}`, true); w.Code != http.StatusOK || stored(hash) != "sql" {
		t.Errorf("change: status %d, language %q", w.Code, stored(hash))
	}
	if after, _ := s.files.get(hash); !after.expiry().Equal(before.expiry()) || after.Permanent {
		t.Error("changing the language changed the expiry")
	}
	if do(http.MethodPatch, path, `{"permanent":true}`, true); stored(hash) != "sql" {
		t.Error("changing the expiry dropped the language")
	}
	if do(http.MethodPatch, path, `{"language":"auto"}`, true); stored(hash) != "" {
		t.Error("auto didn't clear the language")
	}
	for _, body := range []string{`{"language":"klingon"}`, `{}`} {
		if w := do(http.MethodPatch, path, body, true); w.Code != http.StatusBadRequest {
			t.Errorf("PATCH %s: status %d", body, w.Code)
		}
	}
	_, enc := create(url.Values{"content": {"abcd"}, "encrypted": {"true"}})
	if w := do(http.MethodPatch, "/api/files/"+enc, `{"language":"go"}`, true); w.Code != http.StatusBadRequest {
		t.Errorf("encrypted paste: status %d", w.Code)
	}
}
