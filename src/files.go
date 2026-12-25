package main

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type FileRecord struct {
	Hash       string    `json:"hash"`
	Filename   string    `json:"filename"`
	UploadTime time.Time `json:"upload_time"`
	FilePath   string    `json:"file_path"`
	TTLSeconds int64     `json:"ttl_seconds,omitempty"`
	Permanent  bool      `json:"permanent,omitempty"`
	// Size is the file's length on disk, counted against MAX_STORAGE_MB.
	Size int64 `json:"size"`
	// Views counts opens. With MaxViews > 0 the file is deleted when
	// Views reaches it.
	Views    int `json:"views,omitempty"`
	MaxViews int `json:"max_views,omitempty"`
	// Paste files are text shown on the /p/ viewer page.
	Paste bool `json:"paste,omitempty"`
	// Encrypted files hold ciphertext that only the browser can read, with
	// the key from the link's fragment (pastes) or a password (other files).
	Encrypted bool `json:"encrypted,omitempty"`
	// Language is what the paste was said to be, a name from languages.
	// Empty leaves it to the filename, or to detection for .txt.
	Language string `json:"language,omitempty"`
	// DeleteTokenHash is the hex SHA-256 of the token in the deletion URL.
	// Files uploaded before deletion URLs existed have none.
	DeleteTokenHash string `json:"delete_token_sha256,omitempty"`
	// KeyID is the delegated API key that uploaded the file, which may have
	// been revoked since. Empty for the owner.
	KeyID string `json:"key_id,omitempty"`
}

func (f FileRecord) key() string        { return f.Hash }
func (f FileRecord) created() time.Time { return f.UploadTime }
func (f FileRecord) expiry() time.Time {
	if f.Permanent {
		return time.Time{}
	}
	return f.UploadTime.Add(time.Duration(f.TTLSeconds) * time.Second)
}
func (f FileRecord) ext() string { return filepath.Ext(f.FilePath) }

// pagePath is the page people are sent to: the viewer for pastes, the
// landing page for other files.
func (f FileRecord) pagePath() string {
	if f.Paste {
		return "/p/" + f.Hash
	}
	return "/f/" + f.Hash
}

// rawPath is where the file itself is served, escaped because the extension
// is whatever the uploader's file had.
func (f FileRecord) rawPath() string {
	return (&url.URL{Path: "/" + f.Hash + f.ext()}).EscapedPath()
}

// viewsLeft is how many more times a view-limited file can be opened.
func (f FileRecord) viewsLeft() int { return f.MaxViews - f.Views }

// uploadsIn returns the names of the files in dir, without the stores'
// own files and hidden ones.
func uploadsIn(dir string) (map[string]bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	names := make(map[string]bool)
	for _, e := range entries {
		name := e.Name()
		stem, _, _ := strings.Cut(name, ".")
		if e.Type().IsRegular() && !slices.Contains([]string{"", "files", "urls", "apikeys", "bundles"}, stem) {
			names[name] = true
		}
	}
	return names, nil
}

// prepareFile drops records whose file is gone, fills in sizes and
// defaults missing from older records, and counts the kept files against
// the storage cap. It runs before any expiry timer, so the count can't
// miss a file that is removed right after loading.
func (s *Server) prepareFile(f *FileRecord) (keep, changed bool) {
	info, err := os.Stat(f.FilePath)
	if os.IsNotExist(err) {
		return false, false
	}
	if err == nil && f.Size != info.Size() {
		f.Size = info.Size()
		changed = true
	}
	if !f.Permanent && f.TTLSeconds <= 0 {
		f.TTLSeconds = int64(s.cfg.DefaultTTL / time.Second)
		changed = true
	}
	s.storageMu.Lock()
	s.usedBytes += f.Size
	s.storageMu.Unlock()
	return true, changed
}

// removeFile deletes f from disk and returns its bytes to the storage cap.
// Callers remove f's record from the store first, so each file is removed
// once.
func (s *Server) removeFile(f FileRecord) {
	if err := os.Remove(f.FilePath); err != nil && !os.IsNotExist(err) {
		log.Printf("Error deleting file %s: %v", f.FilePath, err)
	}
	s.releaseStorage(f.Size)
}

