package document

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

var (
	ErrUnsupportedFormat = errors.New("unsupported document format")
	ErrDuplicateFormat   = errors.New("document format is already registered")
	ErrExtractorRequired = errors.New("document extractor is required")
)

// ExtractRequest contains raw bytes read by the safe file loader.
type ExtractRequest struct {
	Source   string
	Filename string
	Data     []byte
}

// ExtractedContent is format-specific output normalized for the chunker.
type ExtractedContent struct {
	Format  Format
	Content string
}

// Extractor isolates file-format parsing from cleaning and chunking. DOCX or
// PDF support can be added later by registering another implementation.
type Extractor interface {
	Extract(ctx context.Context, request ExtractRequest) (ExtractedContent, error)
}

// ExtractorRegistry maps file extensions to format-specific extractors.
type ExtractorRegistry struct {
	byExtension map[string]Extractor
}

func NewExtractorRegistry() *ExtractorRegistry {
	return &ExtractorRegistry{byExtension: make(map[string]Extractor)}
}

func NewDefaultExtractorRegistry() (*ExtractorRegistry, error) {
	registry := NewExtractorRegistry()
	if err := registry.Register(".txt", NewTextExtractor()); err != nil {
		return nil, err
	}
	if err := registry.Register(".md", NewMarkdownExtractor()); err != nil {
		return nil, err
	}
	return registry, nil
}

func (r *ExtractorRegistry) Register(extension string, extractor Extractor) error {
	if r == nil {
		return fmt.Errorf("extractor registry is required")
	}
	if extractor == nil {
		return ErrExtractorRequired
	}
	extension = normalizeExtension(extension)
	if extension == "" {
		return fmt.Errorf("document extension is required")
	}
	if _, exists := r.byExtension[extension]; exists {
		return fmt.Errorf("%w: %s", ErrDuplicateFormat, extension)
	}
	r.byExtension[extension] = extractor
	return nil
}

func (r *ExtractorRegistry) Lookup(filename string) (Extractor, error) {
	if r == nil {
		return nil, fmt.Errorf("extractor registry is required")
	}
	extension := normalizeExtension(filepath.Ext(filename))
	extractor, exists := r.byExtension[extension]
	if !exists {
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedFormat, extension)
	}
	return extractor, nil
}

func (r *ExtractorRegistry) Extensions() []string {
	if r == nil {
		return nil
	}
	extensions := make([]string, 0, len(r.byExtension))
	for extension := range r.byExtension {
		extensions = append(extensions, extension)
	}
	sort.Strings(extensions)
	return extensions
}

func normalizeExtension(extension string) string {
	extension = strings.ToLower(strings.TrimSpace(extension))
	if extension != "" && !strings.HasPrefix(extension, ".") {
		extension = "." + extension
	}
	return extension
}
