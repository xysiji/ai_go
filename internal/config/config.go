package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultHTTPHost        = "127.0.0.1"
	defaultLogLevel        = "info"
	defaultShutdownTimeout = 5 * time.Second
	defaultLLMProvider     = "fake"
	defaultLLMBaseURL      = "https://api.deepseek.com"
	defaultLLMModel        = "deepseek-v4-flash"
	defaultLLMTimeout      = 30 * time.Second
	defaultLLMMaxTokens    = 512
)

const (
	LLMProviderFake     = "fake"
	LLMProviderDeepSeek = "deepseek"
)

type LLMConfig struct {
	Provider  string
	BaseURL   string
	APIKey    string
	Model     string
	Timeout   time.Duration
	MaxTokens int
}

type Config struct {
	AppName         string
	HTTPHost        string
	HTTPPort        int
	LogLevel        string
	ShutdownTimeout time.Duration
	LLM             LLMConfig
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

	llmConfig, err := loadLLMConfig()
	if err != nil {
		return Config{}, err
	}

	return Config{
		AppName:         appName,
		HTTPHost:        host,
		HTTPPort:        port,
		LogLevel:        logLevel,
		ShutdownTimeout: shutdownTimeout,
		LLM:             llmConfig,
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

func validLogLevel(level string) bool {
	switch level {
	case "debug", "info", "warn", "error":
		return true
	default:
		return false
	}
}
