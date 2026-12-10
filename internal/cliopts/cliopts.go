// Package cliopts defines the command-line flag surface shared by the ds4go
// CLI and examples.
//
// Model and runtime flags follow the upstream ds4 C programs. Server-only
// options implement a documented subset; ValidateCacheFlags rejects unsupported
// cache and trace settings. --lib selects the shared library loaded at runtime.
//
// The engine and runtime flags common to both programs live on EngineFlags,
// embedded in CLIConfig and ServerConfig. Invalid flag values surface as
// errors from EngineOptions; only Parse itself exits the process.
package cliopts

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/NimbleMarkets/ds4go"
	"github.com/NimbleMarkets/ds4go/ds4api"
	"github.com/spf13/pflag"
)

// CLIConfig holds the `ds4` CLI option surface (ds4_cli.c).
type CLIConfig struct {
	flags *pflag.FlagSet
	// EngineFlags is the engine and runtime option surface shared with
	// ds4-server.
	EngineFlags

	// Model and runtime (CLI-only).
	Images                  []string
	ExpertProfile           string
	RawPrompt               bool
	PrefixFile              string
	DumpLogits              string
	DecodeConsistency       int
	PerplexityFile          string
	IMatrixMinExpertSamples int

	// Prompt and generation.
	Prompt          string
	PromptFile      string
	System          string
	Tokens          int
	Temp            float32
	TopK            int32
	PresencePenalty float32
	TopP            float32
	MinP            float32
	Seed            uint64
	Think           bool
	ThinkMax        bool
	ThinkLevel      ThinkLevelFlag // --think-level (V4.1 reasoning effort); unset unless given
	NoThink         bool

	// Diagnostics.
	Inspect              bool
	DumpTokens           bool
	DumpLogprobs         string
	LogprobsTopK         int
	IMatrixDataset       string
	IMatrixOut           string
	IMatrixMaxPrompts    int
	IMatrixMaxTokens     int
	HeadTest             bool
	FirstTokenTest       bool
	MetalGraphTest       bool
	MetalGraphFullTest   bool
	MetalGraphPromptTest bool
}

