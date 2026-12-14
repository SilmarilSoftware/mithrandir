package ai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// ModelRoleTest marks the calls an admin's provider test makes, so they are
// counted apart from the work roles.
const ModelRoleTest = "test"

// ErrTokenCap is returned, before any request is sent, by a metered model
// whose provider has used its monthly token cap.
var ErrTokenCap = errors.New("ai: the provider's monthly token cap is reached")

// UsageStore records model calls and reports a provider's token budget.
// *store.Store implements it.
type UsageStore interface {
	RecordAIUsage(ctx context.Context, u store.AIUsage) error
	AITokenBudget(ctx context.Context, providerID string, since time.Time) (store.AITokenBudget, error)
	AIRoleProvider(ctx context.Context, role string) (store.AIProvider, string, error)
}

// RoleModel connects to the provider picked for role (chat or categorize)
// and returns its model, metered. A role with no model picked is
// store.ErrNotFound.
func (s *Settings) RoleModel(ctx context.Context, role string) (Model, error) {
	p, name, err := s.Usage.AIRoleProvider(ctx, role)
	if err != nil {
		return nil, err
	}
	return s.ProviderModel(ctx, p, name, role)
}

// ProviderModel connects to p and returns its model name, metered as role:
// a chat model a person picked, which is not the role's own.
func (s *Settings) ProviderModel(ctx context.Context, p store.AIProvider, name, role string) (Model, error) {
	host, err := s.Connect(ctx, p)
	if err != nil {
		return nil, err
	}
	caps := Capabilities{Tools: p.Tools, JSONSchema: p.JSONSchema, Streaming: p.Streaming, ContextTokens: p.ContextTokens, ParallelCalls: ParallelCalls(p)}
	return s.Metered(host.Model(name, caps), p, role, name), nil
}

// RoleEmbedder is RoleModel for the embed role.
func (s *Settings) RoleEmbedder(ctx context.Context) (Embedder, error) {
	m, err := s.RoleEmbedModel(ctx)
	return m.Embedder, err
}

// EmbedModel is the embed role's embedder, metered, with the provider type
// and model name that, with the vector size, identify its vectors.
type EmbedModel struct {
	Embedder            Embedder
	ProviderType, Model string
}

// RoleEmbedModel is RoleEmbedder, also naming the provider type and model
// it connected to. A role with no model picked is store.ErrNotFound.
func (s *Settings) RoleEmbedModel(ctx context.Context) (EmbedModel, error) {
	p, name, err := s.Usage.AIRoleProvider(ctx, ModelRoleEmbed)
	if err != nil {
		return EmbedModel{}, err
	}
	host, err := s.Connect(ctx, p)
	if err != nil {
		return EmbedModel{}, err
	}
	return EmbedModel{Embedder: s.MeteredEmbedder(host.Embedder(name), p, name), ProviderType: p.Type, Model: name}, nil
}

// Metered wraps m so that every call is refused with ErrTokenCap once p has
// used its monthly token cap, and otherwise recorded in ai_usage with its
// tokens and latency, whether it succeeds or not.
func (s *Settings) Metered(m Model, p store.AIProvider, role, model string) Model {
	return &meteredModel{inner: m, meter: s.meter(p, role, model)}
}

// MeteredEmbedder is Metered for an embedder. Hosts do not report tokens
// for embeddings, so only latency is recorded.
func (s *Settings) MeteredEmbedder(e Embedder, p store.AIProvider, model string) Embedder {
	return &meteredEmbedder{inner: e, meter: s.meter(p, ModelRoleEmbed, model)}
}

func (s *Settings) meter(p store.AIProvider, role, model string) meter {
	now := s.Clock
	if now == nil {
		now = time.Now
	}
	log := s.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	tracer := s.Tracer
	if tracer == nil {
		tracer = noop.NewTracerProvider().Tracer("")
	}
	return meter{usage: s.Usage, observe: s.Observe, tracer: tracer, now: now, log: log, provider: p, role: role, model: model}
}

type meter struct {
	usage    UsageStore
	observe  func(role, providerKind string, inputTokens, outputTokens, cacheRead, cacheWrite int, ok bool)
	tracer   trace.Tracer
	now      func() time.Time
	log      *slog.Logger
	provider store.AIProvider
	role     string
	model    string
}

