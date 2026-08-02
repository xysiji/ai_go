package embedding

import (
	"errors"
	"testing"
)

func TestNewCreatesFakeEmbedder(t *testing.T) {
	embedder, err := New(Config{Provider: ProviderFake, Dimension: 24})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	if embedder.ModelName() != DefaultFakeModelName || embedder.Dimension() != 24 {
		t.Fatalf("New() embedder = %s/%d", embedder.ModelName(), embedder.Dimension())
	}
}

func TestNewRejectsUnknownProvider(t *testing.T) {
	if _, err := New(Config{Provider: "unknown", Dimension: 8}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("New() error = %v, want ErrInvalidConfig", err)
	}
}
