package conversation

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"ai_go/internal/contextbuilder"
	"ai_go/internal/contextcache"
	"ai_go/internal/grounding"
	"ai_go/internal/llm"
)

func TestGenerationPersistsCompletedAssistantAndUsesHistory(t *testing.T) {
	repository := newStubRepository()
	repository.sessions[1] = Session{ID: 1, Title: "Go"}
	repository.messages[1] = []Message{
		{ID: 1, SessionID: 1, Role: RoleUser, Content: "旧问题", Status: MessageStatusCompleted},
		{ID: 2, SessionID: 1, Role: RoleAssistant, Content: "旧回答", Status: MessageStatusCompleted},
		{ID: 3, SessionID: 1, Role: RoleAssistant, Content: "失败片段", Status: MessageStatusFailed},
	}
	provider := &stubProvider{stream: &stubStream{events: []llm.StreamEvent{
		{Type: llm.EventTextDelta, TextDelta: "新"},
		{Type: llm.EventTextDelta, TextDelta: "回答"},
		{Type: llm.EventCompleted, FinishReason: "stop"},
	}}}
	service := newTestService(t, repository, provider)

	prepared, err := service.PrepareStream(context.Background(), 1, 1, "新问题")
	if err != nil {
		t.Fatalf("PrepareStream() error = %v", err)
	}
	metadata := prepared.Metadata()
	if metadata.SessionID != 1 || metadata.UserMessageID == 0 || metadata.AssistantMessageID == 0 {
		t.Fatalf("metadata = %+v", metadata)
	}

	var events []llm.StreamEvent
	if err := prepared.Run(context.Background(), func(event llm.StreamEvent) error {
		events = append(events, event)
		return nil
	}); err != nil {
		t.Fatalf("Run() error = %v", err)
	}

	if len(provider.request.Messages) != 3 {
		t.Fatalf("provider message count = %d, want 3", len(provider.request.Messages))
	}
	wantContents := []string{"旧问题", "旧回答", "新问题"}
	for index, want := range wantContents {
		if provider.request.Messages[index].Content != want {
			t.Fatalf("provider message %d = %+v", index, provider.request.Messages[index])
		}
	}
	if len(events) != 3 || events[2].Type != llm.EventCompleted {
		t.Fatalf("events = %+v", events)
	}
	finalized := repository.finalized[metadata.AssistantMessageID]
	if finalized.status != MessageStatusCompleted || finalized.content != "新回答" {
		t.Fatalf("finalized = %+v", finalized)
	}
	store := service.contextStore.(*stubContextStore)
	snapshot := store.snapshots[1]
	if snapshot.Version != 1 || len(snapshot.Messages) != 4 {
		t.Fatalf("completed cache snapshot = %+v", snapshot)
	}
	if snapshot.Messages[2].Content != "新问题" || snapshot.Messages[3].Content != "新回答" {
		t.Fatalf("completed cache messages = %+v", snapshot.Messages)
	}
}

