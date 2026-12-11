package hub

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/wjzhangq/portguards/internal/audit"
	"github.com/wjzhangq/portguards/internal/policy"
	"github.com/wjzhangq/portguards/internal/store"
)

type Options struct {
	StatsInterval int           // welcome.stats_interval_secs
	HelloTimeout  time.Duration // close 4001 if no hello
	IdleTimeout   time.Duration // close 4009 if no frame at all
	PingInterval  time.Duration
	ReplyTimeout  time.Duration // cmd/sync reply wait; also op catch-up deadline
	RealIP        func(*http.Request) string
	// IsHTTPS reports whether the client-facing request was HTTPS.
	// Nil means r.TLS != nil. Set this when a trusted proxy terminates TLS.
	IsHTTPS func(*http.Request) bool
	// Inbound flow control; zero values select the defaults below.
	MsgRate       float64 // sustained messages per second per connection
	MsgBurst      int     // token bucket size
	MaxQueueBytes int64   // payload bytes queued for the worker
}

const (
	defaultMsgRate       = 50
	defaultMsgBurst      = 200
	defaultMaxQueueBytes = 8 << 20
)

// DefaultOptions follows protocol.md / PRD section 6.
func DefaultOptions(statsInterval int) Options {
	return Options{StatsInterval: statsInterval, HelloTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second,
		PingInterval: 20 * time.Second, ReplyTimeout: 30 * time.Second}
}

// Hub tracks live client connections.
type Hub struct {
	st    *store.Store
	audit *audit.Logger
	opts  Options
	now   func() time.Time

	mu    sync.Mutex
	byMAC map[string]*Conn // every registered connection, pending ones included
	byID  map[string]*Conn // connections whose client row is known
	locks map[string]*clientLock

	sessions sync.WaitGroup // running sessions, awaited by Shutdown

	// OnPolicyChanged is called (with the client lock held) after the stored
	// policy of a client changed for any reason.
	OnPolicyChanged func(clientID string, before, after policy.Policy)
	// OnReport receives ports_report / stats_report / event messages.
	OnReport func(c *Conn, env Envelope)
}

func New(st *store.Store, al *audit.Logger, opts Options) *Hub {
	if opts.StatsInterval <= 0 {
		opts.StatsInterval = defaultStatsPeriod
	}
	if opts.MsgRate <= 0 {
		opts.MsgRate = defaultMsgRate
	}
	if opts.MsgBurst <= 0 {
		opts.MsgBurst = defaultMsgBurst
	}
	if opts.MaxQueueBytes <= 0 {
		opts.MaxQueueBytes = defaultMaxQueueBytes
	}
	return &Hub{st: st, audit: al, opts: opts, now: time.Now,
		byMAC: map[string]*Conn{}, byID: map[string]*Conn{}, locks: map[string]*clientLock{}}
}

// clientLock is a mutex that can be abandoned when the waiter's ctx ends.
// refs counts holders plus waiters; the entry is deleted when it drops to 0.
type clientLock struct {
	ch   chan struct{}
	refs int
}

// lock serializes every policy read-modify-write of one client. It returns
// ctx.Err() if ctx ends before the lock is acquired.
func (h *Hub) lock(ctx context.Context, clientID string) (func(), error) {
	h.mu.Lock()
	l := h.locks[clientID]
	if l == nil {
		l = &clientLock{ch: make(chan struct{}, 1)}
		h.locks[clientID] = l
	}
	l.refs++
	h.mu.Unlock()
	select {
	case l.ch <- struct{}{}:
	case <-ctx.Done():
		h.release(clientID, l)
		return nil, ctx.Err()
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			<-l.ch
			h.release(clientID, l)
		})
	}, nil
}

func (h *Hub) release(clientID string, l *clientLock) {
	h.mu.Lock()
	defer h.mu.Unlock()
	l.refs--
	if l.refs == 0 && h.locks[clientID] == l {
		delete(h.locks, clientID)
	}
}

// lockCount returns the number of lock entries (for tests).
func (h *Hub) lockCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.locks)
}

// ServeHTTP upgrades without credentials and runs the session; the client
// is identified by hello.mac and must be approved (protocol.md 3).
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	remote := r.RemoteAddr
	if h.opts.RealIP != nil {
		remote = h.opts.RealIP(r)
	}
	host := r.Host
	https := r.TLS != nil
	if h.opts.IsHTTPS != nil {
		https = h.opts.IsHTTPS(r)
	}
	c := newConn(h, remote, host, https)
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OnPingReceived: func(_ ctxT, _ []byte) bool { c.touch(); return true },
		OnPongReceived: func(_ ctxT, _ []byte) { c.touch() },
	})
	if err != nil {
		slog.Debug("websocket accept failed", "err", err)
		return
	}
	ws.SetReadLimit(MaxFrameBytes)
	c.ws = ws
	h.sessions.Add(1)
	defer h.sessions.Done()
	c.run()
}

// Online reports whether the client has a live connection, approved or not.
func (h *Hub) Online(clientID string) bool { return h.anyConn(clientID) != nil }

// conn returns the live connection of an approved client that got welcome.
// Pending connections are invisible to commands, syncs and reports.
func (h *Hub) conn(clientID string) *Conn {
	if c := h.anyConn(clientID); c != nil && c.admitted.Load() {
		return c
	}
	return nil
}

func (h *Hub) anyConn(clientID string) *Conn {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.byID[clientID]
}

// ClientArch returns the arch from the live hello, or the last hello stored
// for an offline client. An empty string means the client never reported one.
func (h *Hub) ClientArch(clientID string) string {
	if c := h.conn(clientID); c != nil && c.hello.Arch != "" {
		return c.hello.Arch
	}
	row, err := h.st.ClientByID(context.Background(), clientID)
	if err != nil {
		return ""
	}
	return row.Arch
}

// Shutdown closes every connection and waits (up to 5s) for the sessions to
// finish their final writes, so the store can be closed safely afterwards.
func (h *Hub) Shutdown() {
	for _, c := range h.all() {
		c.closeWith(websocket.StatusGoingAway, "server shutting down")
	}
	done := make(chan struct{})
	go func() { h.sessions.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		slog.Warn("sessions still running at shutdown")
	}
}

func (h *Hub) all() []*Conn {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]*Conn, 0, len(h.byMAC))
	for _, c := range h.byMAC {
		out = append(out, c)
	}
	return out
}
