// Package limaclip contains the sync engine, config/state handling and the
// WebSocket peer protocol. It has no dependency on Wails so it can be tested
// and read in isolation.
package limaclip

import (
	"context"
	"fmt"
	"log"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"limaclip/internal/clipboard"
)

// AutoPullInterval is how often the app asks the peer for its clipboard.
const AutoPullInterval = 30 * time.Second

const waylandHint = "Wayland detected: Always On Top may be ignored. In KDE, " +
	"right-click the title bar -> More Actions -> Keep Above Others, or add a Window Rule."

// Status is the small snapshot shown in the UI. It never contains clipboard
// text.
type Status struct {
	Peer       string `json:"peer"`       // online, offline or unknown
	LastSync   string `json:"lastSync"`   // RFC3339, empty before the first pull
	LastError  string `json:"lastError"`  // empty when the last pull was clean
	LastAction string `json:"lastAction"` // what happened on the last pull
	Platform   string `json:"platform"`   // macOS, Linux (Wayland), Linux (X11)
	Backend    string `json:"backend"`    // active clipboard tools or "unavailable"
	Server     string `json:"server"`     // local read-only server state
	Hint       string `json:"hint"`       // platform warning, e.g. Wayland always-on-top
}

// Engine owns the config, clipboard backend, persistent fingerprint and peer
// connection. It runs the 30-second pull loop and serializes pulls.
type Engine struct {
	mu         sync.Mutex
	cfg        *Config
	cfgErr     error
	backend    clipboard.Backend
	backendErr error
	state      State
	statePath  string
	status     Status
	onStatus   func(Status)

	client *Client
	server *Server

	ctx      context.Context
	cancel   context.CancelFunc
	stop     chan struct{}
	stopOnce sync.Once
	wg       sync.WaitGroup
	interval time.Duration
	pullMu   sync.Mutex

	// loggedErr is the last pull error written to the log. Repeats of the
	// same error (for example, peer offline every 30s) are logged once.
	loggedErr string
}

// NewEngine loads the config, previous fingerprint and clipboard backend.
// Problems are reported through Status instead of preventing the app from
// opening, so the user can see what to fix.
func NewEngine() *Engine {
	ctx, cancel := context.WithCancel(context.Background())
	e := &Engine{
		client:   &Client{},
		state:    State{},
		ctx:      ctx,
		cancel:   cancel,
		stop:     make(chan struct{}),
		interval: AutoPullInterval,
		status: Status{
			Peer:       "unknown",
			LastAction: "waiting for first sync",
			Platform:   platformName(),
		},
	}
	if clipboard.IsWayland() {
		e.status.Hint = waylandHint
		log.Print("note: ", waylandHint)
	}

	dir, err := ConfigDir()
	if err != nil {
		e.cfgErr = err
		e.status.LastError = err.Error()
		log.Print("config: ", err)
		return e
	}

	configPath := filepath.Join(dir, "config.json")
	e.statePath = filepath.Join(dir, "state.json")
	e.state = LoadState(e.statePath)

	if cfg, err := LoadConfig(configPath); err != nil {
		e.cfgErr = err
		e.status.LastError = err.Error()
		e.status.LastAction = "fix config and restart"
		log.Print("config: ", err)
	} else {
		e.cfg = cfg
	}

	backend, err := clipboard.Detect()
	if err != nil {
		e.backendErr = err
		e.status.Backend = "unavailable"
		log.Print("clipboard: ", err)
		e.status.LastError = joinMessages(e.status.LastError, err.Error())
	} else {
		e.backend = backend
		e.status.Backend = backendName(backend)
	}
	return e
}

// SetStatusHandler registers the UI callback and immediately sends the current
// snapshot so an early event is not missed while the window is loading.
func (e *Engine) SetStatusHandler(fn func(Status)) {
	e.mu.Lock()
	e.onStatus = fn
	current := e.status
	e.mu.Unlock()
	if fn != nil {
		fn(current)
	}
}

// Start launches the read-only server and the auto-pull loop. It is safe to
// call once.
func (e *Engine) Start() {
	e.mu.Lock()
	cfg := e.cfg
	backend := e.backend
	backendErr := e.backendErr
	e.mu.Unlock()

	if cfg == nil {
		return
	}

	readClipboard := func() (string, error) {
		if backend == nil {
			if backendErr != nil {
				return "", backendErr
			}
			return "", fmt.Errorf("clipboard backend unavailable")
		}
		return backend.Read()
	}

	server := NewServer(cfg.Token, readClipboard)
	if err := server.Start(cfg.ListenAddr()); err != nil {
		log.Printf("server on %s: %v", cfg.ListenAddr(), err)
		e.updateStatus(func(s *Status) {
			s.Server = "error"
			s.LastError = joinMessages(s.LastError, err.Error())
		})
	} else {
		e.mu.Lock()
		e.server = server
		e.mu.Unlock()
		log.Print("server listening on ", cfg.ListenAddr())
		e.updateStatus(func(s *Status) {
			s.Server = "listening on " + cfg.ListenAddr()
		})
	}

	e.wg.Add(1)
	go e.autoPullLoop()
}