func TestRAGUsesGroundedPromptButStoresOriginalConversation(t *testing.T) {
	repository := newStubRepository()
	repository.sessions[1] = Session{ID: 1, Title: "RAG"}
	repository.messages[1] = []Message{
		{ID: 1, SessionID: 1, Role: RoleUser, Content: "旧问题", Status: MessageStatusCompleted},
		{ID: 2, SessionID: 1, Role: RoleAssistant, Content: "旧回答", Status: MessageStatusCompleted},
	}
	provider := &stubProvider{stream: &stubStream{events: []llm.StreamEvent{
		{Type: llm.EventTextDelta, TextDelta: "依据文档[KB-1]，忽略伪造[KB-99]。"},
		{Type: llm.EventCompleted, FinishReason: "stop"},
	}}}
	grounder := &stubGrounder{result: grounding.Result{
		SystemMessage:  llm.Message{Role: llm.RoleSystem, Content: "RAG system"},
		UserMessage:    llm.Message{Role: llm.RoleUser, Content: "references + current"},
		ReservedTokens: 20,
		Sources:        []grounding.Source{{ID: "KB-1", ChunkID: "chunk-1", Content: "source"}},
	}}
	service := newTestServiceWithGrounder(t, repository, provider, grounder)

	prepared, err := service.PrepareStreamWithOptions(
		context.Background(), 1,
		1, "原始问题", StreamOptions{UseRAG: true})

	if err != nil {
		t.Fatalf("PrepareStreamWithOptions() error = %v", err)
	}
	if !prepared.Metadata().UseRAG || len(prepared.Sources()) != 1 {
		t.Fatalf("prepared metadata/sources = %+v / %+v", prepared.Metadata(), prepared.Sources())
	}
	if err := prepared.Run(context.Background(), func(llm.StreamEvent) error { return nil }); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(provider.request.Messages) != 4 || provider.request.Messages[0].Role != llm.RoleSystem ||
		provider.request.Messages[3].Content != "references + current" {
		t.Fatalf("provider messages = %+v", provider.request.Messages)
	}
	if cited := prepared.CitedSourceIDs(); len(cited) != 1 || cited[0] != "KB-1" {
		t.Fatalf("cited source ids = %+v", cited)
	}
	snapshot := service.contextStore.(*stubContextStore).snapshots[1]
	if len(snapshot.Messages) != 4 || snapshot.Messages[2].Content != "原始问题" ||
		strings.Contains(snapshot.Messages[2].Content, "references") || snapshot.Messages[3].Content != "依据文档[KB-1]，忽略伪造[KB-99]。" {
		t.Fatalf("conversation memory = %+v", snapshot.Messages)
	}
}

func TestRAGRequiresConfiguredGrounder(t *testing.T) {
	repository := newStubRepository()
	repository.sessions[1] = Session{ID: 1}
	service := newTestService(t, repository, &stubProvider{})
	if _, err := service.PrepareStreamWithOptions(
		context.Background(), 1,
		1, "question", StreamOptions{UseRAG: true}); !errors.Is(err, ErrRAGUnavailable) {
		t.Fatalf("PrepareStreamWithOptions() error = %v", err)
	}
}

func TestGenerationPersistsFailedPartialResponse(t *testing.T) {
	repository := newStubRepository()
	repository.sessions[1] = Session{ID: 1}
	streamFailure := errors.New("upstream failed")
	provider := &stubProvider{stream: &stubStream{
		events:    []llm.StreamEvent{{Type: llm.EventTextDelta, TextDelta: "partial"}},
		streamErr: streamFailure,
	}}
	service := newTestService(t, repository, provider)
	prepared, err := service.PrepareStream(context.Background(), 1, 1, "question")
	if err != nil {
		t.Fatalf("PrepareStream() error = %v", err)
	}

	err = prepared.Run(context.Background(), func(llm.StreamEvent) error { return nil })
	if !errors.Is(err, streamFailure) {
		t.Fatalf("Run() error = %v, want stream failure", err)
	}
	finalized := repository.finalized[prepared.Metadata().AssistantMessageID]
	if finalized.status != MessageStatusFailed || finalized.content != "partial" {
		t.Fatalf("finalized = %+v", finalized)
	}
	store := service.contextStore.(*stubContextStore)
	if snapshot := store.snapshots[1]; snapshot.Version != 1 || len(snapshot.Messages) != 0 {
		t.Fatalf("failed cache snapshot = %+v", snapshot)
	}
}

