package ds4api

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Library is a loaded libds4 shared library.
type Library struct {
	path    string
	handle  uintptr
	raw     rawSymbols
	abortMu sync.Mutex
	abortID uintptr

	gpuFlavor      GPUFlavor // see GPUFlavor; cached at load
	cudaOnROCmWarn sync.Once // BackendCUDA-on-ROCm deprecation warning
}

var (
	defaultMu  sync.Mutex
	defaultLib *Library
)

// Load loads libds4 from path and registers all ds4.h symbols.
//
// Passing an empty path uses DS4_LIB, then searches common local library
// locations. Higher-level ds4go runtime path policy lives in the module root.
func Load(path string) (*Library, error) {
	if path == "" {
		path = defaultLibraryPath()
	}
	if path == "" {
		return nil, fmt.Errorf("ds4: could not find %s; set DS4_LIB or pass an explicit path", libraryFileName())
	}

	// Loading a shared library executes its code in this process, so verify
	// the file is not third-party-writable and matches its recorded checksum
	// before handing it to the dynamic loader.
	if err := verifyLibrary(path); err != nil {
		return nil, err
	}

	handle, err := openDynamicLibrary(path)
	if err != nil {
		return nil, fmt.Errorf("ds4: load %q: %w", path, err)
	}

	lib := &Library{path: path, handle: handle}
	if err := lib.register(); err != nil {
		return nil, err
	}
	lib.cacheGPUFlavor()
	return lib, nil
}

// SetDefaultLibrary makes lib the package default library.
func SetDefaultLibrary(lib *Library) {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	defaultLib = lib
}

// CurrentDefaultLibrary returns the installed default library without
// lazily loading one, or nil when no default is set. It is the authoritative
// default: the module root keeps no copy of its own.
func CurrentDefaultLibrary() *Library {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	return defaultLib
}

// DefaultLibrary returns the lazily loaded default library.
func DefaultLibrary() (*Library, error) {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	if defaultLib != nil {
		return defaultLib, nil
	}
	lib, err := Load("")
	if err != nil {
		return nil, err
	}
	defaultLib = lib
	return defaultLib, nil
}

// Path returns the filesystem path used to load this library.
func (l *Library) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

// SupportsDynamicSteering reports whether the loaded library exports
// ds4_session_set_directional_steering. When false, callers should rely on
// engine-level (static) steering via EngineOptions.DirectionalSteering* fields.
func (l *Library) SupportsDynamicSteering() bool {
	return l != nil && l.raw.ds4SessionSetDirectionalSteering != nil
}

// SupportsLiveSteeringFFN reports whether the loaded library exports
// ds4_session_set_directional_steering_ffn (upstream commit 87495f6), which
// changes the FFN steering scale for future evaluation without rebuilding the
// session's KV state.
func (l *Library) SupportsLiveSteeringFFN() bool {
	return l != nil && l.raw.ds4SessionSetDirectionalSteeringFFN != nil
}

// SupportsVision reports whether the loaded library exports the vision API
// (upstream ds4 fc8bf3c): image encoding, multimodal prompts, and
// image-aware session sync.
func (l *Library) SupportsVision() bool {
	return l != nil && l.raw.ds4EngineVisionEncodeMemory != nil
}

// SupportsDistributed reports whether the loaded library exports the distributed
// inference and layer-slice entry points. When false, the distributed session
// methods return ErrDistributedNotSupported and callers should fall back to
// single-node execution.
func (l *Library) SupportsDistributed() bool {
	return l != nil && l.raw.ds4SessionIsDistributed != nil
}

// SupportsSessionCancel reports whether the loaded library exports
// ds4_session_set_cancel. When false, Session.SetCancel returns
// ErrCancelNotSupported.
func (l *Library) SupportsSessionCancel() bool {
	return l != nil && l.raw.ds4SessionSetCancel != nil
}