// RegisterCLI registers the full `ds4` CLI flag set on fs and returns the
// config that fs.Parse will populate.
func RegisterCLI(fs *pflag.FlagSet) *CLIConfig {
	c := &CLIConfig{flags: fs}

	// Model and runtime.
	registerEngineFlags(fs, &c.EngineFlags, engineFlagHelp{
		ctx:         "context size allocated for the session",
		threads:     "CPU helper threads for host-side or reference work",
		warmWeights: "touch mapped tensor pages before generation",
	})
	fs.StringArrayVar(&c.Images, "image", nil, "PNG or JPEG to attach to the prompt; repeatable, attached in order after the text")
	fs.StringVar(&c.ExpertProfile, "expert-profile", "", "load one f32 expert profile from FILE")

	// Prompt and generation.
	fs.StringVarP(&c.Prompt, "prompt", "p", "", "prompt to generate from")
	fs.StringVar(&c.PromptFile, "prompt-file", "", "read the prompt text from FILE")
	fs.BoolVar(&c.RawPrompt, "raw", false, "tokenize the one-shot prompt without chat markers")
	fs.BoolVar(&c.RawPrompt, "raw-prompt", false, "same as --raw")
	fs.StringVar(&c.PrefixFile, "prefix-file", "", "preload complete alternating USER:/ASSISTANT: turns from FILE before the live conversation")
	fs.StringVar(&c.System, "system", "You are a helpful assistant", "system prompt; empty string disables the default")
	fs.IntVarP(&c.Tokens, "tokens", "n", 50000, "maximum tokens to generate")
	fs.Float32Var(&c.Temp, "temp", ds4.DefaultTemperature, "sampling temperature; 0 is greedy/deterministic")
	fs.Int32Var(&c.TopK, "top-k", 0, "limit sampling to the best K tokens")
	fs.Float32Var(&c.PresencePenalty, "presence-penalty", 0, "penalty for tokens already emitted in the current reply (-2..2)")
	fs.Float32Var(&c.TopP, "top-p", ds4.DefaultTopP, "nucleus sampling probability")
	fs.Float32Var(&c.MinP, "min-p", ds4.DefaultMinP, "keep tokens scoring at least F times the top token")
	fs.Uint64Var(&c.Seed, "seed", 0, "sampling seed for reproducible non-greedy runs (0 = time-based)")
	fs.BoolVar(&c.Think, "think", false, "use normal thinking mode (the default)")
	fs.BoolVar(&c.ThinkMax, "think-max", false, "use Think Max when --ctx is large enough; otherwise normal thinking")
	fs.BoolVar(&c.NoThink, "nothink", false, "start assistant turns with </think> for direct non-thinking replies")
	fs.Var(&c.ThinkLevel, "think-level", "V4.1 thinking effort, 1..100; 0 disables thinking")

	// Diagnostics.
	fs.BoolVar(&c.Inspect, "inspect", false, "load the model and print a summary only")
	fs.BoolVar(&c.DumpTokens, "dump-tokens", false, "tokenize the prompt exactly as written, then exit")
	fs.StringVar(&c.DumpLogprobs, "dump-logprobs", "", "write greedy continuation top-logprobs as JSON to FILE")
	fs.IntVar(&c.LogprobsTopK, "logprobs-top-k", 20, "number of local alternatives stored by --dump-logprobs")
	fs.StringVar(&c.IMatrixDataset, "imatrix-dataset", "", "rendered DS4 prompt dataset for imatrix collection")
	fs.StringVar(&c.IMatrixOut, "imatrix-out", "", "collect a routed-MoE activation imatrix and write llama-compatible .dat")
	fs.IntVar(&c.IMatrixMaxPrompts, "imatrix-max-prompts", 0, "stop imatrix collection after N prompts (0 = no limit)")
	fs.IntVar(&c.IMatrixMaxTokens, "imatrix-max-tokens", 0, "stop imatrix collection after N prompt tokens (0 = no limit)")
	fs.IntVar(&c.IMatrixMinExpertSamples, "imatrix-min-expert-samples", 0, "continue imatrix collection until every routed expert has N samples")
	fs.StringVar(&c.DumpLogits, "dump-logits", "", "write full next-token logits for the prompt as JSON to FILE")
	fs.IntVar(&c.DecodeConsistency, "decode-consistency", 0, "compare N-token decode logits with a fresh full prefill")
	fs.StringVar(&c.PerplexityFile, "perplexity-file", "", "score the raw text in FILE with teacher-forced NLL")
	fs.BoolVar(&c.HeadTest, "head-test", false, "run the output HC/logits head after the native slice")
	fs.BoolVar(&c.FirstTokenTest, "first-token-test", false, "run an exact CPU whole-model pass for the first prompt token")
	fs.BoolVar(&c.MetalGraphTest, "metal-graph-test", false, "compare first GPU-resident graph stages with CPU")
	fs.BoolVar(&c.MetalGraphFullTest, "metal-graph-full-test", false, "run the GPU-resident self-token graph across all layers")
	fs.BoolVar(&c.MetalGraphPromptTest, "metal-graph-prompt-test", false, "compare CPU and GPU graph logits for the full prompt")

	return c
}

// SystemPrompt resolves the model-specific default after loading the engine.
func (c *CLIConfig) SystemPrompt(engine *ds4.Engine) string {
	if c.flags != nil && !c.flags.Changed("system") && engine.IsQwen435B() {
		return ""
	}
	return c.System
}

// ThinkMode resolves the thinking mode from --think/--think-max/--nothink.
func (c *CLIConfig) ThinkMode() ds4.ThinkMode {
	switch {
	case c.ThinkLevel.Given:
		return ds4.ThinkLevel(c.ThinkLevel.Level)
	case c.NoThink:
		return ds4.ThinkNone
	case c.ThinkMax:
		return ds4.ThinkMax
	default:
		return ds4.ThinkHigh
	}
}

