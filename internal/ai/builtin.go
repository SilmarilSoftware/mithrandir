package ai

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/gomlx/go-huggingface/tokenizers/api"
	"github.com/gomlx/go-huggingface/tokenizers/hftokenizer"
	"github.com/knights-analytics/hugot"
	"github.com/knights-analytics/hugot/pipelines"

	"github.com/SilmarilSoftware/mithrandir/internal/ai/builtinmodel"
)

// BuiltinEmbedModel is the one model a builtin provider serves:
// IBM's granite-embedding-small-english-r2, run in-process in pure Go.
const BuiltinEmbedModel = "granite-embedding-small-english-r2"

// BuiltinDimensions is the length of a BuiltinEmbedModel vector.
const BuiltinDimensions = 384

// builtinMaxTokens is the longest input Mithrandir gives the model, counting
// [CLS] and [SEP]. The model reads up to 8,192 tokens, but an index document
// is about 130 and attention costs grow with the square of the length, so
// longer texts are cut here.
const builtinMaxTokens = 512

// builtinRunSize is the most texts one run of the network takes. The Go
// backend keeps the buffers of every tensor size it has run, so a batch of
// 32 long texts holds about twice the memory of runs of 8, for the same
// speed.
const builtinRunSize = 8

// ErrBuiltinNotInstalled is returned when the builtin model's files are not
// where Settings.BuiltinModelDir points, or do not match their pins. The
// image ships them; elsewhere `make model` fetches them.
var ErrBuiltinNotInstalled = errors.New("ai: the builtin model's files are not installed (models.builtin_dir, MITHRANDIR_MODELS_BUILTIN_DIR)")

// ErrChatUnsupported is returned by Chat on a provider that serves only
// embedding models.
var ErrChatUnsupported = errors.New("ai: this provider has no chat models")

// BuiltinProviderName names the builtin provider that startup adds when it
// makes the builtin model the default Embed model.
const BuiltinProviderName = "Built-in (Granite small r2)"

// BuiltinInstalled reports whether dir holds the builtin model's files with
// their pinned sha256, so the builtin provider can embed.
func BuiltinInstalled(dir string) bool {
	return dir != "" && builtinmodel.Verify(dir, builtinmodel.Files()) == nil
}

// CanChat reports whether a provider type serves chat models. The builtin
// provider only embeds.
func CanChat(providerType string) bool { return providerType != TypeBuiltin }

// BuiltinEmbedder runs BuiltinEmbedModel in-process: tokenize, run the
// network, take the first token's hidden state (the model's CLS pooling),
// L2-normalize. Load it once and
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
	tokJSON, err := os.ReadFile(filepath.Join(dir, "tokenizer.json")) //nolint:gosec // G304: the model directory is the app's own setting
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
	// Texts of about the same length run together, so a run pads little.
	order := make([]int, len(in))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(len(in[a]), len(in[b])) })
	e.mu.Lock()
	defer e.mu.Unlock()
	vecs := make([][]float32, len(texts))
	for run := range slices.Chunk(order, builtinRunSize) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		batch := make([]string, len(run))
		for i, at := range run {
			batch[i] = in[at]
		}
		// hugot only mean-pools, so take the raw hidden states and pool them
		// as the model does: the vector of the first token, [CLS].
		out, err := e.pipeline.RunRaw(ctx, batch)
		if err != nil {
			return nil, fmt.Errorf("builtin embed: %w", err)
		}
		if len(out.HiddenStates) != len(batch) {
			return nil, fmt.Errorf("builtin embed: got %d outputs for %d texts", len(out.HiddenStates), len(batch))
		}
		for i, tokens := range out.HiddenStates {
			if len(tokens) == 0 || len(tokens[0]) != BuiltinDimensions {
				return nil, fmt.Errorf("builtin embed: output %d has no %d-dimension first token", run[i], BuiltinDimensions)
			}
			vecs[run[i]] = normalize(tokens[0])
		}
	}
	return vecs, nil
}

// normalize returns v scaled to unit length, in a new slice.
func normalize(v []float32) []float32 {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	out := make([]float32, len(v))
	if sum == 0 {
		return out
	}
	scale := 1 / math.Sqrt(sum)
	for i, x := range v {
		out[i] = float32(float64(x) * scale)
	}
	return out
}

// truncate cuts text after the last word piece that fits the model, since
// the pipeline itself does not cut and the network rejects longer inputs.
func (e *BuiltinEmbedder) truncate(text string) string {
	keep := builtinMaxTokens - 2 // room for [CLS] and [SEP]
	enc := e.tok.EncodeWithAnnotations(text)
	if len(enc.Spans) <= keep {
		return text
	}
	// A byte-level tokenizer makes a token of a trailing space, so drop it.
	return strings.TrimRightFunc(text[:enc.Spans[keep-1].End], unicode.IsSpace)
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
