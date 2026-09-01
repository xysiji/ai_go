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

	"ai_go/internal/auth"
	"ai_go/internal/config"
	"ai_go/internal/contextbuilder"
	"ai_go/internal/conversation"
	"ai_go/internal/database"
	"ai_go/internal/database/mysqlmigration"
	"ai_go/internal/document"
	"ai_go/internal/embedding"
	"ai_go/internal/httpapi"
	"ai_go/internal/identity"
	"ai_go/internal/knowledge"
	"ai_go/internal/llm"
	"ai_go/internal/llm/fake"
	"ai_go/internal/llm/openaicompat"
	"ai_go/internal/logging"
	"ai_go/internal/rag"
	"ai_go/internal/store/mysqldocument"
	"ai_go/internal/store/mysqlstore"
	"ai_go/internal/store/mysqluser"
	"ai_go/internal/store/ownership"
	"ai_go/internal/store/redisstore"
	"ai_go/internal/store/redisvector"
)

const (
	readHeaderTimeout = 5 * time.Second
	idleTimeout       = 60 * time.Second
	readinessTimeout  = 3 * time.Second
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
	tokenManager, err := auth.NewManager(cfg.Auth.JWTSecret, cfg.Auth.Issuer, cfg.Auth.TokenTTL)
	if err != nil {
		return fmt.Errorf("create authentication token manager: %w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	provider, err := buildProvider(cfg.LLM)
	if err != nil {
		return fmt.Errorf("build model provider: %w", err)
	}
	mysqlConfig := database.MySQLConfig{
		Host:            cfg.MySQL.Host,
		Port:            cfg.MySQL.Port,
		Database:        cfg.MySQL.Database,
		User:            cfg.MySQL.User,
		Password:        cfg.MySQL.Password,
		ConnectTimeout:  cfg.MySQL.ConnectTimeout,
		MaxOpenConns:    cfg.MySQL.MaxOpenConns,
		MaxIdleConns:    cfg.MySQL.MaxIdleConns,
		ConnMaxLifetime: cfg.MySQL.ConnMaxLifetime,
	}
	if err := mysqlmigration.Up(ctx, mysqlConfig); err != nil {
		return fmt.Errorf("migrate MySQL schema: %w", err)
	}
	db, sqlDB, err := database.OpenMySQL(ctx, mysqlConfig)
	if err != nil {
		return fmt.Errorf("connect MySQL: %w", err)
	}
	defer sqlDB.Close()
	userRepository, err := mysqluser.New(db)
	if err != nil {
		return fmt.Errorf("create user repository: %w", err)
	}
	identityService, err := identity.NewService(userRepository, tokenManager)
	if err != nil {
		return fmt.Errorf("create identity service: %w", err)
	}
	var legacyOwnerID uint64
	if cfg.Auth.BootstrapUsername != "" {
		bootstrap, err := identityService.EnsureBootstrap(
			ctx,
			cfg.Auth.BootstrapUsername,
			cfg.Auth.BootstrapPassword,
		)
		if err != nil {
			return fmt.Errorf("ensure bootstrap user: %w", err)
		}
		legacyOwnerID = bootstrap.ID
	}
	ownershipResult, err := ownership.Backfill(ctx, db, legacyOwnerID)
	if err != nil {
		return fmt.Errorf("migrate record ownership: %w", err)
	}
	if ownershipResult.Sessions+ownershipResult.Documents > 0 {
		logger.Info("ownership_migration_completed",
			"sessions", ownershipResult.Sessions,
			"documents", ownershipResult.Documents,
			"legacy_owner_id", legacyOwnerID,
		)
	}
	if err := mysqlstore.RecoverPendingMessages(ctx, db); err != nil {
		return fmt.Errorf("recover pending messages: %w", err)
	}
	repository, err := mysqlstore.New(db)
	if err != nil {
		return fmt.Errorf("create conversation repository: %w", err)
	}
	redisClient, err := database.NewRedis(database.RedisConfig{
		Host:           cfg.Redis.Host,
		Port:           cfg.Redis.Port,
		Password:       cfg.Redis.Password,
		DB:             cfg.Redis.DB,
		ConnectTimeout: cfg.Redis.ConnectTimeout,
		PoolSize:       cfg.Redis.PoolSize,
	})
	if err != nil {
		return fmt.Errorf("create Redis client: %w", err)
	}
	defer redisClient.Close()
	redisPingCtx, redisPingCancel := context.WithTimeout(ctx, cfg.Redis.ConnectTimeout)
	redisAvailable := true
	if err := redisClient.Ping(redisPingCtx).Err(); err != nil {
		redisAvailable = false
		logger.Warn("redis_unavailable_starting_degraded", "error", err)
	}
	redisPingCancel()
	contextStore, err := redisstore.NewContextStore(
		redisClient,
		cfg.Redis.ContextTTL,
		cfg.Redis.OperationTimeout,
	)
	if err != nil {
		return fmt.Errorf("create Redis context store: %w", err)
	}
	tokenEstimator := contextbuilder.HeuristicEstimator{}
	contextBuilder, err := contextbuilder.New(contextbuilder.Config{
		MaxHistoryMessages: cfg.Context.MaxHistoryMessages,
		MaxInputTokens:     cfg.Context.MaxInputTokens,
		MessageOverhead:    cfg.Context.MessageOverhead,
	}, tokenEstimator)
	if err != nil {
		return fmt.Errorf("create context builder: %w", err)
	}
	documentRepository, err := mysqldocument.New(db)
	if err != nil {
		return fmt.Errorf("create knowledge document repository: %w", err)
	}
	fileStorage, err := knowledge.NewLocalFileStorage(cfg.Document.Root, cfg.Document.MaxFileBytes)
	if err != nil {
		return fmt.Errorf("create local document storage: %w", err)
	}
	extractors, err := document.NewDefaultExtractorRegistry()
	if err != nil {
		return fmt.Errorf("create document extractor registry: %w", err)
	}
	loader, err := document.NewFileLoader(document.FileLoaderConfig{
		Root: cfg.Document.Root, MaxFileBytes: cfg.Document.MaxFileBytes,
	}, extractors)
	if err != nil {
		return fmt.Errorf("create document loader: %w", err)
	}
	chunker, err := document.NewSemanticChunker(document.ChunkerConfig{
		Size: cfg.Document.ChunkSize, Overlap: cfg.Document.ChunkOverlap,
		MinSize: cfg.Document.MinChunkSize, Version: cfg.Document.ChunkVersion,
	})
	if err != nil {
		return fmt.Errorf("create document chunker: %w", err)
	}
	processor, err := document.NewProcessor(loader, chunker)
	if err != nil {
		return fmt.Errorf("create document processor: %w", err)
	}
	embedder, err := buildEmbedder(cfg.Embedding)
	if err != nil {
		return fmt.Errorf("create embedding provider: %w", err)
	}
	vectorStore, err := redisvector.New(redisClient, redisvector.Config{
		Namespace: cfg.Vector.Namespace, IndexVersion: cfg.Vector.IndexVersion,
		EmbeddingModel: embedder.ModelName(), Dimension: embedder.Dimension(),
		ChunkVersion: cfg.Document.ChunkVersion, OperationTimeout: cfg.Vector.OperationTimeout,
		ExactSearch: cfg.Vector.ExactSearch,
	})
	if err != nil {
		return fmt.Errorf("create vector store: %w", err)
	}
	if redisAvailable {
		if err := vectorStore.CreateIndex(ctx); err != nil {
			logger.Warn("vector_store_unavailable_starting_degraded", "error", err)
		}
	}
	retriever, err := rag.NewRetriever(embedder, vectorStore, rag.RetrieverConfig{
		CandidateK: cfg.RAG.CandidateK, TopK: cfg.RAG.TopK,
		MinSimilarity: cfg.RAG.MinSimilarity, NeighborWindow: cfg.RAG.NeighborWindow,
		MaxSources: cfg.RAG.MaxSources,
	})
	if err != nil {
		return fmt.Errorf("create RAG retriever: %w", err)
	}
	promptBuilder, err := rag.NewPromptBuilder(rag.AnswerMode(cfg.RAG.AnswerMode))
	if err != nil {
		return fmt.Errorf("create RAG prompt builder: %w", err)
	}
	ragService, err := rag.NewService(retriever, promptBuilder, tokenEstimator, rag.ServiceConfig{
		MaxInputTokens: cfg.Context.MaxInputTokens, MessageOverhead: cfg.Context.MessageOverhead,
	})
	if err != nil {
		return fmt.Errorf("create RAG service: %w", err)
	}
	conversationService, err := conversation.NewService(
		repository,
		provider,
		configuredModelName(cfg.LLM),
		contextBuilder,
		contextStore,
		logger,
		ragService,
	)
	if err != nil {
		return fmt.Errorf("create conversation service: %w", err)
	}
	sessionHandler, err := httpapi.NewSessionHandler(conversationService, logger, cfg.LLM.Provider)
	if err != nil {
		return fmt.Errorf("create session handler: %w", err)
	}
	knowledgeService, err := knowledge.NewService(
		documentRepository,
		fileStorage,
		processor,
		embedder,
		vectorStore,
		knowledge.ServiceConfig{
			ChunkSize: cfg.Document.ChunkSize, ChunkOverlap: cfg.Document.ChunkOverlap,
			ChunkVersion: cfg.Document.ChunkVersion, VectorIndexVersion: cfg.Vector.IndexVersion,
			EmbeddingBatchSize: cfg.Embedding.BatchSize,
		},
		logger,
	)
	if err != nil {
		return fmt.Errorf("create knowledge service: %w", err)
	}
	documentHandler, err := httpapi.NewDocumentHandler(knowledgeService, logger, cfg.Document.MaxFileBytes)
	if err != nil {
		return fmt.Errorf("create document handler: %w", err)
	}
	authHandler, err := httpapi.NewAuthHandler(identityService)
	if err != nil {
		return fmt.Errorf("create authentication handler: %w", err)
	}

	router := httpapi.NewRouter(httpapi.RouterConfig{
		ServiceName:      cfg.AppName,
		Logger:           logger,
		ReadinessTimeout: readinessTimeout,
		ReadinessChecks: []httpapi.ReadinessCheck{
			{Name: "mysql", Check: sqlDB.PingContext},
			{Name: "redis", Check: func(ctx context.Context) error {
				return redisClient.Ping(ctx).Err()
			}},
			{Name: "vector_index", Check: vectorStore.Check},
		},
	})
	httpapi.RegisterAuthRoutes(router, authHandler)
	protected := router.Group("/api/v1")
	protected.Use(httpapi.Authentication(tokenManager))
	httpapi.RegisterSessionRoutes(protected, sessionHandler)
	httpapi.RegisterDocumentRoutes(protected, documentHandler)

	server := &http.Server{
		Addr:              net.JoinHostPort(cfg.HTTPHost, strconv.Itoa(cfg.HTTPPort)),
		Handler:           router,
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
	}

	return serve(ctx, server, cfg.ShutdownTimeout, logger)
}

func configuredModelName(cfg config.LLMConfig) string {
	if cfg.Provider == config.LLMProviderFake {
		return "fake"
	}
	return cfg.Model
}

func buildEmbedder(cfg config.EmbeddingConfig) (embedding.Embedder, error) {
	return embedding.New(embedding.Config{
		Provider:  cfg.Provider,
		BaseURL:   cfg.BaseURL,
		Model:     cfg.Model,
		Dimension: cfg.Dimension,
		Client:    &http.Client{Timeout: cfg.Timeout},
	})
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
