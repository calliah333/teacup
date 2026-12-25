package main

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
)

func TestStaticAssets(t *testing.T) {
	get := func(path, etag string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, path, nil)
		if etag != "" {
			r.Header.Set("If-None-Match", etag)
		}
		w := httptest.NewRecorder()
		(&Server{}).routes().ServeHTTP(w, r)
		return w
	}
	index := get("/", "").Body.String()
	refs := regexp.MustCompile(`(?:src|href)="(/(?:static/)?[\w.-]+)"`).FindAllStringSubmatch(index, -1)
	if len(refs) < 5 {
		t.Fatalf("found only %d assets in the page", len(refs))
	}
	for _, ref := range append(refs, []string{"", "/sw.js"}) {
		w := get(ref[1], "")
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") == "" {
			t.Errorf("%s: status %d, type %q", ref[1], w.Code, w.Header().Get("Content-Type"))
		}
		if again := get(ref[1], w.Header().Get("ETag")); again.Code != http.StatusNotModified {
			t.Errorf("%s: revalidation got %d, want 304", ref[1], again.Code)
		}
	}
	if w := get("/static/nope.js", ""); w.Code != http.StatusNotFound {
		t.Errorf("missing asset: got %d", w.Code)
	}
}
