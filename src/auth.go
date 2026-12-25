package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"log"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	loginRateLimitMax    = 10
	loginRateLimitWindow = 5 * time.Minute
)

// loginLimiter tracks recent wrong owner passwords per client IP, from
// /login and Basic Auth alike.
type loginLimiter struct {
	mu       sync.Mutex
	attempts map[string][]loginAttempt
}

type loginAttempt struct {
	at time.Time
	// guess identifies Basic Auth credentials. Clients repeat those on every
	// request, so the same wrong ones count once. Empty for /login.
	guess string
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{attempts: make(map[string][]loginAttempt)}
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// limiterIP is the address the login limit counts against. With TRUST_PROXY
// that is the last X-Forwarded-For entry, the one the proxy itself added;
// earlier ones are whatever the client sent.
func (s *Server) limiterIP(r *http.Request) string {
	if s.cfg.TrustProxy {
		forwarded := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
		last := strings.TrimSpace(forwarded[strings.LastIndexByte(forwarded, ',')+1:])
		if net.ParseIP(last) != nil {
			return last
		}
	}
	return clientIP(r)
}

// retryAfter reports how long ip must wait before another login attempt,
// or 0 if it is allowed now.
func (l *loginLimiter) retryAfter(ip string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.retryAfterLocked(ip, now)
}

func (l *loginLimiter) retryAfterLocked(ip string, now time.Time) time.Duration {
	recent := pruneAttempts(l.attempts[ip], now.Add(-loginRateLimitWindow))
	if len(recent) < loginRateLimitMax {
		return 0
	}
	return max(recent[0].at.Add(loginRateLimitWindow).Sub(now), time.Second)
}

// check decides on a password that was found to be right or wrong. Checking
// the limit and recording the attempt is one step, so parallel guesses can't
// get past it, and a right password isn't given away while ip has to wait.
func (l *loginLimiter) check(ip, guess string, right bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if l.retryAfterLocked(ip, now) > 0 {
		return false
	}
	if right {
		delete(l.attempts, ip)
		return true
	}
	recent := pruneAttempts(l.attempts[ip], now.Add(-loginRateLimitWindow))
	if guess == "" || !slices.ContainsFunc(recent, func(a loginAttempt) bool { return a.guess == guess }) {
		l.attempts[ip] = append(recent, loginAttempt{now, guess})
	}
	return false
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

func pruneAttempts(attempts []loginAttempt, cutoff time.Time) []loginAttempt {
	i := 0
	for i < len(attempts) && !attempts[i].at.After(cutoff) {
		i++
	}
	return attempts[i:]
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

func (s *Server) isValidSession(sessionToken string) bool {
	s.sessionsMu.RLock()
	defer s.sessionsMu.RUnlock()
	expiry, exists := s.sessions[sessionToken]
	return exists && expiry.After(time.Now())
}

func (s *Server) createSession() string {
	token := randomID(52) // 260 bits
	s.sessionsMu.Lock()
	defer s.sessionsMu.Unlock()
	s.sessions[token] = time.Now().Add(24 * time.Hour)
	return token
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

func setSessionCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     "session_token",
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteStrictMode,
	})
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

// identify reports what r's credentials allow, and the ID of the delegated
// key when they are one. Failed Basic Auth or API key attempts are logged
// for fail2ban.
func (s *Server) identify(r *http.Request) (got access, keyID string) {
	temp := s.validTempAuth(r)
	if s.isValidSession(s.getSessionToken(r)) || s.validAPIKey(r) || !temp && s.validBasicAuth(r) {
		return accessOwner, ""
	}
	if token := r.Header.Get("X-Api-Key"); token != "" {
		if rec, ok := s.lookupAPIKey(token); ok {
			return rec.Scope.access(), rec.ID
		}
	}
	if temp {
		return accessTemp, ""
	}
	s.logPresentedCredentialFailure(r)
	return accessNone, ""
}

// authorized reports whether r may read and manage stored files and links:
// the owner or a full-scope delegated key.
func (s *Server) authorized(r *http.Request) bool {
	got, _ := s.identify(r)
	return got >= accessFull
}

// requireAccess answers 401 without valid credentials and 403 when they
// don't allow enough.
func (s *Server) requireAccess(need access, fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got, keyID := s.identify(r)
		switch {
		case got == accessNone && s.basicAuthLimited(w, r):
			writeError(w, http.StatusTooManyRequests, tooManyLogins)
		case got == accessNone:
			writeError(w, http.StatusUnauthorized, "Authentication required")
		case got < need:
			writeError(w, http.StatusForbidden, "These credentials don't allow this")
		default:
			fn(w, withKeyID(r, keyID))
		}
	}
}

const tooManyLogins = "Too many login attempts, please try again later"

// loginLimited reports whether r's address has to wait before trying another
// owner password, and sets Retry-After if so.
func (s *Server) loginLimited(w http.ResponseWriter, r *http.Request) bool {
	wait := s.loginLimit.retryAfter(s.limiterIP(r), time.Now())
	if wait == 0 {
		return false
	}
	w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())))
	return true
}

func (s *Server) basicAuthLimited(w http.ResponseWriter, r *http.Request) bool {
	_, _, basic := r.BasicAuth()
	return basic && s.loginLimited(w, r)
}

// logAuthFailure writes the line fail2ban matches:
//
//	auth failure: remote=<ip> forwarded="<X-Forwarded-For>" method=<method>
//
// forwarded is client-controlled unless a trusted proxy overwrites it.
func logAuthFailure(r *http.Request, method string) {
	log.Printf("auth failure: remote=%s forwarded=%q method=%s", clientIP(r), r.Header.Get("X-Forwarded-For"), method)
}

// logPresentedCredentialFailure logs failed Basic Auth or API key attempts.
// Missing or expired session cookies are not logged: the UI makes those
// requests routinely.
func (s *Server) logPresentedCredentialFailure(r *http.Request) {
	if _, _, ok := r.BasicAuth(); ok {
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
	return ok && s.loginLimit.check(s.limiterIP(r), tokenHash(username+":"+password), s.ownerCredentials(username, password))
}

// ownerCredentials evaluates both comparisons so timing doesn't reveal a
// correct username.
func (s *Server) ownerCredentials(username, password string) bool {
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
	username, password := "temp-"+randomID(12), randomID(32)
	expires := time.Now().Add(5 * time.Minute)
	s.sessionsMu.Lock()
	s.tempAuth[username] = tempCredential{password: password, expires: expires}
	s.sessionsMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "username": username, "password": password, "expires": expires})
}

func (s *Server) loginHandler(w http.ResponseWriter, r *http.Request) {
	if s.loginLimited(w, r) {
		writeError(w, http.StatusTooManyRequests, tooManyLogins)
		return
	}

	var creds struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}

	if !decodeJSON(w, r, &creds) {
		return
	}

	if !s.loginLimit.check(s.limiterIP(r), "", s.ownerCredentials(creds.Username, creds.Password)) {
		logAuthFailure(r, "login")
		writeError(w, http.StatusUnauthorized, "Invalid username or password")
		return
	}

	setSessionCookie(w, r, s.createSession(), 86400) // 24 hours

	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Server) logoutHandler(w http.ResponseWriter, r *http.Request) {
	s.deleteSession(s.getSessionToken(r))
	setSessionCookie(w, r, "", -1)
	writeJSON(w, http.StatusOK, map[string]any{"success": true})
}

func (s *Server) checkAuthHandler(w http.ResponseWriter, r *http.Request) {
	sessionToken := s.getSessionToken(r)
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": s.isValidSession(sessionToken)})
}