// reserveStorage claims n bytes before a file is written, failing when that
// would exceed MAX_STORAGE_MB. Claiming up front keeps concurrent uploads
// from overshooting the cap together.
func (s *Server) reserveStorage(n int64) bool {
	s.storageMu.Lock()
	defer s.storageMu.Unlock()
	if s.cfg.MaxStorage > 0 && s.usedBytes+n > s.cfg.MaxStorage {
		return false
	}
	s.usedBytes += n
	return true
}

func (s *Server) releaseStorage(n int64) {
	s.storageMu.Lock()
	s.usedBytes -= n
	s.storageMu.Unlock()
}

// randomID returns length characters of lowercase unpadded base32 drawn from crypto/rand.
func randomID(length int) string {
	b := make([]byte, (length*5+7)/8)
	rand.Read(b) // Never fails since Go 1.24; it crashes the program instead.
	return idEncoding.EncodeToString(b)[:length]
}

func tokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// uploadFailure is an upload error and the HTTP status it maps to.
type uploadFailure struct {
	status  int
	message string
}

type uploadedFile struct {
	Hash        string `json:"hash"`
	Filename    string `json:"filename"`
	Extension   string `json:"extension"`
	URL         string `json:"url"`
	PageURL     string `json:"page_url"`
	DeletionURL string `json:"deletion_url"`
}

// fileOptions are the per-upload settings read from the request.
type fileOptions struct {
	ttl       time.Duration // zero when permanent
	permanent bool
	maxViews  int // zero means unlimited
	paste     bool
	encrypted bool
	language  string
}

func formBool(r *http.Request, name string) bool {
	switch strings.ToLower(r.FormValue(name)) {
	case "true", "1", "on", "yes":
		return true
	}
	return false
}

// parseUploadForm caps the body at maxFiles full-size files and parses it.
// On success the caller must call r.MultipartForm.RemoveAll.
func (s *Server) parseUploadForm(w http.ResponseWriter, r *http.Request, maxFiles int) *uploadFailure {
	maxBody := s.cfg.MaxFileSize*int64(maxFiles) + multipartOverhead
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if err := r.ParseMultipartForm(multipartMemory); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return &uploadFailure{http.StatusRequestEntityTooLarge, fmt.Sprintf("Request exceeds maximum size of %d MB", maxBody>>20)}
		}
		return &uploadFailure{http.StatusBadRequest, "Invalid multipart form"}
	}
	return nil
}

// uploadOptions reads the optional permanent, ttl_seconds, max_views and
// burn fields. burn=true, which ShareX configs send, means max_views=1.
func (s *Server) uploadOptions(r *http.Request) (fileOptions, *uploadFailure) {
	var opts fileOptions
	if v := r.FormValue("max_views"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxViewsLimit {
			return opts, &uploadFailure{http.StatusBadRequest, fmt.Sprintf("max_views must be between 1 and %d", maxViewsLimit)}
		}
		opts.maxViews = n
	} else if formBool(r, "burn") {
		opts.maxViews = 1
	}
	if formBool(r, "permanent") {
		if !s.cfg.AllowPermanent {
			return opts, &uploadFailure{http.StatusBadRequest, "Permanent files are not allowed"}
		}
		opts.permanent = true
		return opts, nil
	}
	// Fall back to the server default when missing or invalid
	opts.ttl = s.cfg.DefaultTTL
	if secs, err := strconv.ParseInt(r.FormValue("ttl_seconds"), 10, 64); err == nil && secs > 0 {
		opts.ttl = s.capTTL(secs)
	}
	return opts, nil
}

// capTTL converts a positive number of seconds to a TTL no longer than MAX_TTL_HOURS.
func (s *Server) capTTL(secs int64) time.Duration {
	ttl := time.Duration(min(secs, math.MaxInt64/int64(time.Second))) * time.Second
	if s.cfg.MaxTTL > 0 && ttl > s.cfg.MaxTTL {
		ttl = s.cfg.MaxTTL
	}
	return ttl
}

