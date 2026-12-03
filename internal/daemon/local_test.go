package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalHelpers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PASEO_HOST", "")
	if got := ResolveHost("", home); got != DefaultHost {
		t.Errorf("default host = %s", got)
	}
	os.WriteFile(filepath.Join(home, "paseo.pid"), []byte(`{"listen":"127.0.0.1:7000"}`), 0o600)
	if got := ResolveHost("", home); got != "127.0.0.1:7000" {
		t.Errorf("pid host = %s", got)
	}
	if got := ResolveHost("box:1", home); got != "box:1" {
		t.Errorf("explicit host = %s", got)
	}
	if WSURL("127.0.0.1:6767") != "ws://127.0.0.1:6767/ws" {
		t.Error("WSURL")
	}
	if !IsLocalHost("localhost:1") || IsLocalHost("192.168.1.2:6767") {
		t.Error("IsLocalHost")
	}

	if _, err := LocalCredential(home); err == nil {
		t.Error("missing credential accepted")
	}
	tok := strings.Repeat("A", 42) + "_"
	os.WriteFile(filepath.Join(home, "local-credential"), []byte(tok+"\n"), 0o600)
	if got, err := LocalCredential(home); err != nil || got != tok {
		t.Errorf("credential = %q %v", got, err)
	}

	t.Setenv("XDG_STATE_HOME", t.TempDir())
	id1, err := ClientID()
	if err != nil || !strings.HasPrefix(id1, "cid_") {
		t.Fatalf("client id = %q %v", id1, err)
	}
	if id2, _ := ClientID(); id2 != id1 {
		t.Error("client id not persisted")
	}
}
