package main

import (
	"fmt"
	"html/template"
	"math"
	"net/http"
	"time"
)

// pageCSP covers the small server-rendered pages: only teacup's own
// scripts, and forms may only post back to teacup.
const pageCSP = "default-src 'none'; script-src 'self'; style-src 'unsafe-inline'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

// nonceCSP is for pages that show uploaded content. Uploads share teacup's
// origin, so 'self' would let injected markup load one as a script; here
// only tags carrying the nonce run. connect-src is for the live status and
// for fetching the content itself.
func nonceCSP(nonce, imgSrc, mediaSrc string) string {
	return "default-src 'none'; script-src 'nonce-" + nonce + "'; style-src 'unsafe-inline'; img-src " + imgSrc + "; media-src " + mediaSrc + "; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"
}

// pageStyle is the look shared by every public page. The color tokens are
// those of web/app.css; theme.js puts the dark class on the root element.
const pageStyle = `
:root { color-scheme: light; --page: 210 40% 98%; --background: 0 0% 100%; --foreground: 222.2 84% 4.9%; --card: 0 0% 100%; --primary: 221.2 83.2% 53.3%; --primary-foreground: 210 40% 98%; --secondary: 210 40% 96.1%; --muted: 210 40% 96.1%; --muted-foreground: 215.4 16.3% 46.9%; --border: 214.3 31.8% 91.4%; --input: 214.3 31.8% 91.4%; --ring: 221.2 83.2% 53.3%; --danger: #dc2626; --warn-bg: #fef3c7; --warn-fg: #78350f; --err-bg: #fee2e2; --err-fg: #991b1b; }
:root.dark { color-scheme: dark; --page: 222.2 84% 4.9%; --background: 222.2 84% 4.9%; --foreground: 210 40% 98%; --card: 222.2 47% 8%; --primary: 217.2 91.2% 59.8%; --primary-foreground: 222.2 47.4% 11.2%; --secondary: 217.2 32.6% 17.5%; --muted: 217.2 32.6% 17.5%; --muted-foreground: 215 20.2% 65.1%; --border: 217.2 32.6% 17.5%; --input: 217.2 32.6% 22%; --ring: 217.2 91.2% 59.8%; --warn-bg: #422006; --warn-fg: #fde68a; --err-bg: #450a0a; --err-fg: #fecaca; }
* { box-sizing: border-box; }
[hidden] { display: none !important; }
body { font: 15px/1.5 system-ui, sans-serif; margin: 0; background: hsl(var(--page)); color: hsl(var(--foreground)); }
a { color: hsl(var(--primary)); }
:focus-visible { outline: 2px solid hsl(var(--ring)); outline-offset: 2px; }
.site { display: flex; align-items: center; justify-content: space-between; padding: .5rem 1rem; background: hsl(var(--card)); border-bottom: 1px solid hsl(var(--border)); }
.site .mark { display: flex; align-items: center; gap: .5rem; font-weight: 600; color: inherit; text-decoration: none; border-radius: .25rem; }
.site .mark img { width: 1.5rem; height: 1.5rem; display: block; }
.site .theme { display: grid; place-items: center; width: 2rem; height: 2rem; padding: 0; border: 0; border-radius: .375rem; background: none; color: hsl(var(--muted-foreground)); cursor: pointer; }
.site .theme:hover { background: hsl(var(--muted)); color: hsl(var(--foreground)); }
.site .theme svg { width: 1.125rem; height: 1.125rem; fill: none; stroke: currentColor; stroke-width: 2; stroke-linecap: round; stroke-linejoin: round; }
main { width: calc(100% - 2rem); max-width: 34rem; margin: 10vh auto 2rem; padding: 1.5rem; background: hsl(var(--card)); border: 1px solid hsl(var(--border)); border-radius: .5rem; }
h1 { font-size: 1.25rem; line-height: 1.35; margin: 0 0 .5rem; overflow-wrap: anywhere; }
p { color: hsl(var(--muted-foreground)); margin: 0 0 1.25rem; overflow-wrap: anywhere; }
button, .button { display: inline-block; font: inherit; font-weight: 500; line-height: 1.5; padding: .4375rem 1rem; border-radius: .375rem; border: 1px solid transparent; background: hsl(var(--primary)); color: hsl(var(--primary-foreground)); cursor: pointer; text-decoration: none; }
button:hover, .button:hover { background: hsl(var(--primary) / .9); }
button:disabled { opacity: .5; cursor: default; }
button.danger { background: var(--danger); color: #fff; }
button.secondary, .button.secondary { background: hsl(var(--background)); border-color: hsl(var(--input)); color: hsl(var(--foreground)); }
button.secondary:hover, .button.secondary:hover { background: hsl(var(--muted)); }
main > p:last-child { margin-bottom: 0; }
#expires, #views { white-space: nowrap; }
.notice { margin: 0 0 1.25rem; padding: .625rem .875rem; border-radius: .375rem; background: var(--warn-bg); color: var(--warn-fg); overflow-wrap: anywhere; }
.notice.error { background: var(--err-bg); color: var(--err-fg); }
@media (max-width: 480px) { main { margin-top: 1rem; padding: 1.25rem; } }
`

