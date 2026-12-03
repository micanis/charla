// Package agents finds, fetches and creates Paseo agents.
package agents

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/micanis/charla/internal/protocol"
)

// Requester is the part of daemon.Client this package needs.
type Requester interface {
	Request(ctx context.Context, typ string, body any, out any) error
}

// List returns non-archived, non-internal agents, optionally for one provider.
func List(ctx context.Context, r Requester, provider string) ([]protocol.AgentSnapshot, error) {
	var out []protocol.AgentSnapshot
	cursor := ""
	for range 20 {
		var resp protocol.FetchAgentsResponse
		if err := r.Request(ctx, "fetch_agents_request", protocol.FetchAgentsRequest{
			Sort: []protocol.SortKey{{Key: "updated_at", Direction: "desc"}},
			Page: &protocol.Page{Limit: 200, Cursor: cursor},
		}, &resp); err != nil {
			return nil, err
		}
		for _, e := range resp.Entries {
			a := e.Agent
			if a.Internal || a.IsArchived() || (provider != "" && a.Provider != provider) {
				continue
			}
			out = append(out, a)
		}
		if !resp.PageInfo.HasMore || resp.PageInfo.NextCursor == nil {
			break
		}
		cursor = *resp.PageInfo.NextCursor
	}
	return out, nil
}

// Sort puts agents in cwd first, then the most recently updated.
func Sort(agents []protocol.AgentSnapshot, cwd string) {
	slices.SortStableFunc(agents, func(a, b protocol.AgentSnapshot) int {
		if ia, ib := a.Cwd == cwd, b.Cwd == cwd; ia != ib {
			if ia {
				return -1
			}
			return 1
		}
		return strings.Compare(b.UpdatedAt, a.UpdatedAt)
	})
}

// Latest returns the most recently updated agent of provider in cwd.
func Latest(ctx context.Context, r Requester, provider, cwd string) (protocol.AgentSnapshot, error) {
	list, err := List(ctx, r, provider)
	if err != nil {
		return protocol.AgentSnapshot{}, err
	}
	var best *protocol.AgentSnapshot
	for i := range list {
		a := &list[i]
		if a.Cwd == cwd && (best == nil || a.UpdatedAt > best.UpdatedAt) {
			best = a
		}
	}
	if best == nil {
		return protocol.AgentSnapshot{}, fmt.Errorf("このフォルダに %s のエージェントはありません", provider)
	}
	return *best, nil
}

// Get fetches one agent by id.
func Get(ctx context.Context, r Requester, id string) (protocol.AgentSnapshot, error) {
	var resp protocol.FetchAgentResponse
	if err := r.Request(ctx, "fetch_agent_request", protocol.FetchAgentRequest{AgentID: id}, &resp); err != nil {
		return protocol.AgentSnapshot{}, fmt.Errorf("エージェント %s が見つかりません: %w", id, err)
	}
	if resp.Agent == nil {
		return protocol.AgentSnapshot{}, fmt.Errorf("エージェント %s が見つかりません", id)
	}
	return *resp.Agent, nil
}

// Create starts a new agent; model may be empty for the provider's default.
func Create(ctx context.Context, r Requester, provider, cwd, model string) (protocol.AgentSnapshot, error) {
	var resp protocol.StatusPayload
	if err := r.Request(ctx, "create_agent_request", protocol.CreateAgentRequest{
		Config: protocol.AgentConfig{Provider: provider, Cwd: cwd, Model: model},
		Labels: map[string]string{},
	}, &resp); err != nil {
		return protocol.AgentSnapshot{}, fmt.Errorf("エージェントを作成できません: %w", err)
	}
	if resp.Agent == nil {
		return Get(ctx, r, resp.AgentID)
	}
	return *resp.Agent, nil
}
