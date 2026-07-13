package document

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInvalidChunkerConfig = errors.New("invalid document chunker config")
	ErrInvalidDocument      = errors.New("invalid normalized document")
)

type ChunkerConfig struct {
	Size    int
	Overlap int
	MinSize int
	Version string
}

type Chunker interface {
	Chunk(document Document) ([]Chunk, error)
}

// SemanticChunker prefers Markdown sections, paragraphs, code fences and
// sentence boundaries before falling back to rune-safe hard cuts.
type SemanticChunker struct {
	config ChunkerConfig
}

func NewSemanticChunker(config ChunkerConfig) (*SemanticChunker, error) {
	config.Version = strings.TrimSpace(config.Version)
	if config.Size <= 0 ||
		config.Overlap < 0 ||
		config.Overlap >= config.Size ||
		config.MinSize <= 0 ||
		config.MinSize > config.Size ||
		config.Version == "" {
		return nil, ErrInvalidChunkerConfig
	}
	return &SemanticChunker{config: config}, nil
}

func (c *SemanticChunker) Chunk(document Document) ([]Chunk, error) {
	if err := validateDocument(document); err != nil {
		return nil, err
	}
	runes := []rune(document.Content)
	analysis := analyzeContent(document.Content, document.Format)
	ranges := c.buildRanges(len(runes), analysis)
	ranges = c.normalizeShortTail(ranges, len(runes))

	chunks := make([]Chunk, 0, len(ranges))
	for _, candidate := range ranges {
		candidate = trimRuneRange(runes, candidate)
		if candidate.end <= candidate.start {
			continue
		}
		if candidate.end-candidate.start > c.config.Size {
			return nil, fmt.Errorf("chunk range exceeds configured size")
		}
		content := string(runes[candidate.start:candidate.end])
		if document.Format == FormatMarkdown && containsOnlyMarkdownHeadings(content) {
			continue
		}
		contentHash := hashText(content)
		heading := analysis.headingAt(candidate.start)
		ordinal := len(chunks)
		chunkID := stableIdentifier(
			"chk",
			document.ID,
			c.config.Version,
			strconv.Itoa(c.config.Size),
			strconv.Itoa(c.config.Overlap),
			strconv.Itoa(ordinal),
			strconv.Itoa(candidate.start),
			strconv.Itoa(candidate.end),
			heading,
			contentHash,
		)
		chunks = append(chunks, Chunk{
			ID:                  chunkID,
			DocumentID:          document.ID,
			Ordinal:             ordinal,
			Content:             content,
			ContentHash:         contentHash,
			DocumentContentHash: document.ContentHash,
			Source:              document.Source,
			Filename:            document.Filename,
			Heading:             heading,
			StartRune:           candidate.start,
			EndRune:             candidate.end,
			ChunkVersion:        c.config.Version,
			ChunkSize:           c.config.Size,
			Overlap:             c.config.Overlap,
		})
	}
	if len(chunks) == 0 {
		return nil, ErrEmptyContent
	}
	return chunks, nil
}

func validateDocument(document Document) error {
	if strings.TrimSpace(document.ID) == "" ||
		strings.TrimSpace(document.Source) == "" ||
		strings.TrimSpace(document.Content) == "" ||
		document.ContentHash == "" {
		return ErrInvalidDocument
	}
	if document.Format != FormatText && document.Format != FormatMarkdown {
		return fmt.Errorf("%w: unsupported normalized format %q", ErrInvalidDocument, document.Format)
	}
	if !utf8.ValidString(document.Content) || hashText(document.Content) != document.ContentHash {
		return fmt.Errorf("%w: content hash or UTF-8 mismatch", ErrInvalidDocument)
	}
	return nil
}

type runeRange struct {
	start int
	end   int
}

func (c *SemanticChunker) buildRanges(length int, analysis contentAnalysis) []runeRange {
	if length == 0 {
		return nil
	}
	ranges := make([]runeRange, 0, (length/c.config.Size)+1)
	start := 0
	for start < length {
		limit := minInt(start+c.config.Size, length)
		end := c.chooseEnd(start, limit, analysis)
		if end <= start {
			end = limit
		}
		ranges = append(ranges, runeRange{start: start, end: end})
		if end == length {
			break
		}
		next := c.chooseNextStart(start, end, analysis)
		if next <= start || next >= end {
			next = end
		}
		start = next
	}
	return ranges
}

