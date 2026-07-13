package evals

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"ai_go/internal/document"
	"ai_go/internal/embedding"
	"ai_go/internal/rag"
	"ai_go/internal/vectorstore"
)

func TestFakeEmbeddingRetrievalBaseline(t *testing.T) {
	data, err := os.ReadFile("rag_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var evaluations evaluationFile
	if err := json.Unmarshal(data, &evaluations); err != nil {
		t.Fatal(err)
	}
	processed := processEvaluationFixture(t, evaluations.Fixture)
	embedder, err := embedding.NewFake(embedding.DefaultFakeDimension)
	if err != nil {
		t.Fatal(err)
	}
	texts := make([]string, len(processed.Chunks))
	for index, chunk := range processed.Chunks {
		texts[index] = chunk.Content
	}
	vectors, err := embedder.EmbedDocuments(context.Background(), texts)
	if err != nil {
		t.Fatal(err)
	}
	store := newMemoryVectorSearcher(processed.Chunks, vectors)
	retriever, err := rag.NewRetriever(embedder, store, rag.RetrieverConfig{
		CandidateK: 8, TopK: 4, MinSimilarity: 0.20, NeighborWindow: 1, MaxSources: 8,
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, testCase := range evaluations.Cases {
		t.Run(testCase.ID, func(t *testing.T) {
			sources, err := retriever.Retrieve(context.Background(), testCase.Question)
			if err != nil {
				t.Fatal(err)
			}
			for _, source := range sources {
				t.Logf("source=%s score=%.4f heading=%q", source.ID, source.Score, source.Heading)
			}
			if testCase.Expected.InsufficientEvidence {
				if len(sources) != 0 {
					t.Fatalf("unanswerable case retrieved %+v", sources)
				}
				return
			}
			matched := false
			for _, source := range sources {
				if source.Filename == testCase.Expected.Filename && source.Heading == testCase.Expected.Heading &&
					containsAll(source.Content, testCase.Expected.ContentContains) {
					matched = true
					break
				}
			}
			if !matched {
				t.Fatalf("expected evidence was not retrieved: %+v", sources)
			}
		})
	}
}

func processEvaluationFixture(t *testing.T, fixture string) document.ProcessResult {
	t.Helper()
	fixturePath := filepath.Join("..", filepath.FromSlash(fixture))
	registry, _ := document.NewDefaultExtractorRegistry()
	loader, err := document.NewFileLoader(document.FileLoaderConfig{
		Root: filepath.Dir(fixturePath), MaxFileBytes: 5 * 1024 * 1024,
	}, registry)
	if err != nil {
		t.Fatal(err)
	}
	chunker, err := document.NewSemanticChunker(document.ChunkerConfig{
		Size: 800, Overlap: 120, MinSize: 120, Version: "v1",
	})
	if err != nil {
		t.Fatal(err)
	}
	processor, _ := document.NewProcessor(loader, chunker)
	result, err := processor.Process(context.Background(), filepath.Base(fixturePath))
	if err != nil {
		t.Fatal(err)
	}
	return result
}

type memoryVector struct {
	metadata vectorstore.ChunkMetadata
	vector   []float32
}

type memoryVectorSearcher struct {
	values []memoryVector
	byDoc  map[string][]vectorstore.ChunkMetadata
}

func newMemoryVectorSearcher(chunks []document.Chunk, vectors [][]float32) *memoryVectorSearcher {
	store := &memoryVectorSearcher{values: make([]memoryVector, 0, len(chunks)), byDoc: make(map[string][]vectorstore.ChunkMetadata)}
	for index, chunk := range chunks {
		metadata := vectorstore.ChunkMetadata{
			ChunkID: chunk.ID, DocumentID: chunk.DocumentID, Ordinal: chunk.Ordinal,
			Content: chunk.Content, ContentHash: chunk.ContentHash, Source: chunk.Source,
			Filename: chunk.Filename, Heading: chunk.Heading, StartRune: chunk.StartRune,
			EndRune: chunk.EndRune, ChunkVersion: chunk.ChunkVersion,
		}
		store.values = append(store.values, memoryVector{metadata: metadata, vector: vectors[index]})
		store.byDoc[chunk.DocumentID] = append(store.byDoc[chunk.DocumentID], metadata)
	}
	return store
}

func (s *memoryVectorSearcher) Search(_ context.Context, query []float32, topK int) ([]vectorstore.SearchResult, error) {
	results := make([]vectorstore.SearchResult, 0, len(s.values))
	for _, value := range s.values {
		results = append(results, vectorstore.SearchResult{Metadata: value.metadata, Score: cosineSimilarity(query, value.vector)})
	}
	sort.SliceStable(results, func(left, right int) bool { return results[left].Score > results[right].Score })
	if len(results) > topK {
		results = results[:topK]
	}
	return results, nil
}

func (s *memoryVectorSearcher) ListDocumentChunks(_ context.Context, documentID string) ([]vectorstore.ChunkMetadata, error) {
	return append([]vectorstore.ChunkMetadata(nil), s.byDoc[documentID]...), nil
}

func cosineSimilarity(left, right []float32) float64 {
	var dot, leftNorm, rightNorm float64
	for index := range left {
		dot += float64(left[index] * right[index])
		leftNorm += float64(left[index] * left[index])
		rightNorm += float64(right[index] * right[index])
	}
	if leftNorm == 0 || rightNorm == 0 {
		return 0
	}
	return dot / (math.Sqrt(leftNorm) * math.Sqrt(rightNorm))
}
