// Package daemon talks to a Paseo daemon over WebSocket: hello, request /
// response correlation, keepalive pings and automatic reconnection.
package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"

	"github.com/micanis/charla/internal/protocol"
)

const (
	pingInterval   = 10 * time.Second
	idleTimeout    = 30 * time.Second
	helloTimeout   = 10 * time.Second
	requestTimeout = 60 * time.Second
	maxBackoff     = 10 * time.Second
	readLimit      = 100 << 20
)

var (
	// ErrDisconnected is returned for requests in flight when the connection drops.
	ErrDisconnected = errors.New("daemon connection lost")
	// ErrClosed is returned after Close.
	ErrClosed = errors.New("daemon client closed")
)

// RejectedError is returned when the daemon answers hello with hello.rejected.
type RejectedError struct{ Reason string }

func (e *RejectedError) Error() string { return "daemon rejected hello: " + e.Reason }

// ResponseError is an error reported by the daemon for one request.
type ResponseError struct {
	Type    string
	Message string
	Code    string
}

func (e *ResponseError) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("%s: %s (%s)", e.Type, e.Message, e.Code)
	}
	return fmt.Sprintf("%s: %s", e.Type, e.Message)
}

// Synthetic event types emitted on the Events channel.
const (
	EventConnected    = "charla.connected"
	EventDisconnected = "charla.disconnected"
)

// Event is a session message that is not a response to one of our requests,
// or a synthetic connection event.
type Event struct {
	Type    string
	Payload json.RawMessage
	// Err is set on EventDisconnected.
	Err error
	// Reconnected is set on EventConnected after the first connection.
	Reconnected bool
}

// Options configures a Client.
type Options struct {
	// URL is the WebSocket endpoint, e.g. ws://127.0.0.1:6767/ws.
	URL        string
	ClientID   string
	Token      string
	AppVersion string
	// Trace, when set, receives every frame as a JSON line, with Token redacted.
	Trace io.Writer
}

type result struct {
	msg protocol.Inner
	err error
}

// Client is a connection to a Paseo daemon. It reconnects automatically
// after the first successful Dial until Close is called.
type Client struct {
	opts   Options
	events chan Event

	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	conn    *websocket.Conn
	pending map[string]chan result
	info    protocol.ServerInfo

	traceMu sync.Mutex
}

// Dial connects, performs hello and starts the background loops.
func Dial(ctx context.Context, opts Options) (*Client, error) {
	cctx, cancel := context.WithCancel(context.Background())
	c := &Client{
		opts:    opts,
		events:  make(chan Event, 1024),
		ctx:     cctx,
		cancel:  cancel,
		pending: map[string]chan result{},
	}
	conn, info, err := c.connect(ctx)
	if err != nil {
		cancel()
		return nil, err
	}
	c.mu.Lock()
	c.conn = conn
	c.info = info
	c.mu.Unlock()
	go c.run(conn)
	return c, nil
}

// Events returns the stream of unsolicited session messages.
func (c *Client) Events() <-chan Event { return c.events }

// ServerInfo returns the daemon info from the latest hello.
func (c *Client) ServerInfo() protocol.ServerInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.info
}

// Close shuts the connection down and stops reconnecting.
func (c *Client) Close() error {
	c.cancel()
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	if conn != nil {
		return conn.Close(websocket.StatusNormalClosure, "bye")
	}
	return nil
}

func (c *Client) connect(ctx context.Context) (*websocket.Conn, protocol.ServerInfo, error) {
	var info protocol.ServerInfo
	conn, _, err := websocket.Dial(ctx, c.opts.URL, nil)
	if err != nil {
		return nil, info, fmt.Errorf("connect %s: %w", c.opts.URL, err)
	}
	conn.SetReadLimit(readLimit)

	hello := protocol.Hello{
		Type:            "hello",
		ClientID:        c.opts.ClientID,
		ClientType:      "cli",
		ProtocolVersion: protocol.ProtocolVersion,
		AppVersion:      c.opts.AppVersion,
		Capabilities:    protocol.ClientCapabilities,
	}
	if c.opts.Token != "" {
		hello.Auth = &protocol.Auth{Kind: "localCredential", Token: c.opts.Token}
	}
	hctx, cancel := context.WithTimeout(ctx, helloTimeout)
	defer cancel()
	if err := c.write(hctx, conn, hello); err != nil {
		conn.CloseNow()
		return nil, info, fmt.Errorf("send hello: %w", err)
	}
	for {
		outer, err := c.read(hctx, conn)
		if err != nil {
			conn.CloseNow()
			return nil, info, fmt.Errorf("wait for hello reply: %w", err)
		}
		switch outer.Type {
		case "hello.rejected":
			conn.CloseNow()
			return nil, info, &RejectedError{Reason: outer.Reason}
		case "session":
			var inner protocol.Inner
			if json.Unmarshal(outer.Message, &inner) != nil || inner.Type != "status" {
				continue
			}
			if json.Unmarshal(inner.Payload, &info) != nil || info.Status != "server_info" {
				continue
			}
			return conn, info, nil
		}
	}
}