// pageParts are the templates every public page builds on. Their argument
// is the page's script nonce, empty under pageCSP.
//
//	pageHead    metadata, favicon, pageStyle and the scripts for <head>
//	pageHeader  the bar with the teacup mark and theme button
//	fileStatus  a file's live expiry and views left; takes a fileStatus
var pageParts = template.Must(template.New("parts").Parse(`
{{define "pageHead"}}<meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex"><link rel="icon" href="/static/icon.svg" type="image/svg+xml">
<script src="/static/theme.js"{{with .}} nonce="{{.}}"{{end}}></script>
<script src="/static/page.js"{{with .}} nonce="{{.}}"{{end}} defer></script>
<style>` + pageStyle + `</style>{{end}}

{{define "pageHeader"}}<header class="site"><a class="mark" href="/"><img src="/static/icon.svg" alt="">Teacup</a>
<button type="button" class="theme" id="theme" hidden>
<svg data-theme="light" viewBox="0 0 24 24" aria-hidden="true" hidden><circle cx="12" cy="12" r="4"/><path d="M12 3v1m0 16v1m9-9h-1M4 12H3m15.4 6.4-.7-.7M6.3 6.3l-.7-.7m12.8 0-.7.7M6.3 17.7l-.7.7"/></svg>
<svg data-theme="dark" viewBox="0 0 24 24" aria-hidden="true" hidden><path d="M20.4 15.4A9 9 0 0 1 8.6 3.6 9 9 0 1 0 20.4 15.4z"/></svg>
<svg data-theme="system" viewBox="0 0 24 24" aria-hidden="true" hidden><path d="M9.8 17 9 20l-1 1h8l-1-1-.8-3M3 13h18M5 17h14a2 2 0 0 0 2-2V5a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2z"/></svg>
</button></header>{{end}}

{{define "fileStatus"}}<span id="status-line"{{with .Path}} data-status="{{.}}"{{end}}>
{{- if .Deleted}}deleted from the server{{else -}}
<time id="expires"{{if not .Expires.IsZero}} datetime="{{.Datetime}}" title="{{.Exact}}" data-left="{{.Seconds}}"{{end}}>{{.ExpiresIn}}</time>
{{- if .Limited}} · <span id="views">{{.Views}}</span>{{end}}{{end}}</span>{{end}}
`))

// newPageTmpl parses a page that can use pageParts.
func newPageTmpl(name, text string) *template.Template {
	return template.Must(template.Must(pageParts.Clone()).New(name).Parse(text))
}

