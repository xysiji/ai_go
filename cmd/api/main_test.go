package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"

	"ai_go/internal/config"
)

func TestServeListenerStopsWhenContextIsCancelled(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	server := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		}),
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)

	go func() {
		result <- serveListener(ctx, server, listener, time.Second, logger)
	}()

	cancel()

	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("serveListener() error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("serveListener() did not stop after context cancellation")
	}
}

func TestBuildProviderCreatesFakeProvider(t *testing.T) {
	provider, err := buildProvider(config.LLMConfig{Provider: config.LLMProviderFake})
	if err != nil {
		t.Fatalf("buildProvider() error = %v", err)
	}
	if provider == nil {
		t.Fatal("buildProvider() provider = nil")
	}
}

func TestBuildEmbedderCreatesConfiguredProvider(t *testing.T) {
	embedder, err := buildEmbedder(config.EmbeddingConfig{
		Provider:  config.EmbeddingProviderFake,
		Dimension: 32,
		Timeout:   time.Second,
	})
	if err != nil {
		t.Fatalf("buildEmbedder() error = %v", err)
	}
	if embedder.Dimension() != 32 {
		t.Fatalf("buildEmbedder() dimension = %d, want 32", embedder.Dimension())
	}
}
