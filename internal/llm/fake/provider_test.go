package fake

import (
	"context"
	"errors"
	"testing"
	"time"

	"ai_go/internal/llm"
)

func TestProviderStreamsChunksAndCompletion(t *testing.T) {
	provider := newTestProvider(t, Config{
		Chunks: []string{"你", "好"},
	})

	stream, err := provider.Stream(context.Background(), llm.ChatRequest{})
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}
	defer stream.Close()

	var events []llm.StreamEvent
	for stream.Next() {
		events = append(events, stream.Event())
	}
	if err := stream.Err(); err != nil {
		t.Fatalf("stream error = %v", err)
	}

	if len(events) != 3 {
		t.Fatalf("event count = %d, want 3", len(events))
	}
	if events[0].Type != llm.EventTextDelta || events[0].TextDelta != "你" {
		t.Fatalf("first event = %#v", events[0])
	}
	if events[1].Type != llm.EventTextDelta || events[1].TextDelta != "好" {
		t.Fatalf("second event = %#v", events[1])
	}
	if events[2].Type != llm.EventCompleted || events[2].FinishReason != "stop" {
		t.Fatalf("completion event = %#v", events[2])
	}
}

func TestProviderStopsWhenContextIsCancelled(t *testing.T) {
	provider := newTestProvider(t, Config{
		Chunks: []string{"delayed"},
		Delay:  time.Second,
	})
	ctx, cancel := context.WithCancel(context.Background())
	stream, err := provider.Stream(ctx, llm.ChatRequest{})
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}
	defer stream.Close()

	cancel()
	startedAt := time.Now()
	if stream.Next() {
		t.Fatal("Next() = true after cancellation")
	}
	if !errors.Is(stream.Err(), context.Canceled) {
		t.Fatalf("stream error = %v, want context.Canceled", stream.Err())
	}
	if elapsed := time.Since(startedAt); elapsed > 100*time.Millisecond {
		t.Fatalf("cancellation took %s, want <= 100ms", elapsed)
	}
}

func TestProviderCanFailAfterAChunk(t *testing.T) {
	provider := newTestProvider(t, Config{
		Chunks:    []string{"first", "second"},
		FailAfter: 1,
	})
	stream, err := provider.Stream(context.Background(), llm.ChatRequest{})
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}
	defer stream.Close()

	if !stream.Next() || stream.Event().TextDelta != "first" {
		t.Fatalf("first Next() event = %#v", stream.Event())
	}
	if stream.Next() {
		t.Fatal("second Next() = true, want simulated failure")
	}
	if !errors.Is(stream.Err(), ErrSimulated) {
		t.Fatalf("stream error = %v, want ErrSimulated", stream.Err())
	}
}

func TestStreamCloseIsIdempotent(t *testing.T) {
	provider := newTestProvider(t, Config{Chunks: []string{"unused"}})
	stream, err := provider.Stream(context.Background(), llm.ChatRequest{})
	if err != nil {
		t.Fatalf("Stream() error = %v", err)
	}

	if err := stream.Close(); err != nil {
		t.Fatalf("first Close() error = %v", err)
	}
	if err := stream.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
	if stream.Next() {
		t.Fatal("Next() = true after Close()")
	}
}

func TestNewRejectsInvalidConfig(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Fatal("New() error = nil for empty chunks")
	}
	if _, err := New(Config{Chunks: []string{"x"}, Delay: -time.Second}); err == nil {
		t.Fatal("New() error = nil for negative delay")
	}
	if _, err := New(Config{Chunks: []string{"x"}, FailAfter: 2}); err == nil {
		t.Fatal("New() error = nil for invalid FailAfter")
	}
}

func newTestProvider(t *testing.T, config Config) *Provider {
	t.Helper()
	provider, err := New(config)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return provider
}
