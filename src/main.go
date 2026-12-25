package main

import (
	"context"
	_ "embed"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log"
	"maps"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	apiVersion = 1

	defaultHashLength = 13 // base32 characters (~65 bits); override with HASH_LENGTH
	shortCodeLength   = 13 // base32 characters

	// Bounds for HASH_LENGTH. Below the minimum the ID space is small enough
	// that collision retries could spin; 64 characters is 320 bits.
	minHashLength = 4
	maxHashLength = 64

	// Multipart parts above this size are spooled to temporary files.
	multipartMemory = 32 << 20
	// Cap on JSON request bodies (login, shorten).
	maxJSONBody = 64 << 10
	// Allowance for multipart boundaries, part headers and form fields.
	multipartOverhead = 1 << 20

	// Longer extensions are left off stored files, whose names must fit the
	// file system's limit.
	maxExtension = 64

	// Upper bound for max_views on uploads and pastes.
	maxViewsLimit = 1000

	downloadCSP = "sandbox; default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'"
)

// Types that are safe to render inline: raster images and plain text.
// Everything else, including SVG and HTML, is served as an attachment.
var inlineContentTypes = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/gif":  true,
	"image/webp": true,
	"image/avif": true,
	"text/plain": true,
}

var idEncoding = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

//go:embed index.html
var indexHTML string

var indexTmpl = template.Must(template.New("index").Funcs(template.FuncMap{
	"args": func(a ...string) []string { return a },
}).Parse(indexHTML))

type Server struct {
	uploadDir  string
	cfg        Config
	files      *store[FileRecord]
	urls       *store[URLRecord]
	apiKeys    *store[APIKeyRecord]
	apiKeysMu  sync.Mutex // held while creating a key, so maxAPIKeys holds
	bundles    *store[BundleRecord]
	webhook    *webhook // nil without WEBHOOK_URL
	sessions   map[string]time.Time
	sessionsMu sync.RWMutex
	tempAuth   map[string]tempCredential
	loginLimit *loginLimiter
	stopCh     chan struct{}
	closeOnce  sync.Once
	// usedBytes is the size of all stored files plus uploads in progress,
	// checked against MAX_STORAGE_MB.
	storageMu sync.Mutex
	usedBytes int64
}

func NewServer(uploadDir string, cfg Config) (*Server, error) {
	s := &Server{
		uploadDir:  uploadDir,
		cfg:        cfg,
		sessions:   make(map[string]time.Time),
		tempAuth:   make(map[string]tempCredential),
		loginLimit: newLoginLimiter(),
		stopCh:     make(chan struct{}),
	}
	// File timers can fire before the bundles are loaded; their cleanup waits
	// for this. s.bundles stays nil when startup fails.
	bundlesReady := make(chan struct{})
	defer close(bundlesReady)
	unknown, err := uploadsIn(uploadDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read uploads: %w", err)
	}
	s.files, err = openStore(filepath.Join(uploadDir, "files.json"), func(f *FileRecord) (keep, changed bool) {
		delete(unknown, filepath.Base(f.FilePath))
		return s.prepareFile(f)
	}, func(f FileRecord) {
		s.removeFile(f)
		log.Printf("Deleted expired file: %s (%s)", f.Filename, f.Hash)
	}, func(f FileRecord) {
		<-bundlesReady
		s.removeFromBundles(f.Hash)
	})
	if err != nil {
		return nil, fmt.Errorf("failed to load files: %w", err)
	}
	if len(unknown) > 0 {
		log.Printf("Found %d file(s) in %s that no record refers to. They don't count against MAX_STORAGE_MB and never expire; delete them if they aren't needed: %q",
			len(unknown), uploadDir, slices.Sorted(maps.Keys(unknown)))
	}
	s.urls, err = openStore(filepath.Join(uploadDir, "urls.json"), nil, func(u URLRecord) {
		log.Printf("Expired URL: %s (%s)", u.OriginalURL, u.ShortCode)
	}, nil)
	if err != nil {
		s.Close()
		return nil, fmt.Errorf("failed to load URLs: %w", err)
	}
	s.apiKeys, err = openStore(filepath.Join(uploadDir, "apikeys.json"), nil, func(k APIKeyRecord) {
		log.Printf("Expired API key %q (%s)", k.Name, k.ID)
	}, nil)
	if err != nil {
		s.Close()
		return nil, fmt.Errorf("failed to load API keys: %w", err)
	}
	s.bundles, err = openStore(filepath.Join(uploadDir, "bundles.json"), s.prepareBundle, nil, nil)
	if err != nil {
		s.Close()
		return nil, fmt.Errorf("failed to load bundles: %w", err)
	}
	s.webhook = newWebhook(cfg.WebhookURL, cfg.WebhookSecret)

	go s.cleanupSessions()
	return s, nil
}

