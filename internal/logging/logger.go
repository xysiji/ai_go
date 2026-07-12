package logging

import (
	"fmt"
	"io"
	"log/slog"
	"strings"
)

// New creates the application's structured JSON logger.
func New(level string, output io.Writer) (*slog.Logger, error) {
	if output == nil {
		return nil, fmt.Errorf("log output is required")
	}

	var slogLevel slog.Level
	if err := slogLevel.UnmarshalText([]byte(strings.ToUpper(level))); err != nil {
		return nil, fmt.Errorf("parse log level %q: %w", level, err)
	}

	handler := slog.NewJSONHandler(output, &slog.HandlerOptions{
		Level: slogLevel,
	})
	return slog.New(handler), nil
}
