package httpapi

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	requestIDContextKey = "request_id"
	requestIDHeader     = "X-Request-ID"
)

func requestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		value := c.GetHeader(requestIDHeader)
		if !validRequestID(value) {
			value = newRequestID()
		}
		c.Set(requestIDContextKey, value)
		c.Header(requestIDHeader, value)
		c.Next()
	}
}

func validRequestID(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for _, character := range value {
		if (character >= 'a' && character <= 'z') ||
			(character >= 'A' && character <= 'Z') ||
			(character >= '0' && character <= '9') ||
			character == '-' || character == '_' || character == '.' {
			continue
		}
		return false
	}
	return true
}

func newRequestID() string {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err == nil {
		return hex.EncodeToString(buffer)
	}
	return fmt.Sprintf("fallback-%d", time.Now().UnixNano())
}

func requestIDFromGin(c *gin.Context) string {
	if c == nil {
		return ""
	}
	return c.GetString(requestIDContextKey)
}

func requestLoggerFromGin(c *gin.Context, fallback *slog.Logger) *slog.Logger {
	if value := requestIDFromGin(c); value != "" {
		return fallback.With("request_id", value)
	}
	return fallback
}

func requestLogger(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		startedAt := time.Now()
		c.Next()

		status := c.Writer.Status()
		if status < http.StatusBadRequest &&
			(c.Request.URL.Path == "/healthz" || c.Request.URL.Path == "/readyz") {
			return
		}
		level := slog.LevelInfo
		if status >= http.StatusInternalServerError {
			level = slog.LevelError
		} else if status >= http.StatusBadRequest {
			level = slog.LevelWarn
		}

		logger.Log(c.Request.Context(), level, "http_request",
			"request_id", requestIDFromGin(c),
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", status,
			"duration_ms", time.Since(startedAt).Milliseconds(),
		)
	}
}

func recovery(logger *slog.Logger) gin.HandlerFunc {
	return gin.CustomRecovery(func(c *gin.Context, recovered any) {
		requestLoggerFromGin(c, logger).ErrorContext(c.Request.Context(), "panic_recovered",
			"error", fmt.Sprint(recovered),
		)
		writeError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "internal server error")
	})
}
