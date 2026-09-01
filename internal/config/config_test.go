package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	setRequiredEnvironment(t)
	t.Setenv("APP_NAME", "ai_go")
	t.Setenv("HTTP_PORT", "8080")
	t.Setenv("HTTP_HOST", "0.0.0.0")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("SHUTDOWN_TIMEOUT", "3s")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.AppName != "ai_go" {
		t.Fatalf("AppName = %q, want %q", cfg.AppName, "ai_go")
	}
	if cfg.HTTPHost != "0.0.0.0" {
		t.Fatalf("HTTPHost = %q, want %q", cfg.HTTPHost, "0.0.0.0")
	}
	if cfg.HTTPPort != 8080 {
		t.Fatalf("HTTPPort = %d, want %d", cfg.HTTPPort, 8080)
	}
	if cfg.LogLevel != "debug" {
		t.Fatalf("LogLevel = %q, want %q", cfg.LogLevel, "debug")
	}
	if cfg.ShutdownTimeout != 3*time.Second {
		t.Fatalf("ShutdownTimeout = %s, want %s", cfg.ShutdownTimeout, 3*time.Second)
	}
	if cfg.Auth.Issuer != "ai_go" || cfg.Auth.TokenTTL != defaultAuthTokenTTL {
		t.Fatalf("Auth defaults = %+v", cfg.Auth)
	}
	if cfg.LLM.Provider != defaultLLMProvider {
		t.Fatalf("LLM.Provider = %q, want %q", cfg.LLM.Provider, defaultLLMProvider)
	}
	if cfg.MySQL.Host != defaultMySQLHost || cfg.MySQL.Port != defaultMySQLPort {
		t.Fatalf("MySQL address = %s:%d", cfg.MySQL.Host, cfg.MySQL.Port)
	}
	if cfg.Context.MaxHistoryMessages != defaultContextMessages ||
		cfg.Context.MaxInputTokens != defaultContextTokens {
		t.Fatalf("Context defaults = %+v", cfg.Context)
	}
	if cfg.Document.Root != defaultDocumentRoot ||
		cfg.Document.MaxFileBytes != int64(defaultDocumentBytes) ||
		cfg.Document.ChunkSize != defaultChunkSize ||
		cfg.Document.ChunkOverlap != defaultChunkOverlap {
		t.Fatalf("Document defaults = %+v", cfg.Document)
	}
	if cfg.Embedding.Provider != defaultEmbedding || cfg.Embedding.Dimension != defaultFakeEmbeddingDim ||
		cfg.Embedding.BatchSize != defaultEmbeddingBatch || cfg.Embedding.Timeout != defaultEmbeddingTimeout {
		t.Fatalf("Embedding defaults = %+v", cfg.Embedding)
	}
	if cfg.Vector.Namespace != defaultVectorNamespace || cfg.Vector.IndexVersion != defaultVectorVersion ||
		cfg.Vector.ExactSearch != defaultVectorExact || cfg.Vector.OperationTimeout != defaultVectorOperation {
		t.Fatalf("Vector defaults = %+v", cfg.Vector)
	}
	if cfg.RAG.AnswerMode != defaultRAGAnswerMode || cfg.RAG.CandidateK != defaultRAGCandidateK ||
		cfg.RAG.TopK != defaultRAGTopK || cfg.RAG.MinSimilarity != defaultRAGSimilarity ||
		cfg.RAG.NeighborWindow != defaultRAGNeighbors || cfg.RAG.MaxSources != defaultRAGMaxSources {
		t.Fatalf("RAG defaults = %+v", cfg.RAG)
	}
}

