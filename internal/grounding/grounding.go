// Package grounding defines the small contract between conversation and RAG.
package grounding

import (
	"context"
	"errors"

	"ai_go/internal/llm"
)

var ErrInputTooLarge = errors.New("grounded model input exceeds the token budget")

type Source struct {
	ID         string  `json:"id"`
	DocumentID string  `json:"document_id"`
	ChunkID    string  `json:"chunk_id"`
	Filename   string  `json:"filename"`
	Heading    string  `json:"heading,omitempty"`
	Snippet    string  `json:"snippet"`
	Score      float64 `json:"score,omitempty"`
	Adjacent   bool    `json:"adjacent"`
	Ordinal    int     `json:"ordinal"`
	Content    string  `json:"-"`
}

// Result contains model-only messages plus the actual input cost reserved for
// them. Conversation memory continues to use the original user question.
type Result struct {
	SystemMessage  llm.Message
	UserMessage    llm.Message
	Sources        []Source
	ReservedTokens int
}

type Grounder interface {
	Ground(ctx context.Context, userID uint64, question string) (Result, error)
}