// Close stops background goroutines, flushes any pending store updates and
// gives queued webhook events a few seconds to go out.
func (s *Server) Close() {
	s.closeOnce.Do(func() {
		close(s.stopCh)
		if s.files != nil {
			s.files.close()
		}
		if s.urls != nil {
			s.urls.close()
		}
		if s.apiKeys != nil {
			s.apiKeys.close()
		}
		if s.bundles != nil {
			s.bundles.close()
		}
		s.webhook.close(webhookDrainTimeout)
	})
}

func (s *Server) indexHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		s.downloadHandler(w, r)
		return
	}
	setPageHeaders(w, indexCSP)
	indexTmpl.Execute(w, map[string]any{"Languages": languages})
}

func (s *Server) healthzHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet {
		w.Write([]byte("ok\n"))
	}
}

func (s *Server) capabilitiesHandler(w http.ResponseWriter, r *http.Request) {
	var maxTTLSeconds *int64 // null means no maximum
	if s.cfg.MaxTTL > 0 {
		secs := int64(s.cfg.MaxTTL / time.Second)
		maxTTLSeconds = &secs
	}

	w.Header().Set("Cache-Control", "max-age=60")
	writeJSON(w, http.StatusOK, map[string]any{
		"apiVersion":         apiVersion,
		"maxFileSizeBytes":   s.cfg.MaxFileSize,
		"maxFilesPerRequest": s.cfg.MaxFilesPerRequest,
		"defaultTtlSeconds":  int64(s.cfg.DefaultTTL / time.Second),
		"maxTtlSeconds":      maxTTLSeconds,
		"permanentAllowed":   s.cfg.AllowPermanent,
		"uploadFields":       []string{"file", "files"},
		"maxStorageBytes":    s.maxStorageBytes(),
		"maxViewsLimit":      maxViewsLimit,
	})
}

// maxStorageBytes is MAX_STORAGE_MB in bytes for API responses; null means
// no cap.
func (s *Server) maxStorageBytes() *int64 {
	if s.cfg.MaxStorage <= 0 {
		return nil
	}
	return &s.cfg.MaxStorage
}

// statsHandler summarises what is stored: counts, bytes used against
// MAX_STORAGE_MB, and when the next file or link expires.
func (s *Server) statsHandler(w http.ResponseWriter, r *http.Request) {
	var files, pastes int
	var bytesUsed int64
	var next time.Time
	soonest := func(at time.Time) {
		if !at.IsZero() && (next.IsZero() || at.Before(next)) {
			next = at
		}
	}
	for _, rec := range s.files.list() {
		if rec.Paste {
			pastes++
		} else {
			files++
		}
		bytesUsed += rec.Size
		soonest(rec.expiry())
	}
	urls := s.urls.list()
	for _, u := range urls {
		soonest(u.expiry())
	}
	var nextExpiry *time.Time // null when nothing expires
	if !next.IsZero() {
		nextExpiry = &next
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":           true,
		"files":             files,
		"pastes":            pastes,
		"urls":              len(urls),
		"bytes_used":        bytesUsed,
		"max_storage_bytes": s.maxStorageBytes(),
		"next_expiry":       nextExpiry,
	})
}

// isHTTPS reports whether the client connected over HTTPS, directly or via
// a TLS-terminating proxy that sets X-Forwarded-Proto.
func isHTTPS(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

func absoluteURL(r *http.Request, path string) string {
	scheme := "http"
	if isHTTPS(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host + path
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// takeRecord removes the record named by the path value param, or answers 404
// with notFound or 500 with failed.
func takeRecord[T record](w http.ResponseWriter, r *http.Request, st *store[T], param, failed, notFound string) (T, bool) {
	rec, found, err := st.take(r.PathValue(param))
	if err != nil {
		log.Printf("%s %s: %v", failed, r.PathValue(param), err)
		writeError(w, http.StatusInternalServerError, failed)
	} else if !found {
		writeError(w, http.StatusNotFound, notFound)
	}
	return rec, found
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]any{"success": false, "error": message})
}

// decodeJSON reads the request body into v, answering 400 when it can't.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "Invalid request")
		return false
	}
	return true
}

// allow answers 405 to any method not listed in methods, which is also the
// Allow header.
func allow(methods string, fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !slices.Contains(strings.Split(methods, ", "), r.Method) {
			w.Header().Set("Allow", methods)
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}
		fn(w, r)
	}
}

