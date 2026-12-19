// Package ds4 provides Go-native conveniences for the ds4 inference engine.
//
// The lower-level github.com/NimbleMarkets/ds4go/ds4api package is the strict
// purego wrapper around ds4.h. This package owns runtime policy such as default
// paths, friendly diagnostics, and small convenience entry points.
package ds4

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/NimbleMarkets/ds4go/ds4api"
	"github.com/NimbleMarkets/ds4go/internal/install"
	"github.com/NimbleMarkets/ds4go/internal/models"
	"github.com/NimbleMarkets/ds4go/internal/rocmarch"
)

type (
	// Library is a loaded libds4 shared library.
	Library = ds4api.Library
	// Engine wraps a ds4_engine.
	Engine = ds4api.Engine
	// Session wraps a ds4_session.
	Session = ds4api.Session
	// DecodeItem advances an independent session in Engine.EvalBatch.
	DecodeItem = ds4api.DecodeItem
	// Tokens owns a ds4_tokens value allocated by libds4.
	Tokens = ds4api.Tokens
	// EngineOptions configures ds4_engine_open.
	EngineOptions = ds4api.EngineOptions
	// ContextMemory is ds4_context_memory.
	ContextMemory = ds4api.ContextMemory
	// TokenScore is ds4_token_score.
	TokenScore = ds4api.TokenScore
	// Backend selects the accelerator implementation compiled into libds4.
	Backend = ds4api.Backend
	// GPUFlavor names what a libds4 build serves behind DS4_BACKEND_CUDA.
	GPUFlavor = ds4api.GPUFlavor
	// BackendMismatchError reports a CUDA/ROCm request the library cannot serve.
	BackendMismatchError = ds4api.BackendMismatchError
	// ThinkMode controls ds4's rendered chat thinking mode.
	ThinkMode = ds4api.ThinkMode
	// SessionRewriteResult is returned by session rewrite helpers.
	SessionRewriteResult = ds4api.SessionRewriteResult
	// LogType is the category used by libds4 diagnostics.
	LogType = ds4api.LogType
	// AbortFunc receives a libds4 fatal-invariant message immediately before abort.
	AbortFunc = ds4api.AbortFunc
	// TokenEmitFunc is called when ds4 emits a generated token.
	TokenEmitFunc = ds4api.TokenEmitFunc
	// GenerationDoneFunc is called after ds4 completes generation.
	GenerationDoneFunc = ds4api.GenerationDoneFunc
	// ProgressFunc receives ds4 progress events.
	ProgressFunc = ds4api.ProgressFunc
	// CancelFunc is polled by ds4 at cooperative cancellation points.
	CancelFunc = ds4api.CancelFunc
	// ArgmaxGenerateOptions controls ds4_engine_generate_argmax.
	ArgmaxGenerateOptions = ds4api.ArgmaxGenerateOptions
)