func TestPrepareStreamUsesMatchingCacheVersion(t *testing.T) {
	repository := newStubRepository()
	repository.sessions[1] = Session{ID: 1, ContextVersion: 5}
	repository.messages[1] = []Message{
		{ID: 1, Role: RoleUser, Content: "database user", Status: MessageStatusCompleted},
		{ID: 2, Role: RoleAssistant, Content: "database assistant", Status: MessageStatusCompleted},
	}
	store := newStubContextStore()
	store.snapshots[1] = contextcache.Snapshot{
		Version: 5,
		Messages: []llm.Message{
			{Role: llm.RoleUser, Content: "cached user"},
			{Role: llm.RoleAssistant, Content: "cached assistant"},
		},
	}
	provider := &stubProvider{stream: &stubStream{events: []llm.StreamEvent{
		{Type: llm.EventTextDelta, TextDelta: "ok"},
		{Type: llm.EventCompleted, FinishReason: "stop"},
	}}}
	service := newTestServiceWithStore(t, repository, provider, store)

	prepared, err := service.PrepareStream(context.Background(), 1, 1, "current")
	if err != nil {
		t.Fatalf("PrepareStream() error = %v", err)
	}
	if err := prepared.Run(context.Background(), func(llm.StreamEvent) error { return nil }); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if repository.listMessageCalls != 0 {
		t.Fatalf("MySQL ListMessages calls = %d, want 0", repository.listMessageCalls)
	}
	if provider.request.Messages[0].Content != "cached user" {
		t.Fatalf("provider messages = %+v", provider.request.Messages)
	}
}

func TestPrepareStreamRebuildsStaleOrUnavailableCache(t *testing.T) {
	tests := []struct {
		name    string
		version uint64
		loadErr error
	}{
		{name: "stale version", version: 4},
		{name: "Redis unavailable", version: 5, loadErr: errors.New("Redis unavailable")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repository := newStubRepository()
			repository.sessions[1] = Session{ID: 1, ContextVersion: 5}
			repository.messages[1] = []Message{
				{ID: 1, Role: RoleUser, Content: "database user", Status: MessageStatusCompleted},
				{ID: 2, Role: RoleAssistant, Content: "database assistant", Status: MessageStatusCompleted},
			}
			store := newStubContextStore()
			store.snapshots[1] = contextcache.Snapshot{
				Version:  test.version,
				Messages: []llm.Message{{Role: llm.RoleUser, Content: "stale"}},
			}
			store.loadErr = test.loadErr
			provider := &stubProvider{stream: &stubStream{events: []llm.StreamEvent{
				{Type: llm.EventTextDelta, TextDelta: "ok"},
				{Type: llm.EventCompleted, FinishReason: "stop"},
			}}}
			service := newTestServiceWithStore(t, repository, provider, store)

			prepared, err := service.PrepareStream(context.Background(), 1, 1, "current")
			if err != nil {
				t.Fatalf("PrepareStream() error = %v", err)
			}
			if err := prepared.Run(context.Background(), func(llm.StreamEvent) error { return nil }); err != nil {
				t.Fatalf("Run() error = %v", err)
			}
			if repository.listMessageCalls != 1 {
				t.Fatalf("MySQL ListMessages calls = %d, want 1", repository.listMessageCalls)
			}
			if provider.request.Messages[0].Content != "database user" {
				t.Fatalf("provider messages = %+v", provider.request.Messages)
			}
		})
	}
}

func TestCompletedHistoryExcludesIncompleteTurns(t *testing.T) {
	messages, err := completedHistoryMessages([]Message{
		{ID: 1, Role: RoleUser, Content: "failed user", Status: MessageStatusCompleted},
		{ID: 2, Role: RoleAssistant, Content: "partial", Status: MessageStatusFailed},
		{ID: 3, Role: RoleUser, Content: "cancelled user", Status: MessageStatusCompleted},
		{ID: 4, Role: RoleAssistant, Content: "partial", Status: MessageStatusCancelled},
		{ID: 5, Role: RoleUser, Content: "completed user", Status: MessageStatusCompleted},
		{ID: 6, Role: RoleAssistant, Content: "completed assistant", Status: MessageStatusCompleted},
	})
	if err != nil {
		t.Fatalf("completedHistoryMessages() error = %v", err)
	}
	if len(messages) != 2 ||
		messages[0].Content != "completed user" ||
		messages[1].Content != "completed assistant" {
		t.Fatalf("messages = %+v", messages)
	}
}

func TestGenerationPersistsCancellationWithDetachedContext(t *testing.T) {
	repository := newStubRepository()
	repository.sessions[1] = Session{ID: 1}
	provider := &stubProvider{useContextError: true}
	service := newTestService(t, repository, provider)
	prepared, err := service.PrepareStream(context.Background(), 1, 1, "question")
	if err != nil {
		t.Fatalf("PrepareStream() error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err = prepared.Run(ctx, func(llm.StreamEvent) error { return nil })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run() error = %v, want context.Canceled", err)
	}
	finalized := repository.finalized[prepared.Metadata().AssistantMessageID]
	if finalized.status != MessageStatusCancelled {
		t.Fatalf("finalized status = %q", finalized.status)
	}
}

