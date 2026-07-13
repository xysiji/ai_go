package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ai_go/internal/conversation"
	"ai_go/internal/llm"

	"github.com/gin-gonic/gin"
)

var (
	ErrSessionServiceRequired = errors.New("session service is required")
	ErrSessionLoggerRequired  = errors.New("session logger is required")
	ErrProviderNameRequired   = errors.New("provider name is required")
)

type SessionService interface {
	CreateSession(ctx context.Context, title string) (conversation.Session, error)
	ListSessions(ctx context.Context) ([]conversation.Session, error)
	ListMessages(ctx context.Context, sessionID uint64) ([]conversation.Message, error)
	PrepareStream(ctx context.Context, sessionID uint64, question string) (conversation.PreparedStream, error)
}

type SessionHandler struct {
	service      SessionService
	logger       *slog.Logger
	providerName string
}

func NewSessionHandler(
	service SessionService,
	logger *slog.Logger,
	providerName string,
) (*SessionHandler, error) {
	if service == nil {
		return nil, ErrSessionServiceRequired
	}
	if logger == nil {
		return nil, ErrSessionLoggerRequired
	}
	if strings.TrimSpace(providerName) == "" {
		return nil, ErrProviderNameRequired
	}
	return &SessionHandler{
		service:      service,
		logger:       logger,
		providerName: strings.TrimSpace(providerName),
	}, nil
}

func RegisterSessionRoutes(router *gin.Engine, handler *SessionHandler) {
	router.GET("/api/v1/sessions", handler.ListSessions)
	router.POST("/api/v1/sessions", handler.CreateSession)
	router.GET("/api/v1/sessions/:id/messages", handler.ListMessages)
	router.POST("/api/v1/sessions/:id/stream", handler.Stream)
}

type createSessionRequest struct {
	Title string `json:"title"`
}

type streamSessionRequest struct {
	Question string `json:"question"`
}

