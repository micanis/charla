//go:build integration

package daemon

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/micanis/charla/internal/protocol"
)

// TestIntegrationProbeStream creates a throwaway agent, runs one turn and
// records every frame. Opt in with CHARLA_PROBE_DIR=<cwd> CHARLA_PROBE_OUT=<file>.
func TestIntegrationProbeStream(t *testing.T) {
	dir, out := os.Getenv("CHARLA_PROBE_DIR"), os.Getenv("CHARLA_PROBE_OUT")
	if dir == "" || out == "" {
		t.Skip("set CHARLA_PROBE_DIR and CHARLA_PROBE_OUT")
	}
	provider := os.Getenv("CHARLA_PROBE_PROVIDER")
	if provider == "" {
		provider = "claude"
	}
	f, err := os.Create(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	home := PaseoHome()
	token, _ := LocalCredential(home)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	c, err := Dial(ctx, Options{URL: WSURL(ResolveHost("", home)), ClientID: "cid_charla_probe", Token: token, Trace: f})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	var created protocol.StatusPayload
	if err := c.Request(ctx, "create_agent_request", protocol.CreateAgentRequest{
		Config: protocol.AgentConfig{Provider: provider, Cwd: dir, Title: "charla probe"},
		Labels: map[string]string{},
	}, &created); err != nil {
		t.Fatal(err)
	}
	id := created.AgentID
	t.Logf("agent %s", id)
	defer c.Request(context.Background(), "archive_agent_request", protocol.FetchAgentRequest{AgentID: id}, nil)

	if err := c.Request(ctx, "agent.timeline.set_subscription.request", protocol.TimelineSubscriptionRequest{AgentIDs: []string{id}}, nil); err != nil {
		t.Fatal(err)
	}
	var cmds protocol.ListCommandsResponse
	if err := c.Request(ctx, "list_commands_request", protocol.ListCommandsRequest{AgentID: id}, &cmds); err != nil {
		t.Logf("list_commands: %v", err)
	}
	t.Logf("%d commands", len(cmds.Commands))
	if err := c.Request(ctx, "send_agent_message_request", protocol.SendAgentMessageRequest{
		AgentID: id, MessageID: "probe-1",
		Text: "Read hello.txt with your file read tool, then answer in markdown: a heading `Result`, a 3-item bullet list, and a short code block quoting the file.",
	}, nil); err != nil {
		t.Fatal(err)
	}
	for ev := range c.Events() {
		if ev.Type != "agent_stream" {
			continue
		}
		var s protocol.AgentStream
		if err := json.Unmarshal(ev.Payload, &s); err != nil {
			t.Errorf("decode agent_stream: %v", err)
			continue
		}
		if s.Event.Type == protocol.EventPermissionRequested {
			c.Notify(ctx, "agent_permission_response", protocol.PermissionReply{AgentID: id, RequestID: s.Event.Request.ID, Response: protocol.PermissionResponse{Behavior: "allow"}})
		}
		if s.Event.Type == protocol.EventTurnCompleted || s.Event.Type == protocol.EventTurnFailed {
			break
		}
	}
	var tl protocol.FetchTimelineResponse
	if err := c.Request(ctx, "fetch_agent_timeline_request", protocol.FetchTimelineRequest{AgentID: id, Direction: "tail", Limit: 50, Projection: "projected"}, &tl); err != nil {
		t.Fatal(err)
	}
	t.Logf("timeline epoch=%s entries=%d", tl.Epoch, len(tl.Entries))
}
