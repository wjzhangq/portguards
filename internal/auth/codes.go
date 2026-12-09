// Package auth implements e-mail code login and in-memory sessions.
package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"time"
)

var (
	ErrCodeInvalid = errors.New("invalid or expired code")
	ErrRateLimited = errors.New("too many code requests from this address")
)

type TooSoonError struct{ Wait time.Duration }

func (e *TooSoonError) Error() string {
	return fmt.Sprintf("code already sent, retry in %d seconds", int(e.Wait.Seconds()))
}

type CodeOpts struct {
	Length      int
	TTL         time.Duration
	Resend      time.Duration
	MaxAttempts int
	IPLimit     int // max issued codes per source IP within IPWindow
	IPWindow    time.Duration
}

type pending struct {
	code     string
	sentAt   time.Time
	expires  time.Time
	attempts int
}

// Codes keeps verification codes and rate-limit counters in memory.
type Codes struct {
	o     CodeOpts
	mu    sync.Mutex
	codes map[string]*pending
	byIP  map[string][]time.Time
}

func NewCodes(o CodeOpts) *Codes {
	return &Codes{o: o, codes: map[string]*pending{}, byIP: map[string][]time.Time{}}
}

// Issue generates a new code for itcode requested from ip.
func (c *Codes) Issue(itcode, ip string, now time.Time) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if p := c.codes[itcode]; p != nil && now.Sub(p.sentAt) < c.o.Resend {
		return "", &TooSoonError{Wait: c.o.Resend - now.Sub(p.sentAt)}
	}
	recent := c.byIP[ip][:0:0]
	for _, ts := range c.byIP[ip] {
		if now.Sub(ts) < c.o.IPWindow {
			recent = append(recent, ts)
		}
	}
	if len(recent) >= c.o.IPLimit {
		c.byIP[ip] = recent
		return "", ErrRateLimited
	}
	c.byIP[ip] = append(recent, now)
	code, err := randomDigits(c.o.Length)
	if err != nil {
		return "", err
	}
	c.codes[itcode] = &pending{code: code, sentAt: now, expires: now.Add(c.o.TTL)}
	return code, nil
}

// Cancel drops the pending code, e.g. when sending it failed.
func (c *Codes) Cancel(itcode string) {
	c.mu.Lock()
	delete(c.codes, itcode)
	c.mu.Unlock()
}

// Verify checks code; a code is consumed on success and voided after
// MaxAttempts failures.
func (c *Codes) Verify(itcode, code string, now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.codes[itcode]
	if p == nil || !now.Before(p.expires) {
		delete(c.codes, itcode)
		return ErrCodeInvalid
	}
	if subtle.ConstantTimeCompare([]byte(p.code), []byte(code)) != 1 {
		p.attempts++
		if p.attempts >= c.o.MaxAttempts {
			delete(c.codes, itcode)
		}
		return ErrCodeInvalid
	}
	delete(c.codes, itcode)
	return nil
}

// Sweep removes expired codes and stale rate-limit entries.
func (c *Codes) Sweep(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, p := range c.codes {
		if !now.Before(p.expires) && now.Sub(p.sentAt) >= c.o.Resend {
			delete(c.codes, k)
		}
	}
	for ip, list := range c.byIP {
		if len(list) == 0 || now.Sub(list[len(list)-1]) >= c.o.IPWindow {
			delete(c.byIP, ip)
		}
	}
}

func randomDigits(n int) (string, error) {
	b := make([]byte, n)
	for i := range b {
		d, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", err
		}
		b[i] = byte('0' + d.Int64())
	}
	return string(b), nil
}