func TestLoadUsesOptionalDefaults(t *testing.T) {
	setRequiredEnvironment(t)
	t.Setenv("APP_NAME", "ai_go")
	t.Setenv("HTTP_PORT", "8080")
	t.Setenv("HTTP_HOST", "")
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("SHUTDOWN_TIMEOUT", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.HTTPHost != defaultHTTPHost {
		t.Fatalf("HTTPHost = %q, want %q", cfg.HTTPHost, defaultHTTPHost)
	}
	if cfg.LogLevel != defaultLogLevel {
		t.Fatalf("LogLevel = %q, want %q", cfg.LogLevel, defaultLogLevel)
	}
	if cfg.ShutdownTimeout != defaultShutdownTimeout {
		t.Fatalf("ShutdownTimeout = %s, want %s", cfg.ShutdownTimeout, defaultShutdownTimeout)
	}
}

func TestLoadDeepSeekConfig(t *testing.T) {
	setRequiredEnvironment(t)
	t.Setenv("APP_NAME", "ai_go")
	t.Setenv("HTTP_PORT", "8080")
	t.Setenv("LLM_PROVIDER", "deepseek")
	t.Setenv("LLM_BASE_URL", "https://example.test/v1")
	t.Setenv("LLM_API_KEY", "test-key")
	t.Setenv("LLM_MODEL", "test-model")
	t.Setenv("LLM_TIMEOUT", "12s")
	t.Setenv("LLM_MAX_TOKENS", "64")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.LLM.Provider != LLMProviderDeepSeek {
		t.Fatalf("LLM.Provider = %q, want %q", cfg.LLM.Provider, LLMProviderDeepSeek)
	}
	if cfg.LLM.BaseURL != "https://example.test/v1" {
		t.Fatalf("LLM.BaseURL = %q", cfg.LLM.BaseURL)
	}
	if cfg.LLM.APIKey != "test-key" {
		t.Fatal("LLM.APIKey was not loaded")
	}
	if cfg.LLM.Model != "test-model" {
		t.Fatalf("LLM.Model = %q", cfg.LLM.Model)
	}
	if cfg.LLM.Timeout != 12*time.Second {
		t.Fatalf("LLM.Timeout = %s", cfg.LLM.Timeout)
	}
	if cfg.LLM.MaxTokens != 64 {
		t.Fatalf("LLM.MaxTokens = %d", cfg.LLM.MaxTokens)
	}
}

func TestLoadRequiresAPIKeyForDeepSeek(t *testing.T) {
	setRequiredEnvironment(t)
	t.Setenv("APP_NAME", "ai_go")
	t.Setenv("HTTP_PORT", "8080")
	t.Setenv("LLM_PROVIDER", "deepseek")
	t.Setenv("LLM_API_KEY", "")

	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "LLM_API_KEY") {
		t.Fatalf("Load() error = %v, want missing LLM_API_KEY error", err)
	}
}

func TestLoadRejectsUnknownLLMProvider(t *testing.T) {
	setRequiredEnvironment(t)
	t.Setenv("APP_NAME", "ai_go")
	t.Setenv("HTTP_PORT", "8080")
	t.Setenv("LLM_PROVIDER", "unknown")

	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "LLM_PROVIDER") {
		t.Fatalf("Load() error = %v, want invalid LLM_PROVIDER error", err)
	}
}

func TestLoadRejectsMissingRequiredValues(t *testing.T) {
	t.Setenv("APP_NAME", "")
	t.Setenv("HTTP_PORT", "8080")

	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "APP_NAME") {
		t.Fatalf("Load() error = %v, want missing APP_NAME error", err)
	}
}

func TestLoadRejectsInvalidPort(t *testing.T) {
	setRequiredEnvironment(t)
	t.Setenv("APP_NAME", "ai_go")
	t.Setenv("HTTP_PORT", "70000")

	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "HTTP_PORT") {
		t.Fatalf("Load() error = %v, want invalid HTTP_PORT error", err)
	}
}

func TestLoadRejectsWeakJWTSecret(t *testing.T) {
	setRequiredEnvironment(t)
	t.Setenv("AUTH_JWT_SECRET", "too-short")

	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "AUTH_JWT_SECRET") {
		t.Fatalf("Load() error = %v, want invalid AUTH_JWT_SECRET error", err)
	}
}

func TestLoadRequiresCompleteBootstrapCredentials(t *testing.T) {
	setRequiredEnvironment(t)
	t.Setenv("AUTH_BOOTSTRAP_USERNAME", "legacy-owner")
	t.Setenv("AUTH_BOOTSTRAP_PASSWORD", "")

	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "AUTH_BOOTSTRAP") {
		t.Fatalf("Load() error = %v, want incomplete bootstrap credentials error", err)
	}
}

