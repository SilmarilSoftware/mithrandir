package ai

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/gomlx/go-huggingface/tokenizers/api"
	"github.com/gomlx/go-huggingface/tokenizers/hftokenizer"
	"github.com/knights-analytics/hugot"
	"github.com/knights-analytics/hugot/pipelines"

	"github.com/SilmarilSoftware/mithrandir/internal/ai/builtinmodel"
)

// BuiltinEmbedModel is the one model a builtin provider serves:
// all-minilm-l6-v2, run in-process in pure Go (docs/adr/0015).
const BuiltinEmbedModel = "all-minilm-l6-v2"

// BuiltinDimensions is the length of a BuiltinEmbedModel vector.
const BuiltinDimensions = 384

// builtinMaxTokens is the longest input the model reads, counting [CLS] and
// [SEP]: sentence-transformers' max_seq_length for all-MiniLM-L6-v2. Longer
// texts are cut, as sentence-transformers cuts them.
const builtinMaxTokens = 256

// ErrBuiltinNotInstalled is returned when the builtin model's files are not
// where Settings.BuiltinModelDir points, or do not match their pins. The
// image ships them; elsewhere `make model` fetches them.
var ErrBuiltinNotInstalled = errors.New("ai: the builtin model's files are not installed (models.builtin_dir, MITHRANDIR_MODELS_BUILTIN_DIR)")

// ErrChatUnsupported is returned by Chat on a provider that serves only
// embedding models.
var ErrChatUnsupported = errors.New("ai: this provider has no chat models")

// BuiltinProviderName names the builtin provider that startup adds when it
// makes the builtin model the default Embed model.
const BuiltinProviderName = "Built-in (all-MiniLM-L6-v2)"

// BuiltinInstalled reports whether dir holds the builtin model's files with
// their pinned sha256, so the builtin provider can embed.
func BuiltinInstalled(dir string) bool {
	return dir != "" && builtinmodel.Verify(dir, builtinmodel.Files()) == nil
}

// CanChat reports whether a provider type serves chat models. The builtin
// provider only embeds.
func CanChat(providerType string) bool { return providerType != TypeBuiltin }

// BuiltinEmbedder runs BuiltinEmbedModel in-process: tokenize, run the
// network, mean-pool over the attention mask, L2-normalize. Load it once and
// share it; it is safe for concurrent use and runs one batch at a time.
type BuiltinEmbedder struct {
	mu       sync.Mutex
	session  *hugot.Session
	pipeline *pipelines.FeatureExtractionPipeline
	tok      *hftokenizer.Tokenizer
}

// NewBuiltinEmbedder checks the model files in dir against their pinned
// sha256 and loads them. It takes about a second and a few hundred
// megabytes; Close releases them.
func NewBuiltinEmbedder(ctx context.Context, dir string) (*BuiltinEmbedder, error) {
	if dir == "" {
		return nil, ErrBuiltinNotInstalled
	}
	if err := builtinmodel.Verify(dir, builtinmodel.Files()); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBuiltinNotInstalled, err)
	}
	// The session outlives the call that loads it.
	ctx = context.WithoutCancel(ctx)
	tokJSON, err := os.ReadFile(filepath.Join(dir, "tokenizer.json"))
	if err != nil {
		return nil, fmt.Errorf("read builtin tokenizer: %w", err)
	}
	tok, err := hftokenizer.NewFromContent(nil, tokJSON)
	if err != nil {
		return nil, fmt.Errorf("load builtin tokenizer: %w", err)
	}
	if err := tok.With(api.EncodeOptions{IncludeSpans: true}); err != nil {
		return nil, fmt.Errorf("load builtin tokenizer: %w", err)
	}
	session, err := hugot.NewGoSession(ctx)
	if err != nil {
		return nil, fmt.Errorf("start builtin model session: %w", err)
	}
	pipeline, err := session.NewPipeline(hugot.FeatureExtractionConfig{
		ModelPath:    dir,
		Name:         BuiltinEmbedModel,
		OnnxFilename: "model.onnx",
		Options:      []hugot.FeatureExtractionOption{pipelines.WithNormalization()},
	})
	if err != nil {
		return nil, errors.Join(fmt.Errorf("load builtin model: %w", err), session.Destroy())
	}
	return &BuiltinEmbedder{session: session, pipeline: pipeline, tok: tok}, nil
}

// Embed returns one normalized vector per text, in order.
func (e *BuiltinEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	in := make([]string, len(texts))
	for i, t := range texts {
		in[i] = e.truncate(t)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out, err := e.pipeline.RunPipeline(ctx, in)
	if err != nil {
		return nil, fmt.Errorf("builtin embed: %w", err)
	}
	if len(out.Embeddings) != len(texts) {
		return nil, fmt.Errorf("builtin embed: got %d vectors for %d texts", len(out.Embeddings), len(texts))
	}
	return out.Embeddings, nil
}

// truncate cuts text after the last word piece that fits the model, since
// the pipeline itself does not cut and the network rejects longer inputs.
func (e *BuiltinEmbedder) truncate(text string) string {
	keep := builtinMaxTokens - 2 // room for [CLS] and [SEP]
	enc := e.tok.EncodeWithAnnotations(text)
	if len(enc.Spans) <= keep {
		return text
	}
	return text[:enc.Spans[keep-1].End]
}

// Close releases the model.
func (e *BuiltinEmbedder) Close() error { return e.session.Destroy() }

// builtinHost is the Host of a builtin provider.
type builtinHost struct{ embedder *BuiltinEmbedder }

func (h builtinHost) Model(string, Capabilities) Model { return noChatModel{} }

func (h builtinHost) Embedder(name string) Embedder {
	if name != BuiltinEmbedModel {
		return unknownEmbedder{name: name}
	}
	return h.embedder
}

type noChatModel struct{}

func (noChatModel) Capabilities() Capabilities { return Capabilities{} }

func (noChatModel) Chat(context.Context, Request) (*Response, error) {
	return nil, ErrChatUnsupported
}

type unknownEmbedder struct{ name string }

func (e unknownEmbedder) Embed(context.Context, []string) ([][]float32, error) {
	return nil, fmt.Errorf("%w: the builtin provider has no model %q, only %q", ErrInvalidSettings, e.name, BuiltinEmbedModel)
}

// builtinRuntime loads the shared BuiltinEmbedder on first use. A failed
// load is kept: the files do not change while the process runs.
type builtinRuntime struct {
	once     sync.Once
	embedder *BuiltinEmbedder
	err      error
}

func (r *builtinRuntime) host(ctx context.Context, dir string) (Host, error) {
	r.once.Do(func() { r.embedder, r.err = NewBuiltinEmbedder(ctx, dir) })
	if r.err != nil {
		return nil, r.err
	}
	return builtinHost{embedder: r.embedder}, nil
}
