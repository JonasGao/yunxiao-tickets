package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	sessionCookie = "yunxiao_session"
	sessionTTL    = 8 * time.Hour
	loginWindow   = time.Minute
	loginLimit    = 10
)

type loginAttempts struct {
	expires time.Time
	count   int
}

type authState struct {
	pass   [sha256.Size]byte
	secure bool

	mu       sync.Mutex
	sessions map[string]time.Time
	attempts map[string]loginAttempts
	nextGC   time.Time
}

func newAuth(pass string, secure bool) *authState {
	return &authState{
		pass: sha256.Sum256([]byte(pass)), secure: secure,
		sessions: make(map[string]time.Time), attempts: make(map[string]loginAttempts),
	}
}

func (a *authState) loginAllowed(r *http.Request, password string) (allowed, throttled bool) {
	address, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		address = r.RemoteAddr
	}
	pass := sha256.Sum256([]byte(password))
	valid := subtle.ConstantTimeCompare(a.pass[:], pass[:])

	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	a.prune(now)
	attempts := a.attempts[address]
	if !now.Before(attempts.expires) {
		attempts = loginAttempts{expires: now.Add(loginWindow)}
	}
	if attempts.count >= loginLimit {
		return false, true
	}
	if valid == 1 {
		delete(a.attempts, address)
		return true, false
	}
	if attempts.count == 0 && len(a.attempts) >= 4096 {
		return false, true
	}
	attempts.count++
	a.attempts[address] = attempts
	return false, false
}

// prune runs with mu held.
func (a *authState) prune(now time.Time) {
	if now.Before(a.nextGC) {
		return
	}
	for key, expiry := range a.sessions {
		if !now.Before(expiry) {
			delete(a.sessions, key)
		}
	}
	for key, attempts := range a.attempts {
		if !now.Before(attempts.expires) {
			delete(a.attempts, key)
		}
	}
	a.nextGC = now.Add(loginWindow)
}

func (a *authState) hasSession(r *http.Request) bool {
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return time.Now().Before(a.sessions[cookie.Value])
}

func (a *authState) setSession(w http.ResponseWriter, r *http.Request) {
	value := rand.Text()
	a.mu.Lock()
	a.sessions[value] = time.Now().Add(sessionTTL)
	a.mu.Unlock()
	a.setCookie(w, r, value, int(sessionTTL.Seconds()))
}

func (a *authState) clearSession(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		a.mu.Lock()
		delete(a.sessions, cookie.Value)
		a.mu.Unlock()
	}
	a.setCookie(w, r, "", -1)
}

func (a *authState) setCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: a.secure || r.TLS != nil, SameSite: http.SameSiteLaxMode,
	})
}
