package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/micanis/charla/internal/protocol"
)

// fakeServer speaks just enough of the daemon protocol for the client.
type fakeServer struct {
	t       *testing.T
	reject  string
	conns   atomic.Int32
	hellos  chan protocol.Hello
	dropAll chan struct{}
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer c.CloseNow()
	ctx := r.Context()
	n := f.conns.Add(1)

	_, b, err := c.Read(ctx)
	if err != nil {
		return
	}
	var h protocol.Hello
	json.Unmarshal(b, &h)
	f.hellos <- h
	if f.reject != "" {
		writeJSON(ctx, c, map[string]any{"type": "hello.rejected", "reason": f.reject})
		return
	}
	writeJSON(ctx, c, session("status", map[string]any{"status": "server_info", "serverId": "srv_test", "version": "0.18.2"}))
	// An unsolicited event right after hello.
	writeJSON(ctx, c, session("agent_update", map[string]any{"kind": "remove", "agentId": "x"}))

	go func() {
		<-f.dropAll
		if n == 1 {
			c.CloseNow()
		}
	}()
	for {
		_, b, err := c.Read(ctx)
		if err != nil {
			return
		}
		var outer protocol.Outer
		json.Unmarshal(b, &outer)
		if outer.Type == "ping" {
			writeJSON(ctx, c, map[string]any{"type": "pong"})
			continue
		}
		var in map[string]any
		json.Unmarshal(outer.Message, &in)
		id, _ := in["requestId"].(string)
		switch in["type"] {
		case "echo_request":
			writeJSON(ctx, c, session("echo_response", map[string]any{"requestId": id, "text": in["text"], "error": nil}))
		case "fail_request":
			writeJSON(ctx, c, session("rpc_error", map[string]any{"requestId": id, "error": "nope", "code": "bad"}))
		case "create_agent_request":
			writeJSON(ctx, c, session("status", map[string]any{"status": "agent_create_failed", "requestId": id, "error": "no provider"}))
		}
	}
}

func session(typ string, payload any) map[string]any {
	return map[string]any{"type": "session", "message": map[string]any{"type": typ, "payload": payload}}
}

func writeJSON(ctx context.Context, c *websocket.Conn, v any) {
	b, _ := json.Marshal(v)
	c.Write(ctx, websocket.MessageText, b)
}

func newFake(t *testing.T) (*fakeServer, string) {
	f := &fakeServer{t: t, hellos: make(chan protocol.Hello, 10), dropAll: make(chan struct{})}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
}

func dial(t *testing.T, url string) *Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := Dial(ctx, Options{URL: url, ClientID: "cid_test", Token: strings.Repeat("a", 43)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func nextEvent(t *testing.T, c *Client, typ string) Event {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case ev := <-c.Events():
			if ev.Type == typ {
				return ev
			}
		case <-timeout:
			t.Fatalf("no %s event", typ)
		}
	}
}

func TestHelloAndRequests(t *testing.T) {
	f, url := newFake(t)
	c := dial(t, url)

	h := <-f.hellos
	if h.ClientType != "cli" || h.Auth == nil || h.Auth.Kind != "localCredential" || !h.Capabilities["owned_subscriptions"] || h.Capabilities["binary_chunking_v1"] {
		t.Errorf("hello = %+v", h)
	}
	if c.ServerInfo().Version != "0.18.2" {
		t.Errorf("server info = %+v", c.ServerInfo())
	}
	nextEvent(t, c, "agent_update")

	ctx := context.Background()
	var r struct{ Text string }
	if err := c.Request(ctx, "echo_request", map[string]string{"text": "hi"}, &r); err != nil || r.Text != "hi" {
		t.Errorf("echo: %v %+v", err, r)
	}
	var re *ResponseError
	if err := c.Request(ctx, "fail_request", nil, nil); !errors.As(err, &re) || re.Code != "bad" {
		t.Errorf("rpc_error: %v", err)
	}
	if err := c.Request(ctx, "create_agent_request", nil, nil); !errors.As(err, &re) || re.Type != "agent_create_failed" {
		t.Errorf("create failure: %v", err)
	}
}

func TestHelloRejected(t *testing.T) {
	f, url := newFake(t)
	f.reject = "incorrect_password"
	_, err := Dial(context.Background(), Options{URL: url, ClientID: "cid_test"})
	var rej *RejectedError
	if !errors.As(err, &rej) || rej.Reason != "incorrect_password" {
		t.Fatalf("err = %v", err)
	}
}

func TestReconnect(t *testing.T) {
	f, url := newFake(t)
	c := dial(t, url)
	<-f.hellos
	nextEvent(t, c, EventConnected)

	close(f.dropAll)
	nextEvent(t, c, EventDisconnected)
	ev := nextEvent(t, c, EventConnected)
	if !ev.Reconnected {
		t.Error("second connection not marked as reconnected")
	}
	if h := <-f.hellos; h.ClientID != "cid_test" {
		t.Errorf("rehello = %+v", h)
	}
	var r struct{ Text string }
	if err := c.Request(context.Background(), "echo_request", map[string]string{"text": "again"}, &r); err != nil || r.Text != "again" {
		t.Errorf("after reconnect: %v %+v", err, r)
	}
}

func TestSessionFrame(t *testing.T) {
	f, err := sessionFrame("x_request", "r1", protocol.CancelAgentRequest{AgentID: "a"})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(f)
	want := `{"message":{"agentId":"a","requestId":"r1","type":"x_request"},"type":"session"}`
	if string(b) != want {
		t.Errorf("got %s", b)
	}
}

func TestTraceRedactsToken(t *testing.T) {
	var buf bytes.Buffer
	c := &Client{opts: Options{Token: "secret-token", Trace: &buf}}
	c.trace("out", []byte(`{"type":"hello","auth":{"kind":"localCredential","token":"secret-token"}}`))
	if strings.Contains(buf.String(), "secret-token") {
		t.Fatalf("token leaked into trace: %s", buf.String())
	}
}
