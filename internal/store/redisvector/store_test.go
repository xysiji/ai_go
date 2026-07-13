package redisvector

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestNewRejectsInvalidConfig(t *testing.T) {
	if _, err := New(nil, Config{}); err == nil {
		t.Fatal("New() error = nil")
	}
}

func TestEncodeFP32UsesLittleEndian(t *testing.T) {
	encoded := encodeFP32([]float32{1, -0.5})
	if len(encoded) != 8 {
		t.Fatalf("encoded length = %d", len(encoded))
	}
	if value := math.Float32frombits(binary.LittleEndian.Uint32(encoded[:4])); value != 1 {
		t.Fatalf("first value = %f", value)
	}
	if value := math.Float32frombits(binary.LittleEndian.Uint32(encoded[4:])); value != -0.5 {
		t.Fatalf("second value = %f", value)
	}
}

func TestManifestFingerprintChangesWithCompatibilityFields(t *testing.T) {
	base := map[string]string{
		"index_version": "v1", "embedding_model": "fake", "dimension": "2",
		"chunk_version": "v1", "algorithm": "redis-vector-set-hnsw",
		"distance": "cosine", "storage": "fp32-noquant",
	}
	first := manifestFingerprint(base)
	base["dimension"] = "3"
	if first == manifestFingerprint(base) {
		t.Fatal("fingerprint did not change with dimension")
	}
}
