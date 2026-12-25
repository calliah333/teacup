package main

import (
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
	Clicks int `json:"clicks"`
	// KeyID is the delegated API key that made the link, empty for the owner.
	KeyID string `json:"key_id,omitempty"`
}

func (u URLRecord) key() string        { return u.ShortCode }
func (u URLRecord) created() time.Time { return u.CreatedTime }
func (u URLRecord) expiry() time.Time  { return u.ExpiresAt }

// addURL stores a URL under customCode, or under a fresh random code when
// customCode is empty.
func (s *Server) addURL(originalURL, customCode string, expiresAt time.Time, keyID string) (URLRecord, error) {
	rec := URLRecord{OriginalURL: originalURL, CreatedTime: time.Now(), ExpiresAt: expiresAt, KeyID: keyID}
	if customCode != "" {
		rec.ShortCode = customCode
		return rec, s.urls.add(rec)
	}
	return s.urls.addNew(shortCodeLength, func(id string) URLRecord {
		rec.ShortCode = id
		return rec
	})
}

func validShortCode(code string) string {
	if len(code) < 3 {
		return "Custom code must be at least 3 characters long"
	}
	if len(code) > 20 {
		return "Custom code must be at most 20 characters long"
	}
	if !isBase64URL(code) {
		return "Custom code can only contain letters, numbers, hyphens, and underscores"
	}
	return ""
}

func (s *Server) shortenHandler(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL        string `json:"url"`
		CustomCode string `json:"custom_code,omitempty"`
		// TTLSeconds > 0 expires the link; links never expire by default.
		TTLSeconds int64 `json:"ttl_seconds,omitempty"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.URL == "" {
		writeError(w, http.StatusBadRequest, "URL is required")
		return
	}
	parsedURL, err := url.Parse(req.URL)
	if err != nil || parsedURL.Scheme == "" || parsedURL.Host == "" {
		writeError(w, http.StatusBadRequest, "Invalid URL format")
		return
	}
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		writeError(w, http.StatusBadRequest, "URL must use http or https scheme")
		return
	}
	customCode := strings.TrimSpace(req.CustomCode)
	if customCode != "" {
		if msg := validShortCode(customCode); msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
	}
	if req.TTLSeconds < 0 {
		writeError(w, http.StatusBadRequest, "ttl_seconds must not be negative")
		return
	}
	var expiresAt time.Time
	if req.TTLSeconds > 0 {
		expiresAt = time.Now().Add(time.Duration(min(req.TTLSeconds, math.MaxInt64/int64(time.Second))) * time.Second)
	}

	rec, err := s.addURL(req.URL, customCode, expiresAt, requestKeyID(r))
	if errors.Is(err, errKeyTaken) {
		writeError(w, http.StatusConflict, "Custom code is already taken")
		return
	}
	if err != nil {
		log.Printf("Error saving URL: %v", err)
		writeError(w, http.StatusInternalServerError, "Failed to save URL")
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

func (s *Server) listURLsHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "urls": s.urls.list()})
}

func (s *Server) deleteURLHandler(w http.ResponseWriter, r *http.Request) {
	rec, ok := takeRecord(w, r, s.urls, "code", "Failed to delete URL", "URL not found")
	if !ok {
		return
	}
	log.Printf("Admin deleted URL: %s (%s)", rec.OriginalURL, rec.ShortCode)
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "message": "URL deleted successfully"})
}