// storeFile saves size bytes from src under a fresh ID, records them and
// schedules their expiry. size must be src's exact length: it is claimed
// from the storage cap before anything is written. Failures are 413 when
// the file is too large, 507 when storage is full and 500 when storing
// fails.
func (s *Server) storeFile(r *http.Request, filename string, size int64, src io.Reader, opts fileOptions) (uploadedFile, *uploadFailure) {
	if size > s.cfg.MaxFileSize {
		return uploadedFile{}, &uploadFailure{http.StatusRequestEntityTooLarge, fmt.Sprintf("File size (%d MB) exceeds maximum allowed size of %d MB", size>>20, s.cfg.MaxFileSize>>20)}
	}
	if !s.reserveStorage(size) {
		return uploadedFile{}, &uploadFailure{http.StatusInsufficientStorage, "Storage is full"}
	}
	fail := func(status int, message string) (uploadedFile, *uploadFailure) {
		s.releaseStorage(size)
		return uploadedFile{}, &uploadFailure{status, message}
	}

	ext := filepath.Ext(filename)
	if len(ext) > maxExtension {
		ext = ""
	}
	var hash, filePath string
	var dst *os.File
	for {
		hash = randomID(s.cfg.HashLength)
		if s.files.has(hash) {
			continue
		}
		filePath = filepath.Join(s.uploadDir, hash+ext)
		var err error
		dst, err = os.OpenFile(filePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			log.Printf("Error creating file: %v", err)
			return fail(http.StatusInternalServerError, "Failed to create file")
		}
		break
	}

	n, err := io.Copy(dst, io.LimitReader(src, size+1))
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err == nil && n != size {
		err = fmt.Errorf("wrote %d bytes, expected %d", n, size)
	}
	if err != nil {
		os.Remove(filePath)
		log.Printf("Error saving file: %v", err)
		return fail(http.StatusInternalServerError, "Failed to save file")
	}

	token := randomID(26) // 130 bits
	rec := FileRecord{
		Hash:            hash,
		Filename:        filename,
		UploadTime:      time.Now(),
		FilePath:        filePath,
		TTLSeconds:      int64(opts.ttl / time.Second),
		Permanent:       opts.permanent,
		Size:            size,
		MaxViews:        opts.maxViews,
		Paste:           opts.paste,
		Encrypted:       opts.encrypted,
		Language:        opts.language,
		DeleteTokenHash: tokenHash(token),
		KeyID:           requestKeyID(r),
	}
	if err := s.files.add(rec); err != nil {
		os.Remove(filePath)
		log.Printf("Error storing file info: %v", err)
		return fail(http.StatusInternalServerError, "Failed to store file")
	}
	s.countKeyUpload(rec.KeyID, size)
	log.Printf("Uploaded file: %s (%s)", filename, hash)
	return uploadedFile{
		Hash:        hash,
		Filename:    filename,
		Extension:   ext,
		URL:         absoluteURL(r, rec.rawPath()),
		PageURL:     absoluteURL(r, rec.pagePath()),
		DeletionURL: absoluteURL(r, "/d/"+hash+"?token="+token),
	}, nil
}

func (s *Server) storeMultipart(r *http.Request, fh *multipart.FileHeader, opts fileOptions) (uploadedFile, *uploadFailure) {
	f, err := fh.Open()
	if err != nil {
		log.Printf("Error opening file: %v", err)
		return uploadedFile{}, &uploadFailure{http.StatusInternalServerError, "Failed to open file"}
	}
	defer f.Close()
	filename := fh.Filename
	if opts.encrypted {
		filename = encryptedFileName
	}
	return s.storeFile(r, filename, fh.Size, f, opts)
}

