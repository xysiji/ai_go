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
	"ai_go/internal/grounding"
	"ai_go/internal/llm"

	"github.com/gin-gonic/gin"
)

var (
	ErrSessionServiceRequired = errors.New("session service is required")
	ErrSessionLoggerRequired  = errors.New("session logger is required")
	ErrProviderNameRequired   = errors.New("provider name is required")
)

type SessionService interface {
	CreateSession(ctx context.Context, userID uint64, title string) (conversation.Session, error)
	ListSessions(ctx context.Context, userID uint64) ([]conversation.Session, error)
	ListMessages(ctx context.Context, userID, sessionID uint64) ([]conversation.Message, error)
	PrepareStreamWithOptions(
		ctx context.Context,
		userID uint64,
		sessionID uint64,
		question string,
		options conversation.StreamOptions,
	) (conversation.PreparedStream, error)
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

func RegisterSessionRoutes(router gin.IRoutes, handler *SessionHandler) {
	router.GET("/sessions", handler.ListSessions)
	router.POST("/sessions", handler.CreateSession)
	router.GET("/sessions/:id/messages", handler.ListMessages)
	router.POST("/sessions/:id/stream", handler.Stream)
}

type createSessionRequest struct {
	Title string `json:"title"`
}

type streamSessionRequest struct {
	Question string `json:"question"`
	UseRAG   bool   `json:"use_rag"`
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
	Model              string `json:"model"`
	SessionID          uint64 `json:"session_id"`
	UserMessageID      uint64 `json:"user_message_id"`
	AssistantMessageID uint64 `json:"assistant_message_id"`
	UseRAG             bool   `json:"use_rag"`
}

type sessionStreamDoneData struct {
	FinishReason   string   `json:"finish_reason"`
	MessageID      uint64   `json:"message_id"`
	CitedSourceIDs []string `json:"cited_source_ids"`
}

type sessionSourcesData struct {
	RetrievedSources []grounding.Source `json:"retrieved_sources"`
}

type streamDeltaData struct {
	Content string `json:"content"`
}

type streamErrorData struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (h *SessionHandler) CreateSession(c *gin.Context) {
	principal, ok := authenticatedPrincipal(c)
	if !ok {
		return
	}
	var request createSessionRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "request body must be valid JSON")
		return
	}
	session, err := h.service.CreateSession(c.Request.Context(), principal.UserID, request.Title)
	if err != nil {
		h.writeServiceError(c, err, "create_session_failed")
		return
	}
	c.JSON(http.StatusCreated, mapSessionData(session))
}

