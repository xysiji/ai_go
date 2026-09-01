package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultHTTPHost           = "127.0.0.1"
	defaultLogLevel           = "info"
	defaultShutdownTimeout    = 5 * time.Second
	defaultAuthTokenTTL       = 24 * time.Hour
	defaultLLMProvider        = "fake"
	defaultLLMBaseURL         = "https://api.deepseek.com"
	defaultLLMModel           = "deepseek-v4-flash"
	defaultLLMTimeout         = 30 * time.Second
	defaultLLMMaxTokens       = 512
	defaultMySQLHost          = "127.0.0.1"
	defaultMySQLPort          = 3306
	defaultMySQLDatabase      = "ai_go"
	defaultMySQLUser          = "ai_go"
	defaultMySQLTimeout       = 10 * time.Second
	defaultMySQLMaxOpen       = 10
	defaultMySQLMaxIdle       = 5
	defaultMySQLLifetime      = 30 * time.Minute
	defaultContextMessages    = 20
	defaultContextTokens      = 4096
	defaultMessageOverhead    = 4
	defaultRedisHost          = "127.0.0.1"
	defaultRedisPort          = 6379
	defaultRedisDB            = 0
	defaultRedisTimeout       = 3 * time.Second
	defaultRedisOperation     = 300 * time.Millisecond
	defaultRedisPoolSize      = 10
	defaultRedisContextTTL    = 30 * time.Minute
	defaultDocumentRoot       = "uploads"
	defaultDocumentBytes      = 5 * 1024 * 1024
	defaultChunkSize          = 800
	defaultChunkOverlap       = 120
	defaultMinChunkSize       = 120
	defaultChunkVersion       = "v1"
	defaultEmbedding          = "fake"
	defaultFakeEmbeddingDim   = 128
	defaultOllamaEmbeddingDim = 1024
	defaultEmbeddingBaseURL   = "http://127.0.0.1:11434"
	defaultEmbeddingModel     = "qwen3-embedding:0.6b"
	defaultEmbeddingTimeout   = 30 * time.Second
	defaultEmbeddingBatch     = 32
	defaultVectorNamespace    = "rag"
	defaultVectorVersion      = "v1"
	defaultVectorExact        = true
	defaultVectorOperation    = 10 * time.Second
	defaultRAGAnswerMode      = "mixed"
	defaultRAGCandidateK      = 8
	defaultRAGTopK            = 4
	defaultRAGSimilarity      = 0.20
	defaultRAGNeighbors       = 1
	defaultRAGMaxSources      = 8
)

const (
	LLMProviderFake         = "fake"
	LLMProviderDeepSeek     = "deepseek"
	EmbeddingProviderFake   = "fake"
	EmbeddingProviderOllama = "ollama"
)

type LLMConfig struct {
	Provider  string
	BaseURL   string
	APIKey    string
	Model     string
	Timeout   time.Duration
	MaxTokens int
}

type AuthConfig struct {
	JWTSecret         string
	Issuer            string
	TokenTTL          time.Duration
	BootstrapUsername string
	BootstrapPassword string
}

