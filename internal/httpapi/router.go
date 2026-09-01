package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	openapispec "ai_go/internal/httpapi/openapi"

	"github.com/gin-gonic/gin"
)

type RouterConfig struct {
	ServiceName      string
	Logger           *slog.Logger
	ReadinessTimeout time.Duration
	ReadinessChecks  []ReadinessCheck
}

type ReadinessCheck struct {
	Name  string
	Check func(context.Context) error
}

// NewRouter builds the stage-0 HTTP surface.
func NewRouter(cfg RouterConfig) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.HandleMethodNotAllowed = true
	router.Use(requestID(), requestLogger(cfg.Logger), recovery(cfg.Logger))

	router.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"status":  "ok",
			"service": cfg.ServiceName,
		})
	})
	router.GET("/readyz", readinessHandler(cfg))
	router.GET("/openapi.yaml", func(c *gin.Context) {
		c.Data(http.StatusOK, "application/yaml; charset=utf-8", openapispec.Document)
	})

	router.NoRoute(func(c *gin.Context) {
		writeError(c, http.StatusNotFound, "NOT_FOUND", "route not found")
	})

	router.NoMethod(func(c *gin.Context) {
		writeError(c, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "method not allowed")
	})

	return router
}

func readinessHandler(cfg RouterConfig) gin.HandlerFunc {
	timeout := cfg.ReadinessTimeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
		defer cancel()

		statusCode := http.StatusOK
		status := "ready"
		checks := make(map[string]string, len(cfg.ReadinessChecks))
		for _, dependency := range cfg.ReadinessChecks {
			if dependency.Name == "" || dependency.Check == nil {
				continue
			}
			if err := dependency.Check(ctx); err != nil {
				statusCode = http.StatusServiceUnavailable
				status = "not_ready"
				checks[dependency.Name] = "unavailable"
				requestLoggerFromGin(c, cfg.Logger).WarnContext(ctx, "readiness_check_failed",
					"dependency", dependency.Name,
					"error", err,
				)
				continue
			}
			checks[dependency.Name] = "ok"
		}
		c.JSON(statusCode, gin.H{
			"status": status, "service": cfg.ServiceName, "checks": checks,
		})
	}
}
