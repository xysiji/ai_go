package document

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"unicode/utf8"
)

func TestProcessorRunsGoldenDocumentThroughUnifiedPipeline(t *testing.T) {
	root, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatalf("resolve testdata: %v", err)
	}
	loader := newTestLoader(t, root, 64*1024)
	chunker := newTestChunker(t, ChunkerConfig{Size: 320, Overlap: 60, MinSize: 80, Version: "v1"})
	processor, err := NewProcessor(loader, chunker)
	if err != nil {
		t.Fatalf("NewProcessor() error = %v", err)
	}

	first, err := processor.Process(context.Background(), "standard_project.md")
	if err != nil {
		t.Fatalf("Process() error = %v", err)
	}
	second, err := processor.Process(context.Background(), "standard_project.md")
	if err != nil {
		t.Fatalf("second Process() error = %v", err)
	}
	if len(first.Chunks) < 4 {
		t.Fatalf("Process() returned only %d chunks", len(first.Chunks))
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("unified processing output is not deterministic")
	}
	runes := []rune(first.Document.Content)
	foundRabbitMQ := false
	for _, chunk := range first.Chunks {
		if chunk.EndRune-chunk.StartRune > 320 || utf8.RuneCountInString(chunk.Content) > 320 {
			t.Fatalf("chunk %d exceeds configured size", chunk.Ordinal)
		}
		if chunk.Content != string(runes[chunk.StartRune:chunk.EndRune]) {
			t.Fatalf("chunk %d cannot be traced to normalized source", chunk.Ordinal)
		}
		if chunk.Heading == "ai_go 项目标准测试文档 > 为什么不使用 RabbitMQ" {
			foundRabbitMQ = true
		}
	}
	if !foundRabbitMQ {
		t.Fatal("golden document did not produce the expected RabbitMQ section heading")
	}
}

func TestProcessorValidatesDependenciesAndPropagatesErrors(t *testing.T) {
	chunker := newTestChunker(t, ChunkerConfig{Size: 10, Overlap: 1, MinSize: 1, Version: "v1"})
	if _, err := NewProcessor(nil, chunker); !errors.Is(err, ErrLoaderRequired) {
		t.Fatalf("NewProcessor(nil, chunker) error = %v", err)
	}
	loader := staticLoader{err: ErrEmptyContent}
	if _, err := NewProcessor(loader, nil); !errors.Is(err, ErrChunkerRequired) {
		t.Fatalf("NewProcessor(loader, nil) error = %v", err)
	}
	processor, err := NewProcessor(loader, chunker)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := processor.Process(context.Background(), "empty.txt"); !errors.Is(err, ErrEmptyContent) {
		t.Fatalf("Process() error = %v, want ErrEmptyContent", err)
	}
}

type staticLoader struct {
	document Document
	err      error
}

func (s staticLoader) Load(context.Context, string) (Document, error) {
	return s.document, s.err
}