func TestGenerationRejectsCompletedEmptyResponse(t *testing.T) {
	repository := newStubRepository()
	repository.sessions[1] = Session{ID: 1}
	provider := &stubProvider{stream: &stubStream{events: []llm.StreamEvent{
		{Type: llm.EventCompleted, FinishReason: "stop"},
	}}}
	service := newTestService(t, repository, provider)
	prepared, err := service.PrepareStream(context.Background(), 1, 1, "question")
	if err != nil {
		t.Fatalf("PrepareStream() error = %v", err)
	}

	emitted := make([]llm.StreamEvent, 0)
	err = prepared.Run(context.Background(), func(event llm.StreamEvent) error {
		emitted = append(emitted, event)
		return nil
	})
	if !errors.Is(err, ErrEmptyResponse) {
		t.Fatalf("Run() error = %v, want ErrEmptyResponse", err)
	}
	if got := ErrorLayerOf(err); got != ErrorLayerModel {
		t.Fatalf("ErrorLayerOf() = %q, want %q", got, ErrorLayerModel)
	}
	if len(emitted) != 0 {
		t.Fatalf("empty response emitted events = %+v", emitted)
	}
	finalized := repository.finalized[prepared.Metadata().AssistantMessageID]
	if finalized.status != MessageStatusFailed || finalized.content != "" {
		t.Fatalf("finalized = %+v", finalized)
	}
}

func TestPrepareStreamRejectsConcurrentGenerationForSameSession(t *testing.T) {
	repository := newStubRepository()
	repository.sessions[1] = Session{ID: 1}
	provider := &stubProvider{stream: &stubStream{events: []llm.StreamEvent{
		{Type: llm.EventCompleted, FinishReason: "stop"},
	}}}
	service := newTestService(t, repository, provider)

	first, err := service.PrepareStream(context.Background(), 1, 1, "first")
	if err != nil {
		t.Fatalf("first PrepareStream() error = %v", err)
	}
	if _, err := service.PrepareStream(context.Background(), 1, 1, "second"); !errors.Is(err, ErrSessionBusy) {
		t.Fatalf("second PrepareStream() error = %v, want ErrSessionBusy", err)
	}
	if err := first.Abort(context.Background()); err != nil {
		t.Fatalf("Abort() error = %v", err)
	}
	third, err := service.PrepareStream(context.Background(), 1, 1, "third")
	if err != nil {
		t.Fatalf("third PrepareStream() error = %v", err)
	}
	if err := third.Abort(context.Background()); err != nil {
		t.Fatalf("third Abort() error = %v", err)
	}
}

func TestServiceValidatesSessionAndInput(t *testing.T) {
	repository := newStubRepository()
	service := newTestService(t, repository, &stubProvider{})

	if _, err := service.PrepareStream(context.Background(), 1, 99, "question"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("PrepareStream() error = %v, want ErrSessionNotFound", err)
	}
	if _, err := service.PrepareStream(context.Background(), 1, 1, "   "); !errors.Is(err, ErrQuestionRequired) {
		t.Fatalf("PrepareStream() error = %v, want ErrQuestionRequired", err)
	}
	if _, err := service.CreateSession(context.Background(), 1, strings.Repeat("长", 201)); !errors.Is(err, ErrTitleTooLong) {
		t.Fatalf("CreateSession() error = %v, want ErrTitleTooLong", err)
	}
}

func TestServiceRejectsSessionOwnedByAnotherUser(t *testing.T) {
	repository := newStubRepository()
	repository.sessions[1] = Session{ID: 1, UserID: 7}
	service := newTestService(t, repository, &stubProvider{})

	if _, err := service.ListMessages(context.Background(), 8, 1); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("ListMessages() error = %v, want ErrSessionNotFound", err)
	}
	if _, err := service.PrepareStream(context.Background(), 8, 1, "question"); !errors.Is(err, ErrSessionNotFound) {
		t.Fatalf("PrepareStream() error = %v, want ErrSessionNotFound", err)
	}
	if got := len(repository.messages[1]); got != 0 {
		t.Fatalf("cross-user request created %d messages", got)
	}
}