func (s *Server) uploadHandler(w http.ResponseWriter, r *http.Request) {
	fail := func(f *uploadFailure) {
		writeError(w, f.status, f.message)
	}

	if f := s.parseUploadForm(w, r, s.cfg.MaxFilesPerRequest); f != nil {
		fail(f)
		return
	}
	defer r.MultipartForm.RemoveAll()

	files := slices.Concat(r.MultipartForm.File["files"], r.MultipartForm.File["file"])
	if len(files) == 0 {
		fail(&uploadFailure{http.StatusBadRequest, "No files uploaded"})
		return
	}
	if len(files) > s.cfg.MaxFilesPerRequest {
		fail(&uploadFailure{http.StatusBadRequest, fmt.Sprintf("Too many files: %d (maximum %d per request)", len(files), s.cfg.MaxFilesPerRequest)})
		return
	}
	opts, f := s.uploadOptions(r)
	if f != nil {
		fail(f)
		return
	}

	if opts.encrypted = formBool(r, "encrypted"); opts.encrypted {
		for _, fh := range files {
			if !hasEncryptedMagic(fh) {
				fail(&uploadFailure{http.StatusBadRequest, "Encrypted files must start with " + encryptedMagic})
				return
			}
		}
	}

	type UploadError struct {
		Filename string `json:"filename"`
		Error    string `json:"error"`
	}
	uploadedFiles := []uploadedFile{}
	var uploadErrors []UploadError
	// When every file fails the status is 400 for validation errors, or
	// the server-side one (500, or 507 when storage is full).
	failStatus := http.StatusBadRequest
	for _, fileHeader := range files {
		uploaded, f := s.storeMultipart(r, fileHeader, opts)
		if f != nil {
			if f.status >= http.StatusInternalServerError {
				failStatus = max(failStatus, f.status)
			}
			uploadErrors = append(uploadErrors, UploadError{Filename: fileHeader.Filename, Error: f.message})
			continue
		}
		uploadedFiles = append(uploadedFiles, uploaded)
	}

	status := http.StatusOK
	response := map[string]any{
		"success": len(uploadedFiles) > 0,
		"files":   uploadedFiles,
	}
	if len(uploadedFiles) == 0 {
		status = failStatus
		response["error"] = "No files were uploaded"
	}
	if len(uploadErrors) > 0 {
		response["errors"] = uploadErrors
	}
	writeJSON(w, status, response)
}

// chibisafeUploadHandler implements chibisafe's POST /api/upload so clients
// made for chibisafe (ShareX configs, browser extensions, scripts) work as-is:
// one file per request, x-api-key auth, and chibisafe's response and error
// shapes. Chunked uploads (chibi-* headers) are rejected rather than stored
// as partial files.
func (s *Server) chibisafeUploadHandler(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, message string) {
		writeJSON(w, status, map[string]any{
			"statusCode": status,
			"error":      http.StatusText(status),
			"message":    message,
		})
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		fail(http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	got, keyID := s.identify(r)
	switch {
	case got == accessNone && s.basicAuthLimited(w, r):
		fail(http.StatusTooManyRequests, tooManyLogins)
		return
	case got == accessNone:
		fail(http.StatusUnauthorized, "Invalid authorization")
		return
	case got < accessUpload:
		fail(http.StatusForbidden, "These credentials don't allow this")
		return
	}
	r = withKeyID(r, keyID)
	if r.Header.Get("chibi-uuid") != "" || r.Header.Get("chibi-chunk-number") != "" || r.Header.Get("chibi-chunks-total") != "" {
		fail(http.StatusBadRequest, "Chunked uploads are not supported")
		return
	}

	if f := s.parseUploadForm(w, r, 1); f != nil {
		fail(f.status, f.message)
		return
	}
	defer r.MultipartForm.RemoveAll()

	// chibisafe clients send "file[]", but chibisafe accepts any field name.
	var files []*multipart.FileHeader
	for _, headers := range r.MultipartForm.File {
		files = append(files, headers...)
	}
	if len(files) != 1 {
		fail(http.StatusBadRequest, fmt.Sprintf("Expected exactly one file, got %d", len(files)))
		return
	}
	opts, f := s.uploadOptions(r)
	if f != nil {
		fail(f.status, f.message)
		return
	}
	uploaded, f := s.storeMultipart(r, files[0], opts)
	if f != nil {
		fail(f.status, f.message)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":         uploaded.Hash + uploaded.Extension,
		"uuid":         uploaded.Hash,
		"url":          uploaded.URL,
		"thumb":        "",
		"deletion_url": uploaded.DeletionURL,
	})
}