type MySQLConfig struct {
	Host            string
	Port            int
	Database        string
	User            string
	Password        string
	ConnectTimeout  time.Duration
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

type ContextConfig struct {
	MaxHistoryMessages int
	MaxInputTokens     int
	MessageOverhead    int
}

type RedisConfig struct {
	Host             string
	Port             int
	Password         string
	DB               int
	ConnectTimeout   time.Duration
	OperationTimeout time.Duration
	PoolSize         int
	ContextTTL       time.Duration
}

type DocumentConfig struct {
	Root         string
	MaxFileBytes int64
	ChunkSize    int
	ChunkOverlap int
	MinChunkSize int
	ChunkVersion string
}

type EmbeddingConfig struct {
	Provider  string
	BaseURL   string
	Model     string
	Timeout   time.Duration
	Dimension int
	BatchSize int
}

type VectorConfig struct {
	Namespace        string
	IndexVersion     string
	ExactSearch      bool
	OperationTimeout time.Duration
}

type RAGConfig struct {
	AnswerMode     string
	CandidateK     int
	TopK           int
	MinSimilarity  float64
	NeighborWindow int
	MaxSources     int
}

type Config struct {
	AppName         string
	HTTPHost        string
	HTTPPort        int
	LogLevel        string
	ShutdownTimeout time.Duration
	Auth            AuthConfig
	LLM             LLMConfig
	MySQL           MySQLConfig
	Context         ContextConfig
	Redis           RedisConfig
	Document        DocumentConfig
	Embedding       EmbeddingConfig
	Vector          VectorConfig
	RAG             RAGConfig
}

// Load reads configuration from environment variables and validates it.
func Load() (Config, error) {
	appName, err := required("APP_NAME")
	if err != nil {
		return Config{}, err
	}

	portText, err := required("HTTP_PORT")
	if err != nil {
		return Config{}, err
	}

	port, err := strconv.Atoi(portText)
	if err != nil || port < 1 || port > 65535 {
		return Config{}, fmt.Errorf("HTTP_PORT must be an integer between 1 and 65535")
	}

	host := optional("HTTP_HOST", defaultHTTPHost)
	if strings.TrimSpace(host) == "" {
		return Config{}, fmt.Errorf("HTTP_HOST must not be empty")
	}

	logLevel := strings.ToLower(optional("LOG_LEVEL", defaultLogLevel))
	if !validLogLevel(logLevel) {
		return Config{}, fmt.Errorf("LOG_LEVEL must be one of debug, info, warn, error")
	}

	shutdownTimeoutText := optional("SHUTDOWN_TIMEOUT", defaultShutdownTimeout.String())
	shutdownTimeout, err := time.ParseDuration(shutdownTimeoutText)
	if err != nil || shutdownTimeout <= 0 {
		return Config{}, fmt.Errorf("SHUTDOWN_TIMEOUT must be a positive duration")
	}

	authConfig, err := loadAuthConfig(appName)
	if err != nil {
		return Config{}, err
	}
	llmConfig, err := loadLLMConfig()
	if err != nil {
		return Config{}, err
	}
	mySQLConfig, err := loadMySQLConfig()
	if err != nil {
		return Config{}, err
	}
	contextConfig, err := loadContextConfig()
	if err != nil {
		return Config{}, err
	}
	redisConfig, err := loadRedisConfig()
	if err != nil {
		return Config{}, err
	}
	documentConfig, err := loadDocumentConfig()
	if err != nil {
		return Config{}, err
	}
	embeddingConfig, err := loadEmbeddingConfig()
	if err != nil {
		return Config{}, err
	}
	vectorConfig, err := loadVectorConfig()
	if err != nil {
		return Config{}, err
	}
	ragConfig, err := loadRAGConfig()
	if err != nil {
		return Config{}, err
	}

	return Config{
		AppName:         appName,
		HTTPHost:        host,
		HTTPPort:        port,
		LogLevel:        logLevel,
		ShutdownTimeout: shutdownTimeout,
		Auth:            authConfig,
		LLM:             llmConfig,
		MySQL:           mySQLConfig,
		Context:         contextConfig,
		Redis:           redisConfig,
		Document:        documentConfig,
		Embedding:       embeddingConfig,
		Vector:          vectorConfig,
		RAG:             ragConfig,
	}, nil
}

// LoadMySQLConfig reads only the database settings required by the migration
// command. It deliberately does not require JWT or model credentials.
func LoadMySQLConfig() (MySQLConfig, error) {
	return loadMySQLConfig()
}

func loadAuthConfig(appName string) (AuthConfig, error) {
	secret, err := required("AUTH_JWT_SECRET")
	if err != nil {
		return AuthConfig{}, err
	}
	if len([]byte(secret)) < 32 {
		return AuthConfig{}, fmt.Errorf("AUTH_JWT_SECRET must be at least 32 bytes")
	}
	issuer := optional("AUTH_JWT_ISSUER", appName)
	if strings.TrimSpace(issuer) == "" {
		return AuthConfig{}, fmt.Errorf("AUTH_JWT_ISSUER must not be empty")
	}
	ttlText := optional("AUTH_TOKEN_TTL", defaultAuthTokenTTL.String())
	ttl, err := time.ParseDuration(ttlText)
	if err != nil || ttl <= 0 {
		return AuthConfig{}, fmt.Errorf("AUTH_TOKEN_TTL must be a positive duration")
	}
	bootstrapUsername := strings.TrimSpace(os.Getenv("AUTH_BOOTSTRAP_USERNAME"))
	bootstrapPassword := os.Getenv("AUTH_BOOTSTRAP_PASSWORD")
	if (bootstrapUsername == "") != (bootstrapPassword == "") {
		return AuthConfig{}, fmt.Errorf("AUTH_BOOTSTRAP_USERNAME and AUTH_BOOTSTRAP_PASSWORD must be configured together")
	}
	if bootstrapPassword != "" {
		length := len([]byte(bootstrapPassword))
		if length < 10 || length > 72 {
			return AuthConfig{}, fmt.Errorf("AUTH_BOOTSTRAP_PASSWORD must be 10-72 bytes")
		}
	}
	return AuthConfig{
		JWTSecret: secret, Issuer: issuer, TokenTTL: ttl,
		BootstrapUsername: bootstrapUsername, BootstrapPassword: bootstrapPassword,
	}, nil
}

func loadRAGConfig() (RAGConfig, error) {
	mode := strings.ToLower(optional("RAG_ANSWER_MODE", defaultRAGAnswerMode))
	if mode != "strict" && mode != "mixed" {
		return RAGConfig{}, fmt.Errorf("RAG_ANSWER_MODE must be one of strict, mixed")
	}
	candidateK, err := parsePositiveInt("RAG_CANDIDATE_K", defaultRAGCandidateK)
	if err != nil {
		return RAGConfig{}, err
	}
	topK, err := parsePositiveInt("RAG_TOP_K", defaultRAGTopK)
	if err != nil {
		return RAGConfig{}, err
	}
	if candidateK < topK {
		return RAGConfig{}, fmt.Errorf("RAG_CANDIDATE_K must not be smaller than RAG_TOP_K")
	}
	minSimilarity, err := strconv.ParseFloat(optional("RAG_MIN_SIMILARITY", strconv.FormatFloat(defaultRAGSimilarity, 'f', -1, 64)), 64)
	if err != nil || minSimilarity < -1 || minSimilarity > 1 {
		return RAGConfig{}, fmt.Errorf("RAG_MIN_SIMILARITY must be a number between -1 and 1")
	}
	neighborWindow, err := parseNonNegativeInt("RAG_NEIGHBOR_WINDOW", defaultRAGNeighbors)
	if err != nil {
		return RAGConfig{}, err
	}
	maxSources, err := parsePositiveInt("RAG_MAX_SOURCES", defaultRAGMaxSources)
	if err != nil {
		return RAGConfig{}, err
	}
	if maxSources < topK {
		return RAGConfig{}, fmt.Errorf("RAG_MAX_SOURCES must not be smaller than RAG_TOP_K")
	}
	return RAGConfig{
		AnswerMode: mode, CandidateK: candidateK, TopK: topK,
		MinSimilarity: minSimilarity, NeighborWindow: neighborWindow, MaxSources: maxSources,
	}, nil
}

func loadEmbeddingConfig() (EmbeddingConfig, error) {
	provider := strings.ToLower(optional("EMBEDDING_PROVIDER", defaultEmbedding))
	if provider != EmbeddingProviderFake && provider != EmbeddingProviderOllama {
		return EmbeddingConfig{}, fmt.Errorf("EMBEDDING_PROVIDER must be one of fake, ollama")
	}
	defaultDimension := defaultFakeEmbeddingDim
	if provider == EmbeddingProviderOllama {
		defaultDimension = defaultOllamaEmbeddingDim
	}
	dimension, err := parsePositiveInt("EMBEDDING_DIMENSION", defaultDimension)
	if err != nil {
		return EmbeddingConfig{}, err
	}
	batchSize, err := parsePositiveInt("EMBEDDING_BATCH_SIZE", defaultEmbeddingBatch)
	if err != nil {
		return EmbeddingConfig{}, err
	}
	timeoutText := optional("EMBEDDING_TIMEOUT", defaultEmbeddingTimeout.String())
	timeout, err := time.ParseDuration(timeoutText)
	if err != nil || timeout <= 0 {
		return EmbeddingConfig{}, fmt.Errorf("EMBEDDING_TIMEOUT must be a positive duration")
	}
	config := EmbeddingConfig{
		Provider: provider, Dimension: dimension, BatchSize: batchSize, Timeout: timeout,
	}
	if provider == EmbeddingProviderOllama {
		config.BaseURL = optional("EMBEDDING_BASE_URL", defaultEmbeddingBaseURL)
		config.Model = optional("EMBEDDING_MODEL", defaultEmbeddingModel)
		if strings.TrimSpace(config.BaseURL) == "" {
			return EmbeddingConfig{}, fmt.Errorf("EMBEDDING_BASE_URL is required when EMBEDDING_PROVIDER=ollama")
		}
		if strings.TrimSpace(config.Model) == "" {
			return EmbeddingConfig{}, fmt.Errorf("EMBEDDING_MODEL is required when EMBEDDING_PROVIDER=ollama")
		}
	}
	return config, nil
}

func loadVectorConfig() (VectorConfig, error) {
	namespace := optional("VECTOR_NAMESPACE", defaultVectorNamespace)
	if strings.TrimSpace(namespace) == "" {
		return VectorConfig{}, fmt.Errorf("VECTOR_NAMESPACE must not be empty")
	}
	version := optional("VECTOR_INDEX_VERSION", defaultVectorVersion)
	if strings.TrimSpace(version) == "" {
		return VectorConfig{}, fmt.Errorf("VECTOR_INDEX_VERSION must not be empty")
	}
	exactSearch, err := strconv.ParseBool(optional("VECTOR_EXACT_SEARCH", strconv.FormatBool(defaultVectorExact)))
	if err != nil {
		return VectorConfig{}, fmt.Errorf("VECTOR_EXACT_SEARCH must be a boolean")
	}
	operationText := optional("VECTOR_OPERATION_TIMEOUT", defaultVectorOperation.String())
	operationTimeout, err := time.ParseDuration(operationText)
	if err != nil || operationTimeout <= 0 {
		return VectorConfig{}, fmt.Errorf("VECTOR_OPERATION_TIMEOUT must be a positive duration")
	}
	return VectorConfig{
		Namespace: namespace, IndexVersion: version, ExactSearch: exactSearch,
		OperationTimeout: operationTimeout,
	}, nil
}

func loadDocumentConfig() (DocumentConfig, error) {
	maxBytes, err := parsePositiveInt("DOCUMENT_MAX_FILE_BYTES", defaultDocumentBytes)
	if err != nil {
		return DocumentConfig{}, err
	}
	chunkSize, err := parsePositiveInt("DOCUMENT_CHUNK_SIZE", defaultChunkSize)
	if err != nil {
		return DocumentConfig{}, err
	}
	overlap, err := parseNonNegativeInt("DOCUMENT_CHUNK_OVERLAP", defaultChunkOverlap)
	if err != nil {
		return DocumentConfig{}, err
	}
	if overlap >= chunkSize {
		return DocumentConfig{}, fmt.Errorf("DOCUMENT_CHUNK_OVERLAP must be smaller than DOCUMENT_CHUNK_SIZE")
	}
	minChunkSize, err := parsePositiveInt("DOCUMENT_MIN_CHUNK_SIZE", defaultMinChunkSize)
	if err != nil {
		return DocumentConfig{}, err
	}
	if minChunkSize > chunkSize {
		return DocumentConfig{}, fmt.Errorf("DOCUMENT_MIN_CHUNK_SIZE must not exceed DOCUMENT_CHUNK_SIZE")
	}
	chunkVersion := optional("DOCUMENT_CHUNK_VERSION", defaultChunkVersion)
	if strings.TrimSpace(chunkVersion) == "" {
		return DocumentConfig{}, fmt.Errorf("DOCUMENT_CHUNK_VERSION must not be empty")
	}
	root := optional("DOCUMENT_ROOT", defaultDocumentRoot)
	if strings.TrimSpace(root) == "" {
		return DocumentConfig{}, fmt.Errorf("DOCUMENT_ROOT must not be empty")
	}
	return DocumentConfig{
		Root:         root,
		MaxFileBytes: int64(maxBytes),
		ChunkSize:    chunkSize,
		ChunkOverlap: overlap,
		MinChunkSize: minChunkSize,
		ChunkVersion: chunkVersion,
	}, nil
}

func loadRedisConfig() (RedisConfig, error) {
	port, err := parsePositiveInt("REDIS_PORT", defaultRedisPort)
	if err != nil || port > 65535 {
		return RedisConfig{}, fmt.Errorf("REDIS_PORT must be an integer between 1 and 65535")
	}
	password, err := required("REDIS_PASSWORD")
	if err != nil {
		return RedisConfig{}, err
	}
	database, err := parseNonNegativeInt("REDIS_DB", defaultRedisDB)
	if err != nil {
		return RedisConfig{}, err
	}
	timeoutText := optional("REDIS_CONNECT_TIMEOUT", defaultRedisTimeout.String())
	timeout, err := time.ParseDuration(timeoutText)
	if err != nil || timeout <= 0 {
		return RedisConfig{}, fmt.Errorf("REDIS_CONNECT_TIMEOUT must be a positive duration")
	}
	operationText := optional("REDIS_OPERATION_TIMEOUT", defaultRedisOperation.String())
	operationTimeout, err := time.ParseDuration(operationText)
	if err != nil || operationTimeout <= 0 {
		return RedisConfig{}, fmt.Errorf("REDIS_OPERATION_TIMEOUT must be a positive duration")
	}
	poolSize, err := parsePositiveInt("REDIS_POOL_SIZE", defaultRedisPoolSize)
	if err != nil {
		return RedisConfig{}, err
	}
	ttlText := optional("REDIS_CONTEXT_TTL", defaultRedisContextTTL.String())
	ttl, err := time.ParseDuration(ttlText)
	if err != nil || ttl <= 0 {
		return RedisConfig{}, fmt.Errorf("REDIS_CONTEXT_TTL must be a positive duration")
	}
	return RedisConfig{
		Host:             optional("REDIS_HOST", defaultRedisHost),
		Port:             port,
		Password:         password,
		DB:               database,
		ConnectTimeout:   timeout,
		OperationTimeout: operationTimeout,
		PoolSize:         poolSize,
		ContextTTL:       ttl,
	}, nil
}

func loadContextConfig() (ContextConfig, error) {
	maxMessages, err := parseNonNegativeInt("CONTEXT_MAX_HISTORY_MESSAGES", defaultContextMessages)
	if err != nil {
		return ContextConfig{}, err
	}
	maxTokens, err := parsePositiveInt("CONTEXT_MAX_INPUT_TOKENS", defaultContextTokens)
	if err != nil {
		return ContextConfig{}, err
	}
	overhead, err := parseNonNegativeInt("CONTEXT_MESSAGE_OVERHEAD", defaultMessageOverhead)
	if err != nil {
		return ContextConfig{}, err
	}
	return ContextConfig{
		MaxHistoryMessages: maxMessages,
		MaxInputTokens:     maxTokens,
		MessageOverhead:    overhead,
	}, nil
}

func loadMySQLConfig() (MySQLConfig, error) {
	port, err := parsePositiveInt("MYSQL_PORT", defaultMySQLPort)
	if err != nil || port > 65535 {
		return MySQLConfig{}, fmt.Errorf("MYSQL_PORT must be an integer between 1 and 65535")
	}
	password, err := required("MYSQL_PASSWORD")
	if err != nil {
		return MySQLConfig{}, err
	}

	timeoutText := optional("MYSQL_CONNECT_TIMEOUT", defaultMySQLTimeout.String())
	timeout, err := time.ParseDuration(timeoutText)
	if err != nil || timeout <= 0 {
		return MySQLConfig{}, fmt.Errorf("MYSQL_CONNECT_TIMEOUT must be a positive duration")
	}
	maxOpen, err := parsePositiveInt("MYSQL_MAX_OPEN_CONNS", defaultMySQLMaxOpen)
	if err != nil {
		return MySQLConfig{}, err
	}
	maxIdle, err := parseNonNegativeInt("MYSQL_MAX_IDLE_CONNS", defaultMySQLMaxIdle)
	if err != nil {
		return MySQLConfig{}, err
	}
	if maxIdle > maxOpen {
		return MySQLConfig{}, fmt.Errorf("MYSQL_MAX_IDLE_CONNS must not exceed MYSQL_MAX_OPEN_CONNS")
	}
	lifetimeText := optional("MYSQL_CONN_MAX_LIFETIME", defaultMySQLLifetime.String())
	lifetime, err := time.ParseDuration(lifetimeText)
	if err != nil || lifetime <= 0 {
		return MySQLConfig{}, fmt.Errorf("MYSQL_CONN_MAX_LIFETIME must be a positive duration")
	}

	return MySQLConfig{
		Host:            optional("MYSQL_HOST", defaultMySQLHost),
		Port:            port,
		Database:        optional("MYSQL_DATABASE", defaultMySQLDatabase),
		User:            optional("MYSQL_USER", defaultMySQLUser),
		Password:        password,
		ConnectTimeout:  timeout,
		MaxOpenConns:    maxOpen,
		MaxIdleConns:    maxIdle,
		ConnMaxLifetime: lifetime,
	}, nil
}

func loadLLMConfig() (LLMConfig, error) {
	provider := strings.ToLower(optional("LLM_PROVIDER", defaultLLMProvider))
	if provider != LLMProviderFake && provider != LLMProviderDeepSeek {
		return LLMConfig{}, fmt.Errorf("LLM_PROVIDER must be one of fake, deepseek")
	}

	baseURL := optional("LLM_BASE_URL", defaultLLMBaseURL)
	model := optional("LLM_MODEL", defaultLLMModel)
	apiKey := strings.TrimSpace(os.Getenv("LLM_API_KEY"))
	if provider == LLMProviderDeepSeek {
		if strings.TrimSpace(baseURL) == "" {
			return LLMConfig{}, fmt.Errorf("LLM_BASE_URL is required when LLM_PROVIDER=deepseek")
		}
		if apiKey == "" {
			return LLMConfig{}, fmt.Errorf("LLM_API_KEY is required when LLM_PROVIDER=deepseek")
		}
		if strings.TrimSpace(model) == "" {
			return LLMConfig{}, fmt.Errorf("LLM_MODEL is required when LLM_PROVIDER=deepseek")
		}
	}

	timeoutText := optional("LLM_TIMEOUT", defaultLLMTimeout.String())
	timeout, err := time.ParseDuration(timeoutText)
	if err != nil || timeout <= 0 {
		return LLMConfig{}, fmt.Errorf("LLM_TIMEOUT must be a positive duration")
	}

	maxTokensText := optional("LLM_MAX_TOKENS", strconv.Itoa(defaultLLMMaxTokens))
	maxTokens, err := strconv.Atoi(maxTokensText)
	if err != nil || maxTokens <= 0 {
		return LLMConfig{}, fmt.Errorf("LLM_MAX_TOKENS must be a positive integer")
	}

	return LLMConfig{
		Provider:  provider,
		BaseURL:   baseURL,
		APIKey:    apiKey,
		Model:     model,
		Timeout:   timeout,
		MaxTokens: maxTokens,
	}, nil
}

func required(name string) (string, error) {
	value, ok := os.LookupEnv(name)
	value = strings.TrimSpace(value)
	if !ok || value == "" {
		return "", fmt.Errorf("%s is required", name)
	}
	return value, nil
}

func optional(name, fallback string) string {
	value, ok := os.LookupEnv(name)
	value = strings.TrimSpace(value)
	if !ok || value == "" {
		return fallback
	}
	return value
}

func parsePositiveInt(name string, fallback int) (int, error) {
	value, err := strconv.Atoi(optional(name, strconv.Itoa(fallback)))
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%s must be a positive integer", name)
	}
	return value, nil
}

func parseNonNegativeInt(name string, fallback int) (int, error) {
	value, err := strconv.Atoi(optional(name, strconv.Itoa(fallback)))
	if err != nil || value < 0 {
		return 0, fmt.Errorf("%s must be a non-negative integer", name)
	}
	return value, nil
}

func validLogLevel(level string) bool {
	switch level {
	case "debug", "info", "warn", "error":
		return true
	default:
		return false
	}
}
