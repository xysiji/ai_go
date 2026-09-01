package openapi

import (
	"testing"

	"github.com/goccy/go-yaml"
)

func TestDocumentIsValidOpenAPIYAML(t *testing.T) {
	var parsed map[string]any
	if err := yaml.Unmarshal(Document, &parsed); err != nil {
		t.Fatalf("parse embedded OpenAPI document: %v", err)
	}
	if parsed["openapi"] != "3.1.0" {
		t.Fatalf("openapi version = %v", parsed["openapi"])
	}
	paths, ok := parsed["paths"].(map[string]any)
	if !ok || len(paths) < 8 {
		t.Fatalf("OpenAPI paths = %#v", parsed["paths"])
	}
}