// downloadHandler serves /<hash><ext>. URLs without the stored file's
// extension, if it has one, don't resolve.
func (s *Server) downloadHandler(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/")
	ext := filepath.Ext(name)
	hash := strings.TrimSuffix(name, ext)
	rec, ok := s.files.get(hash)
	if !ok || rec.ext() != ext {
		http.NotFound(w, r)
		return
	}
	if rec.Encrypted && !rec.Paste && rec.MaxViews > 0 && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
		// The confirmation page would spend a view on ciphertext.
		http.Redirect(w, r, rec.pagePath(), http.StatusFound)
		return
	}
	if rec.MaxViews > 0 {
		s.serveLimited(w, r, rec, func(f *os.File, info os.FileInfo, viewsLeft int) {
			// Range requests would use up a view per chunk.
			r.Header.Del("Range")
			w.Header().Set("X-Views-Left", strconv.Itoa(viewsLeft))
			serveContent(w, r, rec, f, info)
		})
		return
	}
	s.serveUnlimited(w, r, rec, func() { http.NotFound(w, r) }, func(f *os.File, info os.FileInfo) {
		serveContent(w, r, rec, f, info)
	})
}

// openFile opens rec's file, dropping the record when the file is gone.
func (s *Server) openFile(rec FileRecord) (*os.File, os.FileInfo, bool) {
	f, err := os.Open(rec.FilePath)
	if err == nil {
		info, statErr := f.Stat()
		if statErr == nil {
			return f, info, true
		}
		f.Close()
		err = statErr
	}
	if os.IsNotExist(err) {
		if _, found, _ := s.files.take(rec.Hash); found {
			s.releaseStorage(rec.Size)
		}
	} else {
		log.Printf("Error opening %s: %v", rec.FilePath, err)
	}
	return nil, nil, false
}

// countsAsView reports whether a GET of an unlimited file is a new view.
// The owner previewing from the dashboard doesn't count, and neither do
// range requests past the first chunk, which players and download
// managers send many of for one viewing.
func (s *Server) countsAsView(r *http.Request) bool {
	return r.Method == http.MethodGet && rangeStartsAtZero(r.Header.Get("Range")) && !s.authorized(r)
}

// rangeStartsAtZero reports whether a Range header is absent or asks for
// the start of the file.
func rangeStartsAtZero(header string) bool {
	if header == "" {
		return true
	}
	spec, ok := strings.CutPrefix(header, "bytes=")
	return ok && strings.HasPrefix(strings.TrimSpace(spec), "0-")
}

// countView adds a view to an unlimited file. Persistence is debounced so
// frequent downloads don't rewrite files.json on every request.
func (s *Server) countView(hash string) {
	s.files.updateDeferred(hash, func(f *FileRecord) { f.Views++ })
}

