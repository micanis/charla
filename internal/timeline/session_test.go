package timeline

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/micanis/charla/internal/daemon"
	"github.com/micanis/charla/internal/protocol"
)

// fakeDaemon answers timeline requests from a canned list of entries.
type fakeDaemon struct {
	epoch    string
	entries  []protocol.TimelineEntry // seq i+1 at index i
	requests []protocol.FetchTimelineRequest
}

func (f *fakeDaemon) Request(_ context.Context, typ string, body, out any) error {
	switch typ {
	case "fetch_agent_timeline_request":
		req := body.(protocol.FetchTimelineRequest)
		f.requests = append(f.requests, req)
		r := out.(*protocol.FetchTimelineResponse)
		r.Epoch = f.epoch
		from := 0
		if req.Direction == "after" {
			from = int(req.Cursor.Seq)
		}
		r.Entries = append([]protocol.TimelineEntry(nil), f.entries[from:]...)
		r.Window.MaxSeq = int64(len(f.entries))
		r.EndCursor = &protocol.Cursor{Epoch: f.epoch, Seq: int64(len(f.entries))}
	}
	return nil
}

func entry(seq int64, text string) protocol.TimelineEntry {
	return protocol.TimelineEntry{SeqStart: seq, SeqEnd: seq, Item: protocol.TimelineItem{Type: protocol.ItemAssistantMessage, Text: text}}
}

func streamEvent(t *testing.T, seq int64, epoch, text string) daemon.Event {
	t.Helper()
	b, err := json.Marshal(protocol.AgentStream{
		AgentID: "a1", Seq: &seq, Epoch: epoch,
		Event: protocol.StreamEvent{Type: protocol.EventTimeline, Item: &protocol.TimelineItem{Type: protocol.ItemAssistantMessage, Text: text}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return daemon.Event{Type: "agent_stream", Payload: b}
}

func collect(t *testing.T, out <-chan Update, n int) []Update {
	t.Helper()
	var got []Update
	for len(got) < n {
		select {
		case u := <-out:
			got = append(got, u)
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out after %d updates: %+v", len(got), got)
		}
	}
	return got
}

func texts(us []Update) []string {
	var s []string
	for _, u := range us {
		if u.Kind == UpdEvent && u.Event.Item != nil {
			s = append(s, u.Event.Item.Text)
		}
	}
	return s
}

func TestSessionFillsGapAndDropsDuplicates(t *testing.T) {
	fd := &fakeDaemon{epoch: "e1", entries: []protocol.TimelineEntry{entry(1, "a"), entry(2, "b")}}
	events := make(chan daemon.Event, 10)
	out := make(chan Update, 100)
	s := NewSession(fd, events, "a1", out)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx)

	hist := collect(t, out, 1)
	if hist[0].Kind != UpdHistory || len(hist[0].Entries) != 2 {
		t.Fatalf("history = %+v", hist[0])
	}

	// seq 2 again is a duplicate; seq 5 skips 3 and 4.
	fd.entries = append(fd.entries, entry(3, "c"), entry(4, "d"), entry(5, "e"))
	events <- streamEvent(t, 2, "e1", "b")
	events <- streamEvent(t, 5, "e1", "e")
	events <- streamEvent(t, 6, "e1", "f")

	got := texts(collect(t, out, 4))
	want := []string{"c", "d", "e", "f"}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	if c := s.Cursor(); c.Seq != 6 {
		t.Errorf("cursor = %+v", c)
	}
}

func TestSessionReloadsOnEpochChange(t *testing.T) {
	fd := &fakeDaemon{epoch: "e1", entries: []protocol.TimelineEntry{entry(1, "a")}}
	events := make(chan daemon.Event, 10)
	out := make(chan Update, 100)
	s := NewSession(fd, events, "a1", out)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Run(ctx)
	collect(t, out, 1)

	fd.epoch = "e2"
	fd.entries = []protocol.TimelineEntry{entry(1, "x")}
	events <- streamEvent(t, 1, "e2", "x")
	got := collect(t, out, 2)
	if got[0].Kind != UpdReset || got[1].Kind != UpdHistory || got[1].Entries[0].Item.Text != "x" {
		t.Fatalf("got %+v", got)
	}
	if s.Cursor().Epoch != "e2" {
		t.Errorf("cursor = %+v", s.Cursor())
	}
}

func TestSessionIgnoresOtherAgents(t *testing.T) {
	fd := &fakeDaemon{epoch: "e1"}
	events := make(chan daemon.Event, 10)
	out := make(chan Update, 100)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go NewSession(fd, events, "other", out).Run(ctx)
	collect(t, out, 1) // empty history
	events <- streamEvent(t, 1, "e1", "nope")
	select {
	case u := <-out:
		t.Fatalf("unexpected update %+v", u)
	case <-time.After(100 * time.Millisecond):
	}
}
