package main

import (
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type URLRecord struct {
	ShortCode   string    `json:"short_code"`
	OriginalURL string    `json:"original_url"`
	CreatedTime time.Time `json:"created_time"`
	// ExpiresAt is zero for links that never expire.
	ExpiresAt time.Time `json:"expires_at,omitzero"`
	// Clicks counts redirects, not counting the owner's.
	Clicks int `json:"clicks,omitempty"`
	// KeyID is the delegated API key that made the link, empty for the owner.
	KeyID string `json:"key_id,omitempty"`
}

func (u URLRecord) key() string        { return u.ShortCode }
func (u URLRecord) created() time.Time { return u.CreatedTime }
func (u URLRecord) expiry() time.Time  { return u.ExpiresAt }

var errShortCodeTaken = errors.New("short code taken")

// addURL stores a URL under customCode, or under a fresh random code when
// customCode is empty.
func (s *Server) addURL(originalURL, customCode string, expiresAt time.Time, keyID string) (URLRecord, error) {
	rec := URLRecord{OriginalURL: originalURL, CreatedTime: time.Now(), ExpiresAt: expiresAt, KeyID: keyID}
	for {
		rec.ShortCode = customCode
		if customCode == "" {
			rec.ShortCode = randomID(shortCodeLength)
		}
		err := s.urls.add(rec)
		if errors.Is(err, errKeyTaken) {
			if customCode != "" {
				return URLRecord{}, errShortCodeTaken
			}
			continue
		}
		return rec, err
	}
}

func validShortCode(code string) string {
	if len(code) < 3 {
		return "Custom code must be at least 3 characters long"
	}
	if len(code) > 20 {
		return "Custom code must be at most 20 characters long"
	}
	for _, c := range code {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return "Custom code can only contain letters, numbers, hyphens, and underscores"
		}
	}
	return ""
}

func (s *Server) shortenHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	fail := func(status int, message string) {
		writeJSON(w, status, map[string]any{"success": false, "error": message})
	}

	var req struct {
		URL        string `json:"url"`
		CustomCode string `json:"custom_code,omitempty"`
		// TTLSeconds > 0 expires the link; links never expire by default.
		TTLSeconds int64 `json:"ttl_seconds,omitempty"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(http.StatusBadRequest, "Invalid request")
		return
	}
	if req.URL == "" {
		fail(http.StatusBadRequest, "URL is required")
		return
	}
	parsedURL, err := url.Parse(req.URL)
	if err != nil || parsedURL.Scheme == "" || parsedURL.Host == "" {
		fail(http.StatusBadRequest, "Invalid URL format")
		return
	}
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		fail(http.StatusBadRequest, "URL must use http or https scheme")
		return
	}
	customCode := strings.TrimSpace(req.CustomCode)
	if customCode != "" {
		if msg := validShortCode(customCode); msg != "" {
			fail(http.StatusBadRequest, msg)
			return
		}
	}
	if req.TTLSeconds < 0 {
		fail(http.StatusBadRequest, "ttl_seconds must be positive")
		return
	}
	var expiresAt time.Time
	if req.TTLSeconds > 0 {
		expiresAt = time.Now().Add(time.Duration(min(req.TTLSeconds, math.MaxInt64/int64(time.Second))) * time.Second)
	}

	rec, err := s.addURL(req.URL, customCode, expiresAt, requestKeyID(r))
	if errors.Is(err, errShortCodeTaken) {
		fail(http.StatusConflict, "Custom code is already taken")
		return
	}
	if err != nil {
		log.Printf("Error saving URL: %v", err)
		fail(http.StatusInternalServerError, "Failed to save URL")
		return
	}
	response := map[string]any{
		"success":      true,
		"short_url":    absoluteURL(r, "/s/"+rec.ShortCode),
		"short_code":   rec.ShortCode,
		"original_url": rec.OriginalURL,
	}
	if !rec.ExpiresAt.IsZero() {
		response["expires_at"] = rec.ExpiresAt
	}
	writeJSON(w, http.StatusOK, response)
}

// redirectHandler follows a short link. GETs from anyone but the owner
// count as clicks; HEAD requests come from link checkers, not people.
func (s *Server) redirectHandler(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	rec, ok := s.urls.get(code)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodGet && !s.authorized(r) {
		s.urls.updateDeferred(code, func(u *URLRecord) { u.Clicks++ })
	}
	http.Redirect(w, r, rec.OriginalURL, http.StatusFound)
}

// urlInfo is a short link as listed by /api/urls, with clicks always
// present.
type urlInfo struct {
	ShortCode   string    `json:"short_code"`
	OriginalURL string    `json:"original_url"`
	CreatedTime time.Time `json:"created_time"`
	ExpiresAt   time.Time `json:"expires_at,omitzero"`
	Clicks      int       `json:"clicks"`
	KeyID       string    `json:"key_id,omitempty"`
}

func (s *Server) listURLsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	recs := s.urls.list()
	infos := make([]urlInfo, 0, len(recs))
	for _, u := range recs {
		infos = append(infos, urlInfo(u))
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "urls": infos})
}

func (s *Server) deleteURLHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete && r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	shortCode := r.PathValue("code")
	rec, found, err := s.urls.take(shortCode)
	if err != nil {
		log.Printf("Error deleting URL: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]any{"success": false, "error": "Failed to delete URL"})
		return
	}
	if !found {
		writeJSON(w, http.StatusNotFound, map[string]any{"success": false, "error": "URL not found"})
		return
	}
	log.Printf("Admin deleted URL: %s (%s)", rec.OriginalURL, shortCode)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "URL deleted successfully"})
}
