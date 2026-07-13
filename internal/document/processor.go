package document

import (
	"context"
	"errors"
	"fmt"
)

var (
	ErrLoaderRequired  = errors.New("document loader is required")
	ErrChunkerRequired = errors.New("document chunker is required")
)

// Processor is the single entry point for every supported source format.
// Later ingestion code can pass its output directly to an Embedder.
type Processor struct {
	loader  Loader
	chunker Chunker
}

func NewProcessor(loader Loader, chunker Chunker) (*Processor, error) {
	if loader == nil {
		return nil, ErrLoaderRequired
	}
	if chunker == nil {
		return nil, ErrChunkerRequired
	}
	return &Processor{loader: loader, chunker: chunker}, nil
}

func (p *Processor) Process(ctx context.Context, relativePath string) (ProcessResult, error) {
	document, err := p.loader.Load(ctx, relativePath)
	if err != nil {
		return ProcessResult{}, fmt.Errorf("load document: %w", err)
	}
	chunks, err := p.chunker.Chunk(document)
	if err != nil {
		return ProcessResult{}, fmt.Errorf("chunk document: %w", err)
	}
	return ProcessResult{Document: document, Chunks: chunks}, nil
}
