// Package rag retrieves document chunks and builds grounded model prompts.
package rag

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"ai_go/internal/embedding"
	"ai_go/internal/grounding"
	"ai_go/internal/vectorstore"
)

var (
	ErrInvalidConfig   = errors.New("invalid RAG configuration")
	ErrQuestionMissing = errors.New("RAG question is required")
	ErrPromptTooLarge  = errors.New("RAG prompt exceeds the model input budget")
)

type RetrieverConfig struct {
	CandidateK     int
	TopK           int
	MinSimilarity  float64
	NeighborWindow int
	MaxSources     int
}

type Retriever struct {
	embedder embedding.Embedder
	store    vectorstore.Searcher
	config   RetrieverConfig
}

func NewRetriever(embedder embedding.Embedder, store vectorstore.Searcher, config RetrieverConfig) (*Retriever, error) {
	if embedder == nil || store == nil || config.TopK <= 0 || config.CandidateK < config.TopK ||
		config.MinSimilarity < -1 || config.MinSimilarity > 1 || config.NeighborWindow < 0 ||
		config.MaxSources < config.TopK {
		return nil, ErrInvalidConfig
	}
	return &Retriever{embedder: embedder, store: store, config: config}, nil
}

func (r *Retriever) Retrieve(ctx context.Context, userID uint64, question string) ([]grounding.Source, error) {
	if userID == 0 {
		return nil, ErrQuestionMissing
	}
	question = strings.TrimSpace(question)
	if question == "" {
		return nil, ErrQuestionMissing
	}
	queryVector, err := r.embedder.EmbedQuery(ctx, question)
	if err != nil {
		return nil, fmt.Errorf("embed RAG query: %w", err)
	}
	results, err := r.store.Search(ctx, userID, queryVector, r.config.CandidateK)
	if err != nil {
		return nil, fmt.Errorf("search RAG vectors: %w", err)
	}

	selected := make([]candidate, 0, r.config.MaxSources)
	seen := make(map[string]struct{}, r.config.MaxSources)
	for _, result := range results {
		if result.Metadata.UserID != userID || math.IsNaN(result.Score) || math.IsInf(result.Score, 0) || result.Score < r.config.MinSimilarity {
			continue
		}
		if _, duplicate := seen[result.Metadata.ChunkID]; duplicate {
			continue
		}
		selected = append(selected, candidate{metadata: result.Metadata, score: result.Score})
		seen[result.Metadata.ChunkID] = struct{}{}
		if len(selected) == r.config.TopK {
			break
		}
	}
	if len(selected) == 0 {
		return []grounding.Source{}, nil
	}

	if r.config.NeighborWindow > 0 && len(selected) < r.config.MaxSources {
		neighbors, err := r.adjacentCandidates(ctx, userID, selected, seen)
		if err != nil {
			return nil, err
		}
		for _, neighbor := range neighbors {
			if len(selected) == r.config.MaxSources {
				break
			}
			selected = append(selected, neighbor)
		}
	}

	sources := make([]grounding.Source, 0, len(selected))
	for index, value := range selected {
		sources = append(sources, grounding.Source{
			ID: fmt.Sprintf("KB-%d", index+1), DocumentID: value.metadata.DocumentID,
			ChunkID: value.metadata.ChunkID, Filename: value.metadata.Filename,
			Heading: value.metadata.Heading, Snippet: snippet(value.metadata.Content, 240),
			Score: value.score, Adjacent: value.adjacent, Ordinal: value.metadata.Ordinal,
			Content: value.metadata.Content,
		})
	}
	return sources, nil
}

type candidate struct {
	metadata vectorstore.ChunkMetadata
	score    float64
	adjacent bool
}

func (r *Retriever) adjacentCandidates(
	ctx context.Context,
	userID uint64,
	primaries []candidate,
	seen map[string]struct{},
) ([]candidate, error) {
	byDocument := make(map[string][]vectorstore.ChunkMetadata)
	neighbors := make([]candidate, 0)
	for _, primary := range primaries {
		chunks, found := byDocument[primary.metadata.DocumentID]
		if !found {
			var err error
			chunks, err = r.store.ListDocumentChunks(ctx, userID, primary.metadata.DocumentID)
			if err != nil {
				return nil, fmt.Errorf("load adjacent RAG chunks: %w", err)
			}
			byDocument[primary.metadata.DocumentID] = chunks
		}
		for offset := -r.config.NeighborWindow; offset <= r.config.NeighborWindow; offset++ {
			if offset == 0 {
				continue
			}
			ordinal := primary.metadata.Ordinal + offset
			for _, chunk := range chunks {
				if chunk.UserID != userID || chunk.Ordinal != ordinal {
					continue
				}
				if _, exists := seen[chunk.ChunkID]; exists {
					break
				}
				seen[chunk.ChunkID] = struct{}{}
				neighbors = append(neighbors, candidate{metadata: chunk, adjacent: true})
				break
			}
		}
	}
	return neighbors, nil
}

func snippet(content string, limit int) string {
	content = strings.Join(strings.Fields(content), " ")
	if utf8.RuneCountInString(content) <= limit {
		return content
	}
	runes := []rune(content)
	return string(runes[:limit]) + "…"
}
