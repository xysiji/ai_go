package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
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

func (s *Service) Ingest(ctx context.Context, userID uint64, filename string, reader io.Reader) (Document, error) {
	if userID == 0 {
		return Document{}, ErrInvalidDocument
	}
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

	documentID := ownedIdentifier("doc", userID, processed.Document.ID)
	metadata := Document{
		UserID: userID, ID: documentID, OriginalFilename: saved.OriginalFilename,
		StoragePath: saved.RelativePath, Format: string(processed.Document.Format),
		ContentHash: processed.Document.ContentHash, Status: StatusProcessing,
		ChunkVersion: s.config.ChunkVersion, ChunkSize: s.config.ChunkSize,
		ChunkOverlap: s.config.ChunkOverlap, EmbeddingModel: s.embedder.ModelName(),
		EmbeddingDimension: s.embedder.Dimension(), VectorIndexVersion: s.config.VectorIndexVersion,
	}
	existing, existingErr := s.repository.Get(ctx, userID, metadata.ID)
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

	records, err := s.embedChunks(ctx, userID, metadata.ID, processed.Chunks, saved.OriginalFilename)
	if err != nil {
		return Document{}, s.failIngestion(userID, metadata.ID, err)
	}
	if err := s.vectors.UpsertChunks(ctx, userID, metadata.ID, records); err != nil {
		return Document{}, s.failIngestion(userID, metadata.ID, fmt.Errorf("store document vectors: %w", err))
	}
	if err := s.repository.MarkReady(ctx, userID, metadata.ID, len(records)); err != nil {
		return Document{}, s.failIngestion(userID, metadata.ID, fmt.Errorf("mark document ready: %w", err))
	}
	ready, err := s.repository.Get(ctx, userID, metadata.ID)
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
	userID uint64,
	documentID string,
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
					UserID: userID, ChunkID: ownedIdentifier("chk", userID, chunk.ID),
					DocumentID: documentID, Ordinal: chunk.Ordinal,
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

func (s *Service) failIngestion(userID uint64, documentID string, cause error) error {
	cleanupCtx := context.Background()
	if err := s.vectors.DeleteDocument(cleanupCtx, userID, documentID); err != nil {
		s.logger.Error("knowledge_vector_cleanup_failed", "document_id", documentID, "error", err)
	}
	if err := s.repository.MarkFailed(cleanupCtx, userID, documentID, cause.Error()); err != nil &&
		!errors.Is(err, ErrStateConflict) {
		s.logger.Error("knowledge_mark_failed_error", "document_id", documentID, "error", err)
	}
	return cause
}

func (s *Service) List(ctx context.Context, userID uint64) ([]Document, error) {
	return s.repository.List(ctx, userID)
}

func (s *Service) Delete(ctx context.Context, userID uint64, documentID string) error {
	document, err := s.repository.Get(ctx, userID, documentID)
	if err != nil {
		return err
	}
	if err := s.vectors.DeleteDocument(ctx, userID, documentID); err != nil {
		return fmt.Errorf("delete document vectors: %w", err)
	}
	if err := s.repository.Delete(ctx, userID, documentID); err != nil {
		return err
	}
	references, err := s.repository.CountByStoragePath(ctx, document.StoragePath)
	if err != nil {
		return fmt.Errorf("count stored document references: %w", err)
	}
	if references == 0 {
		if err := s.storage.Delete(ctx, document.StoragePath); err != nil {
			s.logger.Error("knowledge_file_cleanup_failed", "document_id", documentID, "error", err)
			return err
		}
	}
	return nil
}

func ownedIdentifier(prefix string, userID uint64, baseID string) string {
	digest := sha256.New()
	digest.Write([]byte(strconv.FormatUint(userID, 10)))
	digest.Write([]byte{0})
	digest.Write([]byte(baseID))
	return prefix + "_" + hex.EncodeToString(digest.Sum(nil))[:24]
}
