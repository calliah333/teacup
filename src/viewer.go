package main

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

// pasteState describes the view limit around one paste render.
type pasteState struct {
	Limited   bool // the paste has a view limit (max_views)
	ViewsLeft int  // views remaining after this render; limited pastes only
	Deleted   bool // this render used the last view and the paste is gone
}

const (
	hljsVersion   = "11.11.1"
	hljsScriptSRI = "sha384-RH2xi4eIQ/gjtbs9fUXM68sLSi99C7ZWBRX1vDrVv6GQXRibxXLbwO2NGZB74MbU"
	hljsScript    = "https://cdnjs.cloudflare.com/ajax/libs/highlight.js/" + hljsVersion + "/highlight.min.js"
	// Highlighting larger pastes would stall the browser.
	maxHighlightBytes = 256 << 10
	// pasteChunkLines is how many lines the page turns into numbered rows
	// at a time. A row per line is what keeps numbers aligned with wrapped
	// lines, but a million rows take Chrome minutes to parse and lay out, so
	// the server sends plain text in chunks and the script builds rows only
	// for chunks near the viewport.
	pasteChunkLines = 500

	deletedNotice = "This paste has been deleted from the server. Copy it now if you need it."
)

// pasteStyle adds the viewer's own look to pageStyle. The hljs colors are
// highlight.js's github and github-dark themes.
const pasteStyle = `
:root { --sel: #fff8c5; --hl-keyword: #d73a49; --hl-title: #6f42c1; --hl-attr: #005cc5; --hl-string: #032f62; --hl-builtin: #b34700; --hl-comment: #6a737d; --hl-name: #22863a; --hl-section: #005cc5; --hl-bullet: #735c0f; --hl-add: #22863a; --hl-add-bg: #f0fff4; --hl-del: #b31d28; --hl-del-bg: #ffeef0; }
:root.dark { --sel: #3a3212; --hl-keyword: #ff7b72; --hl-title: #d2a8ff; --hl-attr: #79c0ff; --hl-string: #a5d6ff; --hl-builtin: #ffa657; --hl-comment: #8b949e; --hl-name: #7ee787; --hl-section: #58a6ff; --hl-bullet: #f2cc60; --hl-add: #aff5b4; --hl-add-bg: #033a16; --hl-del: #ffdcd7; --hl-del-bg: #67060c; }
main { width: auto; max-width: none; margin: 0; padding: 0; background: none; border: 0; border-radius: 0; }
.bar { display: flex; flex-wrap: wrap; align-items: center; gap: .375rem .75rem; padding: .5rem 1rem; background: hsl(var(--card)); border-bottom: 1px solid hsl(var(--border)); position: sticky; top: 0; z-index: 1; }
.bar h1 { font-size: 1rem; margin: 0; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.meta { flex: 1 1 auto; color: hsl(var(--muted-foreground)); font-size: .8125rem; }
.actions { display: flex; flex-wrap: wrap; gap: .375rem; }
.btn, button.btn { font-size: .8125rem; font-weight: 400; padding: .25rem .625rem; border: 1px solid hsl(var(--input)); border-radius: .375rem; background: hsl(var(--background)); color: hsl(var(--foreground)); text-decoration: none; cursor: pointer; line-height: 1.5; }
.btn:hover, button.btn:hover { background: hsl(var(--muted)); }
button.btn[aria-pressed=true] { background: hsl(var(--secondary)); border-color: hsl(var(--muted-foreground)); font-weight: 500; }
select.btn { max-width: 11rem; }
select.btn:disabled { opacity: .6; cursor: default; }
.modes { display: flex; }
.modes .btn:first-child { border-radius: .375rem 0 0 .375rem; }
.modes .btn:last-child { border-radius: 0 .375rem .375rem 0; margin-left: -1px; }
.modes .btn[aria-pressed=true] { z-index: 1; }
.notice { margin: 1rem 1rem 0; }
.notice .btn { margin-left: .5rem; }
.code, .md { margin: 1rem; background: hsl(var(--card)); border: 1px solid hsl(var(--border)); border-radius: .5rem; }
.code { overflow: auto; }
.lines { padding: .75rem 0; min-width: max-content; font: 13px/1.5 ui-monospace, SFMono-Regular, Menlo, monospace; tab-size: 4; }
.wrap .lines { min-width: 0; }
/* A chunk not turned into rows yet is plain text indented to where the
   rows' code column starts, so building its rows doesn't move anything. */
.chunk { white-space: pre; padding: 0 1rem 0 calc(var(--d, 1) * 1ch + 2.75rem + 1px); }
.wrap .chunk { white-space: pre-wrap; overflow-wrap: anywhere; }
.chunk.rows { padding: 0; }
.rows > div { display: flex; }
.rows > div > a { flex: none; box-sizing: content-box; width: calc(var(--d, 1) * 1ch); padding: 0 .75rem 0 1rem; border-right: 1px solid hsl(var(--border)); text-align: right; color: hsl(var(--muted-foreground)); text-decoration: none; user-select: none; -webkit-user-select: none; }
.rows > div > a::before { content: attr(data-n); }
.rows > div > a:hover, .rows > div.sel > a { color: hsl(var(--foreground)); }
.rows > div > a:focus-visible { outline-offset: -2px; }
.rows > div > code { flex: 1; padding: 0 1rem; font: inherit; white-space: pre; }
.wrap .rows > div > code { min-width: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
.rows > div.sel { background: var(--sel); }
.md { max-width: 54rem; margin: 1rem auto; padding: 1.5rem 2rem; overflow-wrap: anywhere; line-height: 1.6; }
.md > :first-child { margin-top: 0; }
.md > :last-child { margin-bottom: 0; }
.md h1, .md h2, .md h3, .md h4, .md h5, .md h6 { margin: 1.5rem 0 .75rem; line-height: 1.3; font-weight: 600; }
.md h1 { font-size: 1.75rem; padding-bottom: .3rem; border-bottom: 1px solid hsl(var(--border)); }
.md h2 { font-size: 1.375rem; padding-bottom: .3rem; border-bottom: 1px solid hsl(var(--border)); }
.md h3 { font-size: 1.125rem; }
.md h4, .md h5, .md h6 { font-size: 1rem; }
.md p { color: inherit; margin: 0 0 1rem; }
.md ul, .md ol { margin: 0 0 1rem; padding-left: 1.75rem; }
.md li > ul, .md li > ol { margin: 0; }
.md li { margin: .2rem 0; }
.md li.task { list-style: none; }
.md li.task > input { margin: 0 .4rem 0 -1.4rem; vertical-align: -.1em; }
.md li.task > input + p { display: inline; }
.md blockquote { margin: 0 0 1rem; padding: 0 1rem; border-left: 3px solid hsl(var(--border)); color: hsl(var(--muted-foreground)); }
.md code { font: .875em/1.5 ui-monospace, SFMono-Regular, Menlo, monospace; background: hsl(var(--muted)); padding: .15em .35em; border-radius: .25rem; }
.md pre { margin: 0 0 1rem; padding: .75rem 1rem; background: hsl(var(--muted)); border-radius: .375rem; overflow: auto; tab-size: 4; }
.md pre code { background: none; padding: 0; font-size: 13px; overflow-wrap: normal; }
.md hr { border: 0; border-top: 1px solid hsl(var(--border)); margin: 1.5rem 0; }
.md .table { overflow-x: auto; margin: 0 0 1rem; }
.md table { border-collapse: collapse; overflow-wrap: normal; }
.md th, .md td { padding: .375rem .75rem; border: 1px solid hsl(var(--border)); text-align: left; }
.md th { background: hsl(var(--muted)); font-weight: 600; }
.md a.image::before { content: "Image: "; }
.hljs-doctag, .hljs-keyword, .hljs-meta .hljs-keyword, .hljs-template-tag, .hljs-template-variable, .hljs-type, .hljs-variable.language_ { color: var(--hl-keyword); }
.hljs-title, .hljs-title.class_, .hljs-title.class_.inherited__, .hljs-title.function_ { color: var(--hl-title); }
.hljs-attr, .hljs-attribute, .hljs-literal, .hljs-meta, .hljs-number, .hljs-operator, .hljs-variable, .hljs-selector-attr, .hljs-selector-class, .hljs-selector-id { color: var(--hl-attr); }
.hljs-regexp, .hljs-string, .hljs-meta .hljs-string { color: var(--hl-string); }
.hljs-built_in, .hljs-symbol { color: var(--hl-builtin); }
.hljs-comment, .hljs-code, .hljs-formula { color: var(--hl-comment); }
.hljs-name, .hljs-quote, .hljs-selector-tag, .hljs-selector-pseudo { color: var(--hl-name); }
.hljs-subst { color: inherit; }
.hljs-section { color: var(--hl-section); font-weight: bold; }
.hljs-bullet { color: var(--hl-bullet); }
.hljs-emphasis { font-style: italic; }
.hljs-strong { font-weight: bold; }
.hljs-addition { color: var(--hl-add); background: var(--hl-add-bg); }
.hljs-deletion { color: var(--hl-del); background: var(--hl-del-bg); }
@media (max-width: 640px) {
	.bar { position: static; }
	.btn, button.btn { padding: .25rem .5rem; }
	.bar h1, .meta { flex: 1 1 100%; }
	.code, .md { margin: .75rem; }
	.notice { margin: .75rem .75rem 0; }
	.md { padding: 1rem; }
}
`