// SupportsSampledSpeculative reports whether the loaded library exports
// ds4_session_eval_speculative, the positive-temperature counterpart to
// ds4_session_eval_speculative_argmax. When false, speculative decoding is
// only available in greedy mode.
func (l *Library) SupportsSampledSpeculative() bool {
	return l != nil && l.raw.ds4SessionEvalSpeculative != nil
}

// SupportsGLM reports whether the loaded library exports the GLM DSA entry
// points. When false, the library predates upstream GLM 5.2 support and can
// only run DeepSeek V4 shapes; Engine.IsGLMDSA is then always false and the
// stop-token predicates fall back to EOS-only (DeepSeek) semantics.
func (l *Library) SupportsGLM() bool {
	return l != nil && l.raw.ds4EngineIsGLMDSA != nil
}

// SampleLogits samples a token from a caller-supplied logit vector with
// ds4's sampler (ds4_sample_logits): temperature 0 is greedy, top_k 0 is
// unlimited, top_p 1 and min_p 0 disable those filters, and rng advances the
// caller's state. It returns -1 on a library without the entry point and,
// like upstream, 0 for an empty vector.
func (l *Library) SampleLogits(logits []float32, temperature float32, topK int, topP, minP float32, rng *uint64) int {
	if l == nil || l.raw.ds4SampleLogits == nil {
		return -1
	}
	if len(logits) == 0 {
		return 0
	}
	libCallMu.Lock()
	defer libCallMu.Unlock()
	token := l.raw.ds4SampleLogits(unsafe.Pointer(&logits[0]), int32(len(logits)), temperature, int32(topK), topP, minP, rng)
	runtime.KeepAlive(logits)
	return int(token)
}

// DumpChatTokenization writes the rendered chat prompt's tokenization for
// system and prompt under mode to fp (ds4_dump_chat_tokenization), loading
// the model at modelPath on its own; see [OpenFile]. It fails on a library
// without the entry point.
func (l *Library) DumpChatTokenization(modelPath, system, prompt string, mode ThinkMode, ctxSize int, fp File) error {
	if l == nil || l.raw.ds4DumpChatTokenization == nil {
		return errors.New("ds4_dump_chat_tokenization: not available in this libds4")
	}
	libCallMu.Lock()
	defer libCallMu.Unlock()
	code := l.raw.ds4DumpChatTokenization(modelPath, system, prompt, mode, int32(ctxSize), uintptr(fp))
	return ds4Error("ds4_dump_chat_tokenization", code)
}

// SupportsQwen4 reports whether the library binds the Qwen3.8 Flash Next
// entry points (ds4_engine_is_qwen4, ds4_qwen4_reasoning_effort_text).
func (l *Library) SupportsQwen4() bool {
	return l != nil && l.raw.ds4EngineIsQwen4 != nil
}

// GLMReasoningEffortText returns the GLM reasoning-effort system line for mode
// (ds4_glm_reasoning_effort_text), or "" for ThinkNone and for libraries
// without GLM support. GLM encodes thinking effort as a system message rather
// than the DeepSeek max-effort prompt prefix.
func (l *Library) GLMReasoningEffortText(mode ThinkMode) string {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if l == nil || l.raw.ds4GLMReasoningEffortText == nil {
		return ""
	}
	return l.raw.ds4GLMReasoningEffortText(mode)
}

