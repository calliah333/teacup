package main

import (
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// encryptedMagic starts every file encrypted by filecrypt.js.
	encryptedMagic = "TCF1"
	// Encrypted files are stored under a fixed name: the real one is part of
	// the ciphertext.
	encryptedFileName = "encrypted.bin"
	// Longer text files are offered as a download only.
	maxTextPreview = 128 << 10
)

func init() {
	// Go doesn't know these itself, and under nosniff players need the type.
	for ext, typ := range map[string]string{".aac": "audio/aac", ".m4v": "video/mp4", ".mov": "video/quicktime"} {
		if mime.TypeByExtension(ext) == "" {
			mime.AddExtensionType(ext, typ)
		}
	}
}

// textExtensions are previewed as plain text whatever type they are served
// as. HTML, SVG and other XML are left out: they are offered as downloads
// only.
var textExtensions = func() map[string]bool {
	set := make(map[string]bool)
	for _, ext := range strings.Fields(`txt text md markdown log csv tsv json jsonl yaml yml toml ini conf cfg env diff patch
		srt vtt go py rb rs js mjs ts tsx jsx c h cc cpp hpp cs java kt swift lua pl php sh bash zsh fish ps1 bat sql css scss
		tf nix zig hs ex exs clj scala r jl vim`) {
		set["."+ext] = true
	}
	return set
}()

type landingView struct {
	Name, Kind, Type, Size string
	RawURL                 string // path of the file itself
	Preview                string // "image", "video", "audio", "text" or empty
	Inline                 bool   // the browser shows the file when opened
	Encrypted              bool
	Status                 fileStatus
	OGImage, Nonce         string
}

var landingTmpl = newPageTmpl("landing", `<!DOCTYPE html>
<html lang="en"><head><title>{{.Name}} · teacup</title>{{template "pageHead" .Nonce}}
{{with .OGImage}}<meta property="og:type" content="website">
<meta property="og:site_name" content="teacup">
<meta property="og:title" content="{{$.Name}}">
<meta property="og:image" content="{{.}}">
<meta property="og:image:alt" content="{{$.Name}}">
<meta name="twitter:card" content="summary_large_image">
<meta name="twitter:title" content="{{$.Name}}">
<meta name="twitter:image" content="{{.}}">{{end}}
{{if .Encrypted}}<script src="/static/filecrypt.js" nonce="{{.Nonce}}" defer></script>{{end}}
<script src="/static/landing.js" nonce="{{.Nonce}}" defer></script>
<style>
main { max-width: 42rem; margin-top: 5vh; }
.meta { font-size: .875rem; margin-bottom: 1.25rem; }
.preview { margin: 0 0 1.25rem; border: 1px solid hsl(var(--border)); border-radius: .375rem; background: hsl(var(--page)); overflow: hidden; }
.preview img, .preview video { display: block; max-width: 100%; max-height: 65vh; margin: 0 auto; }
.preview video { width: 100%; background: #000; }
.preview audio { display: block; width: calc(100% - 1.5rem); margin: .75rem; }
.preview pre { margin: 0; padding: .75rem 1rem; max-height: 60vh; overflow: auto; font: 13px/1.5 ui-monospace, SFMono-Regular, Menlo, monospace; tab-size: 4; white-space: pre-wrap; overflow-wrap: anywhere; }
.actions { display: flex; flex-wrap: wrap; gap: .5rem; }
label { display: block; font-size: .875rem; font-weight: 500; margin-bottom: .375rem; }
input { width: 100%; font: inherit; font-size: 1rem; padding: .4375rem .75rem; margin-bottom: 1rem; color: inherit; background: hsl(var(--background)); border: 1px solid hsl(var(--input)); border-radius: .375rem; }
#progress { margin: 1rem 0 0; font-size: .875rem; }
#progress:empty { display: none; }
@media (max-width: 480px) { main { margin-top: 1rem; } }
</style></head>
<body>{{template "pageHeader"}}<main id="file" data-raw="{{.RawURL}}"{{if .Status.Limited}} data-limited{{end}}{{if .Encrypted}} data-encrypted{{end}}>
<h1 id="name">{{.Name}}</h1>
<p class="meta"><span id="kind" title="{{.Type}}">{{.Kind}}</span> · <span id="size">{{.Size}}</span> · {{template "fileStatus" .Status}}</p>
<div class="notice error" id="error" role="alert" hidden></div>
{{if .Preview}}<div class="preview" id="preview"{{if eq .Preview "text"}} hidden{{end}}>
{{- if eq .Preview "image"}}<img src="{{.RawURL}}" alt="{{.Name}}">
{{- else if eq .Preview "video"}}<video src="{{.RawURL}}" controls playsinline preload="metadata"></video>
{{- else if eq .Preview "audio"}}<audio src="{{.RawURL}}" controls preload="metadata"></audio>
{{- else}}<pre id="text" tabindex="0" aria-label="File contents"></pre>{{end}}</div>
{{else if .Encrypted}}<div class="preview" id="preview" hidden></div>{{end}}

{{- if .Status.Limited}}<div class="notice" id="limit">{{if .Encrypted -}}
Decrypting this file uses {{if eq .Status.Left 1}}its last view and deletes it from the server{{else}}one of its {{.Status.Left}} remaining views; after the last one it is deleted{{end}}. If the password is wrong, you can try again on this page without using another.
{{- else if eq .Status.Left 1 -}}
This file is deleted from the server as soon as it is opened. There is no preview, because opening it uses its last view.
{{- else}}Opening this file uses one of its {{.Status.Left}} remaining views, so there is no preview. After the last one it is deleted.{{end}}</div>{{end}}

{{- if .Encrypted}}
<p id="about">This file is encrypted. It is decrypted in your browser; the password is never sent to the server.</p>
<noscript><div class="notice error">Enable JavaScript to decrypt this file.</div></noscript>
<form id="unlock" hidden>
<label for="password">Password</label>
<input id="password" type="password" required autocomplete="off" autocapitalize="off" spellcheck="false">
<div class="actions"><button id="decrypt">{{if .Status.Limited}}Use a view and decrypt{{else}}Decrypt{{end}}</button>
<button type="button" class="secondary copy-link">Copy link</button></div>
</form>
<div class="actions" id="result" hidden><button type="button" id="save">Download</button></div>
<p id="progress" role="status"></p>
{{- else}}
<div class="actions" id="actions">
{{- if .Status.Limited}}
{{if .Inline}}<form method="post" action="{{.RawURL}}"><button>Open file</button></form>{{end}}
<form method="post" action="{{.RawURL}}?dl=1"><button{{if .Inline}} class="secondary"{{end}}>Download</button></form>
{{- else}}
<a class="button" href="{{.RawURL}}?dl=1">Download</a>
{{- end}}
<button type="button" class="secondary copy-link" hidden>Copy link</button>
</div>
{{- end}}
</main></body></html>`)