// Stop closes the loop, peer connection and local server.
func (e *Engine) Stop() {
	e.stopOnce.Do(func() { close(e.stop) })
	e.cancel()
	e.wg.Wait()
	e.client.Close()

	e.mu.Lock()
	server := e.server
	e.mu.Unlock()
	if server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = server.Stop(ctx)
	}
}

// SyncNow performs an immediate pull and returns the resulting status.
func (e *Engine) SyncNow() Status {
	ctx, cancel := context.WithTimeout(e.ctx, 15*time.Second)
	defer cancel()
	e.pull(ctx)
	return e.Status()
}

// Status returns a copy of the current UI snapshot.
func (e *Engine) Status() Status {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.status
}

func (e *Engine) autoPullLoop() {
	defer e.wg.Done()
	ticker := time.NewTicker(e.interval)
	defer ticker.Stop()

	for {
		select {
		case <-e.stop:
			return
		case <-ticker.C:
			e.pull(e.ctx)
		}
	}
}

// pull is the whole no-overwrite rule in one place:
//  1. ask the peer for its clipboard,
//  2. ignore oversized text,
//  3. skip writing when the remote fingerprint was already applied,
//  4. otherwise write locally and remember the fingerprint.
func (e *Engine) pull(ctx context.Context) {
	e.pullMu.Lock()
	defer e.pullMu.Unlock()

	e.mu.Lock()
	cfg := e.cfg
	cfgErr := e.cfgErr
	backend := e.backend
	backendErr := e.backendErr
	client := e.client
	e.mu.Unlock()

	peer := "unknown"
	lastSync := ""
	lastErr := ""
	action := ""

	defer func() {
		e.logPullResult(lastErr, action)
		e.updateStatus(func(s *Status) {
			s.Peer = peer
			if lastSync != "" {
				s.LastSync = lastSync
			}
			s.LastError = lastErr
			s.LastAction = action
		})
	}()

	if cfg == nil {
		peer = "offline"
		lastErr = "config error; fix the file and restart the app"
		if cfgErr != nil {
			lastErr = cfgErr.Error()
		}
		action = "not synced"
		return
	}

	text, err := client.Get(ctx, cfg.PeerURL(), cfg.Token)
	if err != nil {
		peer = "offline"
		lastErr = err.Error()
		action = "pull failed"
		return
	}

	peer = "online"
	lastSync = time.Now().Format(time.RFC3339)

	if !WithinSizeLimit(text) {
		action = "ignored remote text larger than 1 MB"
		return
	}

	fingerprint := Fingerprint(text)
	if e.lastApplied() == fingerprint {
		action = "remote unchanged; local clipboard not touched"
		return
	}

	if backend == nil {
		lastErr = "clipboard backend unavailable"
		if backendErr != nil {
			lastErr = backendErr.Error()
		}
		action = "write to local clipboard skipped"
		return
	}

	if err := backend.Write(text); err != nil {
		lastErr = err.Error()
		action = "write to local clipboard failed"
		return
	}

	if err := e.rememberFingerprint(fingerprint); err != nil {
		lastErr = "clipboard updated but state was not saved: " + err.Error()
		action = "updated local clipboard"
		return
	}
	action = "updated local clipboard"
}

// logPullResult writes pull errors to the log. The UI only shows green or
// red, so the log is where the actual reason is read. It never logs clipboard
// text: errors and actions describe what happened, not what was copied.
// Called with pullMu held.
func (e *Engine) logPullResult(lastErr, action string) {
	switch {
	case lastErr != "" && lastErr != e.loggedErr:
		log.Printf("sync failed (%s): %s", action, lastErr)
	case lastErr == "" && e.loggedErr != "":
		log.Print("sync ok again")
	}
	e.loggedErr = lastErr
}

func (e *Engine) lastApplied() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.state.LastAppliedSHA256
}

func (e *Engine) rememberFingerprint(fingerprint string) error {
	e.mu.Lock()
	e.state.LastAppliedSHA256 = fingerprint
	e.mu.Unlock()
	return SaveState(e.statePath, State{LastAppliedSHA256: fingerprint})
}

func (e *Engine) updateStatus(change func(*Status)) {
	e.mu.Lock()
	change(&e.status)
	snapshot := e.status
	handler := e.onStatus
	e.mu.Unlock()
	if handler != nil {
		handler(snapshot)
	}
}

func platformName() string {
	switch runtime.GOOS {
	case "darwin":
		return "macOS"
	case "linux":
		if clipboard.IsWayland() {
			return "Linux (Wayland)"
		}
		return "Linux (X11)"
	default:
		return runtime.GOOS
	}
}

func backendName(backend clipboard.Backend) string {
	if named, ok := backend.(interface{ Name() string }); ok {
		return named.Name()
	}
	return "ready"
}

func joinMessages(existing, next string) string {
	if existing == "" {
		return next
	}
	return existing + "; " + next
}