// The page is split around the paste text ("head" and "tail") so
// renderPaste can stream the text straight from the file bytes instead of
// building one huge string; pastes can be up to MAX_FILE_SIZE. All scripts
// are deferred, highlight.js last, so a slow CDN doesn't hold up the page.
var pasteTmpl = newPageTmpl("paste", `{{define "head"}}<!DOCTYPE html>
<html lang="en"><head><title>{{.Title}} · teacup</title>{{template "pageHead" .Nonce}}
<script nonce="{{.Nonce}}">
	// Runs before first paint so a stored wrap choice doesn't flash.
	try { document.documentElement.classList.toggle('wrap', localStorage.getItem('teacup-wrap') === '1'); } catch (err) {}
</script>
<script src="/static/markdown.js" nonce="{{.Nonce}}" defer></script>
<script src="/static/viewer.js" nonce="{{.Nonce}}" defer></script>
{{if .Highlight}}<script src="`+hljsScript+`" integrity="`+hljsScriptSRI+`" crossorigin="anonymous" nonce="{{.Nonce}}" defer></script>{{end}}
<style>`+pasteStyle+`</style></head>
<body>{{template "pageHeader"}}<main>
<div class="bar"><h1 id="name" title="{{.Title}}">{{.Title}}</h1><span class="meta"><span id="meta">{{.Meta}}</span> · {{template "fileStatus" .Status}}</span>
<div class="actions" id="actions"{{if .Encrypted}} hidden{{end}}>
<div class="modes" id="modes" role="group" aria-label="View" hidden><button type="button" class="btn" id="rendered" aria-pressed="false">Rendered</button><button type="button" class="btn" id="source" aria-pressed="true">Source</button></div>
<select class="btn" id="language" aria-label="Language" title="Language used for highlighting" disabled><option value="">Auto</option>
{{- range .Languages}}<option value="{{.Name}}" data-exts="{{.ExtList}}">{{.Label}}</option>{{end}}</select>
<button type="button" class="btn" id="save-language" hidden>Save for everyone</button>
<button type="button" class="btn" id="wrap" aria-pressed="false">Wrap</button>
<button type="button" class="btn" id="copy">Copy</button>
{{if .DownloadURL}}<a class="btn" id="download" href="{{.DownloadURL}}">Download</a>{{else}}<button type="button" class="btn" id="download">Download</button>{{end}}
{{if .RawURL}}<a class="btn" href="{{.RawURL}}">Raw</a>{{end}}
</div></div>
{{with .Notice}}<div class="notice">{{.}}</div>{{end}}
{{if .Encrypted}}<div class="notice" id="reveal-box" hidden>{{.RevealNotice}}<button type="button" class="btn" id="reveal">{{.RevealLabel}}</button></div>
<div class="notice" id="status" role="status" hidden></div>
<div class="notice error" id="error" role="alert" hidden></div>
<noscript><div class="notice error">This paste is end-to-end encrypted. Enable JavaScript to decrypt it.</div></noscript>
{{end}}<div class="md" id="md" hidden></div>
<div class="code" id="code"{{if .Encrypted}} hidden{{end}}><div id="lines" class="lines" style="--d: {{.Digits}}">{{end}}

{{define "tail"}}</div></div>
<script type="application/json" id="config">{{.Config}}</script>
</main></body></html>{{end}}`)

