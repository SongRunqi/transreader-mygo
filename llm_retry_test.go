package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"transreader-go/internal/config"
)

// retryProvider is a provider at a test server, for as long as the test runs.
func retryProvider(t *testing.T, handler http.HandlerFunc) *config.Config {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	config.Providers["test-retry"] = config.Provider{Name: "Test", BaseURL: srv.URL, Model: "m"}
	t.Cleanup(func() { delete(config.Providers, "test-retry") })
	return &config.Config{Provider: "test-retry", APIKeys: map[string]string{"test-retry": "k"}}
}

// dropConnection closes the connection without an answer, as a keep-alive
// connection the provider dropped reads to the client.
func dropConnection(w http.ResponseWriter) {
	conn, _, err := w.(http.Hijacker).Hijack()
	if err == nil {
		conn.Close()
	}
}

// TestStreamRetriesADroppedConnection checks that a connection dropped
// before any answer is tried once more, and says so.
func TestStreamRetriesADroppedConnection(t *testing.T) {
	var calls atomic.Int32
	cfg := retryProvider(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			dropConnection(w)
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"好\"}}]}\n\ndata: [DONE]\n\n")
	})
	client, err := newChatClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	noticed := false
	ctx := withRetryNotice(context.Background(), func() { noticed = true })
	var got string
	if err := client.stream(ctx, cfg, "s", "u", 0, func(d string) { got += d }); err != nil {
		t.Fatalf("stream: %v", err)
	}
	if got != "好" || calls.Load() != 2 || !noticed {
		t.Errorf("got %q after %d calls, noticed %v", got, calls.Load(), noticed)
	}
}

// TestStreamGivesUpAfterOneRetry checks that a connection dropping again
// ends in the message the card shows, after one retry and no more.
func TestStreamGivesUpAfterOneRetry(t *testing.T) {
	var calls atomic.Int32
	cfg := retryProvider(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		dropConnection(w)
	})
	client, _ := newChatClient(cfg)
	err := client.stream(context.Background(), cfg, "s", "u", 0, func(string) {})
	var dropped *connDroppedError
	if !errors.As(err, &dropped) || err.Error() != connDroppedMsg {
		t.Fatalf("err = %v", err)
	}
	if calls.Load() != 2 {
		t.Errorf("%d calls, want 2", calls.Load())
	}
}

// TestStreamKeepsAnAnswerThatStarted checks that a connection dropping after
// some of the answer arrived is not retried, which would write it twice.
func TestStreamKeepsAnAnswerThatStarted(t *testing.T) {
	var calls atomic.Int32
	cfg := retryProvider(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"半\"}}]}\n\n")
		w.(http.Flusher).Flush()
		dropConnection(w)
	})
	client, _ := newChatClient(cfg)
	var got string
	_ = client.stream(context.Background(), cfg, "s", "u", 0, func(d string) { got += d })
	if calls.Load() != 1 || got != "半" {
		t.Errorf("got %q after %d calls", got, calls.Load())
	}
}
