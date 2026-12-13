package limaclip

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// State survives restarts so relaunching the app does not immediately rewrite
// the local clipboard with text that was already applied before.
type State struct {
	LastAppliedSHA256 string `json:"last_applied_sha256"`
}

// LoadState returns an empty state when the file is missing or unreadable.
// A corrupt state only costs one extra clipboard write, so it is not fatal.
func LoadState(path string) State {
	data, err := os.ReadFile(path)
	if err != nil {
		return State{}
	}
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		return State{}
	}
	return state
}

// SaveState writes the state with owner-only permissions.
func SaveState(path string, state State) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}