func TestLoadMySQLConfig(t *testing.T) {
	setRequiredEnvironment(t)
	t.Setenv("MYSQL_HOST", "db.internal")
	t.Setenv("MYSQL_PORT", "3307")
	t.Setenv("MYSQL_DATABASE", "chat_test")
	t.Setenv("MYSQL_USER", "tester")
	t.Setenv("MYSQL_CONNECT_TIMEOUT", "4s")
	t.Setenv("MYSQL_MAX_OPEN_CONNS", "8")
	t.Setenv("MYSQL_MAX_IDLE_CONNS", "3")
	t.Setenv("MYSQL_CONN_MAX_LIFETIME", "15m")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.MySQL.Host != "db.internal" || cfg.MySQL.Port != 3307 {
		t.Fatalf("MySQL address = %s:%d", cfg.MySQL.Host, cfg.MySQL.Port)
	}
	if cfg.MySQL.Database != "chat_test" || cfg.MySQL.User != "tester" {
		t.Fatalf("MySQL identity = %s/%s", cfg.MySQL.Database, cfg.MySQL.User)
	}
	if cfg.MySQL.ConnectTimeout != 4*time.Second || cfg.MySQL.ConnMaxLifetime != 15*time.Minute {
		t.Fatalf("MySQL durations = %s/%s", cfg.MySQL.ConnectTimeout, cfg.MySQL.ConnMaxLifetime)
	}
	if cfg.MySQL.MaxOpenConns != 8 || cfg.MySQL.MaxIdleConns != 3 {
		t.Fatalf("MySQL pool = %d/%d", cfg.MySQL.MaxOpenConns, cfg.MySQL.MaxIdleConns)
	}
}

func TestLoadRequiresMySQLPassword(t *testing.T) {
	t.Setenv("APP_NAME", "ai_go")
	t.Setenv("HTTP_PORT", "8080")
	t.Setenv("AUTH_JWT_SECRET", "0123456789abcdef0123456789abcdef")
	t.Setenv("MYSQL_PASSWORD", "")

	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "MYSQL_PASSWORD") {
		t.Fatalf("Load() error = %v, want missing MYSQL_PASSWORD error", err)
	}
}

func TestLoadRejectsInvalidMySQLPool(t *testing.T) {
	setRequiredEnvironment(t)
	t.Setenv("MYSQL_MAX_OPEN_CONNS", "2")
	t.Setenv("MYSQL_MAX_IDLE_CONNS", "3")

	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "MYSQL_MAX_IDLE_CONNS") {
		t.Fatalf("Load() error = %v, want invalid MySQL pool error", err)
	}
}

func TestLoadContextConfig(t *testing.T) {
	setRequiredEnvironment(t)
	t.Setenv("CONTEXT_MAX_HISTORY_MESSAGES", "6")
	t.Setenv("CONTEXT_MAX_INPUT_TOKENS", "512")
	t.Setenv("CONTEXT_MESSAGE_OVERHEAD", "3")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Context.MaxHistoryMessages != 6 ||
		cfg.Context.MaxInputTokens != 512 ||
		cfg.Context.MessageOverhead != 3 {
		t.Fatalf("Context = %+v", cfg.Context)
	}
}

func TestLoadRedisConfig(t *testing.T) {
	setRequiredEnvironment(t)
	t.Setenv("REDIS_HOST", "cache.internal")
	t.Setenv("REDIS_PORT", "6380")
	t.Setenv("REDIS_DB", "2")
	t.Setenv("REDIS_CONNECT_TIMEOUT", "2s")
	t.Setenv("REDIS_OPERATION_TIMEOUT", "150ms")
	t.Setenv("REDIS_POOL_SIZE", "6")
	t.Setenv("REDIS_CONTEXT_TTL", "45m")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Redis.Host != "cache.internal" || cfg.Redis.Port != 6380 || cfg.Redis.DB != 2 {
		t.Fatalf("Redis address = %+v", cfg.Redis)
	}
	if cfg.Redis.ConnectTimeout != 2*time.Second ||
		cfg.Redis.OperationTimeout != 150*time.Millisecond ||
		cfg.Redis.ContextTTL != 45*time.Minute {
		t.Fatalf("Redis durations = %+v", cfg.Redis)
	}
	if cfg.Redis.PoolSize != 6 {
		t.Fatalf("Redis pool size = %d", cfg.Redis.PoolSize)
	}
}

