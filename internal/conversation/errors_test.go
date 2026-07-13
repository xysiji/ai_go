package conversation

import (
	"errors"
	"fmt"
	"testing"
)

func TestErrorLayerOf(t *testing.T) {
	cause := errors.New("upstream")
	err := fmt.Errorf("stream failed: %w", withLayer(ErrorLayerModel, cause))
	if !errors.Is(err, cause) {
		t.Fatal("layered error must preserve errors.Is")
	}
	if got := ErrorLayerOf(err); got != ErrorLayerModel {
		t.Fatalf("ErrorLayerOf() = %q, want %q", got, ErrorLayerModel)
	}
	if got := ErrorLayerOf(ErrRAGUnavailable); got != ErrorLayerRAG {
		t.Fatalf("RAG layer = %q, want %q", got, ErrorLayerRAG)
	}
}
