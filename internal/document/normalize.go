package document

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInvalidUTF8  = errors.New("document must be valid UTF-8")
	ErrEmptyContent = errors.New("document content is empty")
)

type utf8Extractor struct {
	format Format
}

func NewTextExtractor() Extractor {
	return utf8Extractor{format: FormatText}
}

func NewMarkdownExtractor() Extractor {
	return utf8Extractor{format: FormatMarkdown}
}

func (e utf8Extractor) Extract(
	ctx context.Context,
	request ExtractRequest,
) (ExtractedContent, error) {
	if err := ctx.Err(); err != nil {
		return ExtractedContent{}, err
	}
	if !utf8.Valid(request.Data) {
		return ExtractedContent{}, ErrInvalidUTF8
	}
	content := normalizeText(string(request.Data), e.format == FormatMarkdown)
	if strings.TrimSpace(content) == "" {
		return ExtractedContent{}, ErrEmptyContent
	}
	return ExtractedContent{Format: e.format, Content: content}, nil
}

func normalizeText(content string, markdown bool) string {
	content = strings.TrimPrefix(content, "\ufeff")
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")

	var cleaned strings.Builder
	cleaned.Grow(len(content))
	for _, value := range content {
		if unicode.IsControl(value) && value != '\n' && value != '\t' {
			continue
		}
		cleaned.WriteRune(value)
	}

	lines := strings.Split(cleaned.String(), "\n")
	normalized := make([]string, 0, len(lines))
	inFence := false
	previousBlank := false
	for _, line := range lines {
		fence := markdown && isFenceLine(line)
		if !inFence {
			line = strings.TrimRight(line, " \t")
		}
		blank := !inFence && strings.TrimSpace(line) == ""
		if blank && previousBlank {
			continue
		}
		normalized = append(normalized, line)
		previousBlank = blank
		if fence {
			inFence = !inFence
			previousBlank = false
		}
	}

	return strings.Trim(strings.Join(normalized, "\n"), "\n")
}

func isFenceLine(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~")
}
