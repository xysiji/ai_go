package conversation

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"ai_go/internal/contextbuilder"
	"ai_go/internal/contextcache"
	"ai_go/internal/grounding"
	"ai_go/internal/llm"
)

const (
	defaultSessionTitle  = "新会话"
	maxSessionTitleRunes = 200
	finalizeTimeout      = 3 * time.Second
)

var (
	ErrRepositoryRequired     = errors.New("conversation repository is required")
	ErrProviderRequired       = errors.New("conversation provider is required")
	ErrModelRequired          = errors.New("conversation model name is required")
	ErrTitleTooLong           = errors.New("session title is too long")
	ErrQuestionRequired       = errors.New("question is required")
	ErrEmitterRequired        = errors.New("event emitter is required")
	ErrNilStream              = errors.New("provider returned a nil stream")
	ErrIncompleteStream       = errors.New("provider stream ended without completion")
	ErrEmptyResponse          = errors.New("provider completed without response content")
	ErrPreparedStreamUsed     = errors.New("prepared stream has already been used")
	ErrContextBuilderRequired = errors.New("context builder is required")
	ErrContextStoreRequired   = errors.New("context store is required")
	ErrLoggerRequired         = errors.New("conversation logger is required")
	ErrQuestionTooLarge       = errors.New("question exceeds the model input budget")
	ErrRAGUnavailable         = errors.New("RAG service is unavailable")
)

type StreamOptions struct {
	UseRAG bool
}

type StreamMetadata struct {
	SessionID          uint64
	UserMessageID      uint64
	AssistantMessageID uint64
	UseRAG             bool
	Model              string
}

type PreparedStream interface {
	Metadata() StreamMetadata
	Sources() []grounding.Source
	CitedSourceIDs() []string
	Run(ctx context.Context, emit func(llm.StreamEvent) error) error
	Abort(ctx context.Context) error
}

type Service struct {
	repository     Repository
	provider       llm.Provider
	model          string
	contextBuilder contextbuilder.ContextBuilder
	contextStore   contextcache.Store
	logger         *slog.Logger
	grounder       grounding.Grounder
	locks          *sessionLocks
}

func NewService(
	repository Repository,
	provider llm.Provider,
	model string,
	builder contextbuilder.ContextBuilder,
	store contextcache.Store,
	logger *slog.Logger,
	grounders ...grounding.Grounder,
) (*Service, error) {
	if repository == nil {
		return nil, ErrRepositoryRequired
	}
	if provider == nil {
		return nil, ErrProviderRequired
	}
	if strings.TrimSpace(model) == "" {
		return nil, ErrModelRequired
	}
	if builder == nil {
		return nil, ErrContextBuilderRequired
	}
	if store == nil {
		return nil, ErrContextStoreRequired
	}
	if logger == nil {
		return nil, ErrLoggerRequired
	}
	if len(grounders) > 1 || (len(grounders) == 1 && grounders[0] == nil) {
		return nil, ErrRAGUnavailable
	}
	var grounder grounding.Grounder
	if len(grounders) == 1 {
		grounder = grounders[0]
	}
	return &Service{
		repository:     repository,
		provider:       provider,
		model:          strings.TrimSpace(model),
		contextBuilder: builder,
		contextStore:   store,
		logger:         logger,
		grounder:       grounder,
		locks:          newSessionLocks(),
	}, nil
}

func (s *Service) CreateSession(ctx context.Context, userID uint64, title string) (Session, error) {
	if userID == 0 {
		return Session{}, ErrSessionNotFound
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = defaultSessionTitle
	}
	if utf8.RuneCountInString(title) > maxSessionTitleRunes {
		return Session{}, ErrTitleTooLong
	}
	session, err := s.repository.CreateSession(ctx, userID, title)
	if err != nil {
		return Session{}, fmt.Errorf("create session: %w", err)
	}
	return session, nil
}

