package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	// CookieName is the session cookie set by the HTTP server.
	CookieName = "pi_cam_session"

	maxFailures   = 5
	failureWindow = time.Minute
	blockDuration = 30 * time.Second
)

var ErrPasswordTooLong = errors.New("password must be at most 72 bytes")

// HashPassword hashes a plaintext password with bcrypt.
func HashPassword(password string) (string, error) {
	if len(password) > 72 {
		return "", ErrPasswordTooLong
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(hash), nil
}

type failureState struct {
	count        int
	windowStart  time.Time
	blockedUntil time.Time
}

// Manager verifies credentials, issues in-memory sessions and throttles failed logins.
type Manager struct {
	username     string
	passwordHash string
	ttl          time.Duration
	now          func() time.Time

	mu       sync.Mutex
	sessions map[string]time.Time
	failures map[string]*failureState
}

func New(username, passwordHash string, ttl time.Duration) *Manager {
	return &Manager{
		username:     username,
		passwordHash: passwordHash,
		ttl:          ttl,
		now:          time.Now,
		sessions:     make(map[string]time.Time),
		failures:     make(map[string]*failureState),
	}
}

func (m *Manager) Username() string {
	return m.username
}

// Login validates credentials for the given client IP. When retryAfter is positive the
// client is being throttled and should wait before trying again.
func (m *Manager) Login(ip, username, password string) (token string, ok bool, retryAfter time.Duration) {
	now := m.now()

	m.mu.Lock()
	if remaining := m.blockRemaining(ip, now); remaining > 0 {
		m.mu.Unlock()
		return "", false, remaining
	}
	m.mu.Unlock()

	userOK := subtle.ConstantTimeCompare([]byte(username), []byte(m.username)) == 1
	passOK := bcrypt.CompareHashAndPassword([]byte(m.passwordHash), []byte(password)) == nil

	m.mu.Lock()
	defer m.mu.Unlock()

	if !userOK || !passOK {
		m.recordFailure(ip, now)
		return "", false, 0
	}

	delete(m.failures, ip)
	m.pruneLocked(now)
	token, err := newToken()
	if err != nil {
		return "", false, 0
	}
	m.sessions[token] = now.Add(m.ttl)
	return token, true, 0
}

func (m *Manager) blockRemaining(ip string, now time.Time) time.Duration {
	state, exists := m.failures[ip]
	if !exists {
		return 0
	}
	if now.Before(state.blockedUntil) {
		return state.blockedUntil.Sub(now)
	}
	if !state.blockedUntil.IsZero() {
		delete(m.failures, ip)
		return 0
	}
	if now.Sub(state.windowStart) > failureWindow {
		delete(m.failures, ip)
	}
	return 0
}

func (m *Manager) recordFailure(ip string, now time.Time) {
	state, exists := m.failures[ip]
	if !exists || now.Sub(state.windowStart) > failureWindow {
		state = &failureState{windowStart: now}
		m.failures[ip] = state
	}
	state.count++
	if state.count >= maxFailures {
		state.blockedUntil = now.Add(blockDuration)
		state.count = 0
	}
}

func (m *Manager) Validate(token string) bool {
	if token == "" {
		return false
	}
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	expires, exists := m.sessions[token]
	if !exists {
		return false
	}
	if !now.Before(expires) {
		delete(m.sessions, token)
		return false
	}
	return true
}

func (m *Manager) Logout(token string) {
	m.mu.Lock()
	delete(m.sessions, token)
	m.mu.Unlock()
}

func (m *Manager) pruneLocked(now time.Time) {
	for token, expires := range m.sessions {
		if !now.Before(expires) {
			delete(m.sessions, token)
		}
	}
	for ip, state := range m.failures {
		if !state.blockedUntil.IsZero() && now.Sub(state.blockedUntil) > failureWindow {
			delete(m.failures, ip)
		} else if state.blockedUntil.IsZero() && now.Sub(state.windowStart) > failureWindow {
			delete(m.failures, ip)
		}
	}
}

func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
