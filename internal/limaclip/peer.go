package limaclip

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

// The WebSocket protocol is intentionally tiny:
//
//	client -> server  {"type":"get"}
//	server -> client  {"type":"text","text":"..."}
//	server -> client  {"type":"error","error":"..."}
//
// The server never writes to its clipboard. It only reads it to answer "get".
type request struct {
	Type string `json:"type"`
}

type response struct {
	Type  string `json:"type"`
	Text  string `json:"text,omitempty"`
	Error string `json:"error,omitempty"`
}

const (
	dialTimeout    = 3 * time.Second
	writeTimeout   = 5 * time.Second
	readTimeout    = 5 * time.Second
	serverIdleTime = 90 * time.Second
	maxGetBytes    = 4 << 10 // a "get" request is tiny
	// JSON escaping can make a 1 MiB text message several times larger on the
	// wire (worst case \u00XX is 6 bytes per input byte). The text length is
	// checked again after decoding, so this is only a transport safeguard.
	maxWireBytes = 6*MaxTextBytes + 64<<10
	maxBackoff   = 30 * time.Second
)

// Server is the read-only clipboard endpoint. It only answers requests from a
// client that presents the shared token.
type Server struct {
	token         string
	readClipboard func() (string, error)

	ctx    context.Context
	cancel context.CancelFunc
	http   *http.Server
}

// NewServer creates the handler. readClipboard is injected so the transport can
// be tested without touching a real clipboard.
func NewServer(token string, readClipboard func() (string, error)) *Server {
	ctx, cancel := context.WithCancel(context.Background())
	return &Server{
		token:         token,
		readClipboard: readClipboard,
		ctx:           ctx,
		cancel:        cancel,
	}
}

// Start binds the configured port and serves in the background. Binding first
// makes problems such as "port already in use" visible immediately.
func (s *Server) Start(addr string) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleWS)

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}

	s.http = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		// Serve only returns when the listener is closed; that is expected
		// during shutdown, so there is nothing useful to do with the error.
		_ = s.http.Serve(listener)
	}()
	return nil
}

// Stop cancels active WebSocket handlers and then shuts down the HTTP server.
func (s *Server) Stop(ctx context.Context) error {
	s.cancel()
	if s.http == nil {
		return nil
	}
	return s.http.Shutdown(ctx)
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	if !authorized(r.Header.Get("Authorization"), s.token) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(maxGetBytes)

	for {
		readCtx, cancel := context.WithTimeout(s.ctx, serverIdleTime)
		var req request
		err := wsjson.Read(readCtx, conn, &req)
		cancel()
		if err != nil {
			return
		}

		var resp response
		if req.Type != "get" {
			resp = response{Type: "error", Error: "unsupported request type"}
		} else {
			text, err := s.readClipboard()
			switch {
			case err != nil:
				resp = response{Type: "error", Error: err.Error()}
			case !utf8.ValidString(text):
				resp = response{Type: "error", Error: "clipboard does not contain valid UTF-8 text"}
			case !WithinSizeLimit(text):
				resp = response{Type: "error", Error: "clipboard text exceeds the 1 MB limit"}
			default:
				resp = response{Type: "text", Text: text}
			}
		}

		writeCtx, cancel := context.WithTimeout(s.ctx, writeTimeout)
		err = wsjson.Write(writeCtx, conn, resp)
		cancel()
		if err != nil {
			return
		}
	}
}

// authorized checks a bearer token. Both values are hashed to a fixed 32-byte
// length before the constant-time compare so the comparison itself does not
// reveal the token length.
func authorized(header, token string) bool {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return false
	}
	got := sha256.Sum256([]byte(strings.TrimPrefix(header, prefix)))
	want := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(got[:], want[:]) == 1
}

// Client keeps one WebSocket connection alive and asks the peer for its
// clipboard on demand.
type Client struct {
	mu      sync.Mutex
	conn    *websocket.Conn
	backoff time.Duration
	nextTry time.Time
}

// Get returns the peer's clipboard text. The caller serializes calls through
// the engine, and the mutex also protects the connection during shutdown.
func (c *Client) Get(ctx context.Context, url, token string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.conn == nil {
		if time.Now().Before(c.nextTry) {
			return "", fmt.Errorf("peer unavailable; retrying in %s", time.Until(c.nextTry).Round(time.Second))
		}
		conn, err := c.dial(ctx, url, token)
		if err != nil {
			c.failed()
			return "", err
		}
		c.conn = conn
	}

	resp, err := c.request(ctx)
	if err != nil {
		c.closeLocked()
		c.failed()
		return "", err
	}

	c.backoff = 0
	c.nextTry = time.Time{}

	if resp.Type == "text" {
		return resp.Text, nil
	}
	if resp.Error == "" {
		return "", errors.New("peer returned an unknown response")
	}
	return "", fmt.Errorf("peer: %s", resp.Error)
}

// Close drops the connection without a close handshake; used on app shutdown.
func (c *Client) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closeLocked()
}

func (c *Client) closeLocked() {
	if c.conn != nil {
		c.conn.CloseNow()
		c.conn = nil
	}
}

func (c *Client) failed() {
	if c.backoff == 0 {
		c.backoff = time.Second
	} else {
		c.backoff *= 2
	}
	if c.backoff > maxBackoff {
		c.backoff = maxBackoff
	}
	c.nextTry = time.Now().Add(c.backoff)
}

func (c *Client) dial(ctx context.Context, url, token string) (*websocket.Conn, error) {
	dialCtx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()

	conn, resp, err := websocket.Dial(dialCtx, url, &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + token},
		},
	})
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusUnauthorized {
			return nil, errors.New("peer rejected the token (HTTP 401)")
		}
		return nil, fmt.Errorf("connect to peer: %w", err)
	}
	conn.SetReadLimit(maxWireBytes)
	return conn, nil
}

func (c *Client) request(ctx context.Context) (response, error) {
	writeCtx, cancel := context.WithTimeout(ctx, writeTimeout)
	err := wsjson.Write(writeCtx, c.conn, request{Type: "get"})
	cancel()
	if err != nil {
		return response{}, fmt.Errorf("request peer clipboard: %w", err)
	}

	readCtx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	var resp response
	if err := wsjson.Read(readCtx, c.conn, &resp); err != nil {
		return response{}, fmt.Errorf("read peer clipboard: %w", err)
	}
	return resp, nil
}