// check refuses the call when the provider's cap for this calendar month
// (UTC) is used up.
func (m meter) check(ctx context.Context) error {
	now := m.now().UTC()
	b, err := m.usage.AITokenBudget(ctx, m.provider.ID, time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		return fmt.Errorf("ai: check token budget: %w", err)
	}
	if b.Cap > 0 && b.Used >= b.Cap {
		return fmt.Errorf("%w: %s used %d of its %d tokens this month", ErrTokenCap, m.provider.Name, b.Used, b.Cap)
	}
	return nil
}

// span starts the call's span. Only the role, provider type and model name
// go in it, and record adds the token counts: never the request, reply,
// error text or key.
func (m meter) span(ctx context.Context) (context.Context, trace.Span) {
	return m.tracer.Start(ctx, "ai "+m.role, trace.WithSpanKind(trace.SpanKindClient), trace.WithAttributes(
		attribute.String("mithrandir.ai.role", m.role), attribute.String("gen_ai.provider.name", m.provider.Type),
		attribute.String("gen_ai.request.model", m.model)))
}

// record ends span and stores the call, with the number of tools its reply
// asked to call, even when ctx was cancelled. A
// failure to record is logged rather than returned, so it never loses a
// reply.
func (m meter) record(ctx context.Context, span trace.Span, start time.Time, u Usage, toolCalls int, callErr error) {
	span.SetAttributes(attribute.Int("gen_ai.usage.input_tokens", max(u.InputTokens, 0)),
		attribute.Int("gen_ai.usage.output_tokens", max(u.OutputTokens, 0)),
		attribute.Int("gen_ai.usage.cache_read.input_tokens", max(u.CacheReadTokens, 0)),
		attribute.Int("gen_ai.usage.cache_creation.input_tokens", max(u.CacheWriteTokens, 0)))
	if callErr != nil {
		span.SetStatus(codes.Error, "")
	}
	span.End()
	if m.observe != nil {
		m.observe(m.role, m.provider.Type, u.InputTokens, u.OutputTokens, u.CacheReadTokens, u.CacheWriteTokens, callErr == nil)
	}
	err := m.usage.RecordAIUsage(context.WithoutCancel(ctx), store.AIUsage{
		ProviderID: m.provider.ID, Role: m.role, Model: m.model,
		InputTokens: max(u.InputTokens, 0), OutputTokens: max(u.OutputTokens, 0),
		CacheReadTokens: max(u.CacheReadTokens, 0), CacheWriteTokens: max(u.CacheWriteTokens, 0),
		Latency: max(m.now().Sub(start), 0), OK: callErr == nil, Failure: failureOf(callErr), ToolCalls: toolCalls,
	})
	if err != nil {
		m.log.WarnContext(ctx, "record ai usage", "provider", m.provider.ID, "role", m.role, "error", err)
	}
}

type meteredModel struct {
	inner Model
	meter meter
}

func (m *meteredModel) Capabilities() Capabilities { return m.inner.Capabilities() }

func (m *meteredModel) Chat(ctx context.Context, req Request) (*Response, error) {
	if err := m.meter.check(ctx); err != nil {
		return nil, err
	}
	ctx, span := m.meter.span(ctx)
	start := m.meter.now()
	resp, err := m.inner.Chat(ctx, req)
	u, calls := spentUsage(err), 0
	if resp != nil {
		u = resp.Usage
		for _, msg := range resp.Messages {
			calls += len(msg.ToolCalls)
		}
	}
	m.meter.record(ctx, span, start, u, calls, err)
	return resp, err
}

type meteredEmbedder struct {
	inner Embedder
	meter meter
}

func (e *meteredEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if err := e.meter.check(ctx); err != nil {
		return nil, err
	}
	ctx, span := e.meter.span(ctx)
	start := e.meter.now()
	out, err := e.inner.Embed(ctx, texts)
	e.meter.record(ctx, span, start, Usage{}, 0, err)
	return out, err
}

// failureOf names why a recorded call failed: a timeout or a cancelled call
// apart, otherwise the kind Classify gives. A call that worked is "".
func failureOf(err error) string {
	var ne net.Error
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
		return "timeout"
	}
	return string(Classify(err))
}