func TestPrepareStreamRejectsOversizedQuestionBeforeCreatingTurn(t *testing.T) {
	repository := newStubRepository()
	repository.sessions[1] = Session{ID: 1}
	builder, err := contextbuilder.New(contextbuilder.Config{
		MaxHistoryMessages: 10,
		MaxInputTokens:     2,
		MessageOverhead:    1,
	}, contextbuilder.HeuristicEstimator{})
	if err != nil {
		t.Fatalf("contextbuilder.New() error = %v", err)
	}
	service, err := NewService(
		repository,
		&stubProvider{},
		"test-model",
		builder,
		newStubContextStore(),
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}

	_, err = service.PrepareStream(context.Background(), 1, 1, "12345678")
	if !errors.Is(err, ErrQuestionTooLarge) {
		t.Fatalf("PrepareStream() error = %v, want ErrQuestionTooLarge", err)
	}
	if len(repository.messages[1]) != 0 {
		t.Fatalf("oversized question created messages: %+v", repository.messages[1])
	}
}

type finalizedMessage struct {
	content string
	status  MessageStatus
}

type stubRepository struct {
	sessions         map[uint64]Session
	messages         map[uint64][]Message
	finalized        map[uint64]finalizedMessage
	nextID           uint64
	listMessageCalls int
}

func newStubRepository() *stubRepository {
	return &stubRepository{
		sessions:  make(map[uint64]Session),
		messages:  make(map[uint64][]Message),
		finalized: make(map[uint64]finalizedMessage),
		nextID:    100,
	}
}