func TestLoadDocumentConfig(t *testing.T) {
	setRequiredEnvironment(t)
	t.Setenv("DOCUMENT_ROOT", "local-documents")
	t.Setenv("DOCUMENT_MAX_FILE_BYTES", "2048")
	t.Setenv("DOCUMENT_CHUNK_SIZE", "300")
	t.Setenv("DOCUMENT_CHUNK_OVERLAP", "40")
	t.Setenv("DOCUMENT_MIN_CHUNK_SIZE", "60")
	t.Setenv("DOCUMENT_CHUNK_VERSION", "v-test")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Document.Root != "local-documents" ||
		cfg.Document.MaxFileBytes != 2048 ||
		cfg.Document.ChunkSize != 300 ||
		cfg.Document.ChunkOverlap != 40 ||
		cfg.Document.MinChunkSize != 60 ||
		cfg.Document.ChunkVersion != "v-test" {
		t.Fatalf("Document = %+v", cfg.Document)
	}
}

func TestLoadEmbeddingAndVectorConfig(t *testing.T) {
	setRequiredEnvironment(t)
	t.Setenv("EMBEDDING_PROVIDER", "fake")
	t.Setenv("EMBEDDING_DIMENSION", "64")
	t.Setenv("EMBEDDING_BATCH_SIZE", "8")
	t.Setenv("EMBEDDING_TIMEOUT", "12s")
	t.Setenv("VECTOR_NAMESPACE", "test:rag")
	t.Setenv("VECTOR_INDEX_VERSION", "v-test")
	t.Setenv("VECTOR_EXACT_SEARCH", "false")
	t.Setenv("VECTOR_OPERATION_TIMEOUT", "4s")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Embedding.Provider != EmbeddingProviderFake || cfg.Embedding.Dimension != 64 ||
		cfg.Embedding.BatchSize != 8 || cfg.Embedding.Timeout != 12*time.Second ||
		cfg.Vector.Namespace != "test:rag" || cfg.Vector.IndexVersion != "v-test" || cfg.Vector.ExactSearch ||
		cfg.Vector.OperationTimeout != 4*time.Second {
		t.Fatalf("embedding/vector config = %+v / %+v", cfg.Embedding, cfg.Vector)
	}
}

