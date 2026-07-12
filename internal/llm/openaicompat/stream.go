package openaicompat

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"ai_go/internal/llm"
)

const maxStreamLineBytes = 1 << 20

var ErrUnexpectedEOF = errors.New("model stream ended before [DONE]")

type stream struct {
	ctx           context.Context
	body          io.ReadCloser
	scanner       *bufio.Scanner
	apiKey        string
	currentEvent  llm.StreamEvent
	finishReason  string
	streamError   error
	completedSent bool
	closed        bool
}

func newStream(ctx context.Context, body io.ReadCloser, apiKey string) *stream {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 4096), maxStreamLineBytes)
	return &stream{
		ctx:     ctx,
		body:    body,
		scanner: scanner,
		apiKey:  apiKey,
	}
}

type streamChunk struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (s *stream) Next() bool {
	if s.closed || s.streamError != nil || s.completedSent {
		return false
	}

	for s.scanner.Scan() {
		line := strings.TrimSpace(s.scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") || !strings.HasPrefix(line, "data:") {
			continue
		}

		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			finishReason := s.finishReason
			if finishReason == "" {
				finishReason = "stop"
			}
			s.currentEvent = llm.StreamEvent{
				Type:         llm.EventCompleted,
				FinishReason: finishReason,
			}
			s.completedSent = true
			return true
		}

		var chunk streamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			s.streamError = fmt.Errorf("decode model stream event: %w", err)
			return false
		}
		if strings.TrimSpace(chunk.Error.Message) != "" {
			s.streamError = fmt.Errorf("model stream error: %s", redact(chunk.Error.Message, s.apiKey))
			return false
		}
		if len(chunk.Choices) == 0 {
			continue
		}

		choice := chunk.Choices[0]
		if choice.FinishReason != "" {
			s.finishReason = choice.FinishReason
		}
		if choice.Delta.Content == "" {
			continue
		}

		s.currentEvent = llm.StreamEvent{
			Type:      llm.EventTextDelta,
			TextDelta: choice.Delta.Content,
		}
		return true
	}

	if err := s.ctx.Err(); err != nil {
		s.streamError = err
	} else if err := s.scanner.Err(); err != nil {
		s.streamError = fmt.Errorf("read model stream: %w", err)
	} else {
		s.streamError = ErrUnexpectedEOF
	}
	return false
}

func (s *stream) Event() llm.StreamEvent {
	return s.currentEvent
}

func (s *stream) Err() error {
	return s.streamError
}

func (s *stream) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	return s.body.Close()
}
