package timeline

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/micanis/charla/internal/daemon"
	"github.com/micanis/charla/internal/protocol"
)

// HistoryLimit is how many projected entries are loaded on start.
const HistoryLimit = 100

const fillPage = 200

// UpdateKind tells the UI what an Update carries.
type UpdateKind int

const (
	// UpdHistory carries projected (merged) entries to print as-is.
	UpdHistory UpdateKind = iota
	// UpdEvent carries one live stream event.
	UpdEvent
	// UpdAgent carries a fresh agent snapshot.
	UpdAgent
	// UpdConn reports a connection change.
	UpdConn
	// UpdReset means the timeline was reloaded; an UpdHistory follows.
	UpdReset
	// UpdError reports a non-fatal sync error.
	UpdError
)

// Update is sent from the session to the UI.
type Update struct {
	Kind      UpdateKind
	Entries   []protocol.TimelineEntry
	HasOlder  bool
	Event     protocol.StreamEvent
	Agent     *protocol.AgentSnapshot
	Connected bool
	Err       error
}

// Requester is the part of daemon.Client the session needs.
type Requester interface {
	Request(ctx context.Context, typ string, body any, out any) error
}

// Session follows one agent.
type Session struct {
	client  Requester
	events  <-chan daemon.Event
	agentID string
	out     chan<- Update
	tracker Tracker
	subs    []string
}

// NewSession creates a session for agentID (a full id). Updates are
// written to out; events are read from the client's event stream.
func NewSession(client Requester, events <-chan daemon.Event, agentID string, out chan<- Update) *Session {
	return &Session{client: client, events: events, agentID: agentID, out: out}
}

// Cursor returns the last applied position.
func (s *Session) Cursor() Tracker { return s.tracker }

// Run loads history, subscribes and forwards events until ctx ends or the
// event stream closes.
func (s *Session) Run(ctx context.Context) error {
	defer s.release()
	if err := s.start(ctx, false); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ev, ok := <-s.events:
			if !ok {
				return daemon.ErrClosed
			}
			if err := s.handle(ctx, ev); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				s.emit(ctx, Update{Kind: UpdError, Err: err})
			}
		}
	}
}

func (s *Session) start(ctx context.Context, reset bool) error {
	if err := s.loadTail(ctx, reset); err != nil {
		return err
	}
	if err := s.subscribe(ctx); err != nil {
		return err
	}
	return s.fill(ctx)
}

func (s *Session) loadTail(ctx context.Context, reset bool) error {
	var tl protocol.FetchTimelineResponse
	if err := s.client.Request(ctx, "fetch_agent_timeline_request", protocol.FetchTimelineRequest{
		AgentID: s.agentID, Direction: "tail", Limit: HistoryLimit, Projection: "projected",
	}, &tl); err != nil {
		return err
	}
	if tl.Agent != nil {
		s.emit(ctx, Update{Kind: UpdAgent, Agent: tl.Agent})
	}
	if reset {
		s.emit(ctx, Update{Kind: UpdReset})
	}
	s.emit(ctx, Update{Kind: UpdHistory, Entries: tl.Entries, HasOlder: tl.HasOlder})
	seq := tl.Window.MaxSeq
	if tl.EndCursor != nil {
		seq = tl.EndCursor.Seq
	}
	s.tracker.Set(tl.Epoch, seq)
	return nil
}

func (s *Session) subscribe(ctx context.Context) error {
	req := protocol.TimelineSubscriptionRequest{AgentIDs: []string{s.agentID}}
	if s.tracker.Epoch != "" {
		req.Cursors = map[string]protocol.Cursor{s.agentID: {Epoch: s.tracker.Epoch, Seq: s.tracker.Seq}}
	}
	var tsub protocol.TimelineSubscriptionResponse
	if err := s.client.Request(ctx, "agent.timeline.set_subscription.request", req, &tsub); err != nil {
		return err
	}
	// Agent list subscription: delivers agent_update for status / model / mode changes.
	var asub protocol.FetchAgentsResponse
	if err := s.client.Request(ctx, "fetch_agents_request", protocol.FetchAgentsRequest{
		Page: &protocol.Page{Limit: 1}, Subscribe: &struct{}{},
	}, &asub); err != nil {
		return err
	}
	// Subscriptions from an earlier connection died with it.
	s.subs = s.subs[:0]
	for _, id := range []string{tsub.SubscriptionID, asub.SubscriptionID} {
		if id != "" {
			s.subs = append(s.subs, id)
		}
	}
	return nil
}

// release drops this session's subscriptions so another agent can be followed.
func (s *Session) release() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, id := range s.subs {
		_ = s.client.Request(ctx, "subscription.release.request", protocol.ReleaseSubscriptionRequest{SubscriptionID: id}, nil)
	}
}