func containsOnlyMarkdownHeadings(content string) bool {
	foundHeading := false
	for _, line := range strings.Split(content, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if _, _, ok := parseMarkdownHeading(line); !ok {
			return false
		}
		foundHeading = true
	}
	return foundHeading
}

func (c *SemanticChunker) chooseEnd(start, limit int, analysis contentAnalysis) int {
	if code, found := analysis.codeContaining(limit); found && start < code.start {
		return code.start
	}
	if heading := analysis.firstHeadingAfter(start, limit); heading > start {
		return heading
	}
	if boundary := largestBoundary(analysis.strongBoundaries, start, limit); boundary > start {
		return boundary
	}
	if boundary := largestBoundary(analysis.weakBoundaries, start, limit); boundary > start {
		return boundary
	}
	return limit
}

func (c *SemanticChunker) chooseNextStart(
	previousStart int,
	end int,
	analysis contentAnalysis,
) int {
	if c.config.Overlap == 0 {
		return end
	}
	target := end - c.config.Overlap
	if target <= previousStart {
		return end
	}
	if code, found := analysis.codeContaining(target); found && code.start > previousStart {
		target = code.start
	} else if found && code.end < end {
		return code.end
	}
	if heading := analysis.firstHeadingAtOrAfter(target, end); heading >= target {
		return heading
	}
	if boundary := smallestBoundaryAtOrAfter(
		analysis.allBoundaries,
		target,
		previousStart,
		end,
	); boundary > previousStart {
		return boundary
	}
	return target
}

func (c *SemanticChunker) normalizeShortTail(ranges []runeRange, length int) []runeRange {
	if len(ranges) < 2 {
		return ranges
	}
	lastIndex := len(ranges) - 1
	last := ranges[lastIndex]
	if last.end-last.start >= c.config.MinSize {
		return ranges
	}
	previous := ranges[lastIndex-1]
	if last.end-previous.start <= c.config.Size {
		ranges[lastIndex-1].end = last.end
		return ranges[:lastIndex]
	}
	start := maxInt(0, length-c.config.MinSize)
	if start > previous.start && last.end-start <= c.config.Size {
		ranges[lastIndex].start = start
	}
	return ranges
}

func trimRuneRange(content []rune, value runeRange) runeRange {
	for value.start < value.end && unicode.IsSpace(content[value.start]) {
		value.start++
	}
	for value.end > value.start && unicode.IsSpace(content[value.end-1]) {
		value.end--
	}
	return value
}

type headingMarker struct {
	position int
	path     string
}

type contentAnalysis struct {
	strongBoundaries []int
	weakBoundaries   []int
	allBoundaries    []int
	headings         []headingMarker
	codeRanges       []runeRange
}

func (a contentAnalysis) headingAt(position int) string {
	heading := ""
	for _, marker := range a.headings {
		if marker.position > position {
			break
		}
		heading = marker.path
	}
	return heading
}

func (a contentAnalysis) firstHeadingAfter(start, limit int) int {
	for _, marker := range a.headings {
		if marker.position <= start {
			continue
		}
		if marker.position > limit {
			break
		}
		return marker.position
	}
	return -1
}

func (a contentAnalysis) firstHeadingAtOrAfter(start, end int) int {
	for _, marker := range a.headings {
		if marker.position < start {
			continue
		}
		if marker.position >= end {
			break
		}
		return marker.position
	}
	return -1
}

func (a contentAnalysis) codeContaining(position int) (runeRange, bool) {
	for _, candidate := range a.codeRanges {
		if position > candidate.start && position < candidate.end {
			return candidate, true
		}
	}
	return runeRange{}, false
}

