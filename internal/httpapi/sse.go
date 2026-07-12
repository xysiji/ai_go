package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

var (
	ErrStreamingUnsupported = errors.New("response writer does not support streaming")
	ErrInvalidEventName     = errors.New("invalid SSE event name")
)

type SSEEncoder struct {
	writer  http.ResponseWriter
	flusher http.Flusher
}

func NewSSEEncoder(writer http.ResponseWriter) (*SSEEncoder, error) {
	flusher, ok := writer.(http.Flusher)
	if !ok {
		return nil, ErrStreamingUnsupported
	}
	return &SSEEncoder{writer: writer, flusher: flusher}, nil
}

func (e *SSEEncoder) Start() {
	header := e.writer.Header()
	header.Set("Content-Type", "text/event-stream; charset=utf-8")
	header.Set("Cache-Control", "no-cache")
	header.Set("Connection", "keep-alive")
	header.Set("X-Accel-Buffering", "no")
	e.writer.WriteHeader(http.StatusOK)
}

func (e *SSEEncoder) Send(eventName string, data any) error {
	if strings.TrimSpace(eventName) == "" || strings.ContainsAny(eventName, "\r\n") {
		return ErrInvalidEventName
	}

	payload, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("marshal SSE data: %w", err)
	}

	frame := fmt.Sprintf("event: %s\ndata: %s\n\n", eventName, payload)
	if _, err := e.writer.Write([]byte(frame)); err != nil {
		return fmt.Errorf("write SSE frame: %w", err)
	}
	e.flusher.Flush()
	return nil
}
