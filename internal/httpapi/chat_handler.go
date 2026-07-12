package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"ai_go/internal/llm"

	"github.com/gin-gonic/gin"
)

var (
	ErrChatServiceRequired  = errors.New("chat service is required")
	ErrLoggerRequired       = errors.New("logger is required")
	ErrProviderNameRequired = errors.New("provider name is required")
)

type ChatStreamer interface {
	Stream(ctx context.Context, question string, emit func(llm.StreamEvent) error) error
}

type ChatHandler struct {
	service      ChatStreamer
	logger       *slog.Logger
	providerName string
}

func NewChatHandler(service ChatStreamer, logger *slog.Logger, providerName string) (*ChatHandler, error) {
	if service == nil {
		return nil, ErrChatServiceRequired
	}
	if logger == nil {
		return nil, ErrLoggerRequired
	}
	if strings.TrimSpace(providerName) == "" {
		return nil, ErrProviderNameRequired
	}
	return &ChatHandler{
		service:      service,
		logger:       logger,
		providerName: providerName,
	}, nil
}

func RegisterChatRoutes(router *gin.Engine, handler *ChatHandler) {
	router.POST("/api/v1/chat/stream", handler.Stream)
}

type streamChatRequest struct {
	Question string `json:"question"`
}

type streamMetaData struct {
	Provider string `json:"provider"`
}

type streamDeltaData struct {
	Content string `json:"content"`
}

type streamDoneData struct {
	FinishReason string `json:"finish_reason"`
}

type streamErrorData struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (h *ChatHandler) Stream(c *gin.Context) {
	var request streamChatRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "request body must be valid JSON")
		return
	}
	if strings.TrimSpace(request.Question) == "" {
		writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "question is required")
		return
	}

	encoder, err := NewSSEEncoder(c.Writer)
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "create_sse_encoder_failed", "error", err)
		writeError(c, http.StatusInternalServerError, "STREAM_UNSUPPORTED", "streaming is not supported")
		return
	}
	encoder.Start()

	if err := encoder.Send("meta", streamMetaData{Provider: h.providerName}); err != nil {
		h.logger.WarnContext(c.Request.Context(), "send_sse_meta_failed", "error", err)
		return
	}

	err = h.service.Stream(c.Request.Context(), request.Question, func(event llm.StreamEvent) error {
		switch event.Type {
		case llm.EventTextDelta:
			return encoder.Send("delta", streamDeltaData{Content: event.TextDelta})
		case llm.EventCompleted:
			return encoder.Send("done", streamDoneData{FinishReason: event.FinishReason})
		default:
			return fmt.Errorf("unsupported stream event %q", event.Type)
		}
	})
	if err == nil {
		return
	}

	if c.Request.Context().Err() != nil || errors.Is(err, context.Canceled) {
		h.logger.InfoContext(c.Request.Context(), "chat_stream_cancelled")
		return
	}

	h.logger.ErrorContext(c.Request.Context(), "chat_stream_failed", "error", err)
	if sendErr := encoder.Send("error", streamErrorData{
		Code:    "STREAM_ERROR",
		Message: "stream interrupted",
	}); sendErr != nil {
		h.logger.WarnContext(c.Request.Context(), "send_sse_error_failed", "error", sendErr)
	}
}
