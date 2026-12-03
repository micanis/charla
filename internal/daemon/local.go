package daemon

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// DefaultHost is the daemon's default listen address.
const DefaultHost = "127.0.0.1:6767"

var credentialPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// PaseoHome returns $PASEO_HOME or ~/.paseo.
func PaseoHome() string {
	if h := os.Getenv("PASEO_HOME"); h != "" {
		return h
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".paseo")
}

// ResolveHost returns the host to connect to: the explicit value, then
// $PASEO_HOST, then the listen address in $PASEO_HOME/paseo.pid, then the default.
func ResolveHost(explicit, home string) string {
	if explicit != "" {
		return explicit
	}
	if h := os.Getenv("PASEO_HOST"); h != "" {
		return h
	}
	if b, err := os.ReadFile(filepath.Join(home, "paseo.pid")); err == nil {
		var pid struct {
			Listen string `json:"listen"`
		}
		if json.Unmarshal(b, &pid) == nil && pid.Listen != "" && !strings.HasPrefix(pid.Listen, "/") {
			return pid.Listen
		}
	}
	return DefaultHost
}

// WSURL turns host:port (or a ws:// URL) into the daemon's WebSocket URL.
func WSURL(host string) string {
	if strings.HasPrefix(host, "ws://") || strings.HasPrefix(host, "wss://") {
		return host
	}
	return "ws://" + host + "/ws"
}

// IsLocalHost reports whether host points at this machine.
func IsLocalHost(host string) bool {
	h := host
	if i := strings.LastIndex(h, ":"); i >= 0 {
		h = h[:i]
	}
	h = strings.Trim(h, "[]")
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

// LocalCredential reads $PASEO_HOME/local-credential.
func LocalCredential(home string) (string, error) {
	b, err := os.ReadFile(filepath.Join(home, "local-credential"))
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(b))
	if !credentialPattern.MatchString(token) {
		return "", errors.New("local-credential has an unexpected format")
	}
	return token, nil
}

// ClientID returns charla's persistent client id, creating it on first use.
// charla keeps its own id so its session never merges with the paseo CLI's.
func ClientID() (string, error) {
	dir := os.Getenv("XDG_STATE_HOME")
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, ".local", "state")
	}
	path := filepath.Join(dir, "charla", "client-id")
	if b, err := os.ReadFile(path); err == nil {
		if id := strings.TrimSpace(string(b)); id != "" {
			return id, nil
		}
	}
	id := "cid_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", fmt.Errorf("create state dir: %w", err)
	}
	if err := os.WriteFile(path, []byte(id+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("write client id: %w", err)
	}
	return id, nil
}
