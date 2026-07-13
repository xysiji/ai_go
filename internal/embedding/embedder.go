// Package embedding defines the model-independent boundary between text and
// vectors. Application code must not depend on a concrete embedding SDK.
package embedding

import (
	"context"
	"errors"
)

var (
	ErrInvalidConfig = errors.New("invalid embedding configuration")
	ErrEmptyText     = errors.New("text to embed must not be empty")
)

// Embedder converts documents and queries into vectors in the same vector
// space. Implementations must always return Dimension() values per vector.
type Embedder interface {
	EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error)
	EmbedQuery(ctx context.Context, text string) ([]float32, error)
	Dimension() int
	ModelName() string
}
