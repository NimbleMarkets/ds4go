package cliopts

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/NimbleMarkets/ds4go"
	"github.com/NimbleMarkets/ds4go/internal/models"

	"github.com/spf13/pflag"
)

// The DSpark flags mirror upstream ds4_cli.c: --dspark-confidence and
// --dspark-strict imply --dspark, --mtp-exact-sampling is independent.
func TestDsparkFlagsMapToEngineOptions(t *testing.T) {
	cases := []struct {
		args                  []string
		dspark, strict, exact bool
		threshold             float32
	}{
		{args: []string{"--dspark"}, dspark: true},
		{args: []string{"--dspark-confidence", "0.7"}, dspark: true, threshold: 0.7},
		{args: []string{"--dspark-strict"}, dspark: true, strict: true},
		{args: []string{"--mtp-exact-sampling"}, exact: true},
		{args: nil},
	}
	for _, tc := range cases {
		fs := pflag.NewFlagSet("cli", pflag.ContinueOnError)
		cfg := RegisterCLI(fs)
		if err := fs.Parse(tc.args); err != nil {
			t.Fatalf("Parse(%v): %v", tc.args, err)
		}
		got := mustEngineOptions(t, cfg)
		if got.Dspark != tc.dspark || got.DsparkStrict != tc.strict || got.DsparkExactSampling != tc.exact || got.DsparkConfidenceThreshold != tc.threshold {
			t.Errorf("CLI %v: dspark=%v strict=%v exact=%v threshold=%v, want %v/%v/%v/%v",
				tc.args, got.Dspark, got.DsparkStrict, got.DsparkExactSampling, got.DsparkConfidenceThreshold,
				tc.dspark, tc.strict, tc.exact, tc.threshold)
		}

		sfs := pflag.NewFlagSet("server", pflag.ContinueOnError)
		scfg := RegisterServer(sfs)
		if err := sfs.Parse(tc.args); err != nil {
			t.Fatalf("server Parse(%v): %v", tc.args, err)
		}
		sgot := mustEngineOptions(t, scfg)
		if sgot.Dspark != tc.dspark || sgot.DsparkStrict != tc.strict || sgot.DsparkExactSampling != tc.exact || sgot.DsparkConfidenceThreshold != tc.threshold {
			t.Errorf("server %v: dspark=%v strict=%v exact=%v threshold=%v, want %v/%v/%v/%v",
				tc.args, sgot.Dspark, sgot.DsparkStrict, sgot.DsparkExactSampling, sgot.DsparkConfidenceThreshold,
				tc.dspark, tc.strict, tc.exact, tc.threshold)
		}
	}
}

// Hardware and placement flags mirror upstream ds4_cli.c / ds4_server.c on
// both flag sets.
func TestHardwareFlagsMapToEngineOptions(t *testing.T) {
	type want struct {
		power                   int
		mtp, timing, tp, ngrams bool
		fullLayers              uint32
		fullLayersSet           bool
	}
	cases := []struct {
		args []string
		want want
	}{
		{args: nil, want: want{}},
		{args: []string{"--power", "60"}, want: want{power: 60}},
		{args: []string{"--mtp-timing"}, want: want{mtp: true, timing: true}},
		{args: []string{"--ngrams-in-ram"}, want: want{ngrams: true}},
		{args: []string{"--cuda-tensor-parallel"}, want: want{tp: true}},
		{args: []string{"--ssd-streaming-full-layers", "3"}, want: want{fullLayers: 3, fullLayersSet: true}},
		// Zero is an explicit "disable", distinct from unset.
		{args: []string{"--ssd-streaming-full-layers", "0"}, want: want{fullLayers: 0, fullLayersSet: true}},
	}
	check := func(label string, args []string, got ds4.EngineOptions, w want) {
		t.Helper()
		if got.PowerPercent != w.power || got.GLMMTP != w.mtp || got.GLMMTPTiming != w.timing ||
			got.NGramsInRAM != w.ngrams || got.CUDATensorParallel != w.tp || got.SSDStreamingFullLayers != w.fullLayers || got.SSDStreamingFullLayersSet != w.fullLayersSet {
			t.Errorf("%s %v: power=%d mtp=%v timing=%v tp=%v ngrams=%v full=%d set=%v, want %+v",
				label, args, got.PowerPercent, got.GLMMTP, got.GLMMTPTiming, got.CUDATensorParallel, got.NGramsInRAM,
				got.SSDStreamingFullLayers, got.SSDStreamingFullLayersSet, w)
		}
	}
	for _, tc := range cases {
		fs := pflag.NewFlagSet("cli", pflag.ContinueOnError)
		cfg := RegisterCLI(fs)
		if err := fs.Parse(tc.args); err != nil {
			t.Fatalf("Parse(%v): %v", tc.args, err)
		}
		check("CLI", tc.args, mustEngineOptions(t, cfg), tc.want)

		sfs := pflag.NewFlagSet("server", pflag.ContinueOnError)
		scfg := RegisterServer(sfs)
		if err := sfs.Parse(tc.args); err != nil {
			t.Fatalf("server Parse(%v): %v", tc.args, err)
		}
		check("server", tc.args, mustEngineOptions(t, scfg), tc.want)
	}
}

