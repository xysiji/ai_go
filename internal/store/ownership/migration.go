// Package ownership performs the one-time backfill from the original
// single-user schema to explicit user-owned records.
package ownership

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"
)

var ErrLegacyOwnerRequired = errors.New("legacy records require AUTH_BOOTSTRAP_USERNAME and AUTH_BOOTSTRAP_PASSWORD")

const reindexMessage = "ownership migration completed; re-upload this document to rebuild user-scoped vectors"

type Result struct {
	Sessions  int64
	Documents int64
}

func Backfill(ctx context.Context, db *gorm.DB, legacyOwnerID uint64) (Result, error) {
	if db == nil {
		return Result{}, fmt.Errorf("MySQL GORM database is required")
	}
	sessions, err := orphanCount(ctx, db, "sessions")
	if err != nil {
		return Result{}, err
	}
	documents, err := orphanCount(ctx, db, "knowledge_documents")
	if err != nil {
		return Result{}, err
	}
	result := Result{Sessions: sessions, Documents: documents}
	if sessions+documents == 0 {
		return result, nil
	}
	if legacyOwnerID == 0 {
		return Result{}, fmt.Errorf("%w: sessions=%d documents=%d", ErrLegacyOwnerRequired, sessions, documents)
	}
	if sessions > 0 {
		update := db.WithContext(ctx).Table("sessions").
			Where("user_id IS NULL OR user_id = 0").
			Update("user_id", legacyOwnerID)
		if update.Error != nil {
			return Result{}, fmt.Errorf("backfill session owners: %w", update.Error)
		}
	}
	if documents > 0 {
		update := db.WithContext(ctx).Table("knowledge_documents").
			Where("user_id IS NULL OR user_id = 0").
			Updates(map[string]any{
				"user_id":       legacyOwnerID,
				"status":        "failed",
				"chunk_count":   0,
				"error_message": reindexMessage,
			})
		if update.Error != nil {
			return Result{}, fmt.Errorf("backfill document owners: %w", update.Error)
		}
	}
	return result, nil
}

func orphanCount(ctx context.Context, db *gorm.DB, table string) (int64, error) {
	if !db.Migrator().HasTable(table) || !db.Migrator().HasColumn(table, "user_id") {
		return 0, nil
	}
	var count int64
	if err := db.WithContext(ctx).Table(table).Where("user_id IS NULL OR user_id = 0").Count(&count).Error; err != nil {
		return 0, fmt.Errorf("count ownerless %s records: %w", table, err)
	}
	return count, nil
}