const (
	// DefaultTemperature is ds4's default sampling temperature.
	DefaultTemperature = ds4api.DefaultTemperature
	// DefaultTopP is ds4's default nucleus sampling probability.
	DefaultTopP = ds4api.DefaultTopP
	// DefaultMinP is ds4's default minimum relative-probability filter.
	DefaultMinP = ds4api.DefaultMinP

	// BackendMetal selects the Metal backend.
	BackendMetal = ds4api.BackendMetal
	// BackendCUDA selects the CUDA backend.
	BackendCUDA = ds4api.BackendCUDA
	// BackendROCm selects a ROCm build of libds4. It is a Go-only value that
	// crosses the ABI as DS4_BACKEND_CUDA, which ROCm builds serve; engine
	// open rejects it on a library that is not ROCm.
	BackendROCm = ds4api.BackendROCm
	// BackendCPU selects the CPU reference backend.
	BackendCPU = ds4api.BackendCPU

	// GPUFlavorUnknown means the library's GPU slot name was not recognized.
	GPUFlavorUnknown = ds4api.GPUFlavorUnknown
	// GPUFlavorCUDA means the library is not a ROCm build.
	GPUFlavorCUDA = ds4api.GPUFlavorCUDA
	// GPUFlavorROCm means the library is a ROCm build.
	GPUFlavorROCm = ds4api.GPUFlavorROCm

	// ThinkNone disables thinking markers in chat prompts.
	ThinkNone = ds4api.ThinkNone
	// ThinkHigh enables ordinary high-effort thinking.
	ThinkHigh = ds4api.ThinkHigh
	// ThinkMax requests maximum-effort thinking. ds4 may downgrade it to
	// ThinkHigh when the context is below ThinkMaxMinContext.
	ThinkMax = ds4api.ThinkMax
	// ThinkLow is the OpenAI "low" / "minimal" effort. DeepSeek V4.1
	// renders it as level 50 with libds4 v0.11.
	ThinkLow = ds4api.ThinkLow
	// ThinkMedium is the OpenAI "medium" effort (no instruction on Qwen3.8).
	ThinkMedium = ds4api.ThinkMedium
	// ThinkLevelBase offsets explicit V4.1 reasoning effort (ThinkLevel).
	ThinkLevelBase = ds4api.ThinkLevelBase

	// SessionRewriteError means the rewrite failed.
	SessionRewriteError = ds4api.SessionRewriteError
	// SessionRewriteOK means the rewrite completed in place.
	SessionRewriteOK = ds4api.SessionRewriteOK
	// SessionRewriteRebuildNeeded means the caller should restore or rebuild
	// the session state.
	SessionRewriteRebuildNeeded = ds4api.SessionRewriteRebuildNeeded

	// LogDefault is the default ds4 log style.
	LogDefault = ds4api.LogDefault
	// LogPrefill marks prefill messages.
	LogPrefill = ds4api.LogPrefill
	// LogGeneration marks generation messages.
	LogGeneration = ds4api.LogGeneration
	// LogKVCache marks KV-cache messages.
	LogKVCache = ds4api.LogKVCache
	// LogTool marks tool-calling messages.
	LogTool = ds4api.LogTool
	// LogWarning marks warnings.
	LogWarning = ds4api.LogWarning
	// LogTiming marks timing messages.
	LogTiming = ds4api.LogTiming
	// LogOK marks successful status messages.
	LogOK = ds4api.LogOK
	// LogError marks errors.
	LogError = ds4api.LogError

	// DefaultMTPDraftTokens is the default number of draft tokens speculative
	// decoding generates per step when MTP is enabled. A value of 0 disables
	// speculative decoding; set it explicitly to enable MTP.
	DefaultMTPDraftTokens = 0
	// DefaultMTPMargin is the default minimum margin (in tokens) between the
	// draft model's accepted sequence and the full target model output.
	DefaultMTPMargin = 3
)

var (
	// ErrCancelNotSupported is returned when session cancellation is unavailable.
	ErrCancelNotSupported = ds4api.ErrCancelNotSupported
	// ErrSessionSyncInterrupted is returned when session sync is cooperatively interrupted.
	ErrSessionSyncInterrupted = ds4api.ErrSessionSyncInterrupted
)

// Load loads libds4 using ds4go's runtime path policy.
//
// Passing an empty path searches DS4_LIB, DS4_DIR/lib, and executable-local
// library locations. The current working directory is not searched and a
// bare name is never handed to the OS loader; see DefaultLibraryPath.
//
// For a ROCm build, Load first compares the GPU architectures the library
// was compiled for with the host's AMD GPUs and returns a *GPUArchError when
// none matches; see CheckGPUArch.
func Load(path string) (*ds4api.Library, error) {
	if path == "" {
		path = DefaultLibraryPath()
	}
	if path == "" {
		return nil, fmt.Errorf("ds4go: could not find %s; set DS4_LIB or DS4_DIR", libraryFileName())
	}
	if err := CheckGPUArch(path); err != nil {
		return nil, err
	}
	return ds4api.Load(path)
}

// CheckBackend reports whether lib can serve backend before any model is
// loaded. BackendROCm on a library that is not ROCm returns a
// *BackendMismatchError; BackendCUDA on a ROCm library is still accepted for
// one transition release with a deprecation warning (see
// ds4api.Library.CheckBackend). For a ROCm library it also runs
// CheckGPUArch, so a ROCm request gets both the flavor and the GPU
// architecture check. Library.NewEngine repeats the flavor check, and Load
// the architecture check; this is the early, combined form for callers that
// want to fail before opening an engine.
func CheckBackend(lib *ds4api.Library, backend Backend) error {
	if err := lib.CheckBackend(backend); err != nil {
		return err
	}
	if backend == BackendROCm || lib.GPUFlavor() == GPUFlavorROCm {
		return CheckGPUArch(lib.Path())
	}
	return nil
}

// GPUArchError reports that a ROCm libds4 was not compiled for any AMD GPU
// architecture present on this host. Its message names both lists and the
// rebuild command.
type GPUArchError = rocmarch.MismatchError

