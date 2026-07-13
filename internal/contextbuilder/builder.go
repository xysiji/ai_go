// Package contextbuilder creates bounded model input from conversation history.
package contextbuilder

import (
	"errors"
	"fmt"
	"unicode"
	"unicode/utf8"

	"ai_go/internal/llm"
)

var (
	ErrInvalidConfig          = errors.New("invalid context builder config")
	ErrCurrentMessageTooLarge = errors.New("current message exceeds the input token budget")
)

type Config struct {
	MaxHistoryMessages int
	MaxInputTokens     int
	MessageOverhead    int
}

type Result struct {
	Messages        []llm.Message
	EstimatedTokens int
	DroppedMessages int
}

type ContextBuilder interface {
	Build(history []llm.Message, current llm.Message) (Result, error)
	BuildReserved(history []llm.Message, current llm.Message, reservedTokens int) (Result, error)
	Trim(history []llm.Message) (Result, error)
}

type Builder struct {
	config    Config
	estimator Estimator
}

func New(config Config, estimator Estimator) (*Builder, error) {
	if config.MaxHistoryMessages < 0 || config.MaxInputTokens <= 0 || config.MessageOverhead < 0 {
		return nil, ErrInvalidConfig
	}
	if estimator == nil {
		return nil, fmt.Errorf("token estimator is required")
	}
	return &Builder{config: config, estimator: estimator}, nil
}

func (b *Builder) Build(history []llm.Message, current llm.Message) (Result, error) {
	return b.BuildReserved(history, current, b.messageTokens(current))
}

// BuildReserved trims history using the actual cost of an alternate model
// prompt while keeping the original current message in conversation memory.
func (b *Builder) BuildReserved(
	history []llm.Message,
	current llm.Message,
	reservedTokens int,
) (Result, error) {
	if current.Role != llm.RoleUser {
		return Result{}, fmt.Errorf("current message must have role %q", llm.RoleUser)
	}
	currentCost := b.messageTokens(current)
	if reservedTokens < currentCost {
		reservedTokens = currentCost
	}
	if reservedTokens > b.config.MaxInputTokens {
		return Result{}, ErrCurrentMessageTooLarge
	}
	result, err := b.trim(history, reservedTokens)
	if err != nil {
		return Result{}, err
	}
	result.Messages = append(result.Messages, current)
	return result, nil
}

func (b *Builder) Trim(history []llm.Message) (Result, error) {
	return b.trim(history, 0)
}

func (b *Builder) trim(history []llm.Message, reservedTokens int) (Result, error) {
	candidates := append([]llm.Message(nil), history...)
	for index, message := range candidates {
		if message.Role != llm.RoleUser && message.Role != llm.RoleAssistant {
			return Result{}, fmt.Errorf("history message %d has unsupported role %q", index, message.Role)
		}
	}
	dropped := 0
	if len(candidates) > b.config.MaxHistoryMessages {
		dropped = len(candidates) - b.config.MaxHistoryMessages
		candidates = candidates[len(candidates)-b.config.MaxHistoryMessages:]
	}
	for len(candidates) > 0 && candidates[0].Role == llm.RoleAssistant {
		candidates = candidates[1:]
		dropped++
	}

	total := reservedTokens
	for _, message := range candidates {
		total += b.messageTokens(message)
	}
	for total > b.config.MaxInputTokens && len(candidates) > 0 {
		total -= b.messageTokens(candidates[0])
		candidates = candidates[1:]
		dropped++
		for len(candidates) > 0 && candidates[0].Role == llm.RoleAssistant {
			total -= b.messageTokens(candidates[0])
			candidates = candidates[1:]
			dropped++
		}
	}

	messages := make([]llm.Message, 0, len(candidates))
	messages = append(messages, candidates...)
	return Result{
		Messages:        messages,
		EstimatedTokens: total,
		DroppedMessages: dropped,
	}, nil
}

func (b *Builder) messageTokens(message llm.Message) int {
	return b.config.MessageOverhead + b.estimator.Estimate(message.Content)
}

type Estimator interface {
	Estimate(text string) int
}

// HeuristicEstimator is intentionally deterministic rather than pretending to
// be an exact model tokenizer. CJK characters count as one token; other UTF-8
// bytes are estimated at four bytes per token.
type HeuristicEstimator struct{}

func (HeuristicEstimator) Estimate(text string) int {
	if text == "" {
		return 0
	}
	tokens := 0
	nonCJKBytes := 0
	flushNonCJK := func() {
		if nonCJKBytes == 0 {
			return
		}
		tokens += (nonCJKBytes + 3) / 4
		nonCJKBytes = 0
	}
	for _, value := range text {
		if isCJK(value) {
			flushNonCJK()
			tokens++
			continue
		}
		size := utf8.RuneLen(value)
		if size < 1 {
			size = 1
		}
		nonCJKBytes += size
	}
	flushNonCJK()
	return tokens
}

func isCJK(value rune) bool {
	return unicode.Is(unicode.Han, value) ||
		unicode.Is(unicode.Hiragana, value) ||
		unicode.Is(unicode.Katakana, value) ||
		unicode.Is(unicode.Hangul, value)
}