type pasteView struct {
	Title, Meta, Notice, RawURL, DownloadURL, Nonce string
	RevealNotice, RevealLabel                       string // encrypted, view-limited pastes
	Languages                                       []language
	Digits                                          int // width of the largest line number
	Highlight, Encrypted                            bool
	Status                                          fileStatus
	Config                                          pasteConfig
}

// pasteConfig is handed to the page script as JSON.
type pasteConfig struct {
	Hash         string `json:"hash"`     // empty when the language can't be saved
	Language     string `json:"language"` // the chosen one; empty = go by the filename
	FromName     string `json:"fromName"` // language of the extension; empty = auto-detect
	Lines        int    `json:"lines"`    // unknown (0) for encrypted pastes until decrypted
	ChunkLines   int    `json:"chunkLines"`
	MaxHighlight int    `json:"maxHighlight"`
	Encrypted    bool   `json:"encrypted"`
	Raw          string `json:"raw"`
	Filename     string `json:"filename"`
	Limited      bool   `json:"limited"`
	AfterReveal  string `json:"afterReveal"` // notice shown once a limited encrypted paste is revealed
}

func countFileLines(f *os.File) (lines int, size int64, err error) {
	buf := make([]byte, 64<<10)
	var lastByte byte
	for {
		n, readErr := f.Read(buf)
		if n > 0 {
			size += int64(n)
			lines += bytes.Count(buf[:n], []byte{'\n'})
			lastByte = buf[n-1]
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return 0, 0, readErr
		}
	}
	if size == 0 || lastByte != '\n' {
		lines++
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, 0, err
	}
	return lines, size, nil
}

