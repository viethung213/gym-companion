package admin

import (
	"context"
	"testing"
	"time"
)

func TestAdminServer_Lifecycle(t *testing.T) {
	mock := &mockInspector{}
	server := NewServer("127.0.0.1", "0", "admin-secret", mock)

	errChan := make(chan error, 1)
	go func() {
		errChan <- server.Start()
	}()

	time.Sleep(50 * time.Millisecond)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}

	err := <-errChan
	if err != nil {
		t.Fatalf("Server Start returned unexpected error: %v", err)
	}
}

func TestAdminServer_DefaultBindHost(t *testing.T) {
	mock := &mockInspector{}
	server := NewServer("", "", "admin-secret", mock)

	if server.addr != "127.0.0.1:8001" {
		t.Fatalf("got addr %q, want %q", server.addr, "127.0.0.1:8001")
	}
}
