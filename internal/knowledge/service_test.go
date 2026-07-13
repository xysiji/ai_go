package knowledge

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"ai_go/internal/document"
	"ai_go/internal/embedding"
	"ai_go/internal/vectorstore"
)

func TestServiceIngestIsReadyAndDuplicateIsIdempotent(t *testing.T) {
	repository := newMemoryRepository()
	vectors := &recordingVectorStore{}
	service := newTestService(t, repository, vectors)
	content := "# Redis\n\nRedis 缓存近期上下文。\n\n# MySQL\n\nMySQL 保存完整消息。"

	created, err := service.Ingest(context.Background(), "roadmap.md", strings.NewReader(content))
	if err != nil {
		t.Fatalf("Ingest() error = %v", err)
	}
	if created.Status != StatusReady || created.ChunkCount == 0 || vectors.upsertCalls != 1 {
		t.Fatalf("created = %+v, vector calls=%d", created, vectors.upsertCalls)
	}
	if len(vectors.records) != created.ChunkCount {
		t.Fatalf("stored vectors = %d, chunks=%d", len(vectors.records), created.ChunkCount)
	}
	if vectors.records[0].Metadata.Filename != "roadmap.md" {
		t.Fatalf("vector source filename = %q", vectors.records[0].Metadata.Filename)
	}

	vectors.upsertErr = errors.New("must not be called for compatible duplicate")
	duplicate, err := service.Ingest(context.Background(), "copy.md", strings.NewReader(content))
	if err != nil {
		t.Fatalf("duplicate Ingest() error = %v", err)
	}
	if duplicate.ID != created.ID || vectors.upsertCalls != 1 {
		t.Fatalf("duplicate = %+v, vector calls=%d", duplicate, vectors.upsertCalls)
	}
}

func TestServiceMarksFailedAndCleansVectors(t *testing.T) {
	repository := newMemoryRepository()
	vectors := &recordingVectorStore{upsertErr: errors.New("redis unavailable")}
	service := newTestService(t, repository, vectors)

	_, err := service.Ingest(context.Background(), "notes.txt", strings.NewReader("Redis context cache is bounded."))
	if err == nil || !strings.Contains(err.Error(), "redis unavailable") {
		t.Fatalf("Ingest() error = %v", err)
	}
	if vectors.deleteCalls != 1 {
		t.Fatalf("vector cleanup calls = %d, want 1", vectors.deleteCalls)
	}
	documents, _ := repository.List(context.Background())
	if len(documents) != 1 || documents[0].Status != StatusFailed || documents[0].ErrorMessage == "" {
		t.Fatalf("failed documents = %+v", documents)
	}
}

func TestServiceDeleteRemovesAllLayers(t *testing.T) {
	repository := newMemoryRepository()
	vectors := &recordingVectorStore{}
	service := newTestService(t, repository, vectors)
	created, err := service.Ingest(context.Background(), "notes.txt", strings.NewReader("bounded Redis context"))
	if err != nil {
		t.Fatalf("Ingest() error = %v", err)
	}
	if err := service.Delete(context.Background(), created.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if vectors.deleteCalls != 1 {
		t.Fatalf("vector delete calls = %d", vectors.deleteCalls)
	}
	if _, err := repository.Get(context.Background(), created.ID); !errors.Is(err, ErrDocumentNotFound) {
		t.Fatalf("Get() deleted error = %v", err)
	}
}

func newTestService(t *testing.T, repository Repository, vectors vectorstore.Store) *Service {
	t.Helper()
	root := t.TempDir()
	storage, err := NewLocalFileStorage(root, 1<<20)
	if err != nil {
		t.Fatalf("NewLocalFileStorage() error = %v", err)
	}
	registry, _ := document.NewDefaultExtractorRegistry()
	loader, err := document.NewFileLoader(document.FileLoaderConfig{Root: root, MaxFileBytes: 1 << 20}, registry)
	if err != nil {
		t.Fatalf("NewFileLoader() error = %v", err)
	}
	chunker, err := document.NewSemanticChunker(document.ChunkerConfig{Size: 30, Overlap: 5, MinSize: 5, Version: "v1"})
	if err != nil {
		t.Fatalf("NewSemanticChunker() error = %v", err)
	}
	processor, _ := document.NewProcessor(loader, chunker)
	embedder, _ := embedding.NewFake(16)
	service, err := NewService(
		repository, storage, processor, embedder, vectors,
		ServiceConfig{ChunkSize: 30, ChunkOverlap: 5, ChunkVersion: "v1", VectorIndexVersion: "v1", EmbeddingBatchSize: 2},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	return service
}

type memoryRepository struct{ documents map[string]Document }

func newMemoryRepository() *memoryRepository {
	return &memoryRepository{documents: make(map[string]Document)}
}

func (r *memoryRepository) UpsertProcessing(_ context.Context, value Document) (Document, error) {
	now := time.Now().UTC()
	if existing, found := r.documents[value.ID]; found {
		value.CreatedAt = existing.CreatedAt
	} else {
		value.CreatedAt = now
	}
	value.Status, value.UpdatedAt = StatusProcessing, now
	r.documents[value.ID] = value
	return value, nil
}

func (r *memoryRepository) MarkReady(_ context.Context, id string, count int) error {
	value, found := r.documents[id]
	if !found {
		return ErrDocumentNotFound
	}
	if value.Status != StatusProcessing {
		return ErrStateConflict
	}
	value.Status, value.ChunkCount = StatusReady, count
	r.documents[id] = value
	return nil
}

func (r *memoryRepository) MarkFailed(_ context.Context, id, message string) error {
	value, found := r.documents[id]
	if !found {
		return ErrDocumentNotFound
	}
	if value.Status != StatusProcessing {
		return ErrStateConflict
	}
	value.Status, value.ErrorMessage = StatusFailed, message
	r.documents[id] = value
	return nil
}

func (r *memoryRepository) Get(_ context.Context, id string) (Document, error) {
	value, found := r.documents[id]
	if !found {
		return Document{}, ErrDocumentNotFound
	}
	return value, nil
}

func (r *memoryRepository) List(context.Context) ([]Document, error) {
	values := make([]Document, 0, len(r.documents))
	for _, value := range r.documents {
		values = append(values, value)
	}
	return values, nil
}

func (r *memoryRepository) Delete(_ context.Context, id string) error {
	if _, found := r.documents[id]; !found {
		return ErrDocumentNotFound
	}
	delete(r.documents, id)
	return nil
}

type recordingVectorStore struct {
	records     []vectorstore.Record
	upsertErr   error
	upsertCalls int
	deleteCalls int
}

func (s *recordingVectorStore) CreateIndex(context.Context) error { return nil }

func (s *recordingVectorStore) UpsertChunks(_ context.Context, _ string, records []vectorstore.Record) error {
	s.upsertCalls++
	if s.upsertErr != nil {
		return s.upsertErr
	}
	s.records = append([]vectorstore.Record(nil), records...)
	return nil
}

func (s *recordingVectorStore) Search(context.Context, []float32, int) ([]vectorstore.SearchResult, error) {
	return nil, nil
}

func (s *recordingVectorStore) DeleteDocument(context.Context, string) error {
	s.deleteCalls++
	s.records = nil
	return nil
}