// run owns one connection and reconnects when it drops.
func (c *Client) run(conn *websocket.Conn) {
	reconnected := false
	for {
		c.emit(Event{Type: EventConnected, Reconnected: reconnected})
		err := c.serve(conn)
		c.failPending()
		if c.ctx.Err() != nil {
			close(c.events)
			return
		}
		c.emit(Event{Type: EventDisconnected, Err: err})

		conn = c.redial()
		if conn == nil {
			close(c.events)
			return
		}
		reconnected = true
	}
}

func (c *Client) redial() *websocket.Conn {
	backoff := 250 * time.Millisecond
	for {
		select {
		case <-c.ctx.Done():
			return nil
		case <-time.After(backoff + time.Duration(rand.Int64N(int64(backoff/4)+1))):
		}
		ctx, cancel := context.WithTimeout(c.ctx, helloTimeout)
		conn, info, err := c.connect(ctx)
		cancel()
		if err == nil {
			c.mu.Lock()
			c.conn = conn
			c.info = info
			c.mu.Unlock()
			return conn
		}
		backoff = min(backoff*2, maxBackoff)
	}
}

// serve reads frames until the connection fails.
func (c *Client) serve(conn *websocket.Conn) error {
	ctx, cancel := context.WithCancel(c.ctx)
	defer cancel()
	defer conn.CloseNow()

	lastRead := make(chan struct{}, 1)
	go func() {
		t := time.NewTicker(pingInterval)
		defer t.Stop()
		last := time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case <-lastRead:
				last = time.Now()
			case <-t.C:
				// Also covers sleep / resume: a stale socket gets no pong.
				if time.Since(last) > idleTimeout {
					conn.CloseNow()
					return
				}
				wctx, wcancel := context.WithTimeout(ctx, 5*time.Second)
				_ = c.write(wctx, conn, map[string]string{"type": "ping"})
				wcancel()
			}
		}
	}()

	for {
		outer, err := c.read(ctx, conn)
		if err != nil {
			return err
		}
		select {
		case lastRead <- struct{}{}:
		default:
		}
		if outer.Type != "session" {
			continue
		}
		var inner protocol.Inner
		if err := json.Unmarshal(outer.Message, &inner); err != nil {
			continue
		}
		c.dispatch(inner)
	}
}

func (c *Client) dispatch(inner protocol.Inner) {
	var head struct {
		RequestID string `json:"requestId"`
	}
	_ = json.Unmarshal(inner.Payload, &head)
	if head.RequestID != "" {
		c.mu.Lock()
		ch, ok := c.pending[head.RequestID]
		if ok {
			delete(c.pending, head.RequestID)
		}
		c.mu.Unlock()
		if ok {
			ch <- result{msg: inner}
			return
		}
	}
	c.emit(Event{Type: inner.Type, Payload: inner.Payload})
}

func (c *Client) emit(ev Event) {
	select {
	case c.events <- ev:
	case <-c.ctx.Done():
	}
}

func (c *Client) failPending() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, ch := range c.pending {
		ch <- result{err: ErrDisconnected}
		delete(c.pending, id)
	}
}

// Request sends a session request and decodes the response payload into out
// (which may be nil). body's fields are merged with "type" and "requestId".
func (c *Client) Request(ctx context.Context, typ string, body any, out any) error {
	msg, err := c.roundTrip(ctx, typ, body)
	if err != nil {
		return err
	}
	if out != nil && len(msg.Payload) > 0 {
		if err := json.Unmarshal(msg.Payload, out); err != nil {
			return fmt.Errorf("decode %s: %w", msg.Type, err)
		}
	}
	return nil
}