func renderPaste(w http.ResponseWriter, rec FileRecord, f *os.File, st pasteState) {
	lines, size, err := countFileLines(f)
	if err != nil {
		log.Printf("Error reading paste %s: %v", rec.FilePath, err)
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	fromName := languageFromName(rec.ext())
	nonce := randomID(26)
	raw := "/" + rec.Hash + rec.ext()
	view := pasteView{
		Title:     rec.Filename,
		Meta:      countLines(lines) + " · " + formatBytes(size),
		Nonce:     nonce,
		Languages: languages,
		Digits:    len(strconv.Itoa(lines)),
		Highlight: size <= maxHighlightBytes,
		Status:    newFileStatus(rec),
		Config: pasteConfig{
			Hash:         rec.Hash,
			Language:     rec.Language,
			FromName:     fromName,
			Lines:        lines,
			ChunkLines:   pasteChunkLines,
			MaxHighlight: maxHighlightBytes,
			Raw:          raw,
			Filename:     rec.Filename,
			Limited:      st.Limited,
		},
	}
	view.Status.Left = st.ViewsLeft
	switch {
	case st.Deleted:
		view.Notice = deletedNotice
		view.Status = fileStatus{Deleted: true}
		view.Config.Hash = ""
	case st.Limited:
		view.Notice = viewsLeftNotice(st.ViewsLeft)
	default:
		// Only unlimited pastes can be fetched again without the
		// confirmation page or spending a view.
		view.RawURL = raw
		view.DownloadURL = raw + "?dl=1"
	}

	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", nonceCSP(nonce, "'self'", "'none'"))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	if st.Limited {
		h.Set("Cache-Control", "no-store")
	}
	if err := pasteTmpl.ExecuteTemplate(w, "head", view); err != nil {
		log.Printf("Error rendering paste %s: %v", rec.Hash, err)
		return
	}
	if err := writeChunksStream(w, f); err != nil {
		log.Printf("Error rendering paste %s: %v", rec.Hash, err)
		return
	}
	if err := pasteTmpl.ExecuteTemplate(w, "tail", view); err != nil {
		log.Printf("Error rendering paste %s: %v", rec.Hash, err)
	}
}

// languageFromName is the language an extension stands for. Pastes without a
// name are .txt, so that one is left to detection; other extensions that
// aren't known mean plain text. viewer.js does the same for encrypted pastes.
func languageFromName(ext string) string {
	ext = strings.ToLower(ext)
	if ext == "" || ext == ".txt" || ext == ".text" {
		return ""
	}
	if name, ok := languageForExt(ext); ok {
		return name
	}
	return plainText
}