// landingHandler renders /f/{hash}, the page shared for a file. Loading it
// never uses or counts a view; fetching the file for a preview or download
// does, as opening it directly would.
func (s *Server) landingHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	rec, ok := s.files.get(r.PathValue("hash"))
	if !ok {
		renderNotFound(w)
		return
	}
	if rec.Paste {
		http.Redirect(w, r, rec.pagePath(), http.StatusFound)
		return
	}

	mediaType, _, _ := mime.ParseMediaType(rec.contentType())
	raw := url.URL{Path: "/" + rec.Hash + rec.ext()}
	view := landingView{
		Name:      rec.Filename,
		Kind:      fileKind(rec, mediaType),
		Type:      mediaType,
		Size:      formatBytes(rec.Size),
		RawURL:    raw.EscapedPath(),
		Inline:    inlineContentTypes[mediaType],
		Encrypted: rec.Encrypted,
		Status:    newFileStatus(rec),
		Nonce:     randomID(26),
	}
	imgSrc, mediaSrc := "'self'", "'self'"
	switch {
	case rec.Encrypted:
		view.Name, view.Kind = "Encrypted file", "Password protected"
		imgSrc, mediaSrc = "'self' blob:", "blob:"
	case rec.MaxViews == 0:
		view.Preview = previewKind(rec, mediaType)
		if view.Preview == "image" {
			view.OGImage = absoluteURL(r, view.RawURL)
		}
	}

	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", nonceCSP(view.Nonce, imgSrc, mediaSrc))
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	if err := landingTmpl.Execute(w, view); err != nil {
		log.Printf("Error rendering landing page of %s: %v", rec.Hash, err)
	}
}

// previewKind is how the landing page can show an unlimited file, or empty.
// Types that could run script are never previewed.
func previewKind(rec FileRecord, mediaType string) string {
	major, _, _ := strings.Cut(mediaType, "/")
	switch {
	case textExtensions[strings.ToLower(rec.ext())]:
		if rec.Size > 0 && rec.Size <= maxTextPreview {
			return "text"
		}
	case major == "image" && inlineContentTypes[mediaType], major == "video", major == "audio":
		return major
	}
	return ""
}

// fileKind describes a file's type for people: "PNG image", "PDF file".
func fileKind(rec FileRecord, mediaType string) string {
	kind := "file"
	major, _, _ := strings.Cut(mediaType, "/")
	switch {
	case textExtensions[strings.ToLower(rec.ext())]:
		// Some, like .ts, share an extension with a media type.
	case major == "image", major == "video", major == "audio":
		kind = major
	}
	ext := strings.ToUpper(strings.TrimPrefix(rec.ext(), "."))
	if ext == "" || len(ext) > 8 {
		return strings.ToUpper(kind[:1]) + kind[1:]
	}
	return ext + " " + kind
}

// fileStatusHandler serves /f/{hash}/status, which open pages poll to keep
// expiry and views left current. It tells no more than the pages do and
// uses no view.
func (s *Server) fileStatusHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	rec, ok := s.files.get(r.PathValue("hash"))
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "error": "File not found"})
		return
	}
	var status struct {
		Success   bool       `json:"success"`
		ExpiresAt *time.Time `json:"expires_at"` // null when permanent
		ExpiresIn int64      `json:"expires_in"` // seconds
		ViewsLeft *int       `json:"views_left"` // null when unlimited
	}
	status.Success = true
	if at := rec.expiry(); !at.IsZero() {
		at = at.UTC()
		status.ExpiresAt, status.ExpiresIn = &at, secondsLeft(at)
	}
	if rec.MaxViews > 0 {
		left := rec.viewsLeft()
		status.ViewsLeft = &left
	}
	writeJSON(w, http.StatusOK, status)
}

// hasEncryptedMagic reports whether an uploaded part looks like the output
// of filecrypt.js.
func hasEncryptedMagic(fh *multipart.FileHeader) bool {
	f, err := fh.Open()
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, len(encryptedMagic))
	_, err = io.ReadFull(f, head)
	return err == nil && string(head) == encryptedMagic
}
