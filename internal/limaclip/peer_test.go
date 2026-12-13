package limaclip

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestClientGetRoundTrip(t *testing.T) {
	server := NewServer("secret", func() (string, error) { return "hello", nil })
	ts := httptest.NewServer(http.HandlerFunc(server.handleWS))
	defer ts.Close()

	client := &Client{}
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	got, err := client.Get(ctx, wsURL(ts.URL), "secret")
	if err != nil {
		t.Fatalf("first Get: %v", err)
	}
	if got != "hello" {
		t.Fatalf("first Get = %q, want %q", got, "hello")
	}

	// The second call reuses the same WebSocket connection.
	got, err = client.Get(ctx, wsURL(ts.URL), "secret")
	if err != nil {
		t.Fatalf("second Get: %v", err)
	}
	if got != "hello" {
		t.Fatalf("second Get = %q, want %q", got, "hello")
	}
}

func TestClientRejectsWrongToken(t *testing.T) {
	server := NewServer("secret", func() (string, error) { return "hello", nil })
	ts := httptest.NewServer(http.HandlerFunc(server.handleWS))
	defer ts.Close()

	client := &Client{}
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := client.Get(ctx, wsURL(ts.URL), "wrong")
	if err == nil {
		t.Fatal("Get with wrong token succeeded")
	}
	if !strings.Contains(err.Error(), "401") {
		t.Fatalf("error = %q, want an HTTP 401 message", err)
	}
}

func TestServerRefusesOversizedClipboard(t *testing.T) {
	big := strings.Repeat("a", MaxTextBytes+1)
	server := NewServer("secret", func() (string, error) { return big, nil })
	ts := httptest.NewServer(http.HandlerFunc(server.handleWS))
	defer ts.Close()

	client := &Client{}
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := client.Get(ctx, wsURL(ts.URL), "secret")
	if err == nil {
		t.Fatal("Get of oversized clipboard succeeded")
	}
	if !strings.Contains(err.Error(), "1 MB") {
		t.Fatalf("error = %q, want a 1 MB limit message", err)
	}
}

func wsURL(httpURL string) string {
	return strings.Replace(httpURL, "http://", "ws://", 1)
}
