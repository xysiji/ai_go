package embedding

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	DefaultOllamaBaseURL   = "http://127.0.0.1:11434"
	DefaultOllamaModel     = "qwen3-embedding:0.6b"
	DefaultOllamaDimension = 1024
	defaultOllamaTimeout   = 30 * time.Second
	maxOllamaErrorBytes    = 64 << 10
	maxOllamaResponseBytes = 64 << 20
)

type OllamaConfig struct {
	BaseURL   string
	Model     string
	Dimension int
	Client    *http.Client
}

// OllamaEmbedder calls Ollama's native /api/embed endpoint. Ollama is a local
// model runner; the embedding model itself remains replaceable through config.
type OllamaEmbedder struct {
	endpoint  string
	model     string
	dimension int
	client    *http.Client
}

func NewOllama(config OllamaConfig) (*OllamaEmbedder, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	parsedURL, err := url.Parse(baseURL)
	if err != nil || parsedURL.Scheme == "" || parsedURL.Host == "" {
		return nil, fmt.Errorf("%w: Ollama base URL must be an absolute URL", ErrInvalidConfig)
	}
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return nil, fmt.Errorf("%w: Ollama base URL must use http or https", ErrInvalidConfig)
	}
	model := strings.TrimSpace(config.Model)
	if model == "" || config.Dimension <= 0 {
		return nil, fmt.Errorf("%w: Ollama model and positive dimension are required", ErrInvalidConfig)
	}
	client := config.Client
	if client == nil {
		client = &http.Client{Timeout: defaultOllamaTimeout}
	}

	return &OllamaEmbedder{
		endpoint:  baseURL + "/api/embed",
		model:     model,
		dimension: config.Dimension,
		client:    client,
	}, nil
}

func (e *OllamaEmbedder) EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return [][]float32{}, nil
	}
	return e.embed(ctx, texts)
}

func (e *OllamaEmbedder) EmbedQuery(ctx context.Context, text string) ([]float32, error) {
	vectors, err := e.embed(ctx, []string{text})
	if err != nil {
		return nil, err
	}
	return vectors[0], nil
}

func (e *OllamaEmbedder) Dimension() int { return e.dimension }

func (e *OllamaEmbedder) ModelName() string { return e.model }

type ollamaEmbedRequest struct {
	Model      string   `json:"model"`
	Input      []string `json:"input"`
	Truncate   bool     `json:"truncate"`
	Dimensions int      `json:"dimensions"`
}

type ollamaEmbedResponse struct {
	Model      string      `json:"model"`
	Embeddings [][]float32 `json:"embeddings"`
}

func (e *OllamaEmbedder) embed(ctx context.Context, texts []string) ([][]float32, error) {
	if ctx == nil {
		return nil, fmt.Errorf("embedding request context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for index, text := range texts {
		if strings.TrimSpace(text) == "" {
			return nil, fmt.Errorf("embed input %d: %w", index, ErrEmptyText)
		}
	}

	payload, err := json.Marshal(ollamaEmbedRequest{
		Model: e.model, Input: texts, Truncate: false, Dimensions: e.dimension,
	})
	if err != nil {
		return nil, fmt.Errorf("encode Ollama embedding request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, e.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create Ollama embedding request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")

	response, err := e.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("send Ollama embedding request: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, decodeOllamaError(response)
	}

	decoder := json.NewDecoder(io.LimitReader(response.Body, maxOllamaResponseBytes))
	var result ollamaEmbedResponse
	if err := decoder.Decode(&result); err != nil {
		return nil, fmt.Errorf("decode Ollama embedding response: %w", err)
	}
	if len(result.Embeddings) != len(texts) {
		return nil, fmt.Errorf("Ollama returned %d embeddings for %d inputs", len(result.Embeddings), len(texts))
	}
	for vectorIndex, vector := range result.Embeddings {
		if len(vector) != e.dimension {
			return nil, fmt.Errorf("Ollama embedding %d has dimension %d, want %d", vectorIndex, len(vector), e.dimension)
		}
		for valueIndex, value := range vector {
			if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
				return nil, fmt.Errorf("Ollama embedding %d contains a non-finite value at index %d", vectorIndex, valueIndex)
			}
		}
	}
	return result.Embeddings, nil
}

func decodeOllamaError(response *http.Response) error {
	body, readErr := io.ReadAll(io.LimitReader(response.Body, maxOllamaErrorBytes))
	message := http.StatusText(response.StatusCode)
	if readErr == nil {
		var payload struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &payload) == nil && strings.TrimSpace(payload.Error) != "" {
			message = strings.TrimSpace(payload.Error)
		}
	}
	return fmt.Errorf("Ollama embedding returned HTTP %d: %s", response.StatusCode, message)
}
