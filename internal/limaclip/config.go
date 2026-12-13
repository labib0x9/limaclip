package limaclip

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
)

// Config is the on-disk configuration shared by both machines. Each machine
// points peer_host/peer_port at the other machine and listens on its own port.
type Config struct {
	ListenPort int    `json:"listen_port"`
	PeerHost   string `json:"peer_host"`
	PeerPort   int    `json:"peer_port"`
	Token      string `json:"token"`
}

// LoadConfig reads and validates a config file. Error messages never contain
// the token.
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %s: %w", path, err)
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config %s: %w", path, err)
	}
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	return &cfg, nil
}

func (c *Config) validate() error {
	if c.Token == "" {
		return fmt.Errorf("token must not be empty")
	}
	if c.PeerHost == "" {
		return fmt.Errorf("peer_host must not be empty")
	}
	if !validPort(c.PeerPort) {
		return fmt.Errorf("peer_port must be between 1 and 65535")
	}
	if !validPort(c.ListenPort) {
		return fmt.Errorf("listen_port must be between 1 and 65535")
	}
	return nil
}

func validPort(port int) bool {
	return port >= 1 && port <= 65535
}

// ListenAddr is the address the local read-only server binds to.
func (c *Config) ListenAddr() string {
	return ":" + strconv.Itoa(c.ListenPort)
}

// PeerURL is the WebSocket endpoint of the other machine.
func (c *Config) PeerURL() string {
	return "ws://" + net.JoinHostPort(c.PeerHost, strconv.Itoa(c.PeerPort))
}

// ConfigDir returns the config directory, honouring XDG_CONFIG_HOME on Linux.
// The same path is used on macOS so both machines have the same layout.
func ConfigDir() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "limaclip"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home directory: %w", err)
	}
	return filepath.Join(home, ".config", "limaclip"), nil
}
