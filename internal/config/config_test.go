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

func TestLoadRequiresRedisPassword(t *testing.T) {
	t.Setenv("APP_NAME", "ai_go")
	t.Setenv("HTTP_PORT", "8080")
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
}
