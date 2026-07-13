package evals

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ai_go/internal/document"
)

type evaluationFile struct {
	Version int              `json:"version"`
	Fixture string           `json:"fixture"`
	Cases   []evaluationCase `json:"cases"`
}

type evaluationCase struct {
	ID       string             `json:"id"`
	Type     string             `json:"type"`
	Question string             `json:"question"`
	Expected evaluationExpected `json:"expected"`
}

type evaluationExpected struct {
	Filename             string   `json:"filename"`
	Heading              string   `json:"heading"`
	ContentContains      []string `json:"content_contains"`
	InsufficientEvidence bool     `json:"insufficient_evidence"`
}

func TestRAGCasesAreValid(t *testing.T) {
	data, err := os.ReadFile("rag_cases.json")
	if err != nil {
		t.Fatalf("read rag_cases.json: %v", err)
	}
	var evaluations evaluationFile
	if err := json.Unmarshal(data, &evaluations); err != nil {
		t.Fatalf("decode rag_cases.json: %v", err)
	}
	if evaluations.Version != 1 || evaluations.Fixture == "" {
		t.Fatalf("invalid evaluation metadata: %+v", evaluations)
	}
	fixturePath := filepath.Join("..", filepath.FromSlash(evaluations.Fixture))
	if _, err := os.Stat(fixturePath); err != nil {
		t.Fatalf("stat evaluation fixture: %v", err)
	}
	wantedTypes := map[string]bool{
		"answerable":   false,
		"partial":      false,
		"unanswerable": false,
	}
	seenIDs := make(map[string]struct{}, len(evaluations.Cases))
	for _, testCase := range evaluations.Cases {
		if testCase.ID == "" || testCase.Question == "" {
			t.Fatalf("evaluation case is missing id or question: %+v", testCase)
		}
		if _, duplicate := seenIDs[testCase.ID]; duplicate {
			t.Fatalf("duplicate evaluation id %q", testCase.ID)
		}
		seenIDs[testCase.ID] = struct{}{}
		if _, known := wantedTypes[testCase.Type]; !known {
			t.Fatalf("unknown evaluation type %q", testCase.Type)
		}
		wantedTypes[testCase.Type] = true
		if testCase.Type == "unanswerable" && !testCase.Expected.InsufficientEvidence {
			t.Fatalf("unanswerable case %q must require insufficient evidence", testCase.ID)
		}
		if testCase.Type == "answerable" && len(testCase.Expected.ContentContains) == 0 {
			t.Fatalf("answerable case %q must declare expected content", testCase.ID)
		}
	}
	for caseType, found := range wantedTypes {
		if !found {
			t.Fatalf("evaluation set does not contain type %q", caseType)
		}
	}
}

func TestAnswerableCasesMatchGoldenChunks(t *testing.T) {
	data, err := os.ReadFile("rag_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var evaluations evaluationFile
	if err := json.Unmarshal(data, &evaluations); err != nil {
		t.Fatal(err)
	}
	fixturePath := filepath.Join("..", filepath.FromSlash(evaluations.Fixture))
	registry, err := document.NewDefaultExtractorRegistry()
	if err != nil {
		t.Fatal(err)
	}
	loader, err := document.NewFileLoader(document.FileLoaderConfig{
		Root:         filepath.Dir(fixturePath),
		MaxFileBytes: 5 * 1024 * 1024,
	}, registry)
	if err != nil {
		t.Fatal(err)
	}
	chunker, err := document.NewSemanticChunker(document.ChunkerConfig{
		Size: 800, Overlap: 120, MinSize: 120, Version: "v1",
	})
	if err != nil {
		t.Fatal(err)
	}
	processor, err := document.NewProcessor(loader, chunker)
	if err != nil {
		t.Fatal(err)
	}
	result, err := processor.Process(context.Background(), filepath.Base(fixturePath))
	if err != nil {
		t.Fatal(err)
	}

	for _, testCase := range evaluations.Cases {
		if testCase.Expected.InsufficientEvidence {
			for _, chunk := range result.Chunks {
				if strings.Contains(chunk.Content, "咖啡") {
					t.Fatalf("unanswerable case %q unexpectedly exists in golden fixture", testCase.ID)
				}
			}
			continue
		}
		matched := false
		for _, chunk := range result.Chunks {
			if chunk.Filename != testCase.Expected.Filename || chunk.Heading != testCase.Expected.Heading {
				continue
			}
			matched = containsAll(chunk.Content, testCase.Expected.ContentContains)
			if matched {
				break
			}
		}
		if !matched {
			for _, chunk := range result.Chunks {
				t.Logf("golden chunk: heading=%q content=%q", chunk.Heading, chunk.Content)
			}
			t.Fatalf("case %q does not match any deterministic golden chunk", testCase.ID)
		}
	}
}

func containsAll(content string, values []string) bool {
	for _, value := range values {
		if !strings.Contains(content, value) {
			return false
		}
	}
	return true
}