// CheckGPUArch returns a *GPUArchError when the library at path is a ROCm
// build and none of the host's AMD GPUs is among the architectures it was
// compiled for. Without the check, the mismatch only surfaces as an
// "invalid device function" error on the first kernel launch.
//
// The library's list is read from the file itself (the
// ds4_rocm_offload_archs symbol, else the HIP fat binary), falling back to
// the rocm_archs field of a ds4go-install.json beside it. Host GPUs come
// from HSA_OVERRIDE_GFX_VERSION, rocminfo, or the KFD sysfs topology. The
// check never blocks when either list is unknown, for non-ROCm libraries, or
// when DS4_SKIP_GPU_ARCH_CHECK is set. The file is only read, never loaded.
func CheckGPUArch(path string) error {
	return rocmarch.Check(context.Background(), path, installMetadataROCmArchs(path))
}

// SetDefaultLibrary makes lib the low-level package default library.
//
// ds4api owns the one authoritative default; this package keeps no copy, so
// setting it here or through ds4api.SetDefaultLibrary is equivalent.
func SetDefaultLibrary(lib *ds4api.Library) {
	ds4api.SetDefaultLibrary(lib)
}

// SetStderr redirects libds4's diagnostic output to f for the default library.
// Passing nil restores the native stderr.
//
// libds4 dups the descriptor internally and writes its diagnostics there
// unbuffered, so f may be closed once it is no longer the active target. The
// redirect target is process-global inside libds4; install it once at startup,
// before generation is active. Calling Fd on f detaches it from the Go runtime
// poller and puts it in blocking mode, so do not pass a file you also use for
// asynchronous I/O.
//
// Not supported on Windows; see SetStderrFd.
func SetStderr(f *os.File) error {
	if f == nil {
		return SetStderrFd(-1)
	}
	return SetStderrFd(int(f.Fd()))
}

// SetAbortFunc installs a last-chance libds4 fatal-invariant callback.
//
// libds4 invokes the callback after logging the fatal message and immediately
// before native abort(). Passing nil restores the default behavior. This hook
// is process-global inside libds4 and is intended for crash telemetry, flushing
// logs, or deliberate process termination; returning from the callback does not
// recover the engine.
func SetAbortFunc(fn AbortFunc) error {
	lib, err := defaultCallbackLibrary(fn != nil)
	if err != nil {
		return err
	}
	if lib == nil {
		return nil
	}
	return lib.SetAbortFunc(fn)
}

// DiscardLogs redirects libds4's diagnostic output to the null device for the
// default library. The native stderr is restored by SetStderr(nil).
//
// Not supported on Windows; see SetStderrFd.
func DiscardLogs() error {
	f, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	return SetStderr(f)
}

// externalMTPUnsupported reports whether the catalog model at modelPath
// (by file name, or through the active-model link) is a family that takes
// no external MTP support model: libds4 rejects one for GLM, Qwen and Mistral 5,
// whose predictors are embedded in the base GGUF. This is the CLI's --mtp
// policy applied at the root API. DeepSeek V4.1 is not such a family: it
// takes its own DSpark drafter through MTPPath (see ApplyMTPDefaults).
func externalMTPUnsupported(modelPath string) bool {
	model, ok := models.ModelForPath(modelPath)
	return ok && (model.GLM || model.Qwen || model.Mistral5)
}

// noDefaultMTP reports whether the catalog model at modelPath must never
// fall back to the installed default MTP model: DeepSeek V4.1 needs its own
// DSpark support GGUF, and libds4 refuses the V4 Flash drafter for it
// ("support model and target checkpoint families differ"). An explicit
// MTPPath is kept.
func noDefaultMTP(modelPath string) bool {
	model, ok := models.ModelForPath(modelPath)
	return ok && model.DeepSeek41
}

// NewEngine loads the default libds4 shared library and opens a ds4 engine.
func NewEngine(opts ds4api.EngineOptions) (*ds4api.Engine, error) {
	if externalMTPUnsupported(opts.ModelPath) {
		opts.MTPPath = ""
	}
	lib, err := Load("")
	if err != nil {
		return nil, err
	}
	SetDefaultLibrary(lib)
	engine, err := lib.NewEngine(opts)
	if err != nil {
		return nil, EnrichEngineOpenError(err)
	}
	return engine, nil
}

// defaultCallbackLibrary returns the authoritative default library for
// process-global callback installation, lazily loading one with the root
// path policy when load is set and no default is installed yet.
func defaultCallbackLibrary(load bool) (*ds4api.Library, error) {
	if lib := ds4api.CurrentDefaultLibrary(); lib != nil {
		return lib, nil
	}
	if !load {
		return nil, nil
	}
	lib, err := Load("")
	if err != nil {
		return nil, err
	}
	SetDefaultLibrary(lib)
	return lib, nil
}