type sessionData struct {
	ID        uint64    `json:"id"`
	Title     string    `json:"title"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type messageData struct {
	ID        uint64                     `json:"id"`
	SessionID uint64                     `json:"session_id"`
	Role      conversation.Role          `json:"role"`
	Content   string                     `json:"content"`
	Status    conversation.MessageStatus `json:"status"`
	Model     string                     `json:"model"`
	CreatedAt time.Time                  `json:"created_at"`
	UpdatedAt time.Time                  `json:"updated_at"`
}

type sessionListData struct {
	Sessions []sessionData `json:"sessions"`
}

type sessionMessagesData struct {
	Messages []messageData `json:"messages"`
}

type sessionStreamMetaData struct {
	Provider           string `json:"provider"`
	SessionID          uint64 `json:"session_id"`
	UserMessageID      uint64 `json:"user_message_id"`
	AssistantMessageID uint64 `json:"assistant_message_id"`
}

type sessionStreamDoneData struct {
	FinishReason string `json:"finish_reason"`
	MessageID    uint64 `json:"message_id"`
}

type streamDeltaData struct {
	Content string `json:"content"`
}

type streamErrorData struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (h *SessionHandler) CreateSession(c *gin.Context) {
	var request createSessionRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "request body must be valid JSON")
		return
	}
	session, err := h.service.CreateSession(c.Request.Context(), request.Title)
	if err != nil {
		h.writeServiceError(c, err, "create_session_failed")
		return
	}
	c.JSON(http.StatusCreated, mapSessionData(session))
}

func (h *SessionHandler) ListSessions(c *gin.Context) {
	sessions, err := h.service.ListSessions(c.Request.Context())
	if err != nil {
		h.writeServiceError(c, err, "list_sessions_failed")
		return
	}
	data := make([]sessionData, 0, len(sessions))
	for _, session := range sessions {
		data = append(data, mapSessionData(session))
	}
	c.JSON(http.StatusOK, sessionListData{Sessions: data})
}

func (h *SessionHandler) ListMessages(c *gin.Context) {
	sessionID, ok := parseSessionID(c)
	if !ok {
		return
	}
	messages, err := h.service.ListMessages(c.Request.Context(), sessionID)
	if err != nil {
		h.writeServiceError(c, err, "list_session_messages_failed")
		return
	}
	data := make([]messageData, 0, len(messages))
	for _, message := range messages {
		data = append(data, mapMessageData(message))
	}
	c.JSON(http.StatusOK, sessionMessagesData{Messages: data})
}

func (h *SessionHandler) Stream(c *gin.Context) {
	sessionID, ok := parseSessionID(c)
	if !ok {
		return
	}
	var request streamSessionRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "request body must be valid JSON")
		return
	}

	encoder, err := NewSSEEncoder(c.Writer)
	if err != nil {
		h.logger.ErrorContext(c.Request.Context(), "create_sse_encoder_failed", "error", err)
		writeError(c, http.StatusInternalServerError, "STREAM_UNSUPPORTED", "streaming is not supported")
		return
	}
	prepared, err := h.service.PrepareStream(c.Request.Context(), sessionID, request.Question)
	if err != nil {
		h.writeServiceError(c, err, "prepare_session_stream_failed")
		return
	}
	metadata := prepared.Metadata()
	encoder.Start()
	if err := encoder.Send("meta", sessionStreamMetaData{
		Provider:           h.providerName,
		SessionID:          metadata.SessionID,
		UserMessageID:      metadata.UserMessageID,
		AssistantMessageID: metadata.AssistantMessageID,
	}); err != nil {
		h.logger.WarnContext(c.Request.Context(), "send_sse_meta_failed", "error", err)
		h.abortPrepared(prepared)
		return
	}

	err = prepared.Run(c.Request.Context(), func(event llm.StreamEvent) error {
		switch event.Type {
		case llm.EventTextDelta:
			return encoder.Send("delta", streamDeltaData{Content: event.TextDelta})
		case llm.EventCompleted:
			return encoder.Send("done", sessionStreamDoneData{
				FinishReason: event.FinishReason,
				MessageID:    metadata.AssistantMessageID,
			})
		default:
			return fmt.Errorf("unsupported stream event %q", event.Type)
		}
	})
	if err == nil {
		return
	}
	if c.Request.Context().Err() != nil || errors.Is(err, context.Canceled) {
		h.logger.InfoContext(c.Request.Context(), "session_stream_cancelled", "session_id", sessionID)
		return
	}

	h.logger.ErrorContext(
		c.Request.Context(),
		"session_stream_failed",
		"session_id", sessionID,
		"error", err,
	)
	if sendErr := encoder.Send("error", streamErrorData{
		Code:    "STREAM_ERROR",
		Message: "stream interrupted",
	}); sendErr != nil {
		h.logger.WarnContext(c.Request.Context(), "send_sse_error_failed", "error", sendErr)
	}
}

func (h *SessionHandler) abortPrepared(prepared conversation.PreparedStream) {
	abortCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := prepared.Abort(abortCtx); err != nil {
		h.logger.Error("abort_prepared_stream_failed", "error", err)
	}
}

func (h *SessionHandler) writeServiceError(c *gin.Context, err error, logMessage string) {
	switch {
	case errors.Is(err, conversation.ErrSessionNotFound):
		writeError(c, http.StatusNotFound, "SESSION_NOT_FOUND", "session was not found")
	case errors.Is(err, conversation.ErrSessionBusy):
		writeError(c, http.StatusConflict, "SESSION_BUSY", "session is already generating a response")
	case errors.Is(err, conversation.ErrQuestionRequired),
		errors.Is(err, conversation.ErrQuestionTooLarge),
		errors.Is(err, conversation.ErrTitleTooLong):
		writeError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
	default:
		h.logger.ErrorContext(c.Request.Context(), logMessage, "error", err)
		writeError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
	}
}

func parseSessionID(c *gin.Context) (uint64, bool) {
	sessionID, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || sessionID == 0 {
		writeError(c, http.StatusBadRequest, "INVALID_SESSION_ID", "session id must be a positive integer")
		return 0, false
	}
	return sessionID, true
}

func mapSessionData(session conversation.Session) sessionData {
	return sessionData{
		ID:        session.ID,
		Title:     session.Title,
		CreatedAt: session.CreatedAt,
		UpdatedAt: session.UpdatedAt,
	}
}

func mapMessageData(message conversation.Message) messageData {
	return messageData{
		ID:        message.ID,
		SessionID: message.SessionID,
		Role:      message.Role,
		Content:   message.Content,
		Status:    message.Status,
		Model:     message.Model,
		CreatedAt: message.CreatedAt,
		UpdatedAt: message.UpdatedAt,
	}
}
