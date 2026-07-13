package rag

import (
	"strings"
	"testing"

	"ai_go/internal/grounding"
	"ai_go/internal/llm"
)

func TestPromptBuilderBuildsGroundedMixedPrompt(t *testing.T) {
	builder, err := NewPromptBuilder(ModeMixed)
	if err != nil {
		t.Fatalf("NewPromptBuilder() error = %v", err)
	}
	system, user := builder.BuildRAG("Redis 做什么？", []grounding.Source{{
		ID: "KB-1", Filename: "roadmap.md", Heading: "上下文", Content: "Redis 缓存近期上下文。",
	}})
	if system.Role != llm.RoleSystem || user.Role != llm.RoleUser {
		t.Fatalf("roles = %q/%q", system.Role, user.Role)
	}
	for _, expected := range []string{"参数化知识", "当前检索结果中没有找到足够依据", "[KB-n]"} {
		if !strings.Contains(system.Content, expected) {
			t.Fatalf("system prompt missing %q", expected)
		}
	}
	for _, expected := range []string{"[KB-1]", "roadmap.md", "Redis 缓存近期上下文", "Redis 做什么"} {
		if !strings.Contains(user.Content, expected) {
			t.Fatalf("user prompt missing %q", expected)
		}
	}
}

func TestPromptBuilderStrictDoesNotAllowParameterKnowledge(t *testing.T) {
	builder, _ := NewPromptBuilder(ModeStrict)
	system, user := builder.BuildRAG("unknown", nil)
	if strings.Contains(system.Content, "允许使用模型的参数化知识") {
		t.Fatal("strict prompt unexpectedly allows parameter knowledge")
	}
	if !strings.Contains(user.Content, "当前没有达到相似度阈值") {
		t.Fatalf("empty-source prompt = %q", user.Content)
	}
}

func TestPromptBuilderBuildChatCopiesInput(t *testing.T) {
	builder, _ := NewPromptBuilder(ModeStrict)
	original := []llm.Message{{Role: llm.RoleUser, Content: "hello"}}
	copyValue := builder.BuildChat(original)
	copyValue[0].Content = "changed"
	if original[0].Content != "hello" {
		t.Fatal("BuildChat() aliased input")
	}
}
