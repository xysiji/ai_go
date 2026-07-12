package config

import (
	"strings"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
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
}

func TestLoadUsesOptionalDefaults(t *testing.T) {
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
	t.Setenv("APP_NAME", "ai_go")
	t.Setenv("HTTP_PORT", "70000")

	_, err := Load()
	if err == nil || !strings.Contains(err.Error(), "HTTP_PORT") {
		t.Fatalf("Load() error = %v, want invalid HTTP_PORT error", err)
	}
}
