package llm

import (
	"fmt"
	"strings"
)

type Factory func() (Provider, error)

type Registry struct {
	factories map[string]Factory
}

func NewRegistry() *Registry {
	return &Registry{factories: make(map[string]Factory)}
}

func (r *Registry) Register(name string, factory Factory) error {
	name = strings.TrimSpace(strings.ToLower(name))
	if name == "" {
		return fmt.Errorf("provider name is required")
	}
	if factory == nil {
		return fmt.Errorf("provider factory for %q is required", name)
	}
	if _, exists := r.factories[name]; exists {
		return fmt.Errorf("provider %q is already registered", name)
	}

	r.factories[name] = factory
	return nil
}

func (r *Registry) Create(name string) (Provider, error) {
	name = strings.TrimSpace(strings.ToLower(name))
	factory, exists := r.factories[name]
	if !exists {
		return nil, fmt.Errorf("provider %q is not registered", name)
	}

	provider, err := factory()
	if err != nil {
		return nil, fmt.Errorf("create provider %q: %w", name, err)
	}
	if provider == nil {
		return nil, fmt.Errorf("provider factory %q returned nil", name)
	}
	return provider, nil
}