// --batched-session N becomes the two placement hints upstream derives from
// it; without it the server plans for a single session, as ds4-server does.
func TestBatchedSessionMapsToPlacementHints(t *testing.T) {
	sfs := pflag.NewFlagSet("server", pflag.ContinueOnError)
	scfg := RegisterServer(sfs)
	if err := sfs.Parse([]string{"--batched-session", "4"}); err != nil {
		t.Fatal(err)
	}
	if got := mustEngineOptions(t, scfg); got.PlacementSessionCountHint != 4 || !got.ShareSessionPrefillWorkspace {
		t.Errorf("batched: hint=%d share=%v, want 4/true", got.PlacementSessionCountHint, got.ShareSessionPrefillWorkspace)
	}
	plain := RegisterServer(pflag.NewFlagSet("server", pflag.ContinueOnError))
	if got := mustEngineOptions(t, plain); got.PlacementSessionCountHint != 1 || got.ShareSessionPrefillWorkspace {
		t.Errorf("unbatched: hint=%d share=%v, want 1/false", got.PlacementSessionCountHint, got.ShareSessionPrefillWorkspace)
	}
}

func TestCLIOnlyPromptAndDiagnosticFlagsParse(t *testing.T) {
	fs := pflag.NewFlagSet("cli", pflag.ContinueOnError)
	cfg := RegisterCLI(fs)
	err := fs.Parse([]string{"--raw", "--prefix-file", "p.txt", "--dump-logits", "l.json",
		"--decode-consistency", "8", "--perplexity-file", "t.txt", "--imatrix-min-expert-samples", "5"})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if !cfg.RawPrompt || cfg.PrefixFile != "p.txt" || cfg.DumpLogits != "l.json" || cfg.DecodeConsistency != 8 ||
		cfg.PerplexityFile != "t.txt" || cfg.IMatrixMinExpertSamples != 5 {
		t.Errorf("parsed config = %+v", *cfg)
	}
	// --raw-prompt is upstream's long spelling of --raw.
	fs2 := pflag.NewFlagSet("cli", pflag.ContinueOnError)
	cfg2 := RegisterCLI(fs2)
	if err := fs2.Parse([]string{"--raw-prompt"}); err != nil || !cfg2.RawPrompt {
		t.Errorf("--raw-prompt: err=%v raw=%v", err, cfg2.RawPrompt)
	}
	// Server: --chdir is server-only, like ds4-server.
	sfs := pflag.NewFlagSet("server", pflag.ContinueOnError)
	scfg := RegisterServer(sfs)
	if err := sfs.Parse([]string{"--chdir", "/srv/ds4"}); err != nil || scfg.Chdir != "/srv/ds4" {
		t.Errorf("--chdir: err=%v chdir=%q", err, scfg.Chdir)
	}
}

