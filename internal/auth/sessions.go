package auth

import (
	"crypto/rand"
	"encoding/base64"
	"sync"
	"time"
)

type Session struct {
	ID      string
	Itcode  string
	CSRF    string
	Expires time.Time
}

// Sessions is an in-memory session table; restarting the server logs everyone out.
type Sessions struct {
	ttl time.Duration
	mu  sync.Mutex
	m   map[string]*Session
}

func NewSessions(ttl time.Duration) *Sessions {
	return &Sessions{ttl: ttl, m: map[string]*Session{}}
}

func randomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Sessions) Create(itcode string, now time.Time) Session {
	sess := &Session{ID: randomToken(32), Itcode: itcode, CSRF: randomToken(24), Expires: now.Add(s.ttl)}
	s.mu.Lock()
	s.m[sess.ID] = sess
	s.mu.Unlock()
	return *sess
}

// Get returns a copy of the live session or nil.
func (s *Sessions) Get(id string, now time.Time) *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.m[id]
	if sess == nil {
		return nil
	}
	if !now.Before(sess.Expires) {
		delete(s.m, id)
		return nil
	}
	cp := *sess
	return &cp
}

func (s *Sessions) Delete(id string) {
	s.mu.Lock()
	delete(s.m, id)
	s.mu.Unlock()
}

// DeleteUser ends every session of itcode.
func (s *Sessions) DeleteUser(itcode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, sess := range s.m {
		if sess.Itcode == itcode {
			delete(s.m, id)
		}
	}
}

func (s *Sessions) Sweep(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, sess := range s.m {
		if !now.Before(sess.Expires) {
			delete(s.m, id)
		}
	}
}