// EngineOptions builds ds4.EngineOptions from the parsed flags. Invalid flag
// values return an error; the command boundary decides how to report it.
func (c *CLIConfig) EngineOptions() (ds4.EngineOptions, error) {
	if c.TopK < 0 || !(c.PresencePenalty >= -2 && c.PresencePenalty <= 2) {
		return ds4.EngineOptions{}, errors.New("--top-k must be nonnegative and --presence-penalty must be in [-2,2]")
	}
	opts, err := c.EngineFlags.engineOptions()
	if err != nil {
		return ds4.EngineOptions{}, err
	}
	opts.ExpertProfilePath = c.ExpertProfile
	opts.InspectOnly = c.Inspect
	opts.FirstTokenTest = c.FirstTokenTest
	return opts, nil
}

// ThinkLevelFlag is the --think-level value: a V4.1 reasoning effort from 0
// to 100, recorded as set only when the flag was given so a zero-value config
// keeps the named default.
type ThinkLevelFlag struct {
	Level int
	Given bool
}

// String implements pflag.Value.
func (f *ThinkLevelFlag) String() string {
	if !f.Given {
		return ""
	}
	return fmt.Sprint(f.Level)
}

// Set implements pflag.Value.
func (f *ThinkLevelFlag) Set(text string) error {
	mode, err := ds4.ParseThinkLevel(text)
	if err != nil {
		return errors.New("--think-level requires an integer from 0 to 100")
	}
	f.Level, f.Given = mode.Level(), true
	return nil
}

// Type implements pflag.Value.
func (f *ThinkLevelFlag) Type() string { return "int" }

// ImageParts returns the prompt text followed by the --image files as content
// parts, or nil when no images were given so callers keep the text-only path.
func (c *CLIConfig) ImageParts(prompt string) []ds4.ContentPart {
	if len(c.Images) == 0 {
		return nil
	}
	parts := []ds4.ContentPart{{Text: prompt}}
	for _, path := range c.Images {
		parts = append(parts, ds4.ContentPart{Image: &ds4.ImageInput{Path: path}})
	}
	return parts
}

// GenerateOptions builds ds4.GenerateOptions from the parsed sampling flags.
func (c *CLIConfig) GenerateOptions() ds4.GenerateOptions {
	changed := func(name string) bool { return c.flags != nil && c.flags.Changed(name) }
	return ds4.GenerateOptions{
		ModelSampling: &ds4api.SamplingOptions{
			Temperature: c.Temp, TopP: c.TopP, MinP: c.MinP, TopK: c.TopK, PresencePenalty: c.PresencePenalty,
			TemperatureSet: changed("temp"), TopPSet: changed("top-p"), MinPSet: changed("min-p"),
			TopKSet: changed("top-k"), PresencePenaltySet: changed("presence-penalty"),
		},
		TopK: int(c.TopK), PresencePenalty: c.PresencePenalty,
		MaxTokens:   c.Tokens,
		Temperature: c.Temp,
		TopP:        c.TopP,
		MinP:        c.MinP,
		Seed:        c.ResolvedSeed(),
		StopOnEOS:   true,
		// Stop detection must match the think mode the prompt is rendered with;
		// callers that vary it per turn (the chat REPL) override this field.
		ThinkMode: c.ThinkMode(),
	}
}

// ResolvedSeed returns the sampling seed, generating a time-based one when the
// --seed flag is left at its zero default.
func (c *CLIConfig) ResolvedSeed() uint64 {
	if c.Seed != 0 {
		return c.Seed
	}
	return uint64(time.Now().UnixNano())
}