// writeChunksStream streams r as escaped text in chunks of pasteChunkLines
// lines without buffering the entire file in memory. An empty paste still
// gets one (empty) chunk.
func writeChunksStream(w io.Writer, r io.Reader) error {
	br := bufio.NewReaderSize(r, 64<<10)
	bw := bufio.NewWriterSize(w, 64<<10)
	inChunk := false
	chunkLines := 0
	wroteAny := false

	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			wroteAny = true
			if !inChunk {
				bw.WriteString(`<div class="chunk">`)
				inChunk = true
			}
			if !utf8.Valid(line) {
				line = bytes.ToValidUTF8(line, []byte("\uFFFD"))
			}
			writeEscaped(bw, line)
			if line[len(line)-1] == '\n' {
				chunkLines++
				if chunkLines >= pasteChunkLines {
					bw.WriteString(`</div>`)
					inChunk = false
					chunkLines = 0
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
	}
	if !wroteAny {
		bw.WriteString(`<div class="chunk"></div>`)
	} else if inChunk {
		bw.WriteString(`</div>`)
	}
	return bw.Flush()
}

// writeEscaped escapes b for HTML element content. CR is written as a
// character reference because the HTML parser would otherwise turn a lone
// CR into a line break, shifting every line number after it, and drop the
// CR of CRLF.
func writeEscaped(bw *bufio.Writer, b []byte) {
	start := 0
	for i, c := range b {
		var esc string
		switch c {
		case '&':
			esc = "&amp;"
		case '<':
			esc = "&lt;"
		case '>':
			esc = "&gt;"
		case '\r':
			esc = "&#13;"
		case 0:
			esc = "\uFFFD"
		default:
			continue
		}
		bw.Write(b[start:i])
		bw.WriteString(esc)
		start = i + 1
	}
	bw.Write(b[start:])
}

func countLines(n int) string {
	if n == 1 {
		return "1 line"
	}
	return strconv.Itoa(n) + " lines"
}

func viewsLeftNotice(n int) string {
	if n == 1 {
		return "This paste can be opened 1 more time before it is deleted."
	}
	return fmt.Sprintf("This paste can be opened %d more times before it is deleted.", n)
}

func formatBytes(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	}
}

// renderEncryptedPaste renders the shell page for an end-to-end encrypted
// paste. The browser fetches the ciphertext from the raw URL and decrypts it
// with the key in the URL fragment; st.ViewsLeft counts views before reveal.
// The server never sees the plaintext, so the shell carries no content and
// isn't counted as a view itself.
func renderEncryptedPaste(w http.ResponseWriter, rec FileRecord, st pasteState) {
	nonce := randomID(26)
	view := pasteView{
		Title:     "Encrypted paste",
		Meta:      "End-to-end encrypted",
		Nonce:     nonce,
		Languages: languages,
		Digits:    1,
		Highlight: true, // the size is unknown until decrypted
		Encrypted: true,
		Status:    newFileStatus(rec),
		Config: pasteConfig{
			ChunkLines:   pasteChunkLines,
			MaxHighlight: maxHighlightBytes,
			Encrypted:    true,
			Raw:          "/" + rec.Hash + rec.ext(),
			Limited:      st.Limited,
		},
	}
	if st.Limited {
		left := max(st.ViewsLeft, 1)
		if left == 1 {
			view.RevealNotice = "This paste is deleted as soon as it is revealed."
			view.RevealLabel = "Reveal (1 view left)"
			view.Config.AfterReveal = deletedNotice
		} else {
			view.RevealNotice = fmt.Sprintf("This paste can be opened %d more times. Revealing it uses one view.", left)
			view.RevealLabel = fmt.Sprintf("Reveal (%d views left)", left)
			view.Config.AfterReveal = viewsLeftNotice(left - 1)
		}
	}

	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", nonceCSP(nonce, "'self'", "'none'"))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	if err := pasteTmpl.ExecuteTemplate(w, "head", view); err != nil {
		log.Printf("Error rendering encrypted paste %s: %v", rec.Hash, err)
		return
	}
	if err := pasteTmpl.ExecuteTemplate(w, "tail", view); err != nil {
		log.Printf("Error rendering encrypted paste %s: %v", rec.Hash, err)
	}
}
