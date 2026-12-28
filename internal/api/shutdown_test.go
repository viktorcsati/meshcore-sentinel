package api

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestServerShutdownNilSafe(t *testing.T) {
	srv := NewServer(&mockStatusProvider{summariesDir: t.TempDir(), eventsDir: t.TempDir()}, "")
	if err := srv.Shutdown(context.Background()); err != nil {
		t.Fatalf("expected nil on unstarted Shutdown, got %v", err)
	}
}

func TestServerServeAndShutdown(t *testing.T) {
	provider := &mockStatusProvider{summariesDir: t.TempDir(), eventsDir: t.TempDir()}
	srv := NewServer(provider, "")

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	resp, err := http.Get("http://" + ln.Addr().String() + "/api/health")
	if err != nil {
		t.Fatalf("GET /api/health failed: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}

	select {
	case serveErr := <-errCh:
		if serveErr != nil {
			t.Fatalf("expected nil from Serve after Shutdown, got %v", serveErr)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not exit within 2s after Shutdown")
	}
}