func (s *Service) ListSessions(ctx context.Context, userID uint64) ([]Session, error) {
	if userID == 0 {
		return nil, ErrSessionNotFound
	}
	sessions, err := s.repository.ListSessions(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	return sessions, nil
}

func (s *Service) ListMessages(ctx context.Context, userID, sessionID uint64) ([]Message, error) {
	if _, err := s.repository.GetSession(ctx, userID, sessionID); err != nil {
		return nil, fmt.Errorf("get session before listing messages: %w", err)
	}
	messages, err := s.repository.ListMessages(ctx, userID, sessionID)
	if err != nil {
		return nil, fmt.Errorf("list messages: %w", err)
	}
	return messages, nil
}

func (s *Service) PrepareStream(
	ctx context.Context,
	userID uint64,
	sessionID uint64,
	question string,
) (PreparedStream, error) {
	return s.PrepareStreamWithOptions(ctx, userID, sessionID, question, StreamOptions{})
}

func (s *Service) PrepareStreamWithOptions(
	ctx context.Context,
	userID uint64,
	sessionID uint64,
	question string,
	options StreamOptions,
) (PreparedStream, error) {
	question = strings.TrimSpace(question)
	if question == "" {
		return nil, ErrQuestionRequired
	}

	release, acquired := s.locks.tryLock(sessionID)
	if !acquired {
		return nil, ErrSessionBusy
	}
	prepared := false
	defer func() {
		if !prepared {
			release()
		}
	}()

	session, err := s.repository.GetSession(ctx, userID, sessionID)
	if err != nil {
		return nil, fmt.Errorf("get session before generation: %w", err)
	}
	historyMessages, err := s.loadContext(ctx, session)
	if err != nil {
		return nil, err
	}
	currentMessage := llm.Message{Role: llm.RoleUser, Content: question}
	var groundingResult grounding.Result
	var contextResult contextbuilder.Result
	if options.UseRAG {
		if s.grounder == nil {
			return nil, ErrRAGUnavailable
		}
		retrievalStarted := time.Now()
		groundingResult, err = s.grounder.Ground(ctx, userID, question)
		retrievalDuration := time.Since(retrievalStarted)
		if errors.Is(err, grounding.ErrInputTooLarge) {
			return nil, ErrQuestionTooLarge
		}
		if err != nil {
			s.logger.WarnContext(ctx, "rag_retrieval_failed",
				"session_id", sessionID,
				"duration_ms", retrievalDuration.Milliseconds(),
				"error_layer", ErrorLayerRAG,
				"error", err,
			)
			return nil, fmt.Errorf("%w: %v", ErrRAGUnavailable, err)
		}
		s.logger.InfoContext(ctx, "rag_retrieval_completed",
			"session_id", sessionID,
			"duration_ms", retrievalDuration.Milliseconds(),
			"sources", len(groundingResult.Sources),
		)
		contextResult, err = s.contextBuilder.BuildReserved(
			historyMessages,
			currentMessage,
			groundingResult.ReservedTokens,
		)
	} else {
		contextResult, err = s.contextBuilder.Build(historyMessages, currentMessage)
	}
	if errors.Is(err, contextbuilder.ErrCurrentMessageTooLarge) {
		return nil, ErrQuestionTooLarge
	}
	if err != nil {
		return nil, fmt.Errorf("build bounded model context: %w", err)
	}
	boundedHistory := append(
		[]llm.Message(nil),
		contextResult.Messages[:len(contextResult.Messages)-1]...,
	)
	providerMessages := append([]llm.Message(nil), contextResult.Messages...)
	if options.UseRAG {
		providerMessages = make([]llm.Message, 0, len(boundedHistory)+2)
		providerMessages = append(providerMessages, groundingResult.SystemMessage)
		providerMessages = append(providerMessages, boundedHistory...)
		providerMessages = append(providerMessages, groundingResult.UserMessage)
	}
	s.saveContextBestEffort(ctx, sessionID, contextcache.Snapshot{
		Version:  session.ContextVersion,
		Messages: boundedHistory,
	})

	userMessage, assistantMessage, contextVersion, err := s.repository.CreateTurn(
		ctx,
		userID,
		sessionID,
		question,
		s.model,
	)
	if err != nil {
		return nil, fmt.Errorf("create pending conversation turn: %w", err)
	}

	prepared = true
	return &generation{
		repository:       s.repository,
		provider:         s.provider,
		providerMessages: providerMessages,
		memoryMessages:   append([]llm.Message(nil), contextResult.Messages...),
		failureContext:   boundedHistory,
		sources:          append([]grounding.Source(nil), groundingResult.Sources...),
		contextBuilder:   s.contextBuilder,
		contextStore:     s.contextStore,
		contextVersion:   contextVersion,
		logger:           s.logger,
		metadata: StreamMetadata{
			SessionID:          sessionID,
			UserMessageID:      userMessage.ID,
			AssistantMessageID: assistantMessage.ID,
			UseRAG:             options.UseRAG,
			Model:              s.model,
		},
		userID:  userID,
		release: release,
	}, nil
}

func (s *Service) loadContext(ctx context.Context, session Session) ([]llm.Message, error) {
	snapshot, found, err := s.contextStore.Load(ctx, session.ID)
	if err != nil {
		s.logger.WarnContext(ctx, "context_cache_load_failed",
			"session_id", session.ID,
			"error_layer", "redis",
			"error", err,
		)
	} else if found && snapshot.Version == session.ContextVersion {
		return append([]llm.Message(nil), snapshot.Messages...), nil
	}

	history, err := s.repository.ListMessages(ctx, session.UserID, session.ID)
	if err != nil {
		return nil, fmt.Errorf("load session history from MySQL: %w", err)
	}
	historyMessages, err := completedHistoryMessages(history)
	if err != nil {
		return nil, err
	}
	return historyMessages, nil
}

func (s *Service) saveContextBestEffort(
	ctx context.Context,
	sessionID uint64,
	snapshot contextcache.Snapshot,
) {
	if err := s.contextStore.Save(ctx, sessionID, snapshot); err != nil {
		s.logger.WarnContext(ctx, "context_cache_save_failed",
			"session_id", sessionID,
			"error_layer", "redis",
			"error", err,
		)
	}
}

// completedHistoryMessages keeps only complete user/assistant turns. A user
// message whose assistant response failed or was cancelled is not model memory.
func completedHistoryMessages(history []Message) ([]llm.Message, error) {
	messages := make([]llm.Message, 0, len(history))
	var pendingUser *llm.Message
	for _, message := range history {
		switch message.Role {
		case RoleUser:
			pendingUser = nil
			if message.Status == MessageStatusCompleted && strings.TrimSpace(message.Content) != "" {
				value := llm.Message{Role: llm.RoleUser, Content: message.Content}
				pendingUser = &value
			}
		case RoleAssistant:
			if pendingUser != nil &&
				message.Status == MessageStatusCompleted &&
				strings.TrimSpace(message.Content) != "" {
				messages = append(
					messages,
					*pendingUser,
					llm.Message{Role: llm.RoleAssistant, Content: message.Content},
				)
			}
			pendingUser = nil
		default:
			return nil, fmt.Errorf("history message %d has unsupported role %q", message.ID, message.Role)
		}
	}
	return messages, nil
}

type generation struct {
	userID           uint64
	repository       Repository
	provider         llm.Provider
	providerMessages []llm.Message
	memoryMessages   []llm.Message
	failureContext   []llm.Message
	sources          []grounding.Source
	citedSourceIDs   []string
	contextStore     contextcache.Store
	contextBuilder   contextbuilder.ContextBuilder
	contextVersion   uint64
	logger           *slog.Logger
	metadata         StreamMetadata
	release          func()

	stateMu sync.Mutex
	state   generationState
}

type generationState uint8

const (
	generationPrepared generationState = iota
	generationRunning
	generationFinished
)

func (g *generation) Metadata() StreamMetadata {
	return g.metadata
}

func (g *generation) Sources() []grounding.Source {
	result := make([]grounding.Source, len(g.sources))
	copy(result, g.sources)
	return result
}

func (g *generation) CitedSourceIDs() []string {
	g.stateMu.Lock()
	defer g.stateMu.Unlock()
	result := make([]string, len(g.citedSourceIDs))
	copy(result, g.citedSourceIDs)
	return result
}

func (g *generation) Run(ctx context.Context, emit func(llm.StreamEvent) error) error {
	if !g.begin() {
		return ErrPreparedStreamUsed
	}
	defer g.finish()

	if emit == nil {
		return g.fail(ctx, withLayer(ErrorLayerTransport, ErrEmitterRequired), "")
	}
	stream, err := g.provider.Stream(ctx, llm.ChatRequest{Messages: g.providerMessages})
	if err != nil {
		return g.fail(ctx, withLayer(ErrorLayerModel, fmt.Errorf("start provider stream: %w", err)), "")
	}
	if stream == nil {
		return g.fail(ctx, withLayer(ErrorLayerModel, ErrNilStream), "")
	}

	var content strings.Builder
	var completion llm.StreamEvent
	completed := false
	var consumeErr error
	for stream.Next() {
		event := stream.Event()
		if completed {
			consumeErr = withLayer(ErrorLayerModel, fmt.Errorf("provider emitted %q after completion", event.Type))
			break
		}
		switch event.Type {
		case llm.EventTextDelta:
			content.WriteString(event.TextDelta)
			if err := emit(event); err != nil {
				consumeErr = withLayer(ErrorLayerTransport, fmt.Errorf("emit stream event: %w", err))
			}
		case llm.EventCompleted:
			completed = true
			completion = event
		default:
			consumeErr = withLayer(ErrorLayerModel, fmt.Errorf("unsupported provider event type %q", event.Type))
		}
		if consumeErr != nil {
			break
		}
	}
	if consumeErr == nil && stream.Err() != nil {
		consumeErr = withLayer(ErrorLayerModel, fmt.Errorf("read provider stream: %w", stream.Err()))
	}
	if closeErr := stream.Close(); consumeErr == nil && closeErr != nil {
		consumeErr = withLayer(ErrorLayerModel, fmt.Errorf("close provider stream: %w", closeErr))
	}
	if consumeErr != nil {
		return g.fail(ctx, consumeErr, content.String())
	}
	if !completed {
		return g.fail(ctx, withLayer(ErrorLayerModel, ErrIncompleteStream), content.String())
	}
	if strings.TrimSpace(content.String()) == "" {
		return g.fail(ctx, withLayer(ErrorLayerModel, ErrEmptyResponse), "")
	}

	if err := g.finalize(ctx, content.String(), MessageStatusCompleted); err != nil {
		return withLayer(ErrorLayerPersistence, fmt.Errorf("persist completed assistant message: %w", err))
	}
	g.setCitedSourceIDs(grounding.ValidCitedSourceIDs(content.String(), g.sources))
	successContext := append([]llm.Message(nil), g.memoryMessages...)
	successContext = append(successContext, llm.Message{
		Role:    llm.RoleAssistant,
		Content: content.String(),
	})
	g.saveContextBestEffort(ctx, successContext)
	if err := emit(completion); err != nil {
		return withLayer(ErrorLayerTransport, fmt.Errorf("emit completion event: %w", err))
	}
	return nil
}

func (g *generation) setCitedSourceIDs(values []string) {
	g.stateMu.Lock()
	g.citedSourceIDs = append([]string(nil), values...)
	g.stateMu.Unlock()
}

func (g *generation) Abort(ctx context.Context) error {
	if !g.begin() {
		return ErrPreparedStreamUsed
	}
	defer g.finish()
	if err := g.finalize(ctx, "", MessageStatusCancelled); err != nil {
		return withLayer(ErrorLayerPersistence, fmt.Errorf("persist cancelled assistant message: %w", err))
	}
	g.saveContextBestEffort(ctx, g.failureContext)
	return nil
}

func (g *generation) fail(ctx context.Context, cause error, content string) error {
	status := MessageStatusFailed
	if ctx.Err() != nil || errors.Is(cause, context.Canceled) {
		status = MessageStatusCancelled
	}
	if err := g.finalize(ctx, content, status); err != nil {
		return errors.Join(cause, withLayer(ErrorLayerPersistence, fmt.Errorf("persist %s assistant message: %w", status, err)))
	}
	g.saveContextBestEffort(ctx, g.failureContext)
	return cause
}

func (g *generation) finalize(ctx context.Context, content string, status MessageStatus) error {
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finalizeTimeout)
	defer cancel()
	return g.repository.FinalizeAssistant(
		persistCtx,
		g.userID,
		g.metadata.AssistantMessageID,
		content,
		status,
	)
}

