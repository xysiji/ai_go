// Package vectorstore defines the persistence boundary for document vectors.
package vectorstore

import (
	"context"
	"errors"
)

var (
	ErrInvalidConfig    = errors.New("invalid vector store configuration")
	ErrInvalidVector    = errors.New("vector has an invalid dimension")
	ErrInvalidRecord    = errors.New("invalid vector record")
	ErrManifestConflict = errors.New("vector index manifest conflicts with configuration")
)

type ChunkMetadata struct {
	UserID       uint64 `json:"user_id"`
	ChunkID      string `json:"chunk_id"`
	DocumentID   string `json:"document_id"`
	Ordinal      int    `json:"ordinal"`
	Content      string `json:"content"`
	ContentHash  string `json:"content_hash"`
	Source       string `json:"source"`
	Filename     string `json:"filename"`
	Heading      string `json:"heading,omitempty"`
	StartRune    int    `json:"start_rune"`
	EndRune      int    `json:"end_rune"`
	ChunkVersion string `json:"chunk_version"`
}

type Record struct {
	Metadata ChunkMetadata
	Vector   []float32
}

type SearchResult struct {
	Metadata ChunkMetadata `json:"metadata"`
	// Score is cosine similarity: a larger value is closer to the query.
	Score float64 `json:"score"`
}

type Store interface {
	CreateIndex(ctx context.Context) error
	UpsertChunks(ctx context.Context, userID uint64, documentID string, records []Record) error
	Search(ctx context.Context, userID uint64, vector []float32, topK int) ([]SearchResult, error)
	DeleteDocument(ctx context.Context, userID uint64, documentID string) error
}

// Searcher is the read side used by the Retriever. Listing a document's
// chunks allows the Retriever to expand a hit with adjacent context without
// exposing Redis details to the RAG layer.
type Searcher interface {
	Search(ctx context.Context, userID uint64, vector []float32, topK int) ([]SearchResult, error)
	ListDocumentChunks(ctx context.Context, userID uint64, documentID string) ([]ChunkMetadata, error)
}
