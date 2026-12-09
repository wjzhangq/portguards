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
	h       *Hub
	ws      *websocket.Conn
	tokenID int64
	remote  string

	// set once after hello
	hello    Hello
	helloID  string
	clientID string

	// owned by the session goroutine
	offlineReason string

	ctx    context.Context
	cancel context.CancelFunc
	last   atomic.Int64 // unix nanos of the last received frame
	ready  atomic.Bool  // a sync was applied successfully
	work   chan Envelope

	pendMu  sync.Mutex
	pending map[string]chan Envelope

	closeOnce sync.Once

	stateMu  sync.Mutex
	ports    json.RawMessage // last ports_report data
	warnings []string        // last sync_result warnings
	sampling json.RawMessage // last known sampling availability
}

func newConn(h *Hub, tokenID int64, remote string) *Conn {
	ctx, cancel := context.WithCancel(context.Background())
	c := &Conn{h: h, tokenID: tokenID, remote: remote, ctx: ctx, cancel: cancel,
		work: make(chan Envelope, 1024), pending: map[string]chan Envelope{}}
	c.touch()
	return c
}

func (c *Conn) touch() { c.last.Store(time.Now().UnixNano()) }

func (c *Conn) ClientID() string { return c.clientID }
func (c *Conn) Hello() Hello     { return c.hello }
func (c *Conn) Ready() bool      { return c.ready.Load() }
func (c *Conn) Remote() string   { return c.remote }

// closeWith closes the connection once with the given code.
func (c *Conn) closeWith(code websocket.StatusCode, reason string) {
	c.closeOnce.Do(func() {
		go func() {
			c.ws.Close(code, reason)
			c.cancel()
		}()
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
	raw, err := json.Marshal(data)
	if err != nil {
		return Envelope{}, err
	}
	env := Envelope{Type: typ, ID: newID(), TS: stamp(c.h.now()), Data: raw}
	ch := make(chan Envelope, 1)
	c.pendMu.Lock()
	c.pending[env.ID] = ch
	c.pendMu.Unlock()
	defer func() {
		c.pendMu.Lock()
		delete(c.pending, env.ID)
		c.pendMu.Unlock()
	}()
	b, _ := json.Marshal(env)
	wctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	err = c.ws.Write(wctx, websocket.MessageText, b)
	cancel()
	if err != nil {
		return Envelope{}, ErrOffline
	}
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
}

// readLoop dispatches replies to waiters and everything else to the worker.
func (c *Conn) readLoop() {
	defer c.cancel()
	for {
		env, err := c.read()
		if err != nil {
			return
		}
		if env.ReplyTo != "" {
			c.pendMu.Lock()
			ch := c.pending[env.ReplyTo]
			c.pendMu.Unlock()
			if ch != nil {
				ch <- env
				continue
			}
		}
		select {
		case c.work <- env:
		default:
			slog.Warn("client message queue full", "client_ip", c.hello.ClientIP)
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
			slog.Debug("ignoring malformed message", "client_ip", c.hello.ClientIP)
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
			go c.ws.Ping(c.ctx)
		case <-check.C:
			if time.Since(time.Unix(0, c.last.Load())) > c.h.opts.IdleTimeout {
				c.closeWith(CloseHeartbeat, "heartbeat timeout")
				return
			}
		}
	}
}

// SetOfflineReason records why the client is about to disconnect. It must be
// called from the connection's worker (e.g. inside OnReport).
func (c *Conn) SetOfflineReason(r string) { c.offlineReason = r }
