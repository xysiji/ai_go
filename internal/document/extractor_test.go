package document

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestDefaultExtractorRegistry(t *testing.T) {
	registry, err := NewDefaultExtractorRegistry()
	if err != nil {
		t.Fatalf("NewDefaultExtractorRegistry() error = %v", err)
	}
	if got, want := registry.Extensions(), []string{".md", ".txt"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Extensions() = %v, want %v", got, want)
	}
	if _, err := registry.Lookup("NOTES.MD"); err != nil {
		t.Fatalf("Lookup() error = %v", err)
	}
	if _, err := registry.Lookup("report.pdf"); !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("Lookup() error = %v, want ErrUnsupportedFormat", err)
	}
}

func TestExtractorRegistrySupportsFutureAdapter(t *testing.T) {
	registry := NewExtractorRegistry()
	adapter := staticExtractor{result: ExtractedContent{Format: FormatText, Content: "converted docx"}}
	if err := registry.Register("DOCX", adapter); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	extractor, err := registry.Lookup("resume.DoCx")
	if err != nil {
		t.Fatalf("Lookup() error = %v", err)
	}
	result, err := extractor.Extract(context.Background(), ExtractRequest{})
	if err != nil || result.Content != "converted docx" {
		t.Fatalf("Extract() = %+v, %v", result, err)
	}
	if err := registry.Register(".docx", adapter); !errors.Is(err, ErrDuplicateFormat) {
		t.Fatalf("duplicate Register() error = %v", err)
	}
	if err := registry.Register(".pdf", nil); !errors.Is(err, ErrExtractorRequired) {
		t.Fatalf("nil Register() error = %v", err)
	}
}

func TestUTF8ExtractorsNormalizeWithoutDamagingMarkdownCode(t *testing.T) {
	textExtractor := NewTextExtractor()
	text, err := textExtractor.Extract(context.Background(), ExtractRequest{
		Data: []byte("\xef\xbb\xbf第一行  \r\n\r\n\r\n第二\x00行\r末行\t  "),
	})
	if err != nil {
		t.Fatalf("text Extract() error = %v", err)
	}
	if want := "第一行\n\n第二行\n末行"; text.Content != want {
		t.Fatalf("text Content = %q, want %q", text.Content, want)
	}

	markdownExtractor := NewMarkdownExtractor()
	markdown, err := markdownExtractor.Extract(context.Background(), ExtractRequest{
		Data: []byte("# Title  \r\n\r\n```go\r\nvalue := 1  \r\n\r\n```\r\n"),
	})
	if err != nil {
		t.Fatalf("markdown Extract() error = %v", err)
	}
	if want := "# Title\n\n```go\nvalue := 1  \n\n```"; markdown.Content != want {
		t.Fatalf("markdown Content = %q, want %q", markdown.Content, want)
	}
}

func TestUTF8ExtractorRejectsInvalidEmptyAndCancelledInput(t *testing.T) {
	extractor := NewTextExtractor()
	if _, err := extractor.Extract(context.Background(), ExtractRequest{Data: []byte{0xff}}); !errors.Is(err, ErrInvalidUTF8) {
		t.Fatalf("invalid UTF-8 error = %v", err)
	}
	if _, err := extractor.Extract(context.Background(), ExtractRequest{Data: []byte(" \r\n\t")}); !errors.Is(err, ErrEmptyContent) {
		t.Fatalf("empty content error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := extractor.Extract(ctx, ExtractRequest{Data: []byte("content")}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled error = %v", err)
	}
}

type staticExtractor struct {
	result ExtractedContent
	err    error
}

func (s staticExtractor) Extract(context.Context, ExtractRequest) (ExtractedContent, error) {
	return s.result, s.err
}
