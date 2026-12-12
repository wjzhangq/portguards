package hub

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

type ctxT = context.Context

var (
	ErrOffline = errors.New("client offline")
	ErrTimeout = errors.New("no reply from client")
)

// Conn is one live WebSocket session with a client.
type Conn struct {
	h      *Hub
	ws     *websocket.Conn
	remote string

	// set once after hello
	hello    Hello
	helloID  string
	clientID string

	// connection metadata for upgrade download URL construction
	host string
	tls  bool

	ctx    context.Context
	cancel context.CancelFunc
	last   atomic.Int64 // unix nanos of the last received frame
	ready  atomic.Bool  // a sync was applied successfully
	// admitted is set once the client is approved and welcome is about to be
	// sent; before that the connection only waits for a decision.
	admitted atomic.Bool
	decision chan string // approval decided by an admin while pending
	work     chan Envelope

	queuedBytes atomic.Int64 // payload bytes in work, owned by readLoop/worker

	pendMu  sync.Mutex
	pending map[string]chan Envelope

	closeOnce sync.Once

	stateMu       sync.Mutex
	offlineReason string          // why the client is going offline; "" means disconnected
	ports         json.RawMessage // last ports_report data
	portsRev      int64           // revision of ports
	checked       json.RawMessage // last list snapshot, used to confirm execution
	checkedRev    int64
	warnings      []string        // last sync_result warnings
	sampling      json.RawMessage // last known sampling availability
	procs         json.RawMessage // last procs_report data

	// sync coalescing - per-connection sync request channel
	syncReq chan struct{}
}

func newConn(h *Hub, remote string, host string, tls bool) *Conn {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Conn{h: h, remote: remote, ctx: ctx, cancel: cancel,
		host: host, tls: tls,
		work: make(chan Envelope, 64), pending: map[string]chan Envelope{},
		syncReq: make(chan struct{}, 1), decision: make(chan string, 1)}
	c.touch()
	return c
}

func (c *Conn) touch() { c.last.Store(time.Now().UnixNano()) }

// requestSync signals that a sync is due. It coalesces multiple requests into one.
func (c *Conn) requestSync() {
	select {
	case c.syncReq <- struct{}{}:
	default:
	}
}

// syncLoop handles coalesced sync requests.
func (c *Conn) syncLoop() {
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-c.syncReq:
			c.h.sync(c)
		}
	}
}

func (c *Conn) ClientID() string { return c.clientID }
func (c *Conn) Hello() Hello     { return c.hello }
func (c *Conn) Ready() bool      { return c.ready.Load() }
func (c *Conn) Remote() string   { return c.remote }

// closeWith closes the connection once with the given code.
// The handshake runs before cancel. Cancelling the context passed to
// Read/Write makes the websocket library drop TCP with no status code, and a
// TCP close that still has unread client bytes is a RST, so the peer sees
// close code 0.
func (c *Conn) closeWith(code websocket.StatusCode, reason string) {
	c.closeOnce.Do(func() {
		_ = c.ws.Close(code, reason)
		c.cancel()
	})
}

// send writes one envelope and returns its id.
func (c *Conn) send(typ, replyTo string, data any) (string, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return "", err
	}
	env := Envelope{Type: typ, ID: newID(), ReplyTo: replyTo, TS: stamp(c.h.now()), Data: raw}
	b, _ := json.Marshal(env)
	wctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	if err := c.ws.Write(wctx, websocket.MessageText, b); err != nil {
		return "", ErrOffline
	}
	return env.ID, nil
}

// request sends a message and waits for the envelope that replies to it.
func (c *Conn) request(typ string, data any) (Envelope, error) {
	wait, err := c.startRequest(typ, data)
	if err != nil {
		return Envelope{}, err
	}
	return wait()
}

