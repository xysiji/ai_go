// Package contextcache defines the bounded, rebuildable context cache contract.
package contextcache

import (
	"context"

	"ai_go/internal/llm"
)

type Snapshot struct {
	Version  uint64
	Messages []llm.Message
}

type Store interface {
	Load(ctx context.Context, sessionID uint64) (Snapshot, bool, error)
	Save(ctx context.Context, sessionID uint64, snapshot Snapshot) error
	Delete(ctx context.Context, sessionID uint64) error
}