func (c *Client) roundTrip(ctx context.Context, typ string, body any) (protocol.Inner, error) {
	if c.ctx.Err() != nil {
		return protocol.Inner{}, ErrClosed
	}
	id := uuid.NewString()
	frame, err := sessionFrame(typ, id, body)
	if err != nil {
		return protocol.Inner{}, err
	}
	ch := make(chan result, 1)
	c.mu.Lock()
	conn := c.conn
	c.pending[id] = ch
	c.mu.Unlock()
	cleanup := func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}

	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, requestTimeout)
		defer cancel()
	}
	if err := c.write(ctx, conn, frame); err != nil {
		cleanup()
		return protocol.Inner{}, fmt.Errorf("send %s: %w", typ, err)
	}
	select {
	case r := <-ch:
		if r.err != nil {
			return protocol.Inner{}, r.err
		}
		return r.msg, responseError(r.msg)
	case <-ctx.Done():
		cleanup()
		return protocol.Inner{}, fmt.Errorf("%s: %w", typ, ctx.Err())
	case <-c.ctx.Done():
		return protocol.Inner{}, ErrClosed
	}
}

// Notify sends a session message without waiting for a reply.
func (c *Client) Notify(ctx context.Context, typ string, body any) error {
	frame, err := sessionFrame(typ, "", body)
	if err != nil {
		return err
	}
	c.mu.Lock()
	conn := c.conn
	c.mu.Unlock()
	return c.write(ctx, conn, frame)
}

// responseError extracts an error from a response, whatever its shape.
func responseError(msg protocol.Inner) error {
	var p struct {
		Status string  `json:"status"`
		Error  *string `json:"error"`
		Code   string  `json:"code"`
	}
	_ = json.Unmarshal(msg.Payload, &p)
	switch {
	case msg.Type == "rpc_error":
		return &ResponseError{Type: msg.Type, Message: deref(p.Error), Code: p.Code}
	case msg.Type == "status" && strings.HasSuffix(p.Status, "_failed"):
		return &ResponseError{Type: p.Status, Message: deref(p.Error)}
	case p.Error != nil && *p.Error != "":
		return &ResponseError{Type: msg.Type, Message: *p.Error, Code: p.Code}
	}
	return nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// sessionFrame builds {"type":"session","message":{...body, type, requestId}}.
func sessionFrame(typ, requestID string, body any) (map[string]any, error) {
	inner := map[string]any{}
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, &inner); err != nil {
			return nil, fmt.Errorf("%s body must be a JSON object: %w", typ, err)
		}
	}
	inner["type"] = typ
	if requestID != "" {
		inner["requestId"] = requestID
	}
	return map[string]any{"type": "session", "message": inner}, nil
}

func (c *Client) write(ctx context.Context, conn *websocket.Conn, v any) error {
	if conn == nil {
		return ErrDisconnected
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.trace("out", b)
	return conn.Write(ctx, websocket.MessageText, b)
}

func (c *Client) read(ctx context.Context, conn *websocket.Conn) (protocol.Outer, error) {
	var outer protocol.Outer
	for {
		typ, b, err := conn.Read(ctx)
		if err != nil {
			return outer, err
		}
		if typ != websocket.MessageText {
			continue
		}
		c.trace("in", b)
		if err := json.Unmarshal(b, &outer); err != nil {
			continue
		}
		return outer, nil
	}
}

func (c *Client) trace(dir string, frame []byte) {
	if c.opts.Trace == nil {
		return
	}
	if c.opts.Token != "" {
		frame = bytes.ReplaceAll(frame, []byte(c.opts.Token), []byte("REDACTED"))
	}
	line, _ := json.Marshal(struct {
		T     string          `json:"t"`
		Dir   string          `json:"dir"`
		Frame json.RawMessage `json:"frame"`
	}{time.Now().Format(time.RFC3339Nano), dir, frame})
	c.traceMu.Lock()
	defer c.traceMu.Unlock()
	_, _ = c.opts.Trace.Write(append(line, '\n')) // tracing must not break the connection
}
