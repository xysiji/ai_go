// Package mysqldocument stores knowledge-document metadata and ingestion state.
package mysqldocument

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"ai_go/internal/knowledge"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type documentModel struct {
	UserID             uint64    `gorm:"not null;index:idx_documents_user_updated,priority:1"`
	ID                 string    `gorm:"primaryKey;size:32"`
	OriginalFilename   string    `gorm:"size:255;not null"`
	StoragePath        string    `gorm:"size:512;not null"`
	Format             string    `gorm:"size:16;not null"`
	ContentHash        string    `gorm:"type:char(64);not null;index"`
	Status             string    `gorm:"size:16;not null;index"`
	ErrorMessage       string    `gorm:"type:text;not null"`
	ChunkCount         int       `gorm:"not null;default:0"`
	ChunkVersion       string    `gorm:"size:32;not null"`
	ChunkSize          int       `gorm:"not null"`
	ChunkOverlap       int       `gorm:"not null"`
	EmbeddingModel     string    `gorm:"size:128;not null"`
	EmbeddingDimension int       `gorm:"not null"`
	VectorIndexVersion string    `gorm:"size:32;not null"`
	CreatedAt          time.Time `gorm:"type:datetime(6);not null"`
	UpdatedAt          time.Time `gorm:"type:datetime(6);not null;index;index:idx_documents_user_updated,priority:2"`
}

func (documentModel) TableName() string { return "knowledge_documents" }

type Repository struct{ db *gorm.DB }

func New(db *gorm.DB) (*Repository, error) {
	if db == nil {
		return nil, fmt.Errorf("MySQL GORM database is required")
	}
	return &Repository{db: db}, nil
}

func (r *Repository) UpsertProcessing(ctx context.Context, document knowledge.Document) (knowledge.Document, error) {
	if err := validateProcessingDocument(document); err != nil {
		return knowledge.Document{}, err
	}
	model := mapToModel(document)
	model.Status = string(knowledge.StatusProcessing)
	model.ErrorMessage = ""
	model.ChunkCount = 0
	err := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"original_filename", "storage_path", "format", "content_hash", "status",
			"error_message", "chunk_count", "chunk_version", "chunk_size", "chunk_overlap",
			"embedding_model", "embedding_dimension", "vector_index_version", "updated_at",
		}),
	}).Create(&model).Error
	if err != nil {
		return knowledge.Document{}, fmt.Errorf("upsert processing document: %w", err)
	}
	return r.Get(ctx, document.UserID, document.ID)
}

func (r *Repository) MarkReady(ctx context.Context, userID uint64, documentID string, chunkCount int) error {
	if strings.TrimSpace(documentID) == "" || chunkCount <= 0 {
		return knowledge.ErrInvalidDocument
	}
	return r.updateProcessing(ctx, userID, documentID, map[string]any{
		"status":        knowledge.StatusReady,
		"chunk_count":   chunkCount,
		"error_message": "",
	})
}

func (r *Repository) MarkFailed(ctx context.Context, userID uint64, documentID, errorMessage string) error {
	if strings.TrimSpace(documentID) == "" {
		return knowledge.ErrInvalidDocument
	}
	errorMessage = strings.TrimSpace(errorMessage)
	if len(errorMessage) > 2000 {
		errorMessage = errorMessage[:2000]
	}
	return r.updateProcessing(ctx, userID, documentID, map[string]any{
		"status":        knowledge.StatusFailed,
		"chunk_count":   0,
		"error_message": errorMessage,
	})
}