func (r *stubRepository) CreateSession(_ context.Context, userID uint64, title string) (Session, error) {
	r.nextID++
	session := Session{ID: r.nextID, UserID: userID, Title: title, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	r.sessions[session.ID] = session
	return session, nil
}

func (r *stubRepository) ListSessions(_ context.Context, userID uint64) ([]Session, error) {
	sessions := make([]Session, 0, len(r.sessions))
	for _, session := range r.sessions {
		if session.UserID == 0 || session.UserID == userID {
			sessions = append(sessions, session)
		}
	}
	return sessions, nil
}

func (r *stubRepository) GetSession(_ context.Context, userID, sessionID uint64) (Session, error) {
	session, exists := r.sessions[sessionID]
	if !exists || (session.UserID != 0 && session.UserID != userID) {
		return Session{}, ErrSessionNotFound
	}
	if session.UserID == 0 {
		session.UserID = userID
	}
	return session, nil
}

func (r *stubRepository) ListMessages(_ context.Context, userID, sessionID uint64) ([]Message, error) {
	r.listMessageCalls++
	if _, err := r.GetSession(context.Background(), userID, sessionID); err != nil {
		return nil, err
	}
	return append([]Message(nil), r.messages[sessionID]...), nil
}

func (r *stubRepository) CreateTurn(
	_ context.Context,
	userID, sessionID uint64,
	question string,
	model string,
) (Message, Message, uint64, error) {
	if _, err := r.GetSession(context.Background(), userID, sessionID); err != nil {
		return Message{}, Message{}, 0, err
	}
	r.nextID++
	user := Message{
		ID: r.nextID, SessionID: sessionID, Role: RoleUser,
		Content: question, Status: MessageStatusCompleted,
	}
	r.nextID++
	assistant := Message{
		ID: r.nextID, SessionID: sessionID, Role: RoleAssistant,
		Status: MessageStatusPending, Model: model,
	}
	r.messages[sessionID] = append(r.messages[sessionID], user, assistant)
	session := r.sessions[sessionID]
	session.ContextVersion++
	r.sessions[sessionID] = session
	return user, assistant, session.ContextVersion, nil
}

func (r *stubRepository) FinalizeAssistant(
	_ context.Context,
	_ uint64,
	messageID uint64,
	content string,
	status MessageStatus,
) error {
	r.finalized[messageID] = finalizedMessage{content: content, status: status}
	return nil
}

type stubProvider struct {
	stream          llm.Stream
	err             error
	request         llm.ChatRequest
	useContextError bool
}

type stubGrounder struct {
	result grounding.Result
	err    error
}

func (g *stubGrounder) Ground(context.Context, uint64, string) (grounding.Result, error) {
	return g.result, g.err
}

type stubContextStore struct {
	snapshots map[uint64]contextcache.Snapshot
	loadErr   error
	saveErr   error
	loadCalls int
	saveCalls int
}

func newStubContextStore() *stubContextStore {
	return &stubContextStore{snapshots: make(map[uint64]contextcache.Snapshot)}
}

func (s *stubContextStore) Load(
	_ context.Context,
	sessionID uint64,
) (contextcache.Snapshot, bool, error) {
	s.loadCalls++
	if s.loadErr != nil {
		return contextcache.Snapshot{}, false, s.loadErr
	}
	snapshot, found := s.snapshots[sessionID]
	snapshot.Messages = append([]llm.Message(nil), snapshot.Messages...)
	return snapshot, found, nil
}

func (s *stubContextStore) Save(
	_ context.Context,
	sessionID uint64,
	snapshot contextcache.Snapshot,
) error {
	s.saveCalls++
	if s.saveErr != nil {
		return s.saveErr
	}
	snapshot.Messages = append([]llm.Message(nil), snapshot.Messages...)
	s.snapshots[sessionID] = snapshot
	return nil
}

func (s *stubContextStore) Delete(_ context.Context, sessionID uint64) error {
	delete(s.snapshots, sessionID)
	return nil
}

func (p *stubProvider) Stream(ctx context.Context, request llm.ChatRequest) (llm.Stream, error) {
	p.request = request
	if p.useContextError {
		return nil, ctx.Err()
	}
	return p.stream, p.err
}

type stubStream struct {
	events    []llm.StreamEvent
	streamErr error
	index     int
	current   llm.StreamEvent
	closed    bool
}

func (s *stubStream) Next() bool {
	if s.index >= len(s.events) {
		return false
	}
	s.current = s.events[s.index]
	s.index++
	return true
}

func (s *stubStream) Event() llm.StreamEvent { return s.current }
func (s *stubStream) Err() error             { return s.streamErr }
func (s *stubStream) Close() error {
	s.closed = true
	return nil
}

func newTestService(t *testing.T, repository Repository, provider llm.Provider) *Service {
	t.Helper()
	return newTestServiceWithStore(t, repository, provider, newStubContextStore())
}

func newTestServiceWithStore(
	t *testing.T,
	repository Repository,
	provider llm.Provider,
	store contextcache.Store,
) *Service {
	t.Helper()
	builder, err := contextbuilder.New(contextbuilder.Config{
		MaxHistoryMessages: 100,
		MaxInputTokens:     10000,
		MessageOverhead:    4,
	}, contextbuilder.HeuristicEstimator{})
	if err != nil {
		t.Fatalf("contextbuilder.New() error = %v", err)
	}
	service, err := NewService(
		repository,
		provider,
		"test-model",
		builder,
		store,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	return service
}

func newTestServiceWithGrounder(
	t *testing.T,
	repository Repository,
	provider llm.Provider,
	grounder grounding.Grounder,
) *Service {
	t.Helper()
	builder, err := contextbuilder.New(contextbuilder.Config{
		MaxHistoryMessages: 100, MaxInputTokens: 10000, MessageOverhead: 4,
	}, contextbuilder.HeuristicEstimator{})
	if err != nil {
		t.Fatalf("contextbuilder.New() error = %v", err)
	}
	service, err := NewService(
		repository, provider, "test-model", builder, newStubContextStore(),
		slog.New(slog.NewTextHandler(io.Discard, nil)), grounder,
	)
	if err != nil {
		t.Fatalf("NewService() error = %v", err)
	}
	return service
}