// PromptText returns the prompt text, reading --prompt-file when it is set.
func (c *CLIConfig) PromptText() (string, error) {
	if c.PromptFile != "" {
		b, err := os.ReadFile(c.PromptFile)
		if err != nil {
			return "", fmt.Errorf("read --prompt-file: %w", err)
		}
		return string(b), nil
	}
	return c.Prompt, nil
}

// ServerConfig holds the `ds4-server` option surface (ds4_server.c).
type ServerConfig struct {
	flags *pflag.FlagSet

	// EngineFlags is the engine and runtime option surface shared with the
	// `ds4` CLI.
	EngineFlags

	// Tokens is the default and maximum output tokens per request (also limited by context).
	Tokens int

	// HTTP API.
	Host  string
	Port  int
	CORS  bool
	Trace string
	// Process and scheduling (ds4-server).
	Chdir          string
	BatchedSession int

	// Text-prefix disk KV cache; continued checkpoints are not supported.
	KVDiskDir                      string
	KVDiskSpaceMB                  int
	KVCacheMinTokens               int
	KVCacheColdMaxTokens           int
	KVCacheContinuedIntervalTokens int
	KVCacheBoundaryTrimTokens      int
	KVCacheBoundaryAlignTokens     int
	KVCacheRejectDifferentQuant    bool
	DisableExactDSMLToolReplay     bool
	ToolMemoryMaxIDs               int
}

// RegisterServer registers the full `ds4-server` flag set on fs and returns the
// config that fs.Parse will populate.
func RegisterServer(fs *pflag.FlagSet) *ServerConfig {
	c := &ServerConfig{flags: fs}

	// Model and runtime.
	registerEngineFlags(fs, &c.EngineFlags, engineFlagHelp{
		ctx:         "context size allocated at startup",
		threads:     "CPU helper threads for lightweight host-side work",
		warmWeights: "touch mapped tensor pages before serving",
	})
	fs.IntVarP(&c.Tokens, "tokens", "n", 393216, "default and maximum output tokens per request (also limited by context)")

	// HTTP API.
	fs.StringVar(&c.Host, "host", "127.0.0.1", "bind address")
	fs.IntVar(&c.Port, "port", 8000, "bind port")
	fs.StringVar(&c.Chdir, "chdir", "", "change working directory before loading runtime assets")
	fs.IntVar(&c.BatchedSession, "batched-session", 0, "keep N resident sessions for ordinary batched decode (0: single session, supports speculation)")
	fs.BoolVar(&c.CORS, "cors", false, "add Access-Control-Allow-* headers for browser JS clients")
	fs.StringVar(&c.Trace, "trace", "", "upstream trace file option (unsupported by the Go server)")

	// Text-prefix disk KV cache; continued checkpoints are not supported.
	fs.StringVar(&c.KVDiskDir, "kv-disk-dir", "", "persist text-prefix KV checkpoints in DIR")
	fs.IntVar(&c.KVDiskSpaceMB, "kv-disk-space-mb", 4096, "disk budget in MB for checkpoint files")
	fs.IntVar(&c.KVCacheMinTokens, "kv-cache-min-tokens", 512, "do not save or load checkpoints shorter than N tokens")
	fs.IntVar(&c.KVCacheColdMaxTokens, "kv-cache-cold-max-tokens", 30000, "save text prompt prefixes for prompts in [min,N] tokens (0: load only)")
	fs.IntVar(&c.KVCacheContinuedIntervalTokens, "kv-cache-continued-interval-tokens", 0, "continued checkpoints are unsupported; must be 0")
	fs.IntVar(&c.KVCacheBoundaryTrimTokens, "kv-cache-boundary-trim-tokens", 32, "trim this many tail tokens before cold boundary saves")
	fs.IntVar(&c.KVCacheBoundaryAlignTokens, "kv-cache-boundary-align-tokens", 2048, "align cold boundary saves down to this token multiple (0 disables)")
	fs.BoolVar(&c.KVCacheRejectDifferentQuant, "kv-cache-reject-different-quant", true, "isolate cache by model/runtime identity; must be true")
	fs.BoolVar(&c.DisableExactDSMLToolReplay, "disable-exact-dsml-tool-replay", false, "disable the tool-id to exact sampled DSML map")
	fs.IntVar(&c.ToolMemoryMaxIDs, "tool-memory-max-ids", 100000, "maximum exact tool-call IDs kept in RAM for replay")

	return c
}

