package embedding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestOllamaEmbedderSendsBatchAndQueryRequests(t *testing.T) {
	requests := make(chan ollamaEmbedRequest, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/embed" {
			http.Error(w, "unexpected endpoint", http.StatusNotFound)
			return
		}
		var request ollamaEmbedRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, "bad JSON", http.StatusBadRequest)
			return
		}
		requests <- request
		embeddings := make([][]float32, len(request.Input))
		for index := range embeddings {
			embeddings[index] = []float32{float32(index + 1), 0.5, -0.25}
		}
		_ = json.NewEncoder(w).Encode(ollamaEmbedResponse{Model: request.Model, Embeddings: embeddings})
	}))
	defer server.Close()

	embedder, err := NewOllama(OllamaConfig{
		BaseURL: server.URL, Model: "test-model", Dimension: 3, Client: server.Client(),
	})
	if err != nil {
		t.Fatalf("NewOllama() error = %v", err)
	}
	documents, err := embedder.EmbedDocuments(context.Background(), []string{"first", "second"})
	if err != nil {
		t.Fatalf("EmbedDocuments() error = %v", err)
	}
	if len(documents) != 2 || len(documents[0]) != 3 {
		t.Fatalf("EmbedDocuments() shape = %d x %d", len(documents), len(documents[0]))
	}
	query, err := embedder.EmbedQuery(context.Background(), "question")
	if err != nil {
		t.Fatalf("EmbedQuery() error = %v", err)
	}
	if len(query) != 3 {
		t.Fatalf("EmbedQuery() dimension = %d", len(query))
	}

	for index := 0; index < 2; index++ {
		request := <-requests
		if request.Model != "test-model" || request.Truncate || request.Dimensions != 3 {
			t.Fatalf("request = %+v", request)
		}
	}
}

func TestOllamaEmbedderRejectsInvalidConfigAndInput(t *testing.T) {
	tests := []OllamaConfig{
		{BaseURL: "localhost:11434", Model: "model", Dimension: 3},
		{BaseURL: "ftp://localhost:11434", Model: "model", Dimension: 3},
		{BaseURL: "http://localhost:11434", Model: "", Dimension: 3},
		{BaseURL: "http://localhost:11434", Model: "model", Dimension: 0},
	}
	for index, config := range tests {
		if _, err := NewOllama(config); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("case %d: NewOllama() error = %v", index, err)
		}
	}

	embedder, _ := NewOllama(OllamaConfig{
		BaseURL: "http://127.0.0.1:11434", Model: "model", Dimension: 3,
	})
	if _, err := embedder.EmbedQuery(context.Background(), " \n "); !errors.Is(err, ErrEmptyText) {
		t.Fatalf("empty query error = %v", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := embedder.EmbedDocuments(cancelled, []string{"value"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled request error = %v", err)
	}
	empty, err := embedder.EmbedDocuments(context.Background(), nil)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty batch = %#v, %v", empty, err)
	}
}

func TestOllamaEmbedderHandlesHTTPAndInvalidResponses(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		body       string
		want       string
	}{
		{name: "server error", statusCode: http.StatusInternalServerError, body: `{"error":"model unavailable"}`, want: "model unavailable"},
		{name: "invalid JSON", statusCode: http.StatusOK, body: `{`, want: "decode Ollama"},
		{name: "count mismatch", statusCode: http.StatusOK, body: `{"embeddings":[]}`, want: "0 embeddings for 1 inputs"},
		{name: "dimension mismatch", statusCode: http.StatusOK, body: `{"embeddings":[[1,2]]}`, want: "dimension 2, want 3"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(test.statusCode)
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			embedder, _ := NewOllama(OllamaConfig{
				BaseURL: server.URL, Model: "test", Dimension: 3, Client: server.Client(),
			})
			_, err := embedder.EmbedQuery(context.Background(), "value")
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("EmbedQuery() error = %v, want %q", err, test.want)
			}
		})
	}
}

func TestOllamaEmbedderAgainstLocalServer(t *testing.T) {
	if os.Getenv("OLLAMA_INTEGRATION_TEST") != "1" {
		t.Skip("set OLLAMA_INTEGRATION_TEST=1 to use the local Ollama server")
	}
	baseURL := environmentOrDefault("OLLAMA_BASE_URL", DefaultOllamaBaseURL)
	model := environmentOrDefault("OLLAMA_EMBEDDING_MODEL", DefaultOllamaModel)
	dimensionText := environmentOrDefault("OLLAMA_EMBEDDING_DIMENSION", strconv.Itoa(DefaultOllamaDimension))
	dimension, err := strconv.Atoi(dimensionText)
	if err != nil || dimension <= 0 {
		t.Fatalf("OLLAMA_EMBEDDING_DIMENSION = %q", dimensionText)
	}
	embedder, err := NewOllama(OllamaConfig{
		BaseURL: baseURL, Model: model, Dimension: dimension,
		Client: &http.Client{Timeout: 2 * time.Minute},
	})
	if err != nil {
		t.Fatalf("NewOllama() error = %v", err)
	}
	documents, err := embedder.EmbedDocuments(context.Background(), []string{
		"系统通过滑动消息窗口和 Token 预算裁剪，避免历史对话无限增长。",
		"MySQL 用于持久化保存完整的会话和消息记录。",
	})
	if err != nil {
		t.Fatalf("EmbedDocuments() error = %v", err)
	}
	query, err := embedder.EmbedQuery(context.Background(), "怎样防止聊天记录过长撑爆模型上下文？")
	if err != nil {
		t.Fatalf("EmbedQuery() error = %v", err)
	}
	if related, unrelated := dotProduct(query, documents[0]), dotProduct(query, documents[1]); related <= unrelated {
		t.Fatalf("semantic similarity related=%f, unrelated=%f", related, unrelated)
	}
	t.Logf("verified %s with %d dimensions", model, dimension)
}

func environmentOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func dotProduct(left, right []float32) float64 {
	if len(left) != len(right) {
		panic(fmt.Sprintf("vector dimensions differ: %d != %d", len(left), len(right)))
	}
	var result float64
	for index := range left {
		result += float64(left[index] * right[index])
	}
	return result
}
