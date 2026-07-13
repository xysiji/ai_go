package knowledge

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
)

var (
	ErrUnsupportedFileType = errors.New("only .txt and .md documents are supported")
	ErrUploadTooLarge      = errors.New("uploaded document exceeds the maximum file size")
	ErrUnsafeFilename      = errors.New("invalid uploaded document filename")
)

type SavedFile struct {
	OriginalFilename string
	RelativePath     string
	RawContentHash   string
	Size             int64
	Created          bool
}

type FileStorage interface {
	Save(ctx context.Context, originalFilename string, reader io.Reader) (SavedFile, error)
	Delete(ctx context.Context, relativePath string) error
}

type LocalFileStorage struct {
	root     string
	maxBytes int64
}

func NewLocalFileStorage(root string, maxBytes int64) (*LocalFileStorage, error) {
	if strings.TrimSpace(root) == "" || maxBytes <= 0 {
		return nil, ErrInvalidDocument
	}
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve upload root: %w", err)
	}
	if err := os.MkdirAll(absoluteRoot, 0o750); err != nil {
		return nil, fmt.Errorf("create upload root: %w", err)
	}
	return &LocalFileStorage{root: absoluteRoot, maxBytes: maxBytes}, nil
}

func (s *LocalFileStorage) Save(ctx context.Context, originalFilename string, reader io.Reader) (SavedFile, error) {
	if reader == nil {
		return SavedFile{}, ErrInvalidDocument
	}
	filename, extension, err := safeUploadName(originalFilename)
	if err != nil {
		return SavedFile{}, err
	}
	temporary, err := os.CreateTemp(s.root, ".upload-*")
	if err != nil {
		return SavedFile{}, fmt.Errorf("create temporary upload: %w", err)
	}
	temporaryPath := temporary.Name()
	keepTemporary := false
	defer func() {
		_ = temporary.Close()
		if !keepTemporary {
			_ = os.Remove(temporaryPath)
		}
	}()

	hash := sha256.New()
	limited := io.LimitReader(&contextReader{ctx: ctx, reader: reader}, s.maxBytes+1)
	size, err := io.Copy(io.MultiWriter(temporary, hash), limited)
	if err != nil {
		return SavedFile{}, fmt.Errorf("store uploaded document: %w", err)
	}
	if size > s.maxBytes {
		return SavedFile{}, ErrUploadTooLarge
	}
	if err := temporary.Sync(); err != nil {
		return SavedFile{}, fmt.Errorf("sync uploaded document: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return SavedFile{}, fmt.Errorf("close uploaded document: %w", err)
	}

	rawHash := hex.EncodeToString(hash.Sum(nil))
	relativePath := rawHash + extension
	finalPath := filepath.Join(s.root, relativePath)
	if _, err := os.Stat(finalPath); err == nil {
		return SavedFile{
			OriginalFilename: filename, RelativePath: relativePath,
			RawContentHash: rawHash, Size: size, Created: false,
		}, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return SavedFile{}, fmt.Errorf("check existing upload: %w", err)
	}
	created := true
	if err := os.Rename(temporaryPath, finalPath); err != nil {
		if _, statErr := os.Stat(finalPath); statErr != nil {
			return SavedFile{}, fmt.Errorf("commit uploaded document: %w", err)
		}
		created = false
	} else {
		keepTemporary = true
	}
	return SavedFile{
		OriginalFilename: filename, RelativePath: relativePath,
		RawContentHash: rawHash, Size: size, Created: created,
	}, nil
}

func (s *LocalFileStorage) Delete(ctx context.Context, relativePath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(relativePath) == "" || filepath.IsAbs(relativePath) || filepath.Base(relativePath) != relativePath {
		return ErrUnsafeFilename
	}
	path := filepath.Join(s.root, relativePath)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete stored document: %w", err)
	}
	return nil
}

func safeUploadName(originalFilename string) (string, string, error) {
	filename := filepath.Base(strings.TrimSpace(originalFilename))
	if filename == "" || filename == "." || len([]byte(filename)) > 255 {
		return "", "", ErrUnsafeFilename
	}
	extension := strings.ToLower(filepath.Ext(filename))
	if extension != ".txt" && extension != ".md" {
		return "", "", ErrUnsupportedFileType
	}
	return filename, extension, nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}

var _ FileStorage = (*LocalFileStorage)(nil)