// startRequest registers a reply waiter and writes the message. The returned
// wait function blocks until the reply arrives, ReplyTimeout passes or the
// connection closes; it must be called exactly once to release the waiter.
func (c *Conn) startRequest(typ string, data any) (func() (Envelope, error), error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	env := Envelope{Type: typ, ID: newID(), TS: stamp(c.h.now()), Data: raw}
	ch := make(chan Envelope, 1)
	c.pendMu.Lock()
	c.pending[env.ID] = ch
	c.pendMu.Unlock()
	release := func() {
		c.pendMu.Lock()
		delete(c.pending, env.ID)
		c.pendMu.Unlock()
	}
	b, _ := json.Marshal(env)
	wctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	err = c.ws.Write(wctx, websocket.MessageText, b)
	cancel()
	if err != nil {
		release()
		return nil, ErrOffline
	}
	return func() (Envelope, error) {
		defer release()
		t := time.NewTimer(c.h.opts.ReplyTimeout)
		defer t.Stop()
		select {
		case reply := <-ch:
			return reply, nil
		case <-t.C:
			return Envelope{}, ErrTimeout
		case <-c.ctx.Done():
			return Envelope{}, ErrOffline
		}
	}, nil
}

// readLoop dispatches replies to waiters and everything else to the worker.
func (c *Conn) readLoop() {
	defer c.cancel()
	bucket := newBucket(c.h.opts.MsgRate, c.h.opts.MsgBurst, time.Now())
	for {
		env, err := c.read()
		if err != nil {
			return
		}
		if !bucket.take(time.Now()) {
			slog.Warn("client message rate exceeded", "mac", c.hello.MAC)
			c.closeWith(websocket.StatusPolicyViolation, "message rate exceeded")
			return
		}
		if env.ReplyTo != "" {
			c.pendMu.Lock()
			ch := c.pending[env.ReplyTo]
			c.pendMu.Unlock()
			if ch != nil {
				select {
				case ch <- env:
				default: // waiter already got a reply or gave up
				}
				continue
			}
		}
		n := int64(len(env.Data))
		if c.queuedBytes.Add(n) > c.h.opts.MaxQueueBytes {
			slog.Warn("client message queue too large", "mac", c.hello.MAC)
			c.closeWith(websocket.StatusTryAgainLater, "message queue full")
			return
		}
		select {
		case c.work <- env:
		default:
			slog.Warn("client message queue full", "mac", c.hello.MAC)
			c.closeWith(websocket.StatusTryAgainLater, "message queue full")
			return
		}
	}
}

// read returns the next text frame as an envelope; binary frames close with 1003.
func (c *Conn) read() (Envelope, error) {
	for {
		typ, b, err := c.ws.Read(c.ctx)
		if err != nil {
			return Envelope{}, err
		}
		c.touch()
		if typ != websocket.MessageText {
			c.closeWith(websocket.StatusUnsupportedData, "binary frames are not supported")
			return Envelope{}, errors.New("binary frame")
		}
		var env Envelope
		if err := json.Unmarshal(b, &env); err != nil || env.Type == "" {
			slog.Debug("ignoring malformed message", "mac", c.hello.MAC)
			continue
		}
		return env, nil
	}
}

// heartbeat pings periodically and closes with 4009 when the peer is silent.
func (c *Conn) heartbeat() {
	ping := time.NewTicker(c.h.opts.PingInterval)
	defer ping.Stop()
	check := time.NewTicker(max(c.h.opts.IdleTimeout/6, 20*time.Millisecond))
	defer check.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-ping.C:
			go c.ping()
		case <-check.C:
			if time.Since(time.Unix(0, c.last.Load())) > c.h.opts.IdleTimeout {
				c.closeWith(CloseHeartbeat, "heartbeat timeout")
				return
			}
		}
	}
}

// ping sends one ping and waits for the pong at most one ping interval.
func (c *Conn) ping() {
	ctx, cancel := context.WithTimeout(c.ctx, c.h.opts.PingInterval)
	defer cancel()
	if err := c.ws.Ping(ctx); err != nil {
		slog.Debug("ping failed", "mac", c.hello.MAC, "err", err)
	}
}

// bucket is a token bucket used by a single goroutine.
type bucket struct {
	rate, tokens, burst float64
	last                time.Time
}

func newBucket(rate float64, burst int, now time.Time) *bucket {
	return &bucket{rate: rate, tokens: float64(burst), burst: float64(burst), last: now}
}

// take consumes one token and reports whether one was available.
func (b *bucket) take(now time.Time) bool {
	b.tokens = min(b.burst, b.tokens+now.Sub(b.last).Seconds()*b.rate)
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// SetOfflineReason records why the client is about to disconnect.
func (c *Conn) SetOfflineReason(r string) {
	c.stateMu.Lock()
	c.offlineReason = r
	c.stateMu.Unlock()
}

func (c *Conn) getOfflineReason() string {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	return c.offlineReason
}
