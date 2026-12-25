package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const (
	loginRateLimitMax    = 10
	loginRateLimitWindow = 5 * time.Minute
)

// loginLimiter tracks recent failed /login attempts per client IP.
type loginLimiter struct {
	mu       sync.Mutex
	attempts map[string][]time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{attempts: make(map[string][]time.Time)}
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// retryAfter reports how long ip must wait before another login attempt,
// or 0 if it is allowed now.
func (l *loginLimiter) retryAfter(ip string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	times := pruneAttempts(l.attempts[ip], now.Add(-loginRateLimitWindow))
	if len(times) == 0 {
		delete(l.attempts, ip)
		return 0
	}
	l.attempts[ip] = times
	if len(times) < loginRateLimitMax {
		return 0
	}
	wait := times[0].Add(loginRateLimitWindow).Sub(now)
	if wait < time.Second {
		return time.Second
	}
	return wait
}

func (l *loginLimiter) recordFailure(ip string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	times := pruneAttempts(l.attempts[ip], now.Add(-loginRateLimitWindow))
	l.attempts[ip] = append(times, now)
}

func (l *loginLimiter) reset(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, ip)
}

func (l *loginLimiter) prune(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-loginRateLimitWindow)
	for ip, times := range l.attempts {
		times = pruneAttempts(times, cutoff)
		if len(times) == 0 {
			delete(l.attempts, ip)
		} else {
			l.attempts[ip] = times
		}
	}
}

func pruneAttempts(times []time.Time, cutoff time.Time) []time.Time {
	i := 0
	for i < len(times) && !times[i].After(cutoff) {
		i++
	}
	return times[i:]
}

type tempCredential struct {
	password string
	expires  time.Time
}

// equal compares secrets in constant time. Hashing first keeps the
// comparison from revealing the secret's length.
func equal(a, b string) bool {
	ha, hb := sha256.Sum256([]byte(a)), sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

func (s *Server) generateSessionToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (s *Server) isValidSession(sessionToken string) bool {
	s.sessionsMu.RLock()
	defer s.sessionsMu.RUnlock()
	expiry, exists := s.sessions[sessionToken]
	return exists && expiry.After(time.Now())
}

func (s *Server) createSession() (string, error) {
	token, err := s.generateSessionToken()
	if err != nil {
		return "", err
	}
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	s.sessions[token] = time.Now().Add(24 * time.Hour)
	return token, nil
}

func (s *Server) deleteSession(sessionToken string) {
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	delete(s.sessions, sessionToken)
}

func (s *Server) cleanupSessions() {
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			s.sessionsMu.Lock()
			now := time.Now()
			for token, expiry := range s.sessions {
				if expiry.Before(now) {
					delete(s.sessions, token)
				}
			}
			for username, credential := range s.tempAuth {
				if credential.expires.Before(now) {
					delete(s.tempAuth, username)
				}
			}
			s.sessionsMu.Unlock()
			s.loginLimit.prune(now)
		}
	}
}

func (s *Server) getSessionToken(r *http.Request) string {
	cookie, err := r.Cookie("session_token")
	if err != nil {
		return ""
	}
	return cookie.Value
}

// access is what a request may do, from least to most.
type access int

const (
	accessNone access = iota
	// accessTemp: temporary curl credentials, limited to /upload and
	// /paste so a leaked one can't list, delete or mint more.
	accessTemp
	// accessUpload: a delegated key with the "upload" scope; also short
	// links and the chibisafe endpoint.
	accessUpload
	// accessFull: a delegated key with the "full" scope; also listing,
	// changing and deleting files and links.
	accessFull
	// accessOwner: a session, HTTP Basic Auth or API_KEY; also managing
	// delegated keys and minting curl credentials.
	accessOwner
)

// access reports what r's credentials allow.
func (s *Server) access(r *http.Request) access {
	got, _ := s.identify(r)
	return got
}

// identify reports what r's credentials allow, and the ID of the delegated
// key when they are one. Failed Basic Auth or API key attempts are logged
// for fail2ban.
func (s *Server) identify(r *http.Request) (got access, keyID string) {
	if s.isValidSession(s.getSessionToken(r)) || s.validBasicAuth(r) || s.validAPIKey(r) {
		return accessOwner, ""
	}
	if token := r.Header.Get("X-Api-Key"); token != "" {
		if rec, ok := s.lookupAPIKey(token); ok {
			return rec.Scope.access(), rec.ID
		}
	}
	if s.validTempAuth(r) {
		return accessTemp, ""
	}
	s.logPresentedCredentialFailure(r)
	return accessNone, ""
}

// authorized reports whether r may read and manage stored files and links:
// the owner or a full-scope delegated key.
func (s *Server) authorized(r *http.Request) bool {
	return s.access(r) >= accessFull
}

func (s *Server) requireAuth(fn http.HandlerFunc) http.HandlerFunc {
	return s.requireAccess(accessFull, fn)
}

