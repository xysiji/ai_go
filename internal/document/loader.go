package document

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

var (
	ErrInvalidLoaderConfig = errors.New("invalid document loader config")
	ErrUnsafePath          = errors.New("document path escapes the configured root")
	ErrFileTooLarge        = errors.New("document exceeds the maximum file size")
	ErrNotRegularFile      = errors.New("document path is not a regular file")
)

type FileLoaderConfig struct {
	Root         string
	MaxFileBytes int64
}

// Loader is the format-independent document entry point.
type Loader interface {
	Load(ctx context.Context, relativePath string) (Document, error)
}

// FileLoader reads only files contained by a fixed local root.
type FileLoader struct {
	root         string
	maxFileBytes int64
	registry     *ExtractorRegistry
}

func NewFileLoader(config FileLoaderConfig, registry *ExtractorRegistry) (*FileLoader, error) {
	if strings.TrimSpace(config.Root) == "" || config.MaxFileBytes <= 0 || registry == nil {
		return nil, ErrInvalidLoaderConfig
	}
	root, err := filepath.Abs(config.Root)
	if err != nil {
		return nil, fmt.Errorf("resolve document root: %w", err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("resolve document root symlinks: %w", err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("stat document root: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%w: root is not a directory", ErrInvalidLoaderConfig)
	}
	return &FileLoader{
		root:         root,
		maxFileBytes: config.MaxFileBytes,
		registry:     registry,
	}, nil
}

func (l *FileLoader) Load(ctx context.Context, relativePath string) (Document, error) {
	if err := ctx.Err(); err != nil {
		return Document{}, err
	}
	cleanPath, resolvedPath, err := l.resolve(relativePath)
	if err != nil {
		return Document{}, err
	}
	extractor, err := l.registry.Lookup(cleanPath)
	if err != nil {
		return Document{}, err
	}
	file, err := os.Open(resolvedPath)
	if err != nil {
		return Document{}, fmt.Errorf("open document: %w", err)
	}
	defer file.Close()

	info, err := file.Stat()
	if err != nil {
		return Document{}, fmt.Errorf("stat document: %w", err)
	}
	if !info.Mode().IsRegular() {
		return Document{}, ErrNotRegularFile
	}
	if info.Size() > l.maxFileBytes {
		return Document{}, fmt.Errorf("%w: %d > %d", ErrFileTooLarge, info.Size(), l.maxFileBytes)
	}
	data, err := io.ReadAll(io.LimitReader(file, l.maxFileBytes+1))
	if err != nil {
		return Document{}, fmt.Errorf("read document: %w", err)
	}
	if int64(len(data)) > l.maxFileBytes {
		return Document{}, fmt.Errorf("%w: content changed while reading", ErrFileTooLarge)
	}
	if err := ctx.Err(); err != nil {
		return Document{}, err
	}

	source := filepath.ToSlash(cleanPath)
	extracted, err := extractor.Extract(ctx, ExtractRequest{
		Source:   source,
		Filename: filepath.Base(cleanPath),
		Data:     data,
	})
	if err != nil {
		return Document{}, fmt.Errorf("extract document %q: %w", source, err)
	}
	contentHash := hashText(extracted.Content)
	return Document{
		ID:          stableIdentifier("doc", source, contentHash),
		Source:      source,
		Filename:    filepath.Base(cleanPath),
		Format:      extracted.Format,
		Content:     extracted.Content,
		ContentHash: contentHash,
		RuneCount:   utf8.RuneCountInString(extracted.Content),
	}, nil
}

func (l *FileLoader) resolve(relativePath string) (string, string, error) {
	relativePath = strings.TrimSpace(relativePath)
	if relativePath == "" || filepath.IsAbs(relativePath) {
		return "", "", ErrUnsafePath
	}
	cleanPath := filepath.Clean(relativePath)
	if cleanPath == "." || cleanPath == ".." || strings.HasPrefix(cleanPath, ".."+string(filepath.Separator)) {
		return "", "", ErrUnsafePath
	}
	candidate := filepath.Join(l.root, cleanPath)
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", "", fmt.Errorf("resolve document path: %w", err)
	}
	relativeToRoot, err := filepath.Rel(l.root, resolved)
	if err != nil || relativeToRoot == ".." || strings.HasPrefix(relativeToRoot, ".."+string(filepath.Separator)) {
		return "", "", ErrUnsafePath
	}
	return cleanPath, resolved, nil
}

func hashText(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func stableIdentifier(prefix string, parts ...string) string {
	digest := sha256.New()
	for _, part := range parts {
		digest.Write([]byte(part))
		digest.Write([]byte{0})
	}
	return prefix + "_" + hex.EncodeToString(digest.Sum(nil))[:24]
}
