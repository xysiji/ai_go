package rag

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"ai_go/internal/vectorstore"
)

func TestServiceDropsLowestPrioritySourcesToFitBudget(t *testing.T) {
	store := &stubSearcher{results: []vectorstore.SearchResult{
		{Metadata: chunkMetadata("doc", "one", 0, strings.Repeat("甲", 80)), Score: 0.9},
		{Metadata: chunkMetadata("doc", "two", 2, strings.Repeat("乙", 80)), Score: 0.8},
	}}
	retriever, _ := NewRetriever(
		&stubEmbedder{vector: []float32{1}}, store,
		RetrieverConfig{CandidateK: 2, TopK: 2, MinSimilarity: 0, MaxSources: 2},
	)
	prompts, _ := NewPromptBuilder(ModeStrict)
	service, err := NewService(retriever, prompts, runeEstimator{}, ServiceConfig{MaxInputTokens: 420, MessageOverhead: 4})
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	result, err := service.Ground(context.Background(), 1, "问题")
	if err != nil {
		t.Fatalf("Ground() error = %v", err)
	}
	if result.ReservedTokens > 420 || len(result.Sources) >= 2 {
		t.Fatalf("grounding result = tokens %d, sources %d", result.ReservedTokens, len(result.Sources))
	}
}

type runeEstimator struct{}

func (runeEstimator) Estimate(value string) int { return utf8.RuneCountInString(value) }