// requireUploadAuth also accepts temporary curl credentials and
// upload-scope keys.
func (s *Server) requireUploadAuth(fn http.HandlerFunc) http.HandlerFunc {
	return s.requireAccess(accessTemp, fn)
}

func (s *Server) requireOwner(fn http.HandlerFunc) http.HandlerFunc {
	return s.requireAccess(accessOwner, fn)
}

// requireAccess answers 401 without valid credentials and 403 when they
// don't allow enough.
func (s *Server) requireAccess(need access, fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got, keyID := s.identify(r)
		switch {
		case got == accessNone:
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"success": false,
				"error":   "Authentication required",
			})
		case got < need:
			writeJSON(w, http.StatusForbidden, map[string]any{
				"success": false,
				"error":   "These credentials don't allow this",
			})
		default:
			fn(w, withKeyID(r, keyID))
		}
	}
}

// logAuthFailure writes the line fail2ban matches:
//
//	auth failure: remote=<ip> forwarded="<X-Forwarded-For>" method=<method>
//
// forwarded is client-controlled unless a trusted proxy overwrites it.
func logAuthFailure(r *http.Request, method string) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	log.Printf("auth failure: remote=%s forwarded=%q method=%s", host, r.Header.Get("X-Forwarded-For"), method)
}

// logPresentedCredentialFailure logs failed Basic Auth or API key attempts.
// Missing or expired session cookies are not logged: the UI makes those
// requests routinely.
func (s *Server) logPresentedCredentialFailure(r *http.Request) {
	if _, _, ok := r.BasicAuth(); ok && !s.validTempAuth(r) {
		logAuthFailure(r, "basic")
	} else if r.Header.Get("X-Api-Key") != "" {
		logAuthFailure(r, "api-key")
	}
}

// validAPIKey checks the chibisafe-style x-api-key header. API keys are
// disabled when API_KEY is unset.
func (s *Server) validAPIKey(r *http.Request) bool {
	return s.cfg.APIKey != "" && equal(r.Header.Get("X-Api-Key"), s.cfg.APIKey)
}

func (s *Server) validBasicAuth(r *http.Request) bool {
	username, password, ok := r.BasicAuth()
	if !ok {
		return false
	}
	// Evaluate both comparisons so timing doesn't reveal a correct username.
	userOK := equal(username, s.cfg.Username)
	passOK := equal(password, s.cfg.Password)
	return userOK && passOK
}

// validTempAuth checks Basic Auth against unexpired temporary curl credentials.
func (s *Server) validTempAuth(r *http.Request) bool {
	username, password, ok := r.BasicAuth()
	if !ok {
		return false
	}
	s.sessionsMu.RLock()
	credential, exists := s.tempAuth[username]
	s.sessionsMu.RUnlock()
	return exists && equal(password, credential.password) && credential.expires.After(time.Now())
}

func (s *Server) curlCredentialsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	username, err := s.generateSessionToken()
	if err != nil {
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	password, err := s.generateSessionToken()
	if err != nil {
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}
	username = "temp-" + username[:12]
	password = password[:32]
	expires := time.Now().Add(5 * time.Minute)
	s.sessionsMu.Lock()
	s.tempAuth[username] = tempCredential{password: password, expires: expires}
	s.sessionsMu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"username": username, "password": password, "expires": expires})
}

func (s *Server) loginHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	ip := clientIP(r)
	now := time.Now()
	if wait := s.loginLimit.retryAfter(ip, now); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())))
		writeJSON(w, http.StatusTooManyRequests, map[string]any{
			"success": false,
			"error":   "Too many login attempts, please try again later",
		})
		return
	}

	var creds struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBody)
	if err := json.NewDecoder(r.Body).Decode(&creds); err != nil {
		http.Error(w, "Invalid request", http.StatusBadRequest)
		return
	}

	// Evaluate both comparisons so timing doesn't reveal a correct username.
	userOK := equal(creds.Username, s.cfg.Username)
	passOK := equal(creds.Password, s.cfg.Password)
	if !userOK || !passOK {
		s.loginLimit.recordFailure(ip, now)
		logAuthFailure(r, "login")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		json.NewEncoder(w).Encode(map[string]interface{}{
			"success": false,
			"error":   "Invalid username or password",
		})
		return
	}
	s.loginLimit.reset(ip)

	sessionToken, err := s.createSession()
	if err != nil {
		http.Error(w, "Internal server error", http.StatusInternalServerError)
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "session_token",
		Value:    sessionToken,
		Path:     "/",
		MaxAge:   86400, // 24 hours
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteStrictMode,
	})

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
	})
}

func (s *Server) logoutHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	sessionToken := s.getSessionToken(r)
	if sessionToken != "" {
		s.deleteSession(sessionToken)
	}

	http.SetCookie(w, &http.Cookie{
		Name:     "session_token",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteStrictMode,
	})

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
	})
}

func (s *Server) checkAuthHandler(w http.ResponseWriter, r *http.Request) {
	sessionToken := s.getSessionToken(r)
	authenticated := s.isValidSession(sessionToken)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"authenticated": authenticated,
	})
}
