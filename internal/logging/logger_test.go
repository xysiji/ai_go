package logging

import (
	"bytes"
	"strings"
	"testing"
)

func TestNewWritesStructuredLog(t *testing.T) {
	var output bytes.Buffer
	logger, err := New("info", &output)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	logger.Info("service ready", "port", 8080)

	got := output.String()
	if !strings.Contains(got, `"msg":"service ready"`) {
		t.Fatalf("log output %q does not contain message", got)
	}
	if !strings.Contains(got, `"port":8080`) {
		t.Fatalf("log output %q does not contain structured field", got)
	}
}

func TestNewRejectsInvalidLevel(t *testing.T) {
	var output bytes.Buffer
	if _, err := New("verbose", &output); err == nil {
		t.Fatal("New() error = nil, want invalid level error")
	}
}
