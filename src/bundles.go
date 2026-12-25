package main

import (
	"archive/zip"
	"cmp"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"mime"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// A bundle shares several files under one link, /b/{id}. It only refers to
// them: each keeps its own expiry and view limit, and drops out of the
// bundle when it goes. A bundle with nothing left is removed.

const (
	maxBundleFiles = 200
	maxBundleTitle = 100
	// Thumbnails are the images themselves, so larger ones get an icon.
	maxThumbSize = 10 << 20
	// Longest file name in a zip, in bytes.
	maxZipName = 200
)

type BundleRecord struct {
	ID          string    `json:"id"`
	Title       string    `json:"title,omitempty"`
	Hashes      []string  `json:"hashes"`
	CreatedTime time.Time `json:"created_time"`
}

func (b BundleRecord) key() string        { return b.ID }
func (b BundleRecord) created() time.Time { return b.CreatedTime }
func (b BundleRecord) expiry() time.Time  { return time.Time{} }

// keepHashes drops the members keep rejects. It copies the slice, which
// other copies of the record share.
func (b *BundleRecord) keepHashes(keep func(hash string) bool) (changed bool) {
	kept := make([]string, 0, len(b.Hashes))
	for _, h := range b.Hashes {
		if keep(h) {
			kept = append(kept, h)
		}
	}
	changed = len(kept) != len(b.Hashes)
	b.Hashes = kept
	return changed
}

// prepareBundle drops members that were gone when the server started, and
// bundles that had no others.
func (s *Server) prepareBundle(b *BundleRecord) (keep, changed bool) {
	changed = b.keepHashes(s.files.has)
	return len(b.Hashes) > 0, changed
}

// removeFromBundles runs after a file is gone, however that happened. The
// hash leaves every bundle, so a later file that happens to be given the
// same ID can't show up in one. Callers must not hold a store lock.
func (s *Server) removeFromBundles(hash string) {
	if s.bundles == nil {
		return
	}
	for _, b := range s.bundles.list() {
		if !slices.Contains(b.Hashes, hash) {
			continue
		}
		_, _, removed, err := s.bundles.updateOrRemove(b.ID, func(b *BundleRecord) bool {
			b.keepHashes(func(h string) bool { return h != hash })
			return len(b.Hashes) == 0
		})
		if err != nil {
			log.Printf("Error removing %s from bundle %s: %v", hash, b.ID, err)
		} else if removed {
			log.Printf("Deleted bundle %s: its last file is gone", b.ID)
		}
	}
}

// bundleFiles returns the bundle's files that still exist, in order.
func (s *Server) bundleFiles(b BundleRecord) []FileRecord {
	files := make([]FileRecord, 0, len(b.Hashes))
	for _, hash := range b.Hashes {
		if rec, ok := s.files.get(hash); ok {
			files = append(files, rec)
		}
	}
	return files
}

func totalSize(files []FileRecord) (n int64) {
	for _, f := range files {
		n += f.Size
	}
	return n
}

// bundlesHandler serves /api/bundles: GET lists bundles, POST makes one.
func (s *Server) bundlesHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.requireAuth(s.listBundles)(w, r)
	case http.MethodPost:
		s.requireAccess(accessUpload, s.createBundle)(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

type bundleInfo struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	URL         string    `json:"url"`
	CreatedTime time.Time `json:"created_time"`
	FileCount   int       `json:"file_count"`
	Size        int64     `json:"size"`
}

func (s *Server) listBundles(w http.ResponseWriter, r *http.Request) {
	infos := []bundleInfo{}
	for _, b := range s.bundles.list() {
		files := s.bundleFiles(b)
		if len(files) == 0 {
			continue // about to be removed
		}
		infos = append(infos, bundleInfo{
			ID:          b.ID,
			Title:       b.Title,
			URL:         "/b/" + b.ID,
			CreatedTime: b.CreatedTime,
			FileCount:   len(files),
			Size:        totalSize(files),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "bundles": infos})
}

func (s *Server) createBundle(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, message string) {
		writeJSON(w, status, map[string]any{"success": false, "error": message})
	}
	var req struct {
		Hashes []string `json:"hashes"`
		Title  string   `json:"title"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(http.StatusBadRequest, "Invalid request")
		return
	}
	title := strings.TrimSpace(req.Title)
	if utf8.RuneCountInString(title) > maxBundleTitle {
		fail(http.StatusBadRequest, fmt.Sprintf("Title must be at most %d characters", maxBundleTitle))
		return
	}
	var hashes []string
	seen := make(map[string]bool)
	for _, h := range req.Hashes {
		if !seen[h] {
			seen[h] = true
			hashes = append(hashes, h)
		}
	}
	if len(hashes) == 0 || len(hashes) > maxBundleFiles {
		fail(http.StatusBadRequest, fmt.Sprintf("A bundle holds between 1 and %d files", maxBundleFiles))
		return
	}

	// A bundle shows its files' names and contents. Upload-only keys can't
	// read stored files, so they may bundle just what they uploaded; to
	// them, other files look missing.
	anyFile, keyID := s.authorized(r), requestKeyID(r)
	for _, h := range hashes {
		rec, ok := s.files.get(h)
		if !ok || !anyFile && rec.KeyID != keyID {
			fail(http.StatusNotFound, "File not found: "+h)
			return
		}
		if rec.Paste && rec.Encrypted {
			fail(http.StatusBadRequest, "Encrypted pastes can't be bundled: their key is only in their own link")
			return
		}
	}

	rec := BundleRecord{Title: title, Hashes: hashes, CreatedTime: time.Now()}
	for {
		// A bundle opens many files at once, so a short HASH_LENGTH
		// doesn't apply to it.
		rec.ID = randomID(max(s.cfg.HashLength, defaultHashLength))
		err := s.bundles.add(rec)
		if errors.Is(err, errKeyTaken) {
			continue
		}
		if err != nil {
			log.Printf("Error saving bundle: %v", err)
			fail(http.StatusInternalServerError, "Failed to save bundle")
			return
		}
		break
	}
	// Files that went between the check and the add were not in any bundle
	// yet when removeFromBundles looked.
	count := len(hashes)
	for _, h := range hashes {
		if !s.files.has(h) {
			s.removeFromBundles(h)
			count--
		}
	}
	if count == 0 {
		fail(http.StatusNotFound, "The files no longer exist")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "bundle": map[string]any{
		"id":         rec.ID,
		"title":      rec.Title,
		"url":        absoluteURL(r, "/b/"+rec.ID),
		"file_count": count,
	}})
}

// bundleHandler serves DELETE /api/bundles/{id}, which leaves the files.
func (s *Server) bundleHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		w.Header().Set("Allow", "DELETE")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id := r.PathValue("id")
	_, found, err := s.bundles.take(id)
	if err != nil {
		log.Printf("Error deleting bundle %s: %v", id, err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "Failed to delete bundle"})
		return
	}
	if !found {
		writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "error": "Bundle not found"})
		return
	}
	log.Printf("Deleted bundle: %s", id)
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

// openBundle finds the bundle of a public GET or HEAD request, answering
// the request itself when there is none to show.
func (s *Server) openBundle(w http.ResponseWriter, r *http.Request) (BundleRecord, []FileRecord, bool) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return BundleRecord{}, nil, false
	}
	if b, ok := s.bundles.get(r.PathValue("id")); ok {
		if files := s.bundleFiles(b); len(files) > 0 {
			return b, files, true
		}
	}
	renderNotFound(w)
	return BundleRecord{}, nil, false
}

// zippable reports whether "Download all" includes f. A view-limited file
// must be opened knowingly, and ciphertext is useless outside its page.
func zippable(f FileRecord) bool { return f.MaxViews == 0 && !f.Encrypted }

// hasThumb reports whether the gallery shows f itself as its thumbnail.
func hasThumb(f FileRecord) bool {
	mediaType, _, _ := mime.ParseMediaType(mime.TypeByExtension(f.ext()))
	return f.MaxViews == 0 && !f.Encrypted && !f.Paste && f.Size <= maxThumbSize &&
		strings.HasPrefix(mediaType, "image/") && inlineContentTypes[mediaType]
}

// bundleThumbHandler serves a member image for the gallery without counting
// a view. It answers only for files hasThumb allows, none of which has a
// view limit to get around.
func (s *Server) bundleThumbHandler(w http.ResponseWriter, r *http.Request) {
	_, files, ok := s.openBundle(w, r)
	if !ok {
		return
	}
	i := slices.IndexFunc(files, func(f FileRecord) bool { return f.Hash == r.PathValue("hash") })
	if i < 0 || !hasThumb(files[i]) {
		http.NotFound(w, r)
		return
	}
	f, info, ok := s.openFile(files[i])
	if !ok {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Cache-Control", "private, no-cache")
	// Keeps other sites from embedding the uncounted URL.
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	serveContent(w, r, files[i], f, info)
}

// bundleZipHandler streams the bundle's zippable files as one zip, using a
// view of each.
func (s *Server) bundleZipHandler(w http.ResponseWriter, r *http.Request) {
	b, files, ok := s.openBundle(w, r)
	if !ok {
		return
	}
	files = slices.DeleteFunc(files, func(f FileRecord) bool { return !zippable(f) })
	if len(files) == 0 {
		renderPage(w, http.StatusNotFound, page{Title: "Nothing to download", Message: "The files in this bundle can only be opened one by one."})
		return
	}
	name := "teacup-" + b.ID + ".zip"
	if b.Title != "" {
		name = zipEntryName(b.Title) + ".zip"
	}
	h := w.Header()
	h.Set("Content-Type", "application/zip")
	h.Set("Content-Disposition", cmp.Or(mime.FormatMediaType("attachment", map[string]string{"filename": name}), "attachment"))
	h.Set("Content-Security-Policy", downloadCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		return
	}

	count := !s.authorized(r) // like single downloads, the owner's don't count
	zw := zip.NewWriter(w)
	used := make(map[string]bool)
	for _, rec := range files {
		if err := s.addToZip(zw, rec, used, count); err != nil {
			log.Printf("Error sending bundle %s: %v", b.ID, err)
			// Break the connection off, so the client can't take the
			// truncated zip for a complete one.
			panic(http.ErrAbortHandler)
		}
	}
	if err := zw.Close(); err != nil {
		panic(http.ErrAbortHandler)
	}
}

// addToZip appends one file. Files are opened one at a time, and one that
// was deleted since the zip was started is left out.
func (s *Server) addToZip(zw *zip.Writer, rec FileRecord, used map[string]bool, count bool) error {
	if _, ok := s.files.get(rec.Hash); !ok {
		return nil
	}
	f, _, ok := s.openFile(rec)
	if !ok {
		if s.files.has(rec.Hash) {
			return fmt.Errorf("%s could not be opened", rec.Hash)
		}
		return nil
	}
	defer f.Close()
	method := zip.Deflate
	if compressedExts[strings.ToLower(rec.ext())] {
		method = zip.Store
	}
	dst, err := zw.CreateHeader(&zip.FileHeader{
		Name:     uniqueName(zipEntryName(rec.Filename), used),
		Method:   method,
		Modified: rec.UploadTime,
	})
	if err != nil {
		return err
	}
	if count {
		s.countView(rec.Hash)
	}
	_, err = io.Copy(dst, f)
	return err
}

// compressedExts are types that deflating again wouldn't shrink.
var compressedExts = func() map[string]bool {
	m := make(map[string]bool)
	for _, ext := range strings.Fields(`.png .jpg .jpeg .gif .webp .avif .heic .jxl
		.mp4 .m4v .mov .mkv .webm .avi .mp3 .m4a .aac .ogg .opus .flac
		.zip .gz .tgz .bz2 .xz .zst .br .7z .rar .jar .apk .dmg
		.docx .xlsx .pptx .odt .ods .odp .epub .pdf .woff .woff2`) {
		m[ext] = true
	}
	return m
}()

// zipEntryName reduces an uploaded file's name to a plain file name that
// can't leave the directory a zip is extracted to and that Windows accepts.
func zipEntryName(name string) string {
	name = strings.ToValidUTF8(name, "_")
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	name = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsControl(r), unicode.Is(unicode.Bidi_Control, r):
			return -1
		case strings.ContainsRune(`<>:"|?*`, r):
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	if name == "" {
		return "file"
	}
	stem, _, _ := strings.Cut(name, ".")
	switch stem = strings.ToUpper(strings.TrimSpace(stem)); stem {
	case "CON", "PRN", "AUX", "NUL":
		name = "_" + name
	default:
		if len(stem) == 4 && (stem[:3] == "COM" || stem[:3] == "LPT") && stem[3] >= '1' && stem[3] <= '9' {
			name = "_" + name
		}
	}
	if len(name) > maxZipName {
		stem, ext := splitExt(name)
		if len(ext) > 20 {
			stem, ext = name, ""
		}
		// Cutting may split a character; ToValidUTF8 drops the remains.
		name = strings.ToValidUTF8(stem[:maxZipName-len(ext)], "") + ext
	}
	return name
}

// uniqueName returns name, numbered when it is already used. Names that
// differ only in case count as the same: they would overwrite each other on
// macOS and Windows.
func uniqueName(name string, used map[string]bool) string {
	stem, ext := splitExt(name)
	candidate := name
	for n := 2; used[strings.ToLower(candidate)]; n++ {
		candidate = fmt.Sprintf("%s (%d)%s", stem, n, ext)
	}
	used[strings.ToLower(candidate)] = true
	return candidate
}

// splitExt splits off the extension, taking ".bashrc" as a name without one.
func splitExt(name string) (stem, ext string) {
	ext = filepath.Ext(name)
	if ext == name {
		return name, ""
	}
	return strings.TrimSuffix(name, ext), ext
}

const bundleStyle = `
:root { --b-page: #f8fafc; --b-card: #fff; --b-text: #0f172a; --b-muted: #475569; --b-border: #e2e8f0; --b-fill: #f1f5f9; --b-primary: #2563eb; --b-on-primary: #fff; }
.dark { color-scheme: dark; --b-page: #020817; --b-card: #0b1220; --b-text: #f8fafc; --b-muted: #94a3b8; --b-border: #1e293b; --b-fill: #1e293b; --b-primary: #3b82f6; --b-on-primary: #0b1220; }
body { background: var(--b-page); color: var(--b-text); }
main.bundle { box-sizing: border-box; max-width: 64rem; margin: 0 auto; padding: 1.5rem 1rem 3rem; background: none; border: 0; }
.bundle header { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .75rem 1rem; margin-bottom: 1rem; }
.bundle h1 { margin: 0; overflow-wrap: anywhere; }
.bundle p { margin: 0; color: var(--b-muted); }
.bundle .note { margin-bottom: 1rem; font-size: .875rem; }
.bundle .button { background: var(--b-primary); color: var(--b-on-primary); }
.bundle ul { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(auto-fill, minmax(9.5rem, 1fr)); gap: .75rem; }
.bundle li a { display: block; height: 100%; box-sizing: border-box; overflow: hidden; background: var(--b-card); color: inherit; border: 1px solid var(--b-border); border-radius: .5rem; text-decoration: none; }
.bundle li a:hover { border-color: var(--b-primary); }
.bundle a:focus-visible { outline: 2px solid var(--b-primary); outline-offset: 2px; }
.bundle .thumb { display: flex; flex-direction: column; align-items: center; justify-content: center; gap: .25rem; aspect-ratio: 4 / 3; background: var(--b-fill); color: var(--b-muted); font-size: .75rem; font-weight: 500; }
.bundle .thumb img { width: 100%; height: 100%; object-fit: cover; }
.bundle .info { display: block; padding: .5rem .625rem .625rem; font-size: .8125rem; line-height: 1.4; }
.bundle .name { display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; overflow: hidden; overflow-wrap: anywhere; font-size: .875rem; font-weight: 500; }
.bundle .meta { display: block; color: var(--b-muted); }
`

// bundleThemeScript applies the theme picked in the web UI. It is inlined
// and allowed by its hash, so the page can run no other script.
var bundleThemeScript, bundleCSP = func() (template.HTML, string) {
	js := staticAssets["theme.js"].data
	sum := sha256.Sum256(js)
	return template.HTML("<script>" + string(js) + "</script>"),
		"default-src 'none'; script-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'; style-src 'unsafe-inline'; img-src 'self'; form-action 'none'; frame-ancestors 'none'; base-uri 'none'"
}()

var bundleTmpl = template.Must(template.New("bundle").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex, nofollow"><title>{{.Title}} · teacup</title><link rel="icon" href="/static/icon.svg">
{{.ThemeScript}}<style>` + pageStyle + bundleStyle + `</style></head>
<body><main class="bundle">
<header><div><h1>{{.Title}}</h1><p>{{.Summary}}</p></div>
{{with .ZipURL}}<a class="button" href="{{.}}" rel="nofollow">Download all{{with $.ZipSize}} ({{.}}){{end}}</a>{{end}}</header>
{{with .Note}}<p class="note">{{.}}</p>{{end}}
<ul>{{range .Files}}
<li><a href="{{.URL}}" title="{{.Name}}"><span class="thumb">
{{- if .Thumb}}<img src="{{.Thumb}}" alt="" loading="lazy" decoding="async">
{{- else}}<svg width="32" height="32" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
{{- if eq .Icon "lock"}}<rect x="5" y="11" width="14" height="10" rx="2"/><path d="M8 11V7a4 4 0 0 1 8 0v4"/>
{{- else}}<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8zM14 3v5h5"/>{{if eq .Icon "text"}}<path d="M9 13h6M9 17h4"/>{{end}}
{{- end}}</svg>{{with .Kind}}<span>{{.}}</span>{{end}}
{{- end}}</span>
<span class="info"><span class="name">{{.Name}}</span><span class="meta">{{.Size}}</span><span class="meta">{{.Expiry}}</span>
{{- with .Limit}}<span class="meta">{{.}}</span>{{end}}</span></a></li>{{end}}
</ul>
</main></body></html>`))

type bundleItem struct {
	URL, Name, Thumb, Icon, Kind string
	Size, Expiry, Limit          string
}

// bundlePageHandler renders the public gallery. It uses no views.
func (s *Server) bundlePageHandler(w http.ResponseWriter, r *http.Request) {
	b, files, ok := s.openBundle(w, r)
	if !ok {
		return
	}
	now := time.Now()
	items := make([]bundleItem, 0, len(files))
	var zipped []FileRecord
	limited, encrypted := 0, 0
	for _, f := range files {
		items = append(items, newBundleItem(b.ID, f, now))
		switch {
		case zippable(f):
			zipped = append(zipped, f)
		case f.MaxViews > 0:
			limited++
		default:
			encrypted++
		}
	}
	data := map[string]any{
		"Title":       cmp.Or(b.Title, "Shared files"),
		"Summary":     countNoun(len(files), "file") + ", " + formatBytes(totalSize(files)),
		"Files":       items,
		"Note":        zipNote(limited, encrypted, len(zipped) > 0),
		"ThemeScript": bundleThemeScript,
	}
	if len(zipped) > 0 {
		data["ZipURL"] = "/b/" + b.ID + "/zip"
		if len(zipped) < len(files) {
			data["ZipSize"] = countNoun(len(zipped), "file")
		}
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", bundleCSP)
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("X-Frame-Options", "DENY")
	if err := bundleTmpl.Execute(w, data); err != nil {
		log.Printf("Error rendering bundle %s: %v", b.ID, err)
	}
}

func newBundleItem(bundleID string, f FileRecord, now time.Time) bundleItem {
	it := bundleItem{
		URL:    "/f/" + f.Hash,
		Name:   f.Filename,
		Icon:   "file",
		Size:   formatBytes(f.Size),
		Expiry: expiryText(f, now),
	}
	if ext := strings.TrimPrefix(f.ext(), "."); len(ext) <= 6 {
		it.Kind = strings.ToUpper(ext)
	}
	switch {
	case f.Encrypted:
		it.Icon, it.Kind = "lock", "Encrypted"
	case f.Paste:
		it.URL, it.Icon = "/p/"+f.Hash, "text"
	case hasThumb(f):
		it.Thumb = "/b/" + bundleID + "/thumb/" + f.Hash
	}
	if f.MaxViews > 0 {
		it.Limit = countNoun(f.viewsLeft(), "view") + " left"
	}
	return it
}

// zipNote says which files "Download all" leaves out.
func zipNote(limited, encrypted int, zip bool) string {
	var parts []string
	if limited > 0 {
		parts = append(parts, countNoun(limited, "view-limited file"))
	}
	if encrypted > 0 {
		parts = append(parts, countNoun(encrypted, "encrypted file"))
	}
	if len(parts) == 0 {
		return ""
	}
	if !zip {
		return "View-limited and encrypted files can't be downloaded together. Open each one individually."
	}
	them := "them"
	if limited+encrypted == 1 {
		them = "it"
	}
	return "Download all leaves out " + strings.Join(parts, " and ") + ". Open " + them + " individually."
}

func countNoun(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// expiryText says roughly how long f has left, rounding down.
func expiryText(f FileRecord, now time.Time) string {
	if f.Permanent {
		return "Never expires"
	}
	left := f.expiry().Sub(now)
	switch {
	case left < time.Minute:
		return "Expires in under a minute"
	case left < time.Hour:
		return "Expires in " + countNoun(int(left/time.Minute), "minute")
	case left < 48*time.Hour:
		return "Expires in " + countNoun(int(left/time.Hour), "hour")
	}
	return "Expires in " + countNoun(int(left/(24*time.Hour)), "day")
}