func (r *Repository) updateProcessing(ctx context.Context, userID uint64, documentID string, values map[string]any) error {
	values["updated_at"] = time.Now().UTC()
	result := r.db.WithContext(ctx).Model(&documentModel{}).
		Where("id = ? AND user_id = ? AND status = ?", documentID, userID, knowledge.StatusProcessing).
		Updates(values)
	if result.Error != nil {
		return fmt.Errorf("update knowledge document state: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		var count int64
		if err := r.db.WithContext(ctx).Model(&documentModel{}).Where("id = ? AND user_id = ?", documentID, userID).Count(&count).Error; err != nil {
			return fmt.Errorf("check knowledge document state: %w", err)
		}
		if count == 0 {
			return knowledge.ErrDocumentNotFound
		}
		return knowledge.ErrStateConflict
	}
	return nil
}

func (r *Repository) Get(ctx context.Context, userID uint64, documentID string) (knowledge.Document, error) {
	var model documentModel
	err := r.db.WithContext(ctx).First(&model, "id = ? AND user_id = ?", documentID, userID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return knowledge.Document{}, knowledge.ErrDocumentNotFound
	}
	if err != nil {
		return knowledge.Document{}, fmt.Errorf("get knowledge document: %w", err)
	}
	return mapDocument(model), nil
}

func (r *Repository) List(ctx context.Context, userID uint64) ([]knowledge.Document, error) {
	var models []documentModel
	if err := r.db.WithContext(ctx).Where("user_id = ?", userID).Order("updated_at DESC").Order("id ASC").Find(&models).Error; err != nil {
		return nil, fmt.Errorf("list knowledge documents: %w", err)
	}
	documents := make([]knowledge.Document, 0, len(models))
	for _, model := range models {
		documents = append(documents, mapDocument(model))
	}
	return documents, nil
}

func (r *Repository) Delete(ctx context.Context, userID uint64, documentID string) error {
	result := r.db.WithContext(ctx).Delete(&documentModel{}, "id = ? AND user_id = ?", documentID, userID)
	if result.Error != nil {
		return fmt.Errorf("delete knowledge document: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return knowledge.ErrDocumentNotFound
	}
	return nil
}

func (r *Repository) CountByStoragePath(ctx context.Context, storagePath string) (int64, error) {
	var count int64
	if err := r.db.WithContext(ctx).Model(&documentModel{}).Where("storage_path = ?", storagePath).Count(&count).Error; err != nil {
		return 0, fmt.Errorf("count documents by storage path: %w", err)
	}
	return count, nil
}

func validateProcessingDocument(document knowledge.Document) error {
	if document.UserID == 0 || strings.TrimSpace(document.ID) == "" || strings.TrimSpace(document.OriginalFilename) == "" ||
		strings.TrimSpace(document.StoragePath) == "" || strings.TrimSpace(document.Format) == "" ||
		strings.TrimSpace(document.ContentHash) == "" || strings.TrimSpace(document.ChunkVersion) == "" ||
		document.ChunkSize <= 0 || document.ChunkOverlap < 0 || document.ChunkOverlap >= document.ChunkSize ||
		strings.TrimSpace(document.EmbeddingModel) == "" || document.EmbeddingDimension <= 0 ||
		strings.TrimSpace(document.VectorIndexVersion) == "" {
		return knowledge.ErrInvalidDocument
	}
	return nil
}

func mapToModel(document knowledge.Document) documentModel {
	return documentModel{
		UserID: document.UserID, ID: document.ID, OriginalFilename: document.OriginalFilename, StoragePath: document.StoragePath,
		Format: document.Format, ContentHash: document.ContentHash, Status: string(document.Status),
		ErrorMessage: document.ErrorMessage, ChunkCount: document.ChunkCount,
		ChunkVersion: document.ChunkVersion, ChunkSize: document.ChunkSize, ChunkOverlap: document.ChunkOverlap,
		EmbeddingModel: document.EmbeddingModel, EmbeddingDimension: document.EmbeddingDimension,
		VectorIndexVersion: document.VectorIndexVersion,
	}
}

func mapDocument(model documentModel) knowledge.Document {
	return knowledge.Document{
		UserID: model.UserID, ID: model.ID, OriginalFilename: model.OriginalFilename, StoragePath: model.StoragePath,
		Format: model.Format, ContentHash: model.ContentHash, Status: knowledge.DocumentStatus(model.Status),
		ErrorMessage: model.ErrorMessage, ChunkCount: model.ChunkCount,
		ChunkVersion: model.ChunkVersion, ChunkSize: model.ChunkSize, ChunkOverlap: model.ChunkOverlap,
		EmbeddingModel: model.EmbeddingModel, EmbeddingDimension: model.EmbeddingDimension,
		VectorIndexVersion: model.VectorIndexVersion, CreatedAt: model.CreatedAt, UpdatedAt: model.UpdatedAt,
	}
}

var _ knowledge.Repository = (*Repository)(nil)