func (g *generation) saveContextBestEffort(ctx context.Context, messages []llm.Message) {
	trimmed, err := g.contextBuilder.Trim(messages)
	if err != nil {
		g.logger.Warn("context_cache_trim_failed", "session_id", g.metadata.SessionID, "error", err)
		return
	}
	cacheCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finalizeTimeout)
	defer cancel()
	if err := g.contextStore.Save(cacheCtx, g.metadata.SessionID, contextcache.Snapshot{
		Version:  g.contextVersion,
		Messages: trimmed.Messages,
	}); err != nil {
		g.logger.WarnContext(
			cacheCtx,
			"context_cache_save_failed",
			"session_id", g.metadata.SessionID,
			"error_layer", "redis",
			"error", err,
		)
	}
}

func (g *generation) begin() bool {
	g.stateMu.Lock()
	defer g.stateMu.Unlock()
	if g.state != generationPrepared {
		return false
	}
	g.state = generationRunning
	return true
}

func (g *generation) finish() {
	g.stateMu.Lock()
	g.state = generationFinished
	g.stateMu.Unlock()
	g.release()
}

type sessionLocks struct {
	mu     sync.Mutex
	active map[uint64]struct{}
}

func newSessionLocks() *sessionLocks {
	return &sessionLocks{active: make(map[uint64]struct{})}
}

func (l *sessionLocks) tryLock(sessionID uint64) (func(), bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, exists := l.active[sessionID]; exists {
		return nil, false
	}
	l.active[sessionID] = struct{}{}
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			delete(l.active, sessionID)
			l.mu.Unlock()
		})
	}, true
}
