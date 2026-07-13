package document

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFileLoaderLoadsNormalizedDocumentWithStableIdentity(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "nested", "NOTES.MD"), []byte("\xef\xbb\xbf# 标题\r\n\r\n正文\r\n"))
	loader := newTestLoader(t, root, 1024)

	first, err := loader.Load(context.Background(), filepath.Join("nested", "NOTES.MD"))
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	second, err := loader.Load(context.Background(), filepath.Join("nested", "NOTES.MD"))
	if err != nil {
		t.Fatalf("second Load() error = %v", err)
	}
	if first.ID != second.ID || first.ContentHash != second.ContentHash {
		t.Fatalf("document identity is not stable: %+v / %+v", first, second)
	}
	if first.Source != "nested/NOTES.MD" || first.Filename != "NOTES.MD" {
		t.Fatalf("source metadata = %q/%q", first.Source, first.Filename)
	}
	if first.Format != FormatMarkdown || first.Content != "# 标题\n\n正文" || first.RuneCount != 8 {
		t.Fatalf("loaded document = %+v", first)
	}
	writeTestFile(t, filepath.Join(root, "copy.md"), []byte("# 标题\r\n\r\n正文\r\n"))
	copyDocument, err := loader.Load(context.Background(), "copy.md")
	if err != nil {
		t.Fatalf("copy Load() error = %v", err)
	}
	if copyDocument.ContentHash != first.ContentHash || copyDocument.ID == first.ID {
		t.Fatal("duplicate policy must keep content hashes equal but source identities distinct")
	}

	writeTestFile(t, filepath.Join(root, "nested", "NOTES.MD"), []byte("# 标题\n\n修改后的正文"))
	changed, err := loader.Load(context.Background(), filepath.Join("nested", "NOTES.MD"))
	if err != nil {
		t.Fatalf("changed Load() error = %v", err)
	}
	if changed.ID == first.ID || changed.ContentHash == first.ContentHash {
		t.Fatal("document identity did not change with normalized content")
	}
}

func TestFileLoaderRejectsUnsafeAndInvalidFiles(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeTestFile(t, filepath.Join(root, "large.txt"), []byte("12345"))
	writeTestFile(t, filepath.Join(root, "invalid.txt"), []byte{0xff})
	writeTestFile(t, filepath.Join(root, "empty.txt"), nil)
	writeTestFile(t, filepath.Join(root, "unsupported.pdf"), []byte("pdf"))
	if err := os.Mkdir(filepath.Join(root, "folder.md"), 0o755); err != nil {
		t.Fatalf("mkdir folder.md: %v", err)
	}
	loader := newTestLoader(t, root, 4)

	tests := []struct {
		name string
		path string
		want error
	}{
		{name: "parent traversal", path: filepath.Join("..", "outside.txt"), want: ErrUnsafePath},
		{name: "absolute", path: filepath.Join(outside, "outside.txt"), want: ErrUnsafePath},
		{name: "too large", path: "large.txt", want: ErrFileTooLarge},
		{name: "invalid UTF-8", path: "invalid.txt", want: ErrInvalidUTF8},
		{name: "empty", path: "empty.txt", want: ErrEmptyContent},
		{name: "unsupported", path: "unsupported.pdf", want: ErrUnsupportedFormat},
		{name: "directory", path: "folder.md", want: ErrNotRegularFile},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := loader.Load(context.Background(), test.path)
			if !errors.Is(err, test.want) {
				t.Fatalf("Load(%q) error = %v, want %v", test.path, err, test.want)
			}
		})
	}
}

func TestFileLoaderRejectsSymlinkEscapingRoot(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.txt")
	writeTestFile(t, outside, []byte("outside"))
	link := filepath.Join(root, "link.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("creating symlinks is unavailable: %v", err)
	}
	loader := newTestLoader(t, root, 1024)
	if _, err := loader.Load(context.Background(), "link.txt"); !errors.Is(err, ErrUnsafePath) {
		t.Fatalf("Load() error = %v, want ErrUnsafePath", err)
	}
}

func TestFileLoaderHonorsCancellationAndConfigValidation(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "notes.txt"), []byte("notes"))
	loader := newTestLoader(t, root, 1024)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := loader.Load(ctx, "notes.txt"); !errors.Is(err, context.Canceled) {
		t.Fatalf("Load() error = %v, want context.Canceled", err)
	}
	registry, err := NewDefaultExtractorRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewFileLoader(FileLoaderConfig{Root: root, MaxFileBytes: 0}, registry); !errors.Is(err, ErrInvalidLoaderConfig) {
		t.Fatalf("NewFileLoader() error = %v", err)
	}
	if _, err := NewFileLoader(FileLoaderConfig{Root: filepath.Join(root, "missing"), MaxFileBytes: 1}, registry); err == nil {
		t.Fatal("NewFileLoader() accepted a missing root")
	}
}

func newTestLoader(t *testing.T, root string, maxBytes int64) *FileLoader {
	t.Helper()
	registry, err := NewDefaultExtractorRegistry()
	if err != nil {
		t.Fatalf("NewDefaultExtractorRegistry(): %v", err)
	}
	loader, err := NewFileLoader(FileLoaderConfig{Root: root, MaxFileBytes: maxBytes}, registry)
	if err != nil {
		t.Fatalf("NewFileLoader(): %v", err)
	}
	return loader
}

func writeTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir test file parent: %v", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write test file: %v", err)
	}
}
