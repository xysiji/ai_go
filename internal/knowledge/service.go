package knowledge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"ai_go/internal/document"
	"ai_go/internal/embedding"
	"ai_go/internal/vectorstore"
)

type ServiceConfig struct {
	ChunkSize          int
	ChunkOverlap       int
	ChunkVersion       string
	VectorIndexVersion string
	EmbeddingBatchSize int
}

type Service struct {
	repository Repository
	storage    FileStorage
	processor  *document.Processor
	embedder   embedding.Embedder
	vectors    vectorstore.Store
	config     ServiceConfig
	logger     *slog.Logger
}

func NewService(
	repository Repository,
	storage FileStorage,
	processor *document.Processor,
	embedder embedding.Embedder,
	vectors vectorstore.Store,
	config ServiceConfig,
	logger *slog.Logger,
) (*Service, error) {
	if repository == nil || storage == nil || processor == nil || embedder == nil || vectors == nil || logger == nil ||
		config.ChunkSize <= 0 || config.ChunkOverlap < 0 || config.ChunkOverlap >= config.ChunkSize ||
		strings.TrimSpace(config.ChunkVersion) == "" || strings.TrimSpace(config.VectorIndexVersion) == "" ||
		config.EmbeddingBatchSize <= 0 {
		return nil, ErrInvalidDocument
	}
	return &Service{
		repository: repository, storage: storage, processor: processor,
		embedder: embedder, vectors: vectors, config: config, logger: logger,
	}, nil
}

func (s *Service) Ingest(ctx context.Context, filename string, reader io.Reader) (Document, error) {
	saved, err := s.storage.Save(ctx, filename, reader)
	if err != nil {
		return Document{}, err
	}
	processed, err := s.processor.Process(ctx, saved.RelativePath)
	if err != nil {
		if saved.Created {
			_ = s.storage.Delete(context.Background(), saved.RelativePath)
		}
		return Document{}, fmt.Errorf("process uploaded document: %w", err)
	}
	if len(processed.Chunks) == 0 {
		if saved.Created {
			_ = s.storage.Delete(context.Background(), saved.RelativePath)
		}
		return Document{}, fmt.Errorf("%w: document produced no chunks", ErrInvalidDocument)
	}

	metadata := Document{
		ID: processed.Document.ID, OriginalFilename: saved.OriginalFilename,
		StoragePath: saved.RelativePath, Format: string(processed.Document.Format),
		ContentHash: processed.Document.ContentHash, Status: StatusProcessing,
		ChunkVersion: s.config.ChunkVersion, ChunkSize: s.config.ChunkSize,
		ChunkOverlap: s.config.ChunkOverlap, EmbeddingModel: s.embedder.ModelName(),
		EmbeddingDimension: s.embedder.Dimension(), VectorIndexVersion: s.config.VectorIndexVersion,
	}
	existing, existingErr := s.repository.Get(ctx, metadata.ID)
	if existingErr == nil && compatibleReadyDocument(existing, metadata) {
		return existing, nil
	}
	if existingErr != nil && !errors.Is(existingErr, ErrDocumentNotFound) {
		return Document{}, fmt.Errorf("check existing document: %w", existingErr)
	}
	metadata, err = s.repository.UpsertProcessing(ctx, metadata)
	if err != nil {
		if saved.Created {
			_ = s.storage.Delete(context.Background(), saved.RelativePath)
		}
		return Document{}, fmt.Errorf("save processing document: %w", err)
	}

	records, err := s.embedChunks(ctx, processed.Chunks, saved.OriginalFilename)
	if err != nil {
		return Document{}, s.failIngestion(metadata.ID, err)
	}
	if err := s.vectors.UpsertChunks(ctx, metadata.ID, records); err != nil {
		return Document{}, s.failIngestion(metadata.ID, fmt.Errorf("store document vectors: %w", err))
	}
	if err := s.repository.MarkReady(ctx, metadata.ID, len(records)); err != nil {
		return Document{}, s.failIngestion(metadata.ID, fmt.Errorf("mark document ready: %w", err))
	}
	ready, err := s.repository.Get(ctx, metadata.ID)
	if err != nil {
		return Document{}, fmt.Errorf("load ready document: %w", err)
	}
	s.logger.Info("knowledge_document_ready", "document_id", ready.ID, "chunks", ready.ChunkCount)
	return ready, nil
}