func analyzeContent(content string, format Format) contentAnalysis {
	lines := strings.Split(content, "\n")
	strong := []int{0}
	weak := []int{0}
	headings := make([]headingMarker, 0)
	codeRanges := make([]runeRange, 0)
	headingStack := make([]string, 6)
	position := 0
	inFence := false
	fenceMarker := ""
	fenceStart := 0

	for index, line := range lines {
		lineStart := position
		lineRunes := []rune(line)
		lineEnd := lineStart + len(lineRunes)
		nextLine := lineEnd
		if index < len(lines)-1 {
			nextLine++
		}

		if format == FormatMarkdown {
			marker := markdownFenceMarker(line)
			if marker != "" {
				if !inFence {
					inFence = true
					fenceMarker = marker
					fenceStart = lineStart
					strong = append(strong, lineStart)
				} else if marker == fenceMarker {
					inFence = false
					strong = append(strong, nextLine)
					codeRanges = append(codeRanges, runeRange{start: fenceStart, end: nextLine})
				}
				position = nextLine
				continue
			}
		}

		if !inFence {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" {
				strong = append(strong, nextLine)
			} else {
				if format == FormatMarkdown {
					if level, title, ok := parseMarkdownHeading(line); ok {
						strong = append(strong, lineStart)
						headingStack[level-1] = title
						for reset := level; reset < len(headingStack); reset++ {
							headingStack[reset] = ""
						}
						headings = append(headings, headingMarker{
							position: lineStart,
							path:     joinHeadingPath(headingStack),
						})
					}
				}
				for runeIndex, value := range lineRunes {
					if isSentenceBoundary(value) {
						weak = append(weak, lineStart+runeIndex+1)
					}
				}
				weak = append(weak, nextLine)
			}
		}
		position = nextLine
	}
	if inFence {
		codeRanges = append(codeRanges, runeRange{start: fenceStart, end: position})
	}
	strong = append(strong, position)
	weak = append(weak, position)
	strong = uniqueSortedInts(strong)
	weak = uniqueSortedInts(weak)
	all := uniqueSortedInts(append(append([]int(nil), strong...), weak...))
	return contentAnalysis{
		strongBoundaries: strong,
		weakBoundaries:   weak,
		allBoundaries:    all,
		headings:         headings,
		codeRanges:       codeRanges,
	}
}

func markdownFenceMarker(line string) string {
	trimmed := strings.TrimSpace(line)
	if strings.HasPrefix(trimmed, "```") {
		return "```"
	}
	if strings.HasPrefix(trimmed, "~~~") {
		return "~~~"
	}
	return ""
}

func parseMarkdownHeading(line string) (int, string, bool) {
	trimmed := strings.TrimSpace(line)
	level := 0
	for level < len(trimmed) && level < 6 && trimmed[level] == '#' {
		level++
	}
	if level == 0 || len(trimmed) <= level || !unicode.IsSpace(rune(trimmed[level])) {
		return 0, "", false
	}
	title := strings.TrimSpace(strings.TrimRight(trimmed[level:], "#"))
	if title == "" {
		return 0, "", false
	}
	return level, title, true
}

func joinHeadingPath(stack []string) string {
	values := make([]string, 0, len(stack))
	for _, value := range stack {
		if value != "" {
			values = append(values, value)
		}
	}
	return strings.Join(values, " > ")
}

func isSentenceBoundary(value rune) bool {
	switch value {
	case '.', '!', '?', ';', '。', '！', '？', '；':
		return true
	default:
		return false
	}
}

func largestBoundary(boundaries []int, start, limit int) int {
	result := -1
	for _, boundary := range boundaries {
		if boundary > limit {
			break
		}
		if boundary > start {
			result = boundary
		}
	}
	return result
}

func smallestBoundaryAtOrAfter(boundaries []int, target, start, end int) int {
	for _, boundary := range boundaries {
		if boundary < target {
			continue
		}
		if boundary >= end {
			return -1
		}
		if boundary > start {
			return boundary
		}
	}
	return -1
}

func uniqueSortedInts(values []int) []int {
	if len(values) < 2 {
		return values
	}
	sort.Ints(values)
	result := values[:1]
	for _, value := range values[1:] {
		if value != result[len(result)-1] {
			result = append(result, value)
		}
	}
	return result
}

func minInt(left, right int) int {
	if left < right {
		return left
	}
	return right
}

func maxInt(left, right int) int {
	if left > right {
		return left
	}
	return right
}
