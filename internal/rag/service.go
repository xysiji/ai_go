package rag

import (
	"context"
	"fmt"
	"strings"

	"ai_go/internal/contextbuilder"
	"ai_go/internal/grounding"
)

type ServiceConfig struct {
	MaxInputTokens  int
	MessageOverhead int
}

type Service struct {
	retriever *Retriever
	prompts   *PromptBuilder
	estimator contextbuilder.Estimator
	config    ServiceConfig
}

func NewService(
	retriever *Retriever,
	prompts *PromptBuilder,
	estimator contextbuilder.Estimator,
	config ServiceConfig,
) (*Service, error) {
	if retriever == nil || prompts == nil || estimator == nil || config.MaxInputTokens <= 0 || config.MessageOverhead < 0 {
		return nil, ErrInvalidConfig
	}
	return &Service{retriever: retriever, prompts: prompts, estimator: estimator, config: config}, nil
}

func (s *Service) Ground(ctx context.Context, userID uint64, question string) (grounding.Result, error) {
	if strings.TrimSpace(question) == "" {
		return grounding.Result{}, ErrQuestionMissing
	}
	sources, err := s.retriever.Retrieve(ctx, userID, question)
	if err != nil {
		return grounding.Result{}, err
	}
	for {
		systemMessage, userMessage := s.prompts.BuildRAG(question, sources)
		reserved := 2*s.config.MessageOverhead +
			s.estimator.Estimate(systemMessage.Content) + s.estimator.Estimate(userMessage.Content)
		if reserved <= s.config.MaxInputTokens {
			return grounding.Result{
				SystemMessage: systemMessage, UserMessage: userMessage,
				Sources: append([]grounding.Source(nil), sources...), ReservedTokens: reserved,
			}, nil
		}
		if len(sources) == 0 {
			return grounding.Result{}, fmt.Errorf("%w: %w: instructions and question require %d tokens", grounding.ErrInputTooLarge, ErrPromptTooLarge, reserved)
		}
		sources = sources[:len(sources)-1]
	}
}

var _ grounding.Grounder = (*Service)(nil)
