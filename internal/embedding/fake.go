package embedding

import (
	"context"
	"fmt"
	"hash/fnv"
	"math"
	"strings"
	"unicode"
)

const (
	DefaultFakeDimension = 128
	DefaultFakeModelName = "fake-hash-embedding-v1"
)

// FakeEmbedder is deterministic and free. It is intentionally lexical rather
// than semantic, so it is useful for exercising the RAG pipeline and tests but
// is not presented as a production-quality embedding model.
type FakeEmbedder struct {
	dimension int
	modelName string
}

func NewFake(dimension int) (*FakeEmbedder, error) {
	if dimension <= 0 {
		return nil, ErrInvalidConfig
	}
	return &FakeEmbedder{dimension: dimension, modelName: DefaultFakeModelName}, nil
}

func (e *FakeEmbedder) EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error) {
	vectors := make([][]float32, len(texts))
	for index, value := range texts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		vector, err := e.embed(value)
		if err != nil {
			return nil, fmt.Errorf("embed document %d: %w", index, err)
		}
		vectors[index] = vector
	}
	return vectors, nil
}

func (e *FakeEmbedder) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return e.embed(text)
}

func (e *FakeEmbedder) Dimension() int { return e.dimension }

func (e *FakeEmbedder) ModelName() string { return e.modelName }

func (e *FakeEmbedder) embed(text string) ([]float32, error) {
	text = strings.TrimSpace(strings.ToLower(text))
	if text == "" {
		return nil, ErrEmptyText
	}

	features := lexicalFeatures(text)
	vector := make([]float32, e.dimension)
	for _, feature := range features {
		hash := fnv.New64a()
		_, _ = hash.Write([]byte(feature))
		value := hash.Sum64()
		index := int(value % uint64(e.dimension))
		sign := float32(1)
		if value&(1<<63) != 0 {
			sign = -1
		}
		vector[index] += sign
	}

	var squaredNorm float64
	for _, value := range vector {
		squaredNorm += float64(value * value)
	}
	if squaredNorm == 0 {
		return nil, ErrEmptyText
	}
	norm := float32(math.Sqrt(squaredNorm))
	for index := range vector {
		vector[index] /= norm
	}
	return vector, nil
}

func lexicalFeatures(text string) []string {
	runes := make([]rune, 0, len([]rune(text)))
	words := make([]string, 0)
	var word strings.Builder
	flushWord := func() {
		if word.Len() > 0 {
			words = append(words, "w:"+word.String())
			word.Reset()
		}
	}

	for _, value := range text {
		if unicode.IsLetter(value) || unicode.IsDigit(value) {
			runes = append(runes, value)
			if value <= unicode.MaxASCII {
				word.WriteRune(value)
			} else {
				flushWord()
			}
			continue
		}
		flushWord()
	}
	flushWord()

	features := make([]string, 0, len(runes)*2+len(words))
	features = append(features, words...)
	for index, value := range runes {
		features = append(features, "u:"+string(value))
		if index > 0 {
			features = append(features, "b:"+string(runes[index-1:index+1]))
		}
	}
	return features
}