// serveLimited handles a file with a view limit. GET and HEAD show a
// confirmation page, so link previews and prefetchers don't use up views;
// POST uses one view and hands the open file to serve along with the views
// left. The last view removes the record, and the file once served.
// Views are claimed under the store lock, so concurrent POSTs never share
// one.
func (s *Server) serveLimited(w http.ResponseWriter, r *http.Request, rec FileRecord, serve func(f *os.File, info os.FileInfo, viewsLeft int)) {
	what := "file"
	if rec.Paste {
		what = "paste"
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		action := r.URL.Path
		if r.URL.Query().Get("dl") != "" {
			action += "?dl=1"
		}
		viewLimitPage(w, action, what, rec.viewsLeft())
		return
	case http.MethodPost:
	default:
		w.Header().Set("Allow", "GET, HEAD, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	f, info, ok := s.openFile(rec)
	if !ok {
		renderNotFound(w)
		return
	}
	defer f.Close()
	claimed, found, last, err := s.files.updateOrRemove(rec.Hash, func(f *FileRecord) bool {
		f.Views++
		return f.Views >= f.MaxViews
	})
	if err != nil {
		log.Printf("Error claiming a view of %s: %v", rec.Hash, err)
		renderPage(w, http.StatusInternalServerError, page{Title: "Error", Message: "The " + what + " could not be opened."})
		return
	}
	if !found {
		renderNotFound(w)
		return
	}
	if last {
		// The open handle keeps serving after the file is unlinked.
		defer s.removeFile(claimed)
		log.Printf("Deleted %s after its last view: %s (%s)", what, rec.Filename, rec.Hash)
	}
	s.webhook.fileViewed(claimed, last)
	serve(f, info, claimed.viewsLeft())
}

// serveUnlimited handles a file without a view limit: GET and HEAD hand the
// open file to serve, counting a view.
func (s *Server) serveUnlimited(w http.ResponseWriter, r *http.Request, rec FileRecord, notFound func(), serve func(f *os.File, info os.FileInfo)) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	f, info, ok := s.openFile(rec)
	if !ok {
		notFound()
		return
	}
	defer f.Close()
	if s.countsAsView(r) {
		s.countView(rec.Hash)
	}
	serve(f, info)
}

// contentType is the type rec is served as.
func (f FileRecord) contentType() string {
	if f.Paste {
		return "text/plain; charset=utf-8"
	}
	return cmp.Or(mime.TypeByExtension(f.ext()), "application/octet-stream")
}

func serveContent(w http.ResponseWriter, r *http.Request, rec FileRecord, f *os.File, info os.FileInfo) {
	contentType := rec.contentType()
	mediaType, _, _ := mime.ParseMediaType(contentType)

	// Only raster images and plain text render inline; anything that could
	// run script (SVG, HTML, ...) is downloaded, and the CSP sandbox
	// disables script even if a browser renders it anyway.
	disposition := "attachment"
	if inlineContentTypes[mediaType] && r.URL.Query().Get("dl") == "" {
		disposition = "inline"
	}
	if v := mime.FormatMediaType(disposition, map[string]string{"filename": rec.Filename}); v != "" {
		disposition = v
	}

	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Content-Disposition", disposition)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", downloadCSP)
	if rec.MaxViews > 0 {
		h.Set("Cache-Control", "no-store")
	}
	http.ServeContent(w, r, rec.Filename, info.ModTime(), f)
}

