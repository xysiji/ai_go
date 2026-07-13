package contextbuilder

import (
	"errors"
	"testing"

	"ai_go/internal/llm"
)

func TestBuilderKeepsRecentWholeConversationSuffix(t *testing.T) {
	builder := newTestBuilder(t, Config{MaxHistoryMessages: 3, MaxInputTokens: 100, MessageOverhead: 1})
	history := []llm.Message{
		{Role: llm.RoleUser, Content: "u1"},
		{Role: llm.RoleAssistant, Content: "a1"},
		{Role: llm.RoleUser, Content: "u2"},
		{Role: llm.RoleAssistant, Content: "a2"},
		{Role: llm.RoleUser, Content: "u3"},
		{Role: llm.RoleAssistant, Content: "a3"},
	}

	result, err := builder.Build(history, llm.Message{Role: llm.RoleUser, Content: "current"})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if len(result.Messages) != 3 {
		t.Fatalf("message count = %d, want 3", len(result.Messages))
	}
	if result.Messages[0].Content != "u3" || result.Messages[1].Content != "a3" {
		t.Fatalf("history suffix = %+v", result.Messages)
	}
	if result.Messages[2].Content != "current" || result.DroppedMessages != 4 {
		t.Fatalf("result = %+v", result)
	}
}

func TestBuilderDropsOldestTurnsToMeetTokenBudget(t *testing.T) {
	builder := newTestBuilder(t, Config{MaxHistoryMessages: 10, MaxInputTokens: 10, MessageOverhead: 1})
	history := []llm.Message{
		{Role: llm.RoleUser, Content: "12345678"},
		{Role: llm.RoleAssistant, Content: "12345678"},
		{Role: llm.RoleUser, Content: "1234"},
		{Role: llm.RoleAssistant, Content: "1234"},
	}

	result, err := builder.Build(history, llm.Message{Role: llm.RoleUser, Content: "now"})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if len(result.Messages) != 3 || result.Messages[0].Content != "1234" {
		t.Fatalf("messages = %+v", result.Messages)
	}
	if result.EstimatedTokens > 10 || result.DroppedMessages != 2 {
		t.Fatalf("result = %+v", result)
	}
}

func TestBuilderAlwaysKeepsCurrentMessage(t *testing.T) {
	builder := newTestBuilder(t, Config{MaxHistoryMessages: 0, MaxInputTokens: 5, MessageOverhead: 1})
	result, err := builder.Build(
		[]llm.Message{{Role: llm.RoleUser, Content: "old"}},
		llm.Message{Role: llm.RoleUser, Content: "now"},
	)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if len(result.Messages) != 1 || result.Messages[0].Content != "now" {
		t.Fatalf("messages = %+v", result.Messages)
	}
}

func TestBuilderRejectsOversizedCurrentMessage(t *testing.T) {
	builder := newTestBuilder(t, Config{MaxHistoryMessages: 10, MaxInputTokens: 2, MessageOverhead: 1})
	_, err := builder.Build(nil, llm.Message{Role: llm.RoleUser, Content: "12345678"})
	if !errors.Is(err, ErrCurrentMessageTooLarge) {
		t.Fatalf("Build() error = %v, want ErrCurrentMessageTooLarge", err)
	}
}

func TestBuildReservedUsesRAGCostButKeepsOriginalQuestion(t *testing.T) {
	builder := newTestBuilder(t, Config{MaxHistoryMessages: 10, MaxInputTokens: 20, MessageOverhead: 0})
	history := []llm.Message{
		{Role: llm.RoleUser, Content: "old-user"},
		{Role: llm.RoleAssistant, Content: "old-assistant"},
	}
	result, err := builder.BuildReserved(
		history,
		llm.Message{Role: llm.RoleUser, Content: "original"},
		18,
	)
	if err != nil {
		t.Fatalf("BuildReserved() error = %v", err)
	}
	if len(result.Messages) != 1 || result.Messages[0].Content != "original" {
		t.Fatalf("BuildReserved() messages = %+v", result.Messages)
	}
	if result.EstimatedTokens != 18 {
		t.Fatalf("EstimatedTokens = %d, want 18", result.EstimatedTokens)
	}
}

func TestBuilderRejectsUnsupportedRoles(t *testing.T) {
	builder := newTestBuilder(t, Config{MaxHistoryMessages: 10, MaxInputTokens: 100, MessageOverhead: 1})
	_, err := builder.Build(
		[]llm.Message{{Role: llm.RoleSystem, Content: "system"}},
		llm.Message{Role: llm.RoleUser, Content: "current"},
	)
	if err == nil {
		t.Fatal("Build() error = nil")
	}
}

func TestHeuristicEstimatorHandlesMixedText(t *testing.T) {
	estimator := HeuristicEstimator{}
	if got := estimator.Estimate("你好"); got != 2 {
		t.Fatalf("Estimate(Chinese) = %d, want 2", got)
	}
	if got := estimator.Estimate("abcdefgh"); got != 2 {
		t.Fatalf("Estimate(ASCII) = %d, want 2", got)
	}
	if got := estimator.Estimate("你abcd好"); got != 3 {
		t.Fatalf("Estimate(mixed) = %d, want 3", got)
	}
}

func TestTrimBoundsStoredHistory(t *testing.T) {
	builder := newTestBuilder(t, Config{MaxHistoryMessages: 2, MaxInputTokens: 100, MessageOverhead: 1})
	result, err := builder.Trim([]llm.Message{
		{Role: llm.RoleUser, Content: "u1"},
		{Role: llm.RoleAssistant, Content: "a1"},
		{Role: llm.RoleUser, Content: "u2"},
		{Role: llm.RoleAssistant, Content: "a2"},
	})
	if err != nil {
		t.Fatalf("Trim() error = %v", err)
	}
	if len(result.Messages) != 2 || result.Messages[0].Content != "u2" {
		t.Fatalf("trimmed messages = %+v", result.Messages)
	}
}

func newTestBuilder(t *testing.T, config Config) *Builder {
	t.Helper()
	builder, err := New(config, HeuristicEstimator{})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return builder
}
