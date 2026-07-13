package knowledge

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestLocalFileStorageSaveDeduplicatesAndDeletes(t *testing.T) {
	storage, err := NewLocalFileStorage(t.TempDir(), 64)
	if err != nil {
		t.Fatalf("NewLocalFileStorage() error = %v", err)
	}
	first, err := storage.Save(context.Background(), "notes.MD", strings.NewReader("# Redis\ncache"))
	if err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if !first.Created || !strings.HasSuffix(first.RelativePath, ".md") {
		t.Fatalf("first saved file = %+v", first)
	}
	second, err := storage.Save(context.Background(), "copy.md", strings.NewReader("# Redis\ncache"))
	if err != nil {
		t.Fatalf("second Save() error = %v", err)
	}
	if second.Created || second.RelativePath != first.RelativePath {
		t.Fatalf("second saved file = %+v", second)
	}
	if err := storage.Delete(context.Background(), first.RelativePath); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	third, err := storage.Save(context.Background(), "notes.md", strings.NewReader("# Redis\ncache"))
	if err != nil || !third.Created {
		t.Fatalf("Save() after delete = %+v, %v", third, err)
	}
}

func TestLocalFileStorageRejectsBadUploads(t *testing.T) {
	storage, _ := NewLocalFileStorage(t.TempDir(), 4)
	if _, err := storage.Save(context.Background(), "image.png", strings.NewReader("abc")); !errors.Is(err, ErrUnsupportedFileType) {
		t.Fatalf("unsupported extension error = %v", err)
	}
	if _, err := storage.Save(context.Background(), "large.txt", strings.NewReader("12345")); !errors.Is(err, ErrUploadTooLarge) {
		t.Fatalf("large upload error = %v", err)
	}
	if err := storage.Delete(context.Background(), "../escape.md"); !errors.Is(err, ErrUnsafeFilename) {
		t.Fatalf("unsafe delete error = %v", err)
	}
}