// ApplyMTPDefaults populates MTPPath, MTPDraftTokens, and MTPMargin with
// sensible defaults when an MTP model is installed. GLM, Qwen and Mistral 5 models
// suppress the external MTP path because their predictors are embedded
// in the base GGUF. DeepSeek V4.1 models keep an
// explicit MTPPath (their own DSpark support GGUF) but never receive the
// installed default, which libds4 rejects for them. A model that pins its
// own DSpark drafter (see DSparkSupportPath) gets that drafter or none at
// all, never the standard MTP model. For other model families, only empty or
// zero fields are filled, so explicit caller settings are respected.
func ApplyMTPDefaults(opts *EngineOptions) {
	if opts == nil {
		return
	}
	if externalMTPUnsupported(opts.ModelPath) {
		opts.MTPPath = ""
		return
	}
	if path, required := DSparkSupportPath(opts.ModelPath); required {
		// This checkpoint pins its own drafter and libds4 rejects any other,
		// so never fall back to the standard MTP model: when the pinned
		// drafter is absent the engine opens without speculative decoding.
		if opts.MTPPath == "" {
			opts.MTPPath = path
		}
	} else if opts.MTPPath == "" && !noDefaultMTP(opts.ModelPath) {
		opts.MTPPath = DefaultMTPPath()
	}
	if opts.MTPPath != "" && opts.MTPDraftTokens <= 0 {
		opts.MTPDraftTokens = DefaultMTPDraftTokens
	}
	if opts.MTPPath != "" && opts.MTPMargin <= 0 {
		opts.MTPMargin = DefaultMTPMargin
	}
}

// ProcessInfo represents a process holding or using a ds4 resource.
type ProcessInfo struct {
	PID  int
	Name string
}

// LibraryHolders returns a list of processes currently holding onto the libds4 shared library.
// If libPath is empty, it uses the default library path. To ensure security, queries are restricted
// to paths within authorized directories (DefaultDir, executable directory, or explicit DS4_LIB).
func LibraryHolders(libPath string) ([]ProcessInfo, error) {
	if libPath == "" {
		libPath = DefaultLibraryPath()
	}
	if libPath == "" {
		return nil, fmt.Errorf("ds4go: default library path not resolved")
	}

	if !isPathWithinSafeDomain(libPath) {
		return nil, fmt.Errorf("ds4go: query path %q is outside the authorized security domain", libPath)
	}

	procs, err := install.FindLibraryHolders(libPath)
	if err != nil {
		return nil, err
	}

	var res []ProcessInfo
	for _, p := range procs {
		res = append(res, ProcessInfo{PID: p.PID, Name: p.Name})
	}
	return res, nil
}

// EngineHolders returns a map of process PIDs to the list of model files they are currently running.
// If modelsDir is empty, it uses the default models directory. To ensure security, queries are restricted
// to paths within authorized directories (DefaultDir or executable directory).
func EngineHolders(modelsDir string) (map[int][]string, error) {
	if modelsDir == "" {
		modelsDir = DefaultModelsDir()
	}

	if !isPathWithinSafeDomain(modelsDir) {
		return nil, fmt.Errorf("ds4go: query directory %q is outside the authorized security domain", modelsDir)
	}

	holders, err := install.FindDirHolders(modelsDir)
	if err != nil {
		return nil, err
	}
	return holders, nil
}

func isPathWithinSafeDomain(path string) bool {
	if path == "" {
		return false
	}
	absPath, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return false
	}

	// 1. Check if it is within DefaultDir()
	defaultDir, err := filepath.Abs(DefaultDir())
	if err == nil {
		if absPath == defaultDir || strings.HasPrefix(absPath, defaultDir+string(filepath.Separator)) {
			return true
		}
	}

	// 2. Check if it is in the executable directory
	if exe, err := os.Executable(); err == nil {
		exeDir, err := filepath.Abs(filepath.Dir(exe))
		if err == nil {
			if absPath == exeDir || strings.HasPrefix(absPath, exeDir+string(filepath.Separator)) {
				return true
			}
		}
	}

	// 3. Check if it matches DS4_LIB
	if ds4Lib := os.Getenv("DS4_LIB"); ds4Lib != "" {
		absDs4Lib, err := filepath.Abs(filepath.Clean(ds4Lib))
		if err == nil && absPath == absDs4Lib {
			return true
		}
	}

	return false
}

// ThinkLevel returns the ThinkMode for an explicit DeepSeek V4.1 reasoning
// effort, 0 (thinking off) to 100. See ds4api.ThinkLevel.
func ThinkLevel(level int) ThinkMode { return ds4api.ThinkLevel(level) }

// ParseThinkLevel parses --think-level text (0 to 100). See ds4api.ParseThinkLevel.
func ParseThinkLevel(text string) (ThinkMode, error) { return ds4api.ParseThinkLevel(text) }
