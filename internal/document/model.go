// Package document loads local source files and converts their normalized text
// into deterministic chunks. It deliberately has no embedding or vector-store
// dependencies.
package document

// Format describes the normalized source format seen by the chunker.
type Format string

const (
	FormatText     Format = "text"
	FormatMarkdown Format = "markdown"
)

// Document is the deterministic output of a format-specific Extractor.
type Document struct {
	ID          string
	Source      string
	Filename    string
	Format      Format
	Content     string
	ContentHash string
	RuneCount   int
}

// Chunk is a traceable slice of normalized document content. StartRune is
// inclusive and EndRune is exclusive.
type Chunk struct {
	ID                  string
	DocumentID          string
	Ordinal             int
	Content             string
	ContentHash         string
	DocumentContentHash string
	Source              string
	Filename            string
	Heading             string
	StartRune           int
	EndRune             int
	ChunkVersion        string
	ChunkSize           int
	Overlap             int
}

// ProcessResult is the unified stage-5 output consumed by the later embedding
// pipeline.
type ProcessResult struct {
	Document Document
	Chunks   []Chunk
}
