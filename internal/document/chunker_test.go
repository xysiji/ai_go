package document

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSemanticChunkerHardCutsLongChineseWithOverlap(t *testing.T) {
	content := strings.Repeat("中", 3000)
	document := normalizedTestDocument(FormatText, "long.txt", content)
	chunker := newTestChunker(t, ChunkerConfig{Size: 200, Overlap: 30, MinSize: 40, Version: "v1"})
	chunks, err := chunker.Chunk(document)
	if err != nil {
		t.Fatalf("Chunk() error = %v", err)
	}
	if len(chunks) < 2 {
		t.Fatalf("Chunk() returned %d chunks", len(chunks))
	}
	for index, chunk := range chunks {
		if utf8.RuneCountInString(chunk.Content) > 200 {
			t.Fatalf("chunk %d exceeds size: %d", index, utf8.RuneCountInString(chunk.Content))
		}
		if !utf8.ValidString(chunk.Content) || chunk.Content != string([]rune(content)[chunk.StartRune:chunk.EndRune]) {
			t.Fatalf("chunk %d is not a traceable UTF-8 source slice", index)
		}
		if index > 0 {
			overlap := chunks[index-1].EndRune - chunk.StartRune
			if overlap != 30 {
				t.Fatalf("chunk %d overlap = %d, want 30", index, overlap)
			}
		}
	}
}

func TestSemanticChunkerUsesHeadingHierarchy(t *testing.T) {
	content := "# 项目\n\n总览。\n\n## 缓存\n\n" + strings.Repeat("Redis 保存近期上下文。", 12)
	document := normalizedTestDocument(FormatMarkdown, "design.md", content)
	chunker := newTestChunker(t, ChunkerConfig{Size: 90, Overlap: 15, MinSize: 20, Version: "v1"})
	chunks, err := chunker.Chunk(document)
	if err != nil {
		t.Fatalf("Chunk() error = %v", err)
	}
	found := false
	for _, chunk := range chunks {
		if strings.Contains(chunk.Content, "Redis") {
			found = true
			if chunk.Heading != "项目 > 缓存" {
				t.Fatalf("Redis chunk heading = %q", chunk.Heading)
			}
		}
	}
	if !found {
		t.Fatal("did not find a chunk containing Redis content")
	}
}

func TestSemanticChunkerKeepsReasonablySizedCodeFenceWhole(t *testing.T) {
	prefix := "# Code\n\n" + strings.Repeat("intro text. ", 12) + "\n\n"
	code := "```go\nfunc main() {\n\tfmt.Println(\"hello\")\n}\n```"
	content := prefix + code + "\n\n" + strings.Repeat("after text. ", 10)
	document := normalizedTestDocument(FormatMarkdown, "code.md", content)
	chunker := newTestChunker(t, ChunkerConfig{Size: 180, Overlap: 25, MinSize: 30, Version: "v1"})
	chunks, err := chunker.Chunk(document)
	if err != nil {
		t.Fatalf("Chunk() error = %v", err)
	}
	foundWholeCode := false
	for index, chunk := range chunks {
		hasOpen := strings.Contains(chunk.Content, "```go")
		hasClose := strings.Contains(chunk.Content, "\n```")
		if hasOpen != hasClose {
			t.Fatalf("chunk %d contains an incomplete code fence: %q", index, chunk.Content)
		}
		foundWholeCode = foundWholeCode || (hasOpen && hasClose && strings.Contains(chunk.Content, "fmt.Println"))
	}
	if !foundWholeCode {
		t.Fatal("no chunk preserved the complete code block")
	}
}

func TestSemanticChunkerProducesStableIDsAndMetadata(t *testing.T) {
	content := strings.Repeat("第一句。第二句。", 40)
	document := normalizedTestDocument(FormatText, "stable.txt", content)
	config := ChunkerConfig{Size: 100, Overlap: 20, MinSize: 30, Version: "v1"}
	chunker := newTestChunker(t, config)
	first, err := chunker.Chunk(document)
	if err != nil {
		t.Fatalf("first Chunk() error = %v", err)
	}
	second, err := chunker.Chunk(document)
	if err != nil {
		t.Fatalf("second Chunk() error = %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("Chunk() output is not deterministic")
	}
	for ordinal, chunk := range first {
		if chunk.Ordinal != ordinal ||
			chunk.Source != document.Source ||
			chunk.DocumentID != document.ID ||
			chunk.DocumentContentHash != document.ContentHash ||
			chunk.ContentHash != hashText(chunk.Content) ||
			chunk.ChunkVersion != "v1" {
			t.Fatalf("chunk %d metadata = %+v", ordinal, chunk)
		}
	}
	v2 := newTestChunker(t, ChunkerConfig{Size: 100, Overlap: 20, MinSize: 30, Version: "v2"})
	versioned, err := v2.Chunk(document)
	if err != nil {
		t.Fatalf("v2 Chunk() error = %v", err)
	}
	if first[0].ID == versioned[0].ID {
		t.Fatal("chunk ID did not change when chunk version changed")
	}
}

func TestSemanticChunkerAvoidsTinyFinalChunk(t *testing.T) {
	document := normalizedTestDocument(FormatText, "tail.txt", strings.Repeat("a", 185))
	chunker := newTestChunker(t, ChunkerConfig{Size: 100, Overlap: 20, MinSize: 30, Version: "v1"})
	chunks, err := chunker.Chunk(document)
	if err != nil {
		t.Fatalf("Chunk() error = %v", err)
	}
	last := chunks[len(chunks)-1]
	if got := utf8.RuneCountInString(last.Content); got < 30 || got > 100 {
		t.Fatalf("final chunk size = %d, want 30..100", got)
	}
}

func TestSemanticChunkerRejectsInvalidConfigurationAndDocument(t *testing.T) {
	invalidConfigs := []ChunkerConfig{
		{Size: 0, Overlap: 0, MinSize: 1, Version: "v1"},
		{Size: 10, Overlap: 10, MinSize: 1, Version: "v1"},
		{Size: 10, Overlap: 1, MinSize: 11, Version: "v1"},
		{Size: 10, Overlap: 1, MinSize: 1, Version: ""},
	}
	for _, config := range invalidConfigs {
		if _, err := NewSemanticChunker(config); !errors.Is(err, ErrInvalidChunkerConfig) {
			t.Fatalf("NewSemanticChunker(%+v) error = %v", config, err)
		}
	}
	chunker := newTestChunker(t, ChunkerConfig{Size: 10, Overlap: 1, MinSize: 1, Version: "v1"})
	document := normalizedTestDocument(FormatText, "invalid.txt", "content")
	document.ContentHash = "wrong"
	if _, err := chunker.Chunk(document); !errors.Is(err, ErrInvalidDocument) {
		t.Fatalf("Chunk() error = %v, want ErrInvalidDocument", err)
	}
}

func normalizedTestDocument(format Format, source, content string) Document {
	contentHash := hashText(content)
	return Document{
		ID:          stableIdentifier("doc", source, contentHash),
		Source:      source,
		Filename:    source,
		Format:      format,
		Content:     content,
		ContentHash: contentHash,
		RuneCount:   utf8.RuneCountInString(content),
	}
}

func newTestChunker(t *testing.T, config ChunkerConfig) *SemanticChunker {
	t.Helper()
	chunker, err := NewSemanticChunker(config)
	if err != nil {
		t.Fatalf("NewSemanticChunker() error = %v", err)
	}
	return chunker
}
