package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"ai_go/internal/chat"
	"ai_go/internal/config"
	"ai_go/internal/httpapi"
	"ai_go/internal/llm"
	"ai_go/internal/llm/fake"
	"ai_go/internal/llm/openaicompat"
	"ai_go/internal/logging"
)

const (
	readHeaderTimeout = 5 * time.Second
	idleTimeout       = 60 * time.Second
)

func main() {
	if err := run(); err != nil {
		slog.Error("service stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load config: %w", err)
	}

	logger, err := logging.New(cfg.LogLevel, os.Stdout)
	if err != nil {
		return fmt.Errorf("create logger: %w", err)
	}
	slog.SetDefault(logger)

	provider, err := buildProvider(cfg.LLM)
	if err != nil {
		return fmt.Errorf("build model provider: %w", err)
	}
	chatService, err := chat.NewService(provider)
	if err != nil {
		return fmt.Errorf("create chat service: %w", err)
	}
	chatHandler, err := httpapi.NewChatHandler(chatService, logger, cfg.LLM.Provider)
	if err != nil {
		return fmt.Errorf("create chat handler: %w", err)
	}

	router := httpapi.NewRouter(httpapi.RouterConfig{
		ServiceName: cfg.AppName,
		Logger:      logger,
	})
	httpapi.RegisterChatRoutes(router, chatHandler)

	server := &http.Server{
		Addr:              net.JoinHostPort(cfg.HTTPHost, strconv.Itoa(cfg.HTTPPort)),
		Handler:           router,
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return serve(ctx, server, cfg.ShutdownTimeout, logger)
}

func buildProvider(cfg config.LLMConfig) (llm.Provider, error) {
	registry := llm.NewRegistry()
	if err := registry.Register(config.LLMProviderFake, func() (llm.Provider, error) {
		return fake.New(fake.DefaultConfig())
	}); err != nil {
		return nil, err
	}
	if err := registry.Register(config.LLMProviderDeepSeek, func() (llm.Provider, error) {
		return openaicompat.New(openaicompat.Config{
			BaseURL:         cfg.BaseURL,
			APIKey:          cfg.APIKey,
			Model:           cfg.Model,
			MaxTokens:       cfg.MaxTokens,
			DisableThinking: true,
			Client:          &http.Client{Timeout: cfg.Timeout},
		})
	}); err != nil {
		return nil, err
	}

	return registry.Create(cfg.Provider)
}

func serve(ctx context.Context, server *http.Server, shutdownTimeout time.Duration, logger *slog.Logger) error {
	listener, err := net.Listen("tcp", server.Addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", server.Addr, err)
	}
	return serveListener(ctx, server, listener, shutdownTimeout, logger)
}

func serveListener(
	ctx context.Context,
	server *http.Server,
	listener net.Listener,
	shutdownTimeout time.Duration,
	logger *slog.Logger,
) error {
	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("http_server_started", "address", listener.Addr().String())
		err := server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		serverErrors <- err
	}()

	select {
	case err := <-serverErrors:
		return err
	case <-ctx.Done():
		logger.Info("shutdown_started")

		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()

		if err := server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown HTTP server: %w", err)
		}

		logger.Info("shutdown_completed")
		return nil
	}
}