func (l *Library) register() (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("ds4: register symbols from %q: %v", l.path, r)
		}
	}()
	r := &l.raw
	mustRegister := func(dst any, name string) {
		purego.RegisterLibFunc(dst, l.handle, name)
	}

	mustRegister(&r.ds4EngineOpen, "ds4_engine_open")
	mustRegister(&r.ds4EngineClose, "ds4_engine_close")
	mustRegister(&r.ds4EngineSummary, "ds4_engine_summary")
	mustRegister(&r.ds4EnginePower, "ds4_engine_power")
	mustRegister(&r.ds4EngineSetPower, "ds4_engine_set_power")
	mustRegister(&r.ds4EngineVocabSize, "ds4_engine_vocab_size")
	mustRegister(&r.ds4EngineModelName, "ds4_engine_model_name")
	mustRegister(&r.ds4EngineModelID, "ds4_engine_model_id")
	mustRegister(&r.ds4BackendName, "ds4_backend_name")
	mustRegister(&r.ds4ThinkModeEnabled, "ds4_think_mode_enabled")
	mustRegister(&r.ds4ThinkModeName, "ds4_think_mode_name")
	mustRegister(&r.ds4ThinkMaxPrefix, "ds4_think_max_prefix")
	mustRegister(&r.ds4ThinkMaxMinContext, "ds4_think_max_min_context")
	mustRegister(&r.ds4ThinkModeForContext, "ds4_think_mode_for_context")
	mustRegister(&r.ds4ContextMemoryEstimate, "ds4_context_memory_estimate")
	if _, err := purego.Dlsym(l.handle, "ds4_context_memory_estimate_with_prefill"); err == nil {
		mustRegister(&r.ds4ContextMemoryEstimateWithPrefill, "ds4_context_memory_estimate_with_prefill")
	}
	mustRegister(&r.ds4LogIsTTY, "ds4_log_is_tty")
	mustRegister(&r.ds4LogString, "ds4_log")
	mustRegister(&r.ds4SetStderrFd, "ds4_set_stderr_fd")
	mustRegister(&r.ds4AbortSet, "ds4_abort_set")
	mustRegister(&r.ds4EngineGenerateArgmax, "ds4_engine_generate_argmax")
	mustRegister(&r.ds4EngineCollectIMatrix, "ds4_engine_collect_imatrix")
	mustRegister(&r.ds4EngineDumpTokens, "ds4_engine_dump_tokens")
	mustRegister(&r.ds4DumpTextTokenization, "ds4_dump_text_tokenization")
	mustRegister(&r.ds4EngineHeadTest, "ds4_engine_head_test")
	mustRegister(&r.ds4EngineFirstTokenTest, "ds4_engine_first_token_test")
	mustRegister(&r.ds4EngineMetalGraphTest, "ds4_engine_metal_graph_test")
	mustRegister(&r.ds4EngineMetalGraphFullTest, "ds4_engine_metal_graph_full_test")
	mustRegister(&r.ds4EngineMetalGraphPromptTest, "ds4_engine_metal_graph_prompt_test")
	mustRegister(&r.ds4TokensPush, "ds4_tokens_push")
	mustRegister(&r.ds4TokensFree, "ds4_tokens_free")
	mustRegister(&r.ds4TokensCopy, "ds4_tokens_copy")
	mustRegister(&r.ds4TokensStartsWith, "ds4_tokens_starts_with")
	mustRegister(&r.ds4TokenizeText, "ds4_tokenize_text")
	mustRegister(&r.ds4TokenizeRenderedChat, "ds4_tokenize_rendered_chat")
	mustRegister(&r.ds4ChatBegin, "ds4_chat_begin")
	mustRegister(&r.ds4EncodeChatPrompt, "ds4_encode_chat_prompt")
	mustRegister(&r.ds4ChatAppendMaxEffortPrefix, "ds4_chat_append_max_effort_prefix")
	mustRegister(&r.ds4ChatAppendMessage, "ds4_chat_append_message")
	mustRegister(&r.ds4ChatAppendAssistantPrefix, "ds4_chat_append_assistant_prefix")
	mustRegister(&r.ds4TokenText, "ds4_token_text")
	mustRegister(&r.ds4TokenEOS, "ds4_token_eos")
	mustRegister(&r.ds4TokenUser, "ds4_token_user")
	mustRegister(&r.ds4TokenAssistant, "ds4_token_assistant")
	// GLM DSA support (upstream ds4 "Add GLM 5.2 inference"). These are absent
	// from older libds4 builds, so every one is optional and the wrappers fall
	// back to DeepSeek-only semantics when missing.
	if _, err := purego.Dlsym(l.handle, "ds4_engine_is_glm_dsa"); err == nil {
		mustRegister(&r.ds4EngineIsGLMDSA, "ds4_engine_is_glm_dsa")
	}
	if _, err := purego.Dlsym(l.handle, "ds4_glm_reasoning_effort_text"); err == nil {
		mustRegister(&r.ds4GLMReasoningEffortText, "ds4_glm_reasoning_effort_text")
	}
	// DeepSeek V4.1 Flash and think levels (upstream ds4 bd66c40): optional as
	// a group; Engine.ChatAppendThinkPrefix falls back to the pre-V4.1 prefix
	// logic when the unified appender is absent.
	if _, err := purego.Dlsym(l.handle, "ds4_engine_is_deepseek41"); err == nil {
		mustRegister(&r.ds4EngineIsDeepseek41, "ds4_engine_is_deepseek41")
		mustRegister(&r.ds4Deepseek41ReasoningEffortText, "ds4_deepseek41_reasoning_effort_text")
		mustRegister(&r.ds4ChatAppendThinkPrefix, "ds4_chat_append_think_prefix")
		mustRegister(&r.ds4ThinkModeLevel, "ds4_think_mode_level")
		mustRegister(&r.ds4ThinkModeParseLevel, "ds4_think_mode_parse_level")
	}
	// Qwen3.8 Flash Next (upstream ds4 ccea768): optional as a group. Its
	// reasoning effort is a system-turn instruction, not a think prefix.
	if _, err := purego.Dlsym(l.handle, "ds4_engine_is_qwen4"); err == nil {
		mustRegister(&r.ds4EngineIsQwen4, "ds4_engine_is_qwen4")
		mustRegister(&r.ds4Qwen4ReasoningEffortText, "ds4_qwen4_reasoning_effort_text")
	}
	if _, err := purego.Dlsym(l.handle, "ds4_engine_is_qwen4_35b"); err == nil {
		mustRegister(&r.ds4EngineIsQwen435B, "ds4_engine_is_qwen4_35b")
	}
	// Small entry points added across later upstream syncs; each optional.
	for _, opt := range []struct {
		name string
		fn   any
	}{
		{"ds4_engine_is_mistral5", &r.ds4EngineIsMistral5},
		{"ds4_engine_mistral5_model_id", &r.ds4EngineMistral5ModelID},
		{"ds4_mistral5_settings", &r.ds4Mistral5Settings},
		{"ds4_session_can_eval_argmax", &r.ds4SessionCanEvalArgmax},
		{"ds4_session_eval_argmax", &r.ds4SessionEvalArgmax},
		{"ds4_apply_qwen4_sampling_defaults", &r.ds4ApplyQwen4SamplingDefaults},
		{"ds4_session_begin_sampling", &r.ds4SessionBeginSampling},
		{"ds4_session_note_output", &r.ds4SessionNoteOutput},
		{"ds4_engine_is_glm53", &r.ds4EngineIsGLM53},
		{"ds4_dump_chat_tokenization", &r.ds4DumpChatTokenization},
		{"ds4_session_argmax_ignoring_eos", &r.ds4SessionArgmaxIgnoringEOS},
		{"ds4_session_eval_speculative_argmax_ignoring_eos", &r.ds4SessionEvalSpeculativeArgmaxIgnoringEOS},
		{"ds4_session_set_logits", &r.ds4SessionSetLogits},
		{"ds4_sample_logits", &r.ds4SampleLogits},
		{"ds4_session_gpu_warmup", &r.ds4SessionGPUWarmup},
		{"ds4_session_report_progress", &r.ds4SessionReportProgress},
	} {
		if _, err := purego.Dlsym(l.handle, opt.name); err == nil {
			mustRegister(opt.fn, opt.name)
		}
	}
	if _, err := purego.Dlsym(l.handle, "ds4_token_is_stop"); err == nil {
		mustRegister(&r.ds4TokenIsStop, "ds4_token_is_stop")
	}
	if _, err := purego.Dlsym(l.handle, "ds4_token_is_thinking_control"); err == nil {
		mustRegister(&r.ds4TokenIsThinkingControl, "ds4_token_is_thinking_control")
	}
	if _, err := purego.Dlsym(l.handle, "ds4_token_is_stop_for_think_mode"); err == nil {
		mustRegister(&r.ds4TokenIsStopForThinkMode, "ds4_token_is_stop_for_think_mode")
	}
	if _, err := purego.Dlsym(l.handle, "ds4_engine_prefill_chunk"); err == nil {
		mustRegister(&r.ds4EnginePrefillChunk, "ds4_engine_prefill_chunk")
	}
	if _, err := purego.Dlsym(l.handle, "ds4_session_prefill_cap"); err == nil {
		mustRegister(&r.ds4SessionPrefillCap, "ds4_session_prefill_cap")
	}
	mustRegister(&r.ds4SessionCreate, "ds4_session_create")
	mustRegister(&r.ds4SessionFree, "ds4_session_free")
	mustRegister(&r.ds4SessionPower, "ds4_session_power")
	mustRegister(&r.ds4SessionSetPower, "ds4_session_set_power")
	mustRegister(&r.ds4SessionSetProgress, "ds4_session_set_progress")
	mustRegister(&r.ds4SessionSetDisplayProgress, "ds4_session_set_display_progress")
	if _, err := purego.Dlsym(l.handle, "ds4_session_set_cancel"); err == nil {
		mustRegister(&r.ds4SessionSetCancel, "ds4_session_set_cancel")
	}
	mustRegister(&r.ds4SessionSync, "ds4_session_sync")
	mustRegister(&r.ds4SessionRewriteRequiresRebuild, "ds4_session_rewrite_requires_rebuild")
	mustRegister(&r.ds4SessionRewriteFromCommon, "ds4_session_rewrite_from_common")
	mustRegister(&r.ds4SessionCommonPrefix, "ds4_session_common_prefix")
	mustRegister(&r.ds4SessionArgmax, "ds4_session_argmax")
	mustRegister(&r.ds4SessionArgmaxExcluding, "ds4_session_argmax_excluding")
	mustRegister(&r.ds4SessionSample, "ds4_session_sample")
	mustRegister(&r.ds4SessionTopLogprobs, "ds4_session_top_logprobs")
	mustRegister(&r.ds4SessionTokenLogprob, "ds4_session_token_logprob")
	mustRegister(&r.ds4SessionCopyLogits, "ds4_session_copy_logits")
	mustRegister(&r.ds4SessionEval, "ds4_session_eval")
	if _, err := purego.Dlsym(l.handle, "ds4_sessions_eval_batch"); err == nil {
		mustRegister(&r.ds4SessionsEvalBatch, "ds4_sessions_eval_batch")
	}
	mustRegister(&r.ds4SessionEvalSpeculativeArgmax, "ds4_session_eval_speculative_argmax")
	// Sampled speculative decoding arrived with upstream's exact stochastic
	// DSpark work; older libds4 builds only have the argmax entry point.
	if _, err := purego.Dlsym(l.handle, "ds4_session_eval_speculative"); err == nil {
		mustRegister(&r.ds4SessionEvalSpeculative, "ds4_session_eval_speculative")
	}
	mustRegister(&r.ds4SessionInvalidate, "ds4_session_invalidate")
	mustRegister(&r.ds4SessionRewind, "ds4_session_rewind")
	mustRegister(&r.ds4SessionPos, "ds4_session_pos")
	mustRegister(&r.ds4SessionCtx, "ds4_session_ctx")
	mustRegister(&r.ds4EngineRoutedQuantBits, "ds4_engine_routed_quant_bits")
	mustRegister(&r.ds4EngineHasOutputHead, "ds4_engine_has_output_head")
	mustRegister(&r.ds4EngineHasMTP, "ds4_engine_has_mtp")
	mustRegister(&r.ds4EngineMTPDraftTokens, "ds4_engine_mtp_draft_tokens")
	mustRegister(&r.ds4SessionTokens, "ds4_session_tokens")
	mustRegister(&r.ds4SessionPayloadBytes, "ds4_session_payload_bytes")
	mustRegister(&r.ds4SessionSavePayload, "ds4_session_save_payload")
	mustRegister(&r.ds4SessionLoadPayload, "ds4_session_load_payload")
	mustRegister(&r.ds4SessionSaveSnapshot, "ds4_session_save_snapshot")
	mustRegister(&r.ds4SessionLoadSnapshot, "ds4_session_load_snapshot")
	mustRegister(&r.ds4SessionSnapshotFree, "ds4_session_snapshot_free")
	// Distributed inference is an optional capability of newer libds4 builds.
	// Older libraries do not export these symbols, so register them as a group
	// only when present; callers gate on SupportsDistributed.
	if _, err := purego.Dlsym(l.handle, "ds4_session_is_distributed"); err == nil {
		mustRegister(&r.ds4SessionIsDistributed, "ds4_session_is_distributed")
		mustRegister(&r.ds4SessionDistributedRouteReady, "ds4_session_distributed_route_ready")
		mustRegister(&r.ds4SessionLayerSliceReset, "ds4_session_layer_slice_reset")
		mustRegister(&r.ds4SessionEvalLayerSlice, "ds4_session_eval_layer_slice")
		mustRegister(&r.ds4SessionEvalOutputHeadFromHC, "ds4_session_eval_output_head_from_hc")
		mustRegister(&r.ds4SessionLayerPayloadBytes, "ds4_session_layer_payload_bytes")
		mustRegister(&r.ds4SessionSaveLayerPayload, "ds4_session_save_layer_payload")
		mustRegister(&r.ds4SessionLoadLayerPayload, "ds4_session_load_layer_payload")
	}

	if _, err := purego.Dlsym(l.handle, "ds4_session_set_directional_steering"); err == nil {
		mustRegister(&r.ds4SessionSetDirectionalSteering, "ds4_session_set_directional_steering")
	}
	if _, err := purego.Dlsym(l.handle, "ds4_engine_mtp_exact_sampling"); err == nil {
		mustRegister(&r.ds4EngineMTPExactSampling, "ds4_engine_mtp_exact_sampling")
	}
	if _, err := purego.Dlsym(l.handle, "ds4_session_set_directional_steering_ffn"); err == nil {
		mustRegister(&r.ds4SessionDirectionalSteeringFFN, "ds4_session_directional_steering_ffn")
		mustRegister(&r.ds4SessionSetDirectionalSteeringFFN, "ds4_session_set_directional_steering_ffn")
	}

	if _, err := purego.Dlsym(l.handle, "ds4_engine_layer_count"); err == nil {
		mustRegister(&r.ds4EngineLayerCount, "ds4_engine_layer_count")
	}
	if _, err := purego.Dlsym(l.handle, "ds4_engine_layer_compress_ratio"); err == nil {
		mustRegister(&r.ds4EngineLayerCompressRatio, "ds4_engine_layer_compress_ratio")
	}

	// Vision support (upstream ds4 fc8bf3c) is an optional capability of newer
	// libds4 builds; older libraries do not export these symbols, so register
	// them as a group only when present. Callers gate on SupportsVision.
	if _, err := purego.Dlsym(l.handle, "ds4_engine_vision_encode_memory"); err == nil {
		mustRegister(&r.ds4EngineHasVision, "ds4_engine_has_vision")
		mustRegister(&r.ds4EngineEmbdDim, "ds4_engine_embd_dim")
		mustRegister(&r.ds4EngineVisionEncodeFile, "ds4_engine_vision_encode_file")
		mustRegister(&r.ds4EngineVisionEncodeMemory, "ds4_engine_vision_encode_memory")
		mustRegister(&r.ds4VisionEmbeddingFree, "ds4_vision_embedding_free")
		mustRegister(&r.ds4PromptAppendVision, "ds4_prompt_append_vision")
		mustRegister(&r.ds4ChatAppendMultimodalMessage, "ds4_chat_append_multimodal_message")
		mustRegister(&r.ds4SessionSyncMultimodal, "ds4_session_sync_multimodal")
		mustRegister(&r.ds4SessionVisionPrefixMatches, "ds4_session_vision_prefix_matches")
		mustRegister(&r.ds4SessionVisionStateMatches, "ds4_session_vision_state_matches")
		mustRegister(&r.ds4SessionRebaseVisionState, "ds4_session_rebase_vision_state")
		mustRegister(&r.ds4SessionHasVisionState, "ds4_session_has_vision_state")
	}

	return nil
}