// pageTmpl renders a message with an optional single-button POST form.
var pageTmpl = newPageTmpl("page", `<!DOCTYPE html>
<html lang="en"><head><title>{{.Title}} · teacup</title>{{template "pageHead" ""}}</head>
<body>{{template "pageHeader"}}<main>
<h1>{{.Title}}</h1>
<p>{{.Message}}</p>
{{with .Form}}<form method="post" action="{{.Action}}">
{{range $k, $v := .Fields}}<input type="hidden" name="{{$k}}" value="{{$v}}">{{end}}
<button{{if .Danger}} class="danger"{{end}}>{{.Button}}</button>
</form>{{end}}
</main></body></html>`)

// fileStatus is what a page shows about a file's remaining life. page.js
// keeps it current from Path, unless that is empty.
type fileStatus struct {
	Path    string
	Expires time.Time // zero when permanent
	Limited bool
	Left    int // views left, when Limited
	Deleted bool
}

func newFileStatus(rec FileRecord) fileStatus {
	return fileStatus{
		Path:    "/f/" + rec.Hash + "/status",
		Expires: rec.expiry(),
		Limited: rec.MaxViews > 0,
		Left:    rec.viewsLeft(),
	}
}

func (f fileStatus) Datetime() string  { return f.Expires.UTC().Format(time.RFC3339) }
func (f fileStatus) Exact() string     { return f.Expires.UTC().Format("2 Jan 2006 15:04 UTC") }
func (f fileStatus) Seconds() int64    { return secondsLeft(f.Expires) }
func (f fileStatus) ExpiresIn() string { return expiresIn(f.Expires, time.Now()) }
func (f fileStatus) Views() string     { return countViews(f.Left) }

// secondsLeft rounds up, so a page never asks for news before the expiry.
func secondsLeft(at time.Time) int64 {
	return max(0, int64(math.Ceil(time.Until(at).Seconds())))
}

func countViews(n int) string {
	if n == 1 {
		return "1 view left"
	}
	return fmt.Sprintf("%d views left", n)
}

// expiresIn words a file's remaining time; page.js does the same. Minutes
// round up, so a fresh 3 hour upload reads "3h".
func expiresIn(at, now time.Time) string {
	if at.IsZero() {
		return "never expires"
	}
	left := at.Sub(now)
	if left <= 0 {
		return "expired"
	}
	if left <= time.Minute {
		return fmt.Sprintf("expires in %ds", int(math.Ceil(left.Seconds())))
	}
	mins := int(math.Ceil(left.Minutes()))
	pair := func(a int, unitA string, b int, unitB string) string {
		if b == 0 {
			return fmt.Sprintf("expires in %d%s", a, unitA)
		}
		return fmt.Sprintf("expires in %d%s %d%s", a, unitA, b, unitB)
	}
	switch {
	case mins < 60:
		return pair(mins, "m", 0, "")
	case mins < 24*60:
		return pair(mins/60, "h", mins%60, "m")
	default:
		return pair(mins/(24*60), "d", mins/60%24, "h")
	}
}

type page struct {
	Title, Message string
	Form           *pageForm
}

type pageForm struct {
	Action, Button string
	Fields         map[string]string
	Danger         bool
}

func renderPage(w http.ResponseWriter, status int, p page) {
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", pageCSP)
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	pageTmpl.Execute(w, p)
}

func renderNotFound(w http.ResponseWriter) {
	renderPage(w, http.StatusNotFound, page{Title: "Not found", Message: "This link doesn't exist, has expired or was already viewed."})
}

// viewLimitPage asks before a view-limited file is revealed, so link
// previews and prefetchers that only GET don't use up views. left is how
// many views remain, including the one the button uses.
func viewLimitPage(w http.ResponseWriter, action, what string, left int) {
	p := page{
		Title:   "View once",
		Message: "This " + what + " is deleted as soon as it is opened. Continue only if you're the intended recipient.",
		Form:    &pageForm{Action: action, Button: "Open " + what},
	}
	if left > 1 {
		p.Title = "Limited views"
		p.Message = fmt.Sprintf("This %s can be opened %d more times, then it is deleted. Continue only if you're the intended recipient.", what, left)
	}
	renderPage(w, http.StatusOK, p)
}
