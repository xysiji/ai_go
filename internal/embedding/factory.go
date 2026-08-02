package embedding

import (
	"fmt"
	"net/http"
	"strings"
)

// Config contains the provider-specific values needed to build an Embedder.
// Application code depends on the returned interface instead of a concrete
// local or remote embedding implementation.
type Config struct {
	Provider  string
	BaseURL   string
	Model     string
	Dimension int
	Client    *http.Client
}

func New(config Config) (Embedder, error) {
	switch strings.ToLower(strings.TrimSpace(config.Provider)) {
	case ProviderFake:
		return NewFake(config.Dimension)
	case ProviderOllama:
		return NewOllama(OllamaConfig{
			BaseURL:   config.BaseURL,
			Model:     config.Model,
			Dimension: config.Dimension,
			Client:    config.Client,
		})
	default:
		return nil, fmt.Errorf("%w: unsupported provider %q", ErrInvalidConfig, config.Provider)
	}
}
