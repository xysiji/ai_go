package rag

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"ai_go/internal/vectorstore"
)

func TestRetrieverFiltersDeduplicatesAndExpandsNeighbors(t *testing.T) {
	embedder := &stubEmbedder{vector: []float32{1, 0}}
	store := &stubSearcher{
		results: []vectorstore.SearchResult{
			{Metadata: chunkMetadata("doc-1", "chunk-1", 1, "matched"), Score: 0.91},
			{Metadata: chunkMetadata("doc-1", "chunk-1", 1, "duplicate"), Score: 0.90},
			{Metadata: chunkMetadata("doc-2", "low", 0, "low"), Score: 0.10},
		},
		chunks: map[string][]vectorstore.ChunkMetadata{
			"doc-1": {
				chunkMetadata("doc-1", "chunk-0", 0, "before"),
				chunkMetadata("doc-1", "chunk-1", 1, "matched"),
				chunkMetadata("doc-1", "chunk-2", 2, "after"),
			},
		},
	}
	retriever, err := NewRetriever(embedder, store, RetrieverConfig{
		CandidateK: 4, TopK: 1, MinSimilarity: 0.25, NeighborWindow: 1, MaxSources: 3,
	})
	if err != nil {
		t.Fatalf("NewRetriever() error = %v", err)
	}
	sources, err := retriever.Retrieve(context.Background(), "Redis cache")
	if err != nil {
		t.Fatalf("Retrieve() error = %v", err)
	}
	if store.topK != 4 || embedder.query != "Redis cache" {
		t.Fatalf("retrieval input = topK %d, query %q", store.topK, embedder.query)
	}
	if len(sources) != 3 {
		t.Fatalf("sources = %+v", sources)
	}
	wantChunks := []string{"chunk-1", "chunk-0", "chunk-2"}
	for index, want := range wantChunks {
		if sources[index].ID != fmt.Sprintf("KB-%d", index+1) || sources[index].ChunkID != want {
			t.Fatalf("source %d = %+v", index, sources[index])
		}
	}
	if sources[0].Adjacent || !sources[1].Adjacent || !sources[2].Adjacent {
		t.Fatalf("adjacent flags = %+v", sources)
	}
}

func TestRetrieverReturnsEmptyBelowThreshold(t *testing.T) {
	retriever, _ := NewRetriever(
		&stubEmbedder{vector: []float32{1}},
		&stubSearcher{results: []vectorstore.SearchResult{{Metadata: chunkMetadata("d", "c", 0, "value"), Score: 0.1}}},
		RetrieverConfig{CandidateK: 2, TopK: 1, MinSimilarity: 0.5, MaxSources: 1},
	)
	sources, err := retriever.Retrieve(context.Background(), "unknown")
	if err != nil || len(sources) != 0 {
		t.Fatalf("Retrieve() = %+v, %v", sources, err)
	}
}

func TestRetrieverPropagatesDependenciesAndValidatesConfig(t *testing.T) {
	if _, err := NewRetriever(nil, nil, RetrieverConfig{}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("NewRetriever() error = %v", err)
	}
	searchFailure := errors.New("redis failed")
	retriever, _ := NewRetriever(
		&stubEmbedder{vector: []float32{1}}, &stubSearcher{searchErr: searchFailure},
		RetrieverConfig{CandidateK: 1, TopK: 1, MinSimilarity: 0, MaxSources: 1},
	)
	if _, err := retriever.Retrieve(context.Background(), "question"); !errors.Is(err, searchFailure) {
		t.Fatalf("Retrieve() error = %v", err)
	}
}

type stubEmbedder struct {
	vector []float32
	query  string
}

func (e *stubEmbedder) EmbedDocuments(context.Context, []string) ([][]float32, error) {
	return nil, nil
}
func (e *stubEmbedder) EmbedQuery(_ context.Context, query string) ([]float32, error) {
	e.query = query
	return append([]float32(nil), e.vector...), nil
}
func (e *stubEmbedder) Dimension() int    { return len(e.vector) }
func (e *stubEmbedder) ModelName() string { return "stub" }

type stubSearcher struct {
	results   []vectorstore.SearchResult
	chunks    map[string][]vectorstore.ChunkMetadata
	searchErr error
	topK      int
}

func (s *stubSearcher) Search(_ context.Context, _ []float32, topK int) ([]vectorstore.SearchResult, error) {
	s.topK = topK
	return append([]vectorstore.SearchResult(nil), s.results...), s.searchErr
}

func (s *stubSearcher) ListDocumentChunks(_ context.Context, documentID string) ([]vectorstore.ChunkMetadata, error) {
	return append([]vectorstore.ChunkMetadata(nil), s.chunks[documentID]...), nil
}

func chunkMetadata(documentID, chunkID string, ordinal int, content string) vectorstore.ChunkMetadata {
	return vectorstore.ChunkMetadata{
		DocumentID: documentID, ChunkID: chunkID, Ordinal: ordinal, Content: content,
		Filename: "roadmap.md", Heading: "Redis", StartRune: ordinal * 10, EndRune: ordinal*10 + 5,
		ChunkVersion: "v1",
	}
}
