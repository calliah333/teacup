package main

import (
	"fmt"
	"html/template"
	"net/http"
)

// pageCSP covers the small server-rendered pages: no script, forms may
// only post back to teacup.
const pageCSP = "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

const pageStyle = `
:root { color-scheme: light dark; }
body { font: 15px/1.5 system-ui, sans-serif; margin: 0; background: #f8fafc; color: #0f172a; }
main { max-width: 32rem; margin: 15vh auto; padding: 2rem; background: #fff; border: 1px solid #e2e8f0; border-radius: .5rem; }
h1 { font-size: 1.25rem; margin: 0 0 .5rem; }
p { color: #475569; margin: 0 0 1.25rem; word-break: break-word; }
button, .button { font: inherit; font-weight: 500; padding: .5rem 1rem; border-radius: .375rem; border: 0; background: #2563eb; color: #fff; cursor: pointer; text-decoration: none; }
button.danger { background: #dc2626; }
@media (prefers-color-scheme: dark) {
body { background: #020617; color: #e2e8f0; }
main { background: #0f172a; border-color: #1e293b; }
p { color: #94a3b8; }
button, .button { background: #3b82f6; }
button.danger { background: #ef4444; }
}
`

// pageTmpl renders a message with an optional single-button POST form.
var pageTmpl = template.Must(template.New("page").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex"><title>{{.Title}} · teacup</title><style>` + pageStyle + `</style></head>
<body><main>
<h1>{{.Title}}</h1>
<p>{{.Message}}</p>
{{with .Form}}<form method="post" action="{{.Action}}">
{{range $k, $v := .Fields}}<input type="hidden" name="{{$k}}" value="{{$v}}">{{end}}
<button{{if .Danger}} class="danger"{{end}}>{{.Button}}</button>
</form>{{end}}
</main></body></html>`))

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