func (h *SessionHandler) ListSessions(c *gin.Context) {
	principal, ok := authenticatedPrincipal(c)
	if !ok {
		return
	}
	sessions, err := h.service.ListSessions(c.Request.Context(), principal.UserID)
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
	principal, ok := authenticatedPrincipal(c)
	if !ok {
		return
	}
	sessionID, ok := parseSessionID(c)
	if !ok {
		return
	}
	messages, err := h.service.ListMessages(c.Request.Context(), principal.UserID, sessionID)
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
	startedAt := time.Now()
	logger := requestLoggerFromGin(c, h.logger)
	principal, ok := authenticatedPrincipal(c)
	if !ok {
		return
	}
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
		logger.ErrorContext(c.Request.Context(), "create_sse_encoder_failed",
			"error_layer", conversation.ErrorLayerTransport,
			"error", err,
		)
		writeError(c, http.StatusInternalServerError, "STREAM_UNSUPPORTED", "streaming is not supported")
		return
	}
	prepared, err := h.service.PrepareStreamWithOptions(
		c.Request.Context(),
		principal.UserID,
		sessionID,
		request.Question,
		conversation.StreamOptions{UseRAG: request.UseRAG},
	)
	if err != nil {
		h.writeServiceError(c, err, "prepare_session_stream_failed")
		return
	}
	metadata := prepared.Metadata()
	logger.InfoContext(c.Request.Context(), "session_stream_prepared",
		"user_id", principal.UserID,
		"session_id", sessionID,
		"provider", h.providerName,
		"model", metadata.Model,
		"use_rag", metadata.UseRAG,
		"duration_ms", time.Since(startedAt).Milliseconds(),
	)
	encoder.Start()
	if err := encoder.Send("meta", sessionStreamMetaData{
		Provider:           h.providerName,
		Model:              metadata.Model,
		SessionID:          metadata.SessionID,
		UserMessageID:      metadata.UserMessageID,
		AssistantMessageID: metadata.AssistantMessageID,
		UseRAG:             metadata.UseRAG,
	}); err != nil {
		logger.WarnContext(c.Request.Context(), "send_sse_meta_failed",
			"session_id", sessionID,
			"error_layer", conversation.ErrorLayerTransport,
			"error", err,
		)
		h.abortPrepared(prepared, logger)
		return
	}
	if metadata.UseRAG {
		sources := prepared.Sources()
		if sources == nil {
			sources = []grounding.Source{}
		}
		if err := encoder.Send("sources", sessionSourcesData{
			RetrievedSources: sources,
		}); err != nil {
			logger.WarnContext(c.Request.Context(), "send_sse_sources_failed",
				"session_id", sessionID,
				"error_layer", conversation.ErrorLayerTransport,
				"error", err,
			)
			h.abortPrepared(prepared, logger)
			return
		}
	}

	firstDeltaLogged := false
	err = prepared.Run(c.Request.Context(), func(event llm.StreamEvent) error {
		switch event.Type {
		case llm.EventTextDelta:
			if !firstDeltaLogged {
				firstDeltaLogged = true
				logger.InfoContext(c.Request.Context(), "model_stream_first_delta",
					"session_id", sessionID,
					"provider", h.providerName,
					"model", metadata.Model,
					"first_delta_ms", time.Since(startedAt).Milliseconds(),
				)
			}
			return encoder.Send("delta", streamDeltaData{Content: event.TextDelta})
		case llm.EventCompleted:
			citedSourceIDs := prepared.CitedSourceIDs()
			if citedSourceIDs == nil {
				citedSourceIDs = []string{}
			}
			return encoder.Send("done", sessionStreamDoneData{
				FinishReason:   event.FinishReason,
				MessageID:      metadata.AssistantMessageID,
				CitedSourceIDs: citedSourceIDs,
			})
		default:
			return fmt.Errorf("unsupported stream event %q", event.Type)
		}
	})
	if err == nil {
		logger.InfoContext(c.Request.Context(), "session_stream_completed",
			"session_id", sessionID,
			"provider", h.providerName,
			"model", metadata.Model,
			"use_rag", metadata.UseRAG,
			"duration_ms", time.Since(startedAt).Milliseconds(),
		)
		return
	}
	if c.Request.Context().Err() != nil || errors.Is(err, context.Canceled) {
		logger.InfoContext(c.Request.Context(), "session_stream_cancelled",
			"session_id", sessionID,
			"provider", h.providerName,
			"model", metadata.Model,
			"duration_ms", time.Since(startedAt).Milliseconds(),
		)
		return
	}

	logger.ErrorContext(
		c.Request.Context(),
		"session_stream_failed",
		"session_id", sessionID,
		"provider", h.providerName,
		"model", metadata.Model,
		"error_layer", conversation.ErrorLayerOf(err),
		"duration_ms", time.Since(startedAt).Milliseconds(),
		"error", err,
	)
	if sendErr := encoder.Send("error", streamErrorData{
		Code:    "STREAM_ERROR",
		Message: "stream interrupted",
	}); sendErr != nil {
		logger.WarnContext(c.Request.Context(), "send_sse_error_failed",
			"session_id", sessionID,
			"error_layer", conversation.ErrorLayerTransport,
			"error", sendErr,
		)
	}
}

func (h *SessionHandler) abortPrepared(prepared conversation.PreparedStream, logger *slog.Logger) {
	abortCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := prepared.Abort(abortCtx); err != nil {
		logger.Error("abort_prepared_stream_failed",
			"session_id", prepared.Metadata().SessionID,
			"error_layer", conversation.ErrorLayerOf(err),
			"error", err,
		)
	}
}

func (h *SessionHandler) writeServiceError(c *gin.Context, err error, logMessage string) {
	switch {
	case errors.Is(err, conversation.ErrSessionNotFound):
		writeError(c, http.StatusNotFound, "SESSION_NOT_FOUND", "session was not found")
	case errors.Is(err, conversation.ErrSessionBusy):
		writeError(c, http.StatusConflict, "SESSION_BUSY", "session is already generating a response")
	case errors.Is(err, conversation.ErrRAGUnavailable):
		writeError(c, http.StatusServiceUnavailable, "RAG_UNAVAILABLE", "knowledge retrieval is temporarily unavailable")
	case errors.Is(err, conversation.ErrQuestionRequired),
		errors.Is(err, conversation.ErrQuestionTooLarge),
		errors.Is(err, conversation.ErrTitleTooLong):
		writeError(c, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
	default:
		requestLoggerFromGin(c, h.logger).ErrorContext(c.Request.Context(), logMessage,
			"error_layer", conversation.ErrorLayerOf(err),
			"error", err,
		)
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