func TestLoadOllamaEmbeddingConfig(t *testing.T) {
	setRequiredEnvironment(t)
	t.Setenv("EMBEDDING_PROVIDER", "ollama")
	t.Setenv("EMBEDDING_BASE_URL", "http://ollama.internal:11434")
	t.Setenv("EMBEDDING_MODEL", "test-embedding")
	t.Setenv("EMBEDDING_TIMEOUT", "45s")
	// An empty value selects the provider-specific 1024-dimensional default.
	t.Setenv("EMBEDDING_DIMENSION", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Embedding.Provider != EmbeddingProviderOllama ||
		cfg.Embedding.BaseURL != "http://ollama.internal:11434" ||
		cfg.Embedding.Model != "test-embedding" ||
		cfg.Embedding.Dimension != defaultOllamaEmbeddingDim ||
		cfg.Embedding.Timeout != 45*time.Second {
		t.Fatalf("Ollama embedding config = %+v", cfg.Embedding)
	}
}

func TestLoadRAGConfig(t *testing.T) {
	setRequiredEnvironment(t)
	t.Setenv("RAG_ANSWER_MODE", "strict")
	t.Setenv("RAG_CANDIDATE_K", "6")
	t.Setenv("RAG_TOP_K", "3")
	t.Setenv("RAG_MIN_SIMILARITY", "0.35")
	t.Setenv("RAG_NEIGHBOR_WINDOW", "2")
	t.Setenv("RAG_MAX_SOURCES", "7")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.RAG.AnswerMode != "strict" || cfg.RAG.CandidateK != 6 || cfg.RAG.TopK != 3 ||
		cfg.RAG.MinSimilarity != 0.35 || cfg.RAG.NeighborWindow != 2 || cfg.RAG.MaxSources != 7 {
		t.Fatalf("RAG config = %+v", cfg.RAG)
	}
}

func TestLoadRejectsInvalidRAGConfig(t *testing.T) {
	tests := []struct{ key, value string }{
		{key: "RAG_ANSWER_MODE", value: "auto"},
		{key: "RAG_CANDIDATE_K", value: "2"},
		{key: "RAG_MIN_SIMILARITY", value: "2"},
		{key: "RAG_NEIGHBOR_WINDOW", value: "-1"},
		{key: "RAG_MAX_SOURCES", value: "2"},
	}
	for _, test := range tests {
		t.Run(test.key, func(t *testing.T) {
			setRequiredEnvironment(t)
			t.Setenv(test.key, test.value)
			if _, err := Load(); err == nil {
				t.Fatalf("Load() error = nil for %s=%s", test.key, test.value)
			}
		})
	}
}

func TestLoadRejectsInvalidEmbeddingAndVectorConfig(t *testing.T) {
	tests := []struct{ key, value string }{
		{key: "EMBEDDING_PROVIDER", value: "unknown"},
		{key: "EMBEDDING_DIMENSION", value: "0"},
		{key: "EMBEDDING_BATCH_SIZE", value: "0"},
		{key: "EMBEDDING_TIMEOUT", value: "0s"},
		{key: "VECTOR_EXACT_SEARCH", value: "maybe"},
		{key: "VECTOR_OPERATION_TIMEOUT", value: "0s"},
	}
	for _, test := range tests {
		t.Run(test.key, func(t *testing.T) {
			setRequiredEnvironment(t)
			t.Setenv(test.key, test.value)
			if _, err := Load(); err == nil {
				t.Fatalf("Load() error = nil for %s=%s", test.key, test.value)
			}
		})
	}
}

func TestLoadRejectsInvalidDocumentChunkConfig(t *testing.T) {
	tests := []struct {
		name  string
		key   string
		value string
	}{
		{name: "overlap equals size", key: "DOCUMENT_CHUNK_OVERLAP", value: "800"},
		{name: "minimum exceeds size", key: "DOCUMENT_MIN_CHUNK_SIZE", value: "801"},
		{name: "zero max bytes", key: "DOCUMENT_MAX_FILE_BYTES", value: "0"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			setRequiredEnvironment(t)
			t.Setenv(test.key, test.value)
			if _, err := Load(); err == nil {
				t.Fatalf("Load() error = nil for %s=%s", test.key, test.value)
			}
		})
	}
}

func TestLoadRequiresRedisPassword(t *testing.T) {
	t.Setenv("APP_NAME", "ai_go")
	t.Setenv("HTTP_PORT", "8080")
	t.Setenv("AUTH_JWT_SECRET", "0123456789abcdef0123456789abcdef")
	t.Setenv("MYSQL_PASSWORD", "test-password")
	t.Setenv("REDIS_PASSWORD", "")

	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "REDIS_PASSWORD") {
		t.Fatalf("Load() error = %v, want missing REDIS_PASSWORD error", err)
	}
}

func TestLoadRejectsInvalidContextBudget(t *testing.T) {
	setRequiredEnvironment(t)
	t.Setenv("CONTEXT_MAX_INPUT_TOKENS", "0")

	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "CONTEXT_MAX_INPUT_TOKENS") {
		t.Fatalf("Load() error = %v, want invalid context budget error", err)
	}
}

func setRequiredEnvironment(t *testing.T) {
	t.Helper()
	t.Setenv("APP_NAME", "ai_go")
	t.Setenv("HTTP_PORT", "8080")
	t.Setenv("MYSQL_PASSWORD", "test-password")
	t.Setenv("REDIS_PASSWORD", "test-password")
	t.Setenv("AUTH_JWT_SECRET", "0123456789abcdef0123456789abcdef")
}
