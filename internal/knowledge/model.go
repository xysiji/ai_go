// Package knowledge contains document-ingestion application types. It keeps
// MySQL, Redis and HTTP details behind small interfaces.
package knowledge

import (
	"context"
	"errors"
	"time"
)

var (
	ErrDocumentNotFound = errors.New("knowledge document not found")
	ErrInvalidDocument  = errors.New("invalid knowledge document")
	ErrStateConflict    = errors.New("knowledge document state conflict")
)

type DocumentStatus string

const (
	StatusProcessing DocumentStatus = "processing"
	StatusReady      DocumentStatus = "ready"
	StatusFailed     DocumentStatus = "failed"
)

type Document struct {
	UserID             uint64         `json:"-"`
	ID                 string         `json:"id"`
	OriginalFilename   string         `json:"original_filename"`
	StoragePath        string         `json:"-"`
	Format             string         `json:"format"`
	ContentHash        string         `json:"content_hash"`
	Status             DocumentStatus `json:"status"`
	ErrorMessage       string         `json:"error_message,omitempty"`
	ChunkCount         int            `json:"chunk_count"`
	ChunkVersion       string         `json:"chunk_version"`
	ChunkSize          int            `json:"chunk_size"`
	ChunkOverlap       int            `json:"chunk_overlap"`
	EmbeddingModel     string         `json:"embedding_model"`
	EmbeddingDimension int            `json:"embedding_dimension"`
	VectorIndexVersion string         `json:"vector_index_version"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
}

type Repository interface {
	UpsertProcessing(ctx context.Context, document Document) (Document, error)
	MarkReady(ctx context.Context, userID uint64, documentID string, chunkCount int) error
	MarkFailed(ctx context.Context, userID uint64, documentID, errorMessage string) error
	Get(ctx context.Context, userID uint64, documentID string) (Document, error)
	List(ctx context.Context, userID uint64) ([]Document, error)
	Delete(ctx context.Context, userID uint64, documentID string) error
	CountByStoragePath(ctx context.Context, storagePath string) (int64, error)
}
