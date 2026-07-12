package llm

import (
	"context"
	"errors"
	"testing"
)

func TestRegistryCreatesRegisteredProvider(t *testing.T) {
	registry := NewRegistry()
	want := stubRegistryProvider{}
	if err := registry.Register(" DeepSeek ", func() (Provider, error) {
		return want, nil
	}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	got, err := registry.Create("deepseek")
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if got == nil {
		t.Fatal("Create() provider = nil")
	}
}

func TestRegistryRejectsDuplicateName(t *testing.T) {
	registry := NewRegistry()
	factory := func() (Provider, error) { return stubRegistryProvider{}, nil }
	if err := registry.Register("fake", factory); err != nil {
		t.Fatalf("first Register() error = %v", err)
	}
	if err := registry.Register("fake", factory); err == nil {
		t.Fatal("second Register() error = nil")
	}
}

func TestRegistryRejectsUnknownProvider(t *testing.T) {
	_, err := NewRegistry().Create("missing")
	if err == nil {
		t.Fatal("Create() error = nil")
	}
}

func TestRegistryWrapsFactoryError(t *testing.T) {
	registry := NewRegistry()
	want := errors.New("factory failed")
	if err := registry.Register("broken", func() (Provider, error) {
		return nil, want
	}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	_, err := registry.Create("broken")
	if !errors.Is(err, want) {
		t.Fatalf("Create() error = %v, want wrapped factory error", err)
	}
}

type stubRegistryProvider struct{}

func (stubRegistryProvider) Stream(context.Context, ChatRequest) (Stream, error) {
	return nil, nil
}