func (s *Server) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.indexHandler)
	mux.HandleFunc("/healthz", allow("GET, HEAD", s.healthzHandler))
	mux.HandleFunc("/static/{name}", allow("GET, HEAD", s.staticHandler))
	mux.HandleFunc("/s/{code}", s.redirectHandler)
	mux.HandleFunc("/p/{hash}", s.pasteViewHandler)
	mux.HandleFunc("/f/{hash}", allow("GET, HEAD", s.landingHandler))
	mux.HandleFunc("/f/{hash}/status", allow("GET, HEAD", s.fileStatusHandler))
	mux.HandleFunc("/d/{hash}", s.deletionHandler)
	mux.HandleFunc("/b/{id}", allow("GET, HEAD", s.bundlePageHandler))
	mux.HandleFunc("/b/{id}/zip", allow("GET, HEAD", s.bundleZipHandler))
	mux.HandleFunc("/b/{id}/thumb/{hash}", allow("GET, HEAD", s.bundleThumbHandler))
	mux.HandleFunc("/upload", s.requireAccess(accessTemp, allow("POST", s.uploadHandler)))
	mux.HandleFunc("/paste", s.requireAccess(accessTemp, allow("POST, PUT", s.pasteHandler)))
	// The rest of the path names the paste, so `curl -T main.go host/paste/`
	// works; an empty name means the default.
	mux.HandleFunc("/paste/{filename...}", s.requireAccess(accessTemp, allow("POST, PUT", s.pasteHandler)))
	mux.HandleFunc("/api/upload", s.chibisafeUploadHandler)
	mux.HandleFunc("/api/curl-credentials", s.requireAccess(accessOwner, allow("POST", s.curlCredentialsHandler)))
	mux.HandleFunc("/api/keys", s.requireAccess(accessOwner, s.apiKeysHandler))
	mux.HandleFunc("/api/keys/{id}", s.requireAccess(accessOwner, allow("DELETE", s.apiKeyHandler)))
	mux.HandleFunc("/api/bundles", s.bundlesHandler)
	mux.HandleFunc("/api/bundles/{id}", s.requireAccess(accessFull, allow("DELETE", s.bundleHandler)))
	mux.HandleFunc("/shorten", s.requireAccess(accessUpload, allow("POST", s.shortenHandler)))
	mux.HandleFunc("/login", allow("POST", s.loginHandler))
	mux.HandleFunc("/logout", allow("POST", s.logoutHandler))
	mux.HandleFunc("/check-auth", s.checkAuthHandler)
	mux.HandleFunc("/api/capabilities", allow("GET, HEAD", s.capabilitiesHandler))
	mux.HandleFunc("/api/files", s.requireAccess(accessFull, allow("GET", s.listFilesHandler)))
	mux.HandleFunc("/api/stats", s.requireAccess(accessFull, allow("GET", s.statsHandler)))
	mux.HandleFunc("/api/urls", s.requireAccess(accessFull, allow("GET", s.listURLsHandler)))
	mux.HandleFunc("/api/files/{hash}", s.requireAccess(accessFull, s.fileHandler))
	mux.HandleFunc("/api/urls/{code}", s.requireAccess(accessFull, allow("DELETE, POST", s.deleteURLHandler)))
	return mux
}

func main() {
	cfg, err := loadConfig(".env")
	if err != nil {
		log.Fatal("Failed to load config: ", err)
	}

	log.Printf("Loaded config: USERNAME=%s, PORT=%s", cfg.Username, cfg.Port)
	log.Printf("File size limit: %d MB, max %d files per request", cfg.MaxFileSize>>20, cfg.MaxFilesPerRequest)
	if cfg.MaxStorage > 0 {
		log.Printf("Storage limit: %d MB", cfg.MaxStorage>>20)
	}

	if cfg.WebhookURL != "" {
		log.Printf("Webhook enabled: %s", webhookHost(cfg.WebhookURL))
	}

	uploadDir := "./uploads"
	if uploadEnv := os.Getenv("UPLOAD_DIR"); uploadEnv != "" {
		uploadDir = uploadEnv
	}
	if err := os.MkdirAll(uploadDir, 0755); err != nil {
		log.Fatal("Failed to create upload directory: ", err)
	}

	server, err := NewServer(uploadDir, cfg)
	if err != nil {
		log.Fatal("Failed to create server: ", err)
	}

	log.Printf("Server starting on %s", cfg.Port)
	log.Printf("Files expire after %v by default", cfg.DefaultTTL)
	srv := &http.Server{
		Addr:    cfg.Port,
		Handler: server.routes(),
		// Body reads and writes are left unbounded so large uploads and
		// downloads on slow links still finish; headers and idle
		// connections are bounded against slowloris.
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		server.Close()
		log.Fatal(err)
	case <-ctx.Done():
		log.Printf("Shutting down...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			log.Printf("Shutdown error: %v", err)
		}
		server.Close()
	}
}