func compatibleReadyDocument(existing, candidate Document) bool {
	return existing.Status == StatusReady && existing.ContentHash == candidate.ContentHash &&
		existing.StoragePath == candidate.StoragePath && existing.ChunkVersion == candidate.ChunkVersion &&
		existing.ChunkSize == candidate.ChunkSize && existing.ChunkOverlap == candidate.ChunkOverlap &&
		existing.EmbeddingModel == candidate.EmbeddingModel &&
		existing.EmbeddingDimension == candidate.EmbeddingDimension &&
		existing.VectorIndexVersion == candidate.VectorIndexVersion
}

func (s *Service) embedChunks(
	ctx context.Context,
	chunks []document.Chunk,
	originalFilename string,
) ([]vectorstore.Record, error) {
	records := make([]vectorstore.Record, 0, len(chunks))
	for start := 0; start < len(chunks); start += s.config.EmbeddingBatchSize {
		end := start + s.config.EmbeddingBatchSize
		if end > len(chunks) {
			end = len(chunks)
		}
		texts := make([]string, end-start)
		for index := start; index < end; index++ {
			texts[index-start] = chunks[index].Content
		}
		vectors, err := s.embedder.EmbedDocuments(ctx, texts)
		if err != nil {
			return nil, fmt.Errorf("embed document chunks %d-%d: %w", start, end-1, err)
		}
		if len(vectors) != len(texts) {
			return nil, fmt.Errorf("embedder returned %d vectors for %d chunks", len(vectors), len(texts))
		}
		for offset, vector := range vectors {
			chunk := chunks[start+offset]
			if len(vector) != s.embedder.Dimension() {
				return nil, vectorstore.ErrInvalidVector
			}
			records = append(records, vectorstore.Record{
				Metadata: vectorstore.ChunkMetadata{
					ChunkID: chunk.ID, DocumentID: chunk.DocumentID, Ordinal: chunk.Ordinal,
					Content: chunk.Content, ContentHash: chunk.ContentHash, Source: chunk.Source,
					Filename: originalFilename, Heading: chunk.Heading, StartRune: chunk.StartRune,
					EndRune: chunk.EndRune, ChunkVersion: chunk.ChunkVersion,
				},
				Vector: vector,
			})
		}
	}
	return records, nil
}

func (s *Service) failIngestion(documentID string, cause error) error {
	cleanupCtx := context.Background()
	if err := s.vectors.DeleteDocument(cleanupCtx, documentID); err != nil {
		s.logger.Error("knowledge_vector_cleanup_failed", "document_id", documentID, "error", err)
	}
	if err := s.repository.MarkFailed(cleanupCtx, documentID, cause.Error()); err != nil &&
		!errors.Is(err, ErrStateConflict) {
		s.logger.Error("knowledge_mark_failed_error", "document_id", documentID, "error", err)
	}
	return cause
}

func (s *Service) List(ctx context.Context) ([]Document, error) {
	return s.repository.List(ctx)
}

func (s *Service) Delete(ctx context.Context, documentID string) error {
	document, err := s.repository.Get(ctx, documentID)
	if err != nil {
		return err
	}
	if err := s.vectors.DeleteDocument(ctx, documentID); err != nil {
		return fmt.Errorf("delete document vectors: %w", err)
	}
	if err := s.repository.Delete(ctx, documentID); err != nil {
		return err
	}
	if err := s.storage.Delete(ctx, document.StoragePath); err != nil {
		s.logger.Error("knowledge_file_cleanup_failed", "document_id", documentID, "error", err)
		return err
	}
	return nil
}
