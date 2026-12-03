package protocol

import (
	"bufio"
	"encoding/json"
	"os"
	"testing"
)

// The recorded trace from a real daemon must decode with our types.
func TestDecodeRecordedTurn(t *testing.T) {
	f, err := os.Open("../../testdata/claude_turn.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	var assistant string
	var tools, users int
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var line struct {
			Dir   string          `json:"dir"`
			Frame json.RawMessage `json:"frame"`
		}
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			t.Fatal(err)
		}
		var outer Outer
		if err := json.Unmarshal(line.Frame, &outer); err != nil {
			t.Fatalf("outer: %v", err)
		}
		if line.Dir != "in" || outer.Type != "session" {
			continue
		}
		var inner Inner
		if err := json.Unmarshal(outer.Message, &inner); err != nil {
			t.Fatalf("inner: %v", err)
		}
		switch inner.Type {
		case "agent_stream":
			var s AgentStream
			if err := json.Unmarshal(inner.Payload, &s); err != nil {
				t.Fatalf("agent_stream: %v", err)
			}
			if s.Event.Type == EventTimeline && s.Seq == nil {
				t.Error("timeline event without seq")
			}
			if it := s.Event.Item; it != nil {
				switch it.Type {
				case ItemAssistantMessage:
					assistant += it.Text
				case ItemToolCall:
					tools++
					if it.Detail == nil || it.Detail.Type != "read" {
						t.Errorf("tool detail = %+v", it.Detail)
					}
				case ItemUserMessage:
					users++
					if it.ClientMessageID != "probe-1" {
						t.Errorf("clientMessageId = %q", it.ClientMessageID)
					}
				}
			}
		case "fetch_agent_timeline_response":
			var r FetchTimelineResponse
			if err := json.Unmarshal(inner.Payload, &r); err != nil {
				t.Fatalf("timeline: %v", err)
			}
			if r.Epoch == "" || len(r.Entries) != 3 || r.EndCursor == nil || r.EndCursor.Seq != 6 {
				t.Errorf("timeline = epoch %q, %d entries, end %+v", r.Epoch, len(r.Entries), r.EndCursor)
			}
		case "status":
			var p StatusPayload
			if err := json.Unmarshal(inner.Payload, &p); err != nil {
				t.Fatalf("status: %v", err)
			}
			if p.Status == "agent_created" && (p.Agent == nil || p.Agent.Provider != "claude") {
				t.Errorf("agent_created without agent: %+v", p)
			}
		}
	}
	if users != 1 || tools != 3 {
		t.Errorf("users=%d tools=%d", users, tools)
	}
	if len(assistant) < 20 || assistant[:8] != "# Result" {
		t.Errorf("assistant deltas did not join: %q", assistant)
	}
}

func TestUnknownFieldsAndOutputShapes(t *testing.T) {
	raw := `{"type":"tool_call","callId":"c","name":"x","status":"failed","error":{"msg":"boom"},
	  "detail":{"type":"unknown","input":{"a":1},"output":[1,2]},"brandNew":true}`
	var it TimelineItem
	if err := json.Unmarshal([]byte(raw), &it); err != nil {
		t.Fatal(err)
	}
	if it.ErrorText() != `{"msg":"boom"}` || it.Detail.OutputText() != "[1,2]" {
		t.Errorf("error=%q output=%q", it.ErrorText(), it.Detail.OutputText())
	}
	var sh ToolDetail
	_ = json.Unmarshal([]byte(`{"type":"shell","command":"ls","output":"a\nb"}`), &sh)
	if sh.OutputText() != "a\nb" {
		t.Errorf("shell output = %q", sh.OutputText())
	}
}

func TestVersionSupported(t *testing.T) {
	for v, want := range map[string]bool{
		"0.18.2": true, "0.18.0": true, "0.18.9-beta.1": true, "v0.18.3": true,
		"0.17.9": false, "0.19.0": false, "1.0.0": false, "": true, "weird": true,
	} {
		if got := VersionSupported(v); got != want {
			t.Errorf("VersionSupported(%q) = %v", v, got)
		}
	}
}