// defaultLibraryPath resolves libds4 from DS4_LIB and executable-local
// paths, or returns "" when neither has it. The current working directory
// is deliberately not searched, and a bare library name is never handed to
// the OS loader (which would search the working directory on macOS and
// Windows), to avoid loading an attacker-planted library (binary planting).
func defaultLibraryPath() string {
	if path := os.Getenv("DS4_LIB"); path != "" {
		return path
	}

	name := libraryFileName()
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates, filepath.Join(dir, name), filepath.Join(dir, "lib", name))
	}

	for _, candidate := range candidates {
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			return candidate
		}
	}
	return ""
}

func libraryFileName() string {
	switch runtime.GOOS {
	case "darwin":
		return "libds4.dylib"
	case "windows":
		return "libds4.dll"
	default:
		return "libds4.so"
	}
}

// verifyLibrary performs integrity checks on a resolved libds4 path before it
// is loaded into the process. A bare library name (no directory component) is
// refused: the OS loader would search the working directory for it on macOS
// and Windows, bypassing every check below.
func verifyLibrary(path string) error {
	if filepath.Base(path) == path {
		return fmt.Errorf("ds4: refusing to load %q: give a path to the library (a bare name is resolved through the working directory)", path)
	}
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("ds4: refusing to load %q: not a regular file", path)
	}

	// A library file or directory writable by group/other lets another
	// unprivileged account replace it and run arbitrary code in this
	// process. The Go file mode is not meaningful on Windows (NTFS uses
	// ACLs), so this check is POSIX-only there.
	if runtime.GOOS != "windows" {
		if perm := fi.Mode().Perm(); perm&0o022 != 0 {
			return fmt.Errorf("ds4: refusing to load %q: writable by group/other (%#o); run: chmod go-w %q", path, perm, path)
		}
		dir := filepath.Dir(path)
		if di, err := os.Stat(dir); err == nil {
			if perm := di.Mode().Perm(); perm&0o022 != 0 {
				return fmt.Errorf("ds4: refusing to load %q: directory %q is writable by group/other (%#o); run: chmod go-w %q", path, dir, perm, dir)
			}
		}
	}

	return verifyChecksumSidecar(path)
}

// verifyChecksumSidecar checks path against a "<path>.sha256" file when one
// exists (written by `ds4go install`). A missing sidecar is not an error: a
// manually placed or DS4_LIB library simply has no recorded checksum.
func verifyChecksumSidecar(path string) error {
	recorded, err := os.ReadFile(path + ".sha256")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	expected := strings.TrimSpace(string(recorded))
	if expected == "" {
		return nil
	}
	got, err := fileSHA256(path)
	if err != nil {
		return err
	}
	if !strings.EqualFold(got, expected) {
		return fmt.Errorf("ds4: %q failed its integrity check: sha256 %s does not match recorded %s; reinstall with: ds4go install --force", path, got, expected)
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func ensureLibrary(lib *Library) (*Library, error) {
	if lib != nil {
		return lib, nil
	}
	return DefaultLibrary()
}

var errClosed = errors.New("ds4: object is closed")
