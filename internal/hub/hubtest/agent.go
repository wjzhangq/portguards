// Package hubtest provides a scriptable fake portguard agent for tests.
package hubtest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// Agent is one fake client connection.
type Agent struct {
	WS      *websocket.Conn
	seq     atomic.Int64
	in      chan Msg
	done    chan struct{}
	close   websocket.CloseError
	readErr error
}

// Msg is a received envelope.
type Msg struct {
	Type    string          `json:"type"`
	ID      string          `json:"id"`
	ReplyTo string          `json:"reply_to"`
	TS      string          `json:"ts"`
	Data    json.RawMessage `json:"data"`
}

// Decode unmarshals Data into v.
func (m Msg) Decode(v any) error { return json.Unmarshal(m.Data, v) }

// Dial connects to wsURL (ws://host/ws); the protocol sends no credentials.
// On HTTP rejection it returns the status code with a nil agent.
func Dial(ctx context.Context, wsURL string) (*Agent, int, error) {
	ws, resp, err := websocket.Dial(ctx, wsURL, nil)
	if err != nil {
		if resp != nil {
			return nil, resp.StatusCode, err
		}
		return nil, 0, err
	}
	ws.SetReadLimit(4 << 20)
	a := &Agent{WS: ws, in: make(chan Msg, 64), done: make(chan struct{})}
	go a.readLoop()
	return a, http.StatusSwitchingProtocols, nil
}

func (a *Agent) readLoop() {
	defer close(a.done)
	for {
		_, b, err := a.WS.Read(context.Background())
		if err != nil {
			a.readErr = err
			errors.As(err, &a.close)
			return
		}
		var m Msg
		if json.Unmarshal(b, &m) == nil {
			a.in <- m
		}
	}
}

// Send writes an envelope with a fresh id and returns that id.
func (a *Agent) Send(typ string, data any) string {
	id := fmt.Sprintf("%s-%d", typ, a.seq.Add(1))
	a.SendReply(typ, id, "", data)
	return id
}

// SendReply writes an envelope with explicit id and reply_to.
func (a *Agent) SendReply(typ, id, replyTo string, data any) {
	raw, _ := json.Marshal(data)
	env := map[string]any{"type": typ, "id": id, "ts": time.Now().UTC().Format(time.RFC3339), "data": json.RawMessage(raw)}
	if replyTo != "" {
		env["reply_to"] = replyTo
	}
	b, _ := json.Marshal(env)
	a.WS.Write(context.Background(), websocket.MessageText, b)
}

// Recv waits for the next message of any type.
func (a *Agent) Recv(timeout time.Duration) (Msg, error) {
	select {
	case m := <-a.in:
		return m, nil
	case <-a.done:
		select {
		case m := <-a.in:
			return m, nil
		default:
		}
		return Msg{}, fmt.Errorf("connection closed: %d %s", a.close.Code, a.close.Reason)
	case <-time.After(timeout):
		return Msg{}, errors.New("timeout waiting for message")
	}
}

// Expect waits for the next message and fails unless it has type typ.
func (a *Agent) Expect(typ string, timeout time.Duration) (Msg, error) {
	m, err := a.Recv(timeout)
	if err != nil {
		return m, fmt.Errorf("want %s: %w", typ, err)
	}
	if m.Type != typ {
		return m, fmt.Errorf("want %s, got %s: %s", typ, m.Type, strings.TrimSpace(string(m.Data)))
	}
	return m, nil
}

// ReadErr is the error that ended the read loop, if the connection closed.
func (a *Agent) ReadErr() error { return a.readErr }

// Closed waits for the connection to close and returns the close code.
func (a *Agent) Closed(timeout time.Duration) (websocket.StatusCode, error) {
	select {
	case <-a.done:
		return a.close.Code, nil
	case <-time.After(timeout):
		return 0, errors.New("connection still open")
	}
}

// Close closes the connection normally.
func (a *Agent) Close() { a.WS.Close(websocket.StatusNormalClosure, "") }

// MAC derives a stable test MAC from an IPv4 address, so tests that use one
// IP per client also get one MAC per client.
func MAC(ip string) string {
	var a, b, c, d int
	fmt.Sscanf(ip, "%d.%d.%d.%d", &a, &b, &c, &d)
	return fmt.Sprintf("02:00:%02x:%02x:%02x:%02x", a, b, c, d)
}
