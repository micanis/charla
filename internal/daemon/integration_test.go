//go:build integration

package daemon

import (
	"context"
	"testing"
	"time"

	"github.com/micanis/charla/internal/protocol"
)

// Runs against the real local daemon: go test -tags integration ./internal/daemon/
func TestIntegrationHandshake(t *testing.T) {
	home := PaseoHome()
	token, err := LocalCredential(home)
	if err != nil {
		t.Skipf("no local credential: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	c, err := Dial(ctx, Options{
		URL:        WSURL(ResolveHost("", home)),
		ClientID:   "cid_charla_integration_test",
		Token:      token,
		AppVersion: "test",
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer c.Close()

	info := c.ServerInfo()
	t.Logf("daemon %s version=%s", info.ServerID, info.Version)
	if !protocol.VersionSupported(info.Version) {
		t.Errorf("daemon version %s outside supported range", info.Version)
	}

	var agents protocol.FetchAgentsResponse
	if err := c.Request(ctx, "fetch_agents_request", protocol.FetchAgentsRequest{
		Page: &protocol.Page{Limit: 5},
	}, &agents); err != nil {
		t.Fatalf("fetch_agents: %v", err)
	}
	t.Logf("%d agents", len(agents.Entries))

	var providers protocol.ListProvidersResponse
	if err := c.Request(ctx, "list_available_providers_request", struct{}{}, &providers); err != nil {
		t.Fatalf("list providers: %v", err)
	}
	if len(providers.Providers) == 0 {
		t.Error("no providers")
	}
	for _, p := range providers.Providers {
		t.Logf("provider %s available=%v", p.Provider, p.Available)
	}
}