// --think-level N (V4.1 effort) selects ThinkLevel(N); --think / --think-max
// keep their meaning; --mtp-model is upstream's other spelling of --mtp.
func TestThinkLevelAndMTPModelFlags(t *testing.T) {
	fs := pflag.NewFlagSet("cli", pflag.ContinueOnError)
	cfg := RegisterCLI(fs)
	if err := fs.Parse([]string{"--think-level", "25", "--mtp-model", "/m/draft.gguf"}); err != nil {
		t.Fatal(err)
	}
	if got := cfg.ThinkMode(); got != ds4.ThinkLevel(25) {
		t.Errorf("ThinkMode() = %d, want ThinkLevel(25)", got)
	}
	if got := cfg.GenerateOptions().ThinkMode; got != ds4.ThinkLevel(25) {
		t.Errorf("GenerateOptions().ThinkMode = %d, want ThinkLevel(25)", got)
	}
	if cfg.MTP != "/m/draft.gguf" {
		t.Errorf("--mtp-model did not set MTP: %q", cfg.MTP)
	}
	zero := RegisterCLI(pflag.NewFlagSet("cli", pflag.ContinueOnError))
	if got := zero.ThinkMode(); got != ds4.ThinkHigh {
		t.Errorf("default ThinkMode() = %d, want ThinkHigh", got)
	}
	fs2 := pflag.NewFlagSet("cli", pflag.ContinueOnError)
	cfg2 := RegisterCLI(fs2)
	if err := fs2.Parse([]string{"--think-level", "0"}); err != nil {
		t.Fatal(err)
	}
	if got := cfg2.ThinkMode(); got != ds4.ThinkLevel(0) {
		t.Errorf("--think-level 0: ThinkMode() = %d, want ThinkLevel(0)", got)
	}
	sfs := pflag.NewFlagSet("server", pflag.ContinueOnError)
	scfg := RegisterServer(sfs)
	if err := sfs.Parse([]string{"--mtp-model", "/m/draft.gguf"}); err != nil || scfg.MTP != "/m/draft.gguf" {
		t.Errorf("server --mtp-model: err=%v MTP=%q", err, scfg.MTP)
	}
}

// Qwen3.8's predictor is embedded in the base GGUF, so a Qwen catalog model
// drops --mtp the way GLM does.
func TestEngineOptionsSuppressExternalMTPForQwenAndMistral(t *testing.T) {
	const mtp = "/models/deepseek-mtp.gguf"
	for _, alias := range []string{"qwen38-q2", "qwen38-q4k", "mistral5-nano-compact", "mistral5-flash-balanced"} {
		model, ok := models.Lookup(alias)
		if !ok {
			t.Fatalf("missing %s catalog entry", alias)
		}
		cli := CLIConfig{EngineFlags: EngineFlags{Model: model.FileName, MTP: mtp}}
		server := ServerConfig{EngineFlags: EngineFlags{Model: model.FileName, MTP: mtp}}
		if got := mustEngineOptions(t, &cli).MTPPath; got != "" {
			t.Errorf("%s: CLI MTPPath = %q, want suppressed", alias, got)
		}
		if got := mustEngineOptions(t, &server).MTPPath; got != "" {
			t.Errorf("%s: server MTPPath = %q, want suppressed", alias, got)
		}
	}
}

// V4.1 takes its own DSpark drafter through --mtp, but libds4 rejects the
// installed V4 Flash drafter that --mtp defaults to ("families differ"), so
// only that default is dropped for a V4.1 catalog model.
func TestEngineOptionsKeepExplicitMTPForDeepSeek41(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DS4_DIR", dir)
	modelsDir := filepath.Join(dir, "models")
	if err := os.MkdirAll(modelsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mtp, _ := models.Lookup(models.MTPAlias)
	if err := os.WriteFile(filepath.Join(modelsDir, mtp.FileName), []byte("fake-mtp"), 0o644); err != nil {
		t.Fatal(err)
	}
	def := models.DefaultMTPPath()
	if def == "" {
		t.Fatal("DefaultMTPPath() = empty, want the installed drafter")
	}
	v41, ok := models.Lookup("v41-q2-0912")
	if !ok {
		t.Fatal("missing v41-q2-0912 catalog entry")
	}
	const drafter = "/models/DeepSeek-V4.1-Flash-DSpark.gguf"
	for _, tc := range []struct{ mtp, want string }{
		{def, ""},
		{drafter, drafter},
	} {
		cli := CLIConfig{EngineFlags: EngineFlags{Model: v41.FileName, MTP: tc.mtp}}
		server := ServerConfig{EngineFlags: EngineFlags{Model: v41.FileName, MTP: tc.mtp}}
		if got := mustEngineOptions(t, &cli).MTPPath; got != tc.want {
			t.Errorf("--mtp %q: CLI MTPPath = %q, want %q", tc.mtp, got, tc.want)
		}
		if got := mustEngineOptions(t, &server).MTPPath; got != tc.want {
			t.Errorf("--mtp %q: server MTPPath = %q, want %q", tc.mtp, got, tc.want)
		}
	}
}