// fill fetches everything after the cursor and applies it in order.
func (s *Session) fill(ctx context.Context) error {
	for range 50 {
		if s.tracker.Epoch == "" {
			return nil
		}
		var tl protocol.FetchTimelineResponse
		if err := s.client.Request(ctx, "fetch_agent_timeline_request", protocol.FetchTimelineRequest{
			AgentID:    s.agentID,
			Direction:  "after",
			Cursor:     &protocol.Cursor{Epoch: s.tracker.Epoch, Seq: s.tracker.Seq},
			Limit:      fillPage,
			Projection: "canonical",
		}, &tl); err != nil {
			return err
		}
		if tl.Reset || tl.StaleCursor || (tl.Epoch != "" && tl.Epoch != s.tracker.Epoch) {
			return s.reload(ctx)
		}
		for _, e := range tl.Entries {
			if e.SeqEnd <= s.tracker.Seq {
				continue
			}
			item := e.Item
			s.emit(ctx, Update{Kind: UpdEvent, Event: protocol.StreamEvent{
				Type: protocol.EventTimeline, Provider: e.Provider, TurnID: e.TurnID, Item: &item,
			}})
			s.tracker.Advance(tl.Epoch, e.SeqEnd)
		}
		if !tl.HasNewer || len(tl.Entries) == 0 {
			return nil
		}
	}
	return errors.New("timeline fill did not converge")
}

func (s *Session) reload(ctx context.Context) error {
	return s.loadTail(ctx, true)
}

func (s *Session) handle(ctx context.Context, ev daemon.Event) error {
	switch ev.Type {
	case daemon.EventDisconnected:
		s.emit(ctx, Update{Kind: UpdConn, Connected: false, Err: ev.Err})
	case daemon.EventConnected:
		if !ev.Reconnected {
			return nil
		}
		s.emit(ctx, Update{Kind: UpdConn, Connected: true})
		var a protocol.FetchAgentResponse
		if err := s.client.Request(ctx, "fetch_agent_request", protocol.FetchAgentRequest{AgentID: s.agentID}, &a); err == nil && a.Agent != nil {
			s.emit(ctx, Update{Kind: UpdAgent, Agent: a.Agent})
		}
		if err := s.subscribe(ctx); err != nil {
			return err
		}
		return s.fill(ctx)
	case "agent_stream":
		var st protocol.AgentStream
		if err := json.Unmarshal(ev.Payload, &st); err != nil || st.AgentID != s.agentID {
			return nil
		}
		return s.onStream(ctx, st)
	case "agent_update":
		var u protocol.AgentUpdate
		if json.Unmarshal(ev.Payload, &u) == nil && u.Kind == "upsert" && u.Agent != nil && u.Agent.ID == s.agentID {
			s.emit(ctx, Update{Kind: UpdAgent, Agent: u.Agent})
		}
	case "agent_status":
		var st protocol.AgentStatusEvent
		if json.Unmarshal(ev.Payload, &st) == nil && st.AgentID == s.agentID {
			s.emit(ctx, Update{Kind: UpdAgent, Agent: &st.Info})
		}
	case "agent_permission_request":
		var p protocol.PermissionRequestEvent
		if json.Unmarshal(ev.Payload, &p) == nil && p.AgentID == s.agentID {
			s.emit(ctx, Update{Kind: UpdEvent, Event: protocol.StreamEvent{Type: protocol.EventPermissionRequested, Request: &p.Request}})
		}
	case "agent_permission_resolved":
		var p protocol.PermissionResolvedEvent
		if json.Unmarshal(ev.Payload, &p) == nil && p.AgentID == s.agentID {
			s.emit(ctx, Update{Kind: UpdEvent, Event: protocol.StreamEvent{Type: protocol.EventPermissionResolved, RequestID: p.RequestID}})
		}
	}
	return nil
}

func (s *Session) onStream(ctx context.Context, st protocol.AgentStream) error {
	switch s.tracker.Check(st.Epoch, st.Seq) {
	case Duplicate:
		return nil
	case Reset:
		return s.reload(ctx)
	case Gap:
		if err := s.fill(ctx); err != nil {
			return err
		}
		// fill normally covers this event too; apply it only if it is still new.
		if s.tracker.Check(st.Epoch, st.Seq) != Apply {
			return nil
		}
	}
	s.emit(ctx, Update{Kind: UpdEvent, Event: st.Event})
	if st.Seq != nil {
		s.tracker.Advance(st.Epoch, *st.Seq)
	}
	return nil
}

func (s *Session) emit(ctx context.Context, u Update) {
	select {
	case s.out <- u:
	case <-ctx.Done():
	}
}
