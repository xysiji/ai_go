package embedding

import (
	"context"
	"errors"
	"math"
	"reflect"
	"testing"
)

func TestFakeEmbedderIsDeterministicAndNormalized(t *testing.T) {
	embedder, err := NewFake(64)
	if err != nil {
		t.Fatalf("NewFake() error = %v", err)
	}

	first, err := embedder.EmbedQuery(context.Background(), "Redis 缓存近期上下文")
	if err != nil {
		t.Fatalf("EmbedQuery() error = %v", err)
	}
	second, err := embedder.EmbedQuery(context.Background(), "Redis 缓存近期上下文")
	if err != nil {
		t.Fatalf("EmbedQuery() second error = %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("same text produced different vectors")
	}
	if len(first) != 64 {
		t.Fatalf("vector length = %d, want 64", len(first))
	}

	var norm float64
	for _, value := range first {
		norm += float64(value * value)
	}
	if math.Abs(math.Sqrt(norm)-1) > 0.00001 {
		t.Fatalf("vector norm = %f, want 1", math.Sqrt(norm))
	}
}

func TestFakeEmbedderSharesDocumentAndQuerySpace(t *testing.T) {
	embedder, _ := NewFake(DefaultFakeDimension)
	documents, err := embedder.EmbedDocuments(context.Background(), []string{
		"Redis 缓存近期聊天上下文",
		"MySQL 保存完整消息历史",
	})
	if err != nil {
		t.Fatalf("EmbedDocuments() error = %v", err)
	}
	query, err := embedder.EmbedQuery(context.Background(), "Redis 上下文缓存")
	if err != nil {
		t.Fatalf("EmbedQuery() error = %v", err)
	}
	if cosine(query, documents[0]) <= cosine(query, documents[1]) {
		t.Fatal("lexically related document was not closer to query")
	}
}

func TestFakeEmbedderRejectsInvalidInput(t *testing.T) {
	if _, err := NewFake(0); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("NewFake(0) error = %v", err)
	}
	embedder, _ := NewFake(8)
	if _, err := embedder.EmbedQuery(context.Background(), " \n "); !errors.Is(err, ErrEmptyText) {
		t.Fatalf("empty query error = %v", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := embedder.EmbedDocuments(cancelled, []string{"value"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled error = %v", err)
	}
}

func cosine(left, right []float32) float64 {
	var result float64
	for index := range left {
		result += float64(left[index] * right[index])
	}
	return result
}
