// Package openaicompat adapts an OpenAI-compatible Chat Completions API to the
// application's provider contract.
package openaicompat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"ai_go/internal/llm"
)

const maxErrorBodyBytes = 64 << 10

type Config struct {
	BaseURL         string
	APIKey          string
	Model           string
	MaxTokens       int
	DisableThinking bool
	Client          *http.Client
}

type Provider struct {
	endpoint        string
	apiKey          string
	model           string
	maxTokens       int
	disableThinking bool
	client          *http.Client
}

func New(config Config) (*Provider, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(config.BaseURL), "/")
	parsedURL, err := url.Parse(baseURL)
	if err != nil || parsedURL.Scheme == "" || parsedURL.Host == "" {
		return nil, fmt.Errorf("OpenAI-compatible base URL must be an absolute URL")
	}
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return nil, fmt.Errorf("OpenAI-compatible base URL must use http or https")
	}
	if strings.TrimSpace(config.APIKey) == "" {
		return nil, fmt.Errorf("OpenAI-compatible API key is required")
	}
	if strings.TrimSpace(config.Model) == "" {
		return nil, fmt.Errorf("OpenAI-compatible model is required")
	}
	if config.MaxTokens <= 0 {
		return nil, fmt.Errorf("OpenAI-compatible max tokens must be positive")
	}
	if config.Client == nil {
		return nil, fmt.Errorf("OpenAI-compatible HTTP client is required")
	}

	return &Provider{
		endpoint:        baseURL + "/chat/completions",
		apiKey:          strings.TrimSpace(config.APIKey),
		model:           strings.TrimSpace(config.Model),
		maxTokens:       config.MaxTokens,
		disableThinking: config.DisableThinking,
		client:          config.Client,
	}, nil
}

type chatCompletionRequest struct {
	Model     string          `json:"model"`
	Messages  []chatMessage   `json:"messages"`
	Stream    bool            `json:"stream"`
	MaxTokens int             `json:"max_tokens"`
	Thinking  *thinkingConfig `json:"thinking,omitempty"`
}

type thinkingConfig struct {
	Type string `json:"type"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (p *Provider) Stream(ctx context.Context, request llm.ChatRequest) (llm.Stream, error) {
	if ctx == nil {
		return nil, fmt.Errorf("request context is required")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	messages, err := mapMessages(request.Messages)
	if err != nil {
		return nil, err
	}
	payload := chatCompletionRequest{
		Model:     p.model,
		Messages:  messages,
		Stream:    true,
		MaxTokens: p.maxTokens,
	}
	if p.disableThinking {
		payload.Thinking = &thinkingConfig{Type: "disabled"}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode chat completion request: %w", err)
	}

	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create chat completion request: %w", err)
	}
	httpRequest.Header.Set("Authorization", "Bearer "+p.apiKey)
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Accept", "text/event-stream")

	response, err := p.client.Do(httpRequest)
	if err != nil {
		return nil, fmt.Errorf("send chat completion request: %w", err)
	}
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		defer response.Body.Close()
		return nil, p.decodeHTTPError(response)
	}

	return newStream(ctx, response.Body, p.apiKey), nil
}

func mapMessages(messages []llm.Message) ([]chatMessage, error) {
	if len(messages) == 0 {
		return nil, fmt.Errorf("chat request requires at least one message")
	}

	mapped := make([]chatMessage, 0, len(messages))
	for index, message := range messages {
		switch message.Role {
		case llm.RoleSystem, llm.RoleUser, llm.RoleAssistant:
		default:
			return nil, fmt.Errorf("message %d has unsupported role %q", index, message.Role)
		}
		if strings.TrimSpace(message.Content) == "" {
			return nil, fmt.Errorf("message %d content is required", index)
		}
		mapped = append(mapped, chatMessage{
			Role:    string(message.Role),
			Content: message.Content,
		})
	}
	return mapped, nil
}

type errorResponse struct {
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (p *Provider) decodeHTTPError(response *http.Response) error {
	body, readErr := io.ReadAll(io.LimitReader(response.Body, maxErrorBodyBytes))
	message := http.StatusText(response.StatusCode)
	if readErr == nil {
		var payload errorResponse
		if json.Unmarshal(body, &payload) == nil && strings.TrimSpace(payload.Error.Message) != "" {
			message = payload.Error.Message
		}
	}
	message = redact(message, p.apiKey)
	return fmt.Errorf("chat completion returned HTTP %d: %s", response.StatusCode, message)
}

func redact(value, secret string) string {
	if secret == "" {
		return value
	}
	return strings.ReplaceAll(value, secret, "[REDACTED]")
}