// deletionHandler implements the per-file deletion URL returned on upload
// (ShareX's DeletionURL). GET asks for confirmation so link scanners
// can't delete files; POST deletes.
func (s *Server) deletionHandler(w http.ResponseWriter, r *http.Request) {
	hash := r.PathValue("hash")
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	token := r.FormValue("token")
	rec, ok := s.files.get(hash)
	if !ok || rec.DeleteTokenHash == "" || !equal(tokenHash(token), rec.DeleteTokenHash) {
		renderNotFound(w)
		return
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		renderPage(w, http.StatusOK, page{
			Title:   "Delete file?",
			Message: rec.Filename + " will be deleted permanently.",
			Form:    &pageForm{Action: "/d/" + hash, Button: "Delete", Danger: true, Fields: map[string]string{"token": token}},
		})
	case http.MethodPost:
		if _, found, err := s.files.take(hash); err != nil {
			log.Printf("Error deleting file record: %v", err)
			renderPage(w, http.StatusInternalServerError, page{Title: "Error", Message: "The file could not be deleted."})
			return
		} else if !found {
			renderNotFound(w)
			return
		}
		s.removeFile(rec)
		log.Printf("Deleted file via deletion URL: %s (%s)", rec.Filename, hash)
		renderPage(w, http.StatusOK, page{Title: "Deleted", Message: rec.Filename + " has been deleted."})
	default:
		w.Header().Set("Allow", "GET, HEAD, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

type fileInfo struct {
	Hash         string    `json:"hash"`
	Filename     string    `json:"filename"`
	Extension    string    `json:"extension"`
	UploadTime   time.Time `json:"upload_time"`
	Permanent    bool      `json:"permanent"`
	TTLSeconds   int64     `json:"ttl_seconds,omitempty"`
	RemainingTTL int64     `json:"remaining_ttl"`
	Size         int64     `json:"size"`
	Views        int       `json:"views"`
	MaxViews     int       `json:"max_views"` // 0 means unlimited
	Paste        bool      `json:"paste"`
	Encrypted    bool      `json:"encrypted"`
	Language     string    `json:"language,omitempty"` // pastes with a chosen one
	URL          string    `json:"url"`
	PageURL      string    `json:"page_url"`
	ViewURL      string    `json:"view_url"`
	KeyID        string    `json:"key_id,omitempty"` // uploading API key
}

func newFileInfo(rec FileRecord, now time.Time) fileInfo {
	info := fileInfo{
		Hash:       rec.Hash,
		Filename:   rec.Filename,
		Extension:  rec.ext(),
		UploadTime: rec.UploadTime,
		Permanent:  rec.Permanent,
		TTLSeconds: rec.TTLSeconds,
		Size:       rec.Size,
		Views:      rec.Views,
		MaxViews:   rec.MaxViews,
		Paste:      rec.Paste,
		Encrypted:  rec.Encrypted,
		Language:   rec.Language,
		URL:        rec.rawPath(),
		KeyID:      rec.KeyID,
		PageURL:    rec.pagePath(),
	}
	info.ViewURL = info.URL
	if rec.Paste {
		info.ViewURL = info.PageURL
	}
	if !rec.Permanent {
		info.RemainingTTL = max(0, int64(rec.expiry().Sub(now).Seconds()))
	}
	return info
}

func (s *Server) listFilesHandler(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	files := s.files.list()
	infos := make([]fileInfo, 0, len(files))
	for _, rec := range files {
		infos = append(infos, newFileInfo(rec, now))
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "files": infos})
}

// fileHandler serves /api/files/{hash}: DELETE (or POST) removes the file,
// PATCH changes its expiry.
func (s *Server) fileHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodDelete, http.MethodPost:
		s.deleteFileHandler(w, r)
	case http.MethodPatch:
		s.updateFileHandler(w, r)
	default:
		w.Header().Set("Allow", "DELETE, PATCH, POST")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) deleteFileHandler(w http.ResponseWriter, r *http.Request) {
	rec, ok := takeRecord(w, r, s.files, "hash", "Failed to delete file", "File not found")
	if !ok {
		return
	}
	s.removeFile(rec)
	log.Printf("Admin deleted file: %s (%s)", rec.Filename, rec.Hash)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "File deleted successfully"})
}

// updateFileHandler sets a file's expiry: {"permanent": true} keeps it
// forever, {"ttl_seconds": N} expires it N seconds from now. For pastes,
// {"language": "go"} sets the highlighting, alone or along with the expiry.
func (s *Server) updateFileHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TTLSeconds int64   `json:"ttl_seconds"`
		Permanent  bool    `json:"permanent"`
		Language   *string `json:"language"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.Permanent && !s.cfg.AllowPermanent {
		writeError(w, http.StatusBadRequest, "Permanent files are not allowed")
		return
	}
	setExpiry := req.Permanent || req.TTLSeconds > 0
	if !setExpiry && req.Language == nil {
		writeError(w, http.StatusBadRequest, "Set ttl_seconds, permanent or language")
		return
	}
	var language string
	if req.Language != nil {
		var ok bool
		if language, ok = parseLanguage(*req.Language); !ok {
			writeError(w, http.StatusBadRequest, "Unknown language")
			return
		}
		rec, found := s.files.get(r.PathValue("hash"))
		if found && (!rec.Paste || rec.Encrypted) {
			writeError(w, http.StatusBadRequest, "Only pastes that aren't encrypted have a language")
			return
		}
	}

	now := time.Now()
	rec, found, err := s.files.update(r.PathValue("hash"), func(f *FileRecord) {
		if req.Language != nil {
			f.Language = language
		}
		if !setExpiry {
			return
		}
		f.Permanent = req.Permanent
		f.TTLSeconds = 0
		if !req.Permanent {
			// Expiry is stored in whole seconds after upload; rounding
			// down keeps it within MAX_TTL_HOURS.
			expires := now.Add(s.capTTL(req.TTLSeconds))
			f.TTLSeconds = int64(expires.Sub(f.UploadTime) / time.Second)
		}
	})
	if err != nil {
		log.Printf("Error updating file record: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to update file")
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "File not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "file": newFileInfo(rec, now)})
}