// EngineOptions builds ds4.EngineOptions from the parsed flags. Invalid flag
// values return an error; the command boundary decides how to report it.
func (c *ServerConfig) EngineOptions() (ds4.EngineOptions, error) {
	opts, err := c.EngineFlags.engineOptions()
	if err != nil {
		return ds4.EngineOptions{}, err
	}
	// ds4-server plans placement for its resident session count and lets
	// batched sessions share one prefill workspace.
	opts.PlacementSessionCountHint = max(c.BatchedSession, 1)
	opts.ShareSessionPrefillWorkspace = c.BatchedSession > 0
	return opts, nil
}

// Addr returns the host:port listen address.
func (c *ServerConfig) Addr() string { return fmt.Sprintf("%s:%d", c.Host, c.Port) }

// Parse parses args with fs, handling --help by printing usage and exiting 0.
// Any other parse error is printed and the process exits non-zero.
func Parse(fs *pflag.FlagSet, args []string) {
	if err := fs.Parse(args); err != nil {
		if err == pflag.ErrHelp {
			os.Exit(0)
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
}

// ReportUsage writes an invalid flag value the way upstream ds4_cli.c and
// ds4_server.c report it — "<program>: <message>" — and returns exit status
// 2 for the command boundary to pass to os.Exit. EngineOptions returns these
// errors instead of exiting so they stay testable; the boundary keeps the
// upstream exit shape.
func ReportUsage(w io.Writer, program string, err error) int {
	fmt.Fprintf(w, "%s: %v\n", program, err)
	return 2
}

// ValidateCacheFlags rejects unsupported or ineffective server options before loading a model.
func (c *ServerConfig) ValidateCacheFlags() error {
	if c.Trace != "" || c.flags != nil && c.flags.Changed("trace") {
		return fmt.Errorf("--trace is not supported by the Go server")
	}
	if c.KVCacheContinuedIntervalTokens != 0 {
		return fmt.Errorf("--kv-cache-continued-interval-tokens must be 0; continued checkpoints are not supported")
	}
	if c.flags != nil {
		var invalid string
		c.flags.Visit(func(f *pflag.Flag) {
			if c.KVDiskDir == "" && (strings.HasPrefix(f.Name, "kv-cache-") || f.Name == "kv-disk-space-mb" || f.Name == "kv-disk-dir") {
				invalid = f.Name
			}
		})
		if invalid != "" {
			return fmt.Errorf("--%s requires a nonempty --kv-disk-dir", invalid)
		}
	}
	if c.KVDiskDir == "" {
		return nil
	}
	if !c.KVCacheRejectDifferentQuant {
		return fmt.Errorf("--kv-cache-reject-different-quant=false is unsupported; caches require the same model and runtime")
	}
	if c.KVDiskSpaceMB <= 0 || int64(c.KVDiskSpaceMB) > (1<<63-1)/(1<<20) {
		return fmt.Errorf("--kv-disk-space-mb must be positive and fit in int64 bytes")
	}
	if c.KVCacheMinTokens < 1 || c.KVCacheColdMaxTokens < 0 || c.KVCacheBoundaryTrimTokens < 0 || c.KVCacheBoundaryAlignTokens < 0 {
		return fmt.Errorf("cache min tokens must be positive; cold max, trim and alignment must be nonnegative")
	}
	if c.KVCacheColdMaxTokens > 0 && c.KVCacheColdMaxTokens < c.KVCacheMinTokens {
		return fmt.Errorf("cache cold max tokens must be at least min tokens")
	}
	return nil
}
