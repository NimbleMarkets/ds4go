package ds4api

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"
)

// ErrSteeringNotSupported is returned by Session.SetDirectionalSteering when
// the loaded libds4 build does not export ds4_session_set_directional_steering.
// Callers can check with errors.Is and downgrade to a warning so the rest of
// the program can continue without dynamic steering.
var ErrSteeringNotSupported = errors.New("ds4: session directional steering is not supported by the loaded library (missing symbol)")

// ErrDistributedNotSupported is returned by the distributed inference and
// layer-slice session methods when the loaded libds4 build does not export the
// ds4_session distributed symbols. Callers can check with errors.Is and fall
// back to single-node execution.
var ErrDistributedNotSupported = errors.New("ds4: distributed inference is not supported by the loaded library (missing symbols)")

// ErrCancelNotSupported is returned by Session.SetCancel when the loaded
// libds4 build does not export ds4_session_set_cancel.
var ErrCancelNotSupported = errors.New("ds4: session cancellation is not supported by the loaded library (missing symbol)")

// ErrSpeculativeSamplingNotSupported is returned by Session.EvalSpeculative
// when the loaded libds4 build predates ds4_session_eval_speculative. Callers
// can check with errors.Is and fall back to greedy speculation or plain
// sampling.
var ErrSpeculativeSamplingNotSupported = errors.New("ds4: sampled speculative decoding is not supported by the loaded library (missing symbol)")

// ErrSessionSyncInterrupted is returned when ds4_session_sync stops because
// the installed cancel callback requested cooperative cancellation.
var ErrSessionSyncInterrupted = errors.New("ds4: session sync interrupted")

const sessionSyncInterruptedCode int32 = 2

// Session wraps a ds4_session.
type Session struct {
	lib     *Library
	engine  *Engine
	ptr     uintptr
	once    sync.Once
	state   *sessionCleanupState
	cleanup runtime.Cleanup
}

type sessionCleanupState struct {
	progressID        uintptr
	displayProgressID uintptr
	cancelID          uintptr
}

// sessionCleanupArg is the runtime.AddCleanup argument for a leaked Session.
// It must not reference the Session (the cleanup would then never run), but it
// deliberately holds the *Engine: ds4_session_free dereferences s->engine, and
// runtime.AddCleanup orders nothing between objects, so when a leaked session
// and its engine become unreachable in the same GC cycle the engine's cleanup
// could otherwise call ds4_engine_close first. Reaching the engine from this
// argument keeps it alive until the session cleanup has run; only then can a
// later cycle collect the engine and close it.
type sessionCleanupArg struct {
	lib    *Library
	engine *Engine
	ptr    uintptr
	state  *sessionCleanupState
}

func cleanSession(arg sessionCleanupArg) {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if arg.ptr != 0 {
		arg.lib.raw.ds4SessionSetProgress(arg.ptr, 0, 0)
		arg.lib.raw.ds4SessionSetDisplayProgress(arg.ptr, 0, 0)
		if arg.lib.raw.ds4SessionSetCancel != nil {
			arg.lib.raw.ds4SessionSetCancel(arg.ptr, 0, 0)
		}
		unregisterProgressCallback(arg.state.progressID)
		unregisterProgressCallback(arg.state.displayProgressID)
		unregisterCancelCallback(arg.state.cancelID)
		arg.lib.raw.ds4SessionFree(arg.ptr)
	}
}

var maxInt = int(^uint(0) >> 1)

// NewSession creates a ds4 session for this engine and context size.
func (e *Engine) NewSession(ctxSize int) (*Session, error) {
	unlock, err := e.require()
	if err != nil {
		return nil, err
	}
	defer unlock()
	var out uintptr
	code := e.lib.raw.ds4SessionCreate(&out, e.ptr, int32(ctxSize))
	if err := ds4Error("ds4_session_create", code); err != nil {
		return nil, err
	}
	state := &sessionCleanupState{}
	s := &Session{lib: e.lib, engine: e, ptr: out, state: state}
	s.cleanup = runtime.AddCleanup(s, cleanSession, sessionCleanupArg{
		lib:    e.lib,
		engine: e,
		ptr:    out,
		state:  state,
	})
	return s, nil
}

// Close releases the underlying ds4_session.
func (s *Session) Close() {
	if s == nil {
		return
	}
	s.once.Do(func() {
		s.cleanup.Stop()
		libCallMu.Lock()
		defer libCallMu.Unlock()
		if s.ptr != 0 {
			s.lib.raw.ds4SessionSetProgress(s.ptr, 0, 0)
			s.lib.raw.ds4SessionSetDisplayProgress(s.ptr, 0, 0)
			if s.lib.raw.ds4SessionSetCancel != nil {
				s.lib.raw.ds4SessionSetCancel(s.ptr, 0, 0)
			}
			unregisterProgressCallback(s.state.progressID)
			unregisterProgressCallback(s.state.displayProgressID)
			unregisterCancelCallback(s.state.cancelID)
			s.lib.raw.ds4SessionFree(s.ptr)
			s.ptr = 0
		}
	})
}

func (s *Session) require() (unlock func(), err error) {
	libCallMu.Lock()
	if s == nil || s.ptr == 0 {
		libCallMu.Unlock()
		return nil, errClosed
	}
	return libCallMu.Unlock, nil
}

// requireEngine is require for methods that also call into the session's
// engine (ds4_engine_vocab_size): after Engine.Close that pointer is freed C
// memory, so the engine must be open as well. Both checks happen under the
// single libCallMu, which Engine.Close also takes, so the engine cannot close
// between the check and the call.
func (s *Session) requireEngine() (unlock func(), err error) {
	unlock, err = s.require()
	if err != nil {
		return nil, err
	}
	if s.engine == nil || s.engine.ptr == 0 {
		unlock()
		return nil, errClosed
	}
	return unlock, nil
}

// SetProgress sets a persistent progress callback for ds4_session_set_progress.
func (s *Session) SetProgress(fn ProgressFunc) error {
	unlock, err := s.require()
	if err != nil {
		return err
	}
	defer unlock()
	if s.state.progressID != 0 {
		s.lib.raw.ds4SessionSetProgress(s.ptr, 0, 0)
		unregisterProgressCallback(s.state.progressID)
		s.state.progressID = 0
	}
	if fn == nil {
		return nil
	}
	id := registerProgressCallback(fn)
	s.state.progressID = id
	s.lib.raw.ds4SessionSetProgress(s.ptr, progressCallback, id)
	return nil
}

// SetDisplayProgress sets a persistent UI-only progress callback for
// ds4_session_set_display_progress. It may report fine-grained progress
// inside a prefill chunk; callers must not treat it as a durable KV
// checkpoint boundary. Use SetProgress for checkpoint-anchored events.
func (s *Session) SetDisplayProgress(fn ProgressFunc) error {
	unlock, err := s.require()
	if err != nil {
		return err
	}
	defer unlock()
	if s.state.displayProgressID != 0 {
		s.lib.raw.ds4SessionSetDisplayProgress(s.ptr, 0, 0)
		unregisterProgressCallback(s.state.displayProgressID)
		s.state.displayProgressID = 0
	}
	if fn == nil {
		return nil
	}
	id := registerProgressCallback(fn)
	s.state.displayProgressID = id
	s.lib.raw.ds4SessionSetDisplayProgress(s.ptr, progressCallback, id)
	return nil
}

// SetCancel sets a persistent cooperative cancellation callback for
// ds4_session_set_cancel. ds4_session_sync polls this callback only at safe
// boundaries where the live checkpoint remains valid.
func (s *Session) SetCancel(fn CancelFunc) error {
	unlock, err := s.require()
	if err != nil {
		return err
	}
	defer unlock()
	if s.lib.raw.ds4SessionSetCancel == nil {
		return ErrCancelNotSupported
	}
	if s.state.cancelID != 0 {
		s.lib.raw.ds4SessionSetCancel(s.ptr, 0, 0)
		unregisterCancelCallback(s.state.cancelID)
		s.state.cancelID = 0
	}
	if fn == nil {
		return nil
	}
	id := registerCancelCallback(fn)
	s.state.cancelID = id
	s.lib.raw.ds4SessionSetCancel(s.ptr, cancelCallback, id)
	return nil
}

// Sync synchronizes the live session to a full prompt token prefix.
func (s *Session) Sync(prompt []int) error {
	tokens, err := newTokensWithLibrary(s.lib, prompt)
	if err != nil {
		return err
	}
	defer tokens.Free()
	return s.SyncTokens(tokens)
}

// SyncWithCancel synchronizes the live session to a full prompt token prefix
// while polling fn for cooperative cancellation. Any persistent SetCancel
// callback is restored before SyncWithCancel returns.
func (s *Session) SyncWithCancel(prompt []int, fn CancelFunc) error {
	tokens, err := newTokensWithLibrary(s.lib, prompt)
	if err != nil {
		return err
	}
	defer tokens.Free()
	return s.SyncTokensWithCancel(tokens, fn)
}

// SyncTokens synchronizes the live session to a full prompt token prefix.
func (s *Session) SyncTokens(prompt *Tokens) error {
	unlock, err := s.require()
	if err != nil {
		return err
	}
	defer unlock()
	return s.syncTokensLocked(prompt)
}

// SyncTokensWithCancel synchronizes the live session to a full prompt token
// prefix while polling fn for cooperative cancellation. Any persistent
// SetCancel callback is restored before SyncTokensWithCancel returns.
func (s *Session) SyncTokensWithCancel(prompt *Tokens, fn CancelFunc) error {
	if fn == nil {
		return s.SyncTokens(prompt)
	}
	unlock, err := s.require()
	if err != nil {
		return err
	}
	defer unlock()
	if s.lib.raw.ds4SessionSetCancel == nil {
		return ErrCancelNotSupported
	}
	tempID := registerCancelCallback(fn)
	s.lib.raw.ds4SessionSetCancel(s.ptr, cancelCallback, tempID)
	defer func() {
		if s.state.cancelID != 0 {
			s.lib.raw.ds4SessionSetCancel(s.ptr, cancelCallback, s.state.cancelID)
		} else {
			s.lib.raw.ds4SessionSetCancel(s.ptr, 0, 0)
		}
		unregisterCancelCallback(tempID)
	}()
	return s.syncTokensLocked(prompt)
}

func (s *Session) syncTokensLocked(prompt *Tokens) error {
	buf, ptr, n := errorBuffer()
	code := s.lib.raw.ds4SessionSync(s.ptr, prompt.cptr(), ptr, n)
	if code == sessionSyncInterruptedCode {
		return ErrSessionSyncInterrupted
	}
	return errorFromBuffer("ds4_session_sync", code, buf)
}

// RewriteRequiresRebuild calls ds4_session_rewrite_requires_rebuild.
func RewriteRequiresRebuild(liveLen, canonicalLen, common int) bool {
	lib, err := DefaultLibrary()
	if err != nil {
		return false
	}
	return lib.raw.ds4SessionRewriteRequiresRebuild(int32(liveLen), int32(canonicalLen), int32(common))
}

// RewriteFromCommon rewrites a session from a known common prefix length.
func (s *Session) RewriteFromCommon(prompt *Tokens, common int) (SessionRewriteResult, error) {
	unlock, err := s.require()
	if err != nil {
		return SessionRewriteError, err
	}
	defer unlock()
	buf, ptr, n := errorBuffer()
	result := s.lib.raw.ds4SessionRewriteFromCommon(s.ptr, prompt.cptr(), int32(common), ptr, n)
	if result == SessionRewriteError {
		return result, errorFromBuffer("ds4_session_rewrite_from_common", -1, buf)
	}
	return result, nil
}

// CommonPrefix returns the common prefix length between the live session and prompt.
func (s *Session) CommonPrefix(prompt *Tokens) int {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s == nil || s.ptr == 0 {
		return 0
	}
	return int(s.lib.raw.ds4SessionCommonPrefix(s.ptr, prompt.cptr()))
}

// Argmax returns the argmax token id for the current logits, or -1 when the
// session has no valid checkpoint (for example after a DeepSeek Rewind that
// was not followed by a sync).
func (s *Session) Argmax() int {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s == nil || s.ptr == 0 {
		return 0
	}
	return int(s.lib.raw.ds4SessionArgmax(s.ptr))
}

// ArgmaxExcluding returns the argmax token id excluding one token.
func (s *Session) ArgmaxExcluding(excludedID int) int {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s == nil || s.ptr == 0 {
		return 0
	}
	return int(s.lib.raw.ds4SessionArgmaxExcluding(s.ptr, int32(excludedID)))
}

// ArgmaxIgnoringEOS returns the argmax token id skipping every token that
// is a generation stop under mode (ds4_session_argmax_ignoring_eos): EOS,
// the family's role markers, and thinking-control tokens when thinking is
// off. It returns -1 without a valid checkpoint or on a library without the
// entry point.
func (s *Session) ArgmaxIgnoringEOS(mode ThinkMode) int {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s == nil || s.ptr == 0 || s.lib.raw.ds4SessionArgmaxIgnoringEOS == nil {
		return -1
	}
	return int(s.lib.raw.ds4SessionArgmaxIgnoringEOS(s.ptr, mode))
}

// SetLogits replaces the session's current logits (ds4_session_set_logits).
// The vector must hold exactly the engine's vocabulary size; the next
// Argmax, Sample, or logprob call reads it.
func (s *Session) SetLogits(logits []float32) error {
	unlock, err := s.requireEngine()
	if err != nil {
		return err
	}
	defer unlock()
	if s.lib.raw.ds4SessionSetLogits == nil {
		return errors.New("ds4_session_set_logits: not available in this libds4")
	}
	vocab := int(s.lib.raw.ds4EngineVocabSize(s.engine.ptr))
	if len(logits) != vocab || vocab <= 0 {
		return fmt.Errorf("ds4_session_set_logits: got %d logits, want the vocabulary size %d", len(logits), vocab)
	}
	code := s.lib.raw.ds4SessionSetLogits(s.ptr, unsafe.Pointer(&logits[0]), int32(len(logits)))
	runtime.KeepAlive(logits)
	return ds4Error("ds4_session_set_logits", code)
}

// GPUWarmup pays the one-time first-submission GPU cost outside any measured
// window (ds4_session_gpu_warmup); a no-op on CPU, on non-DeepSeek families,
// and on libraries without the entry point.
func (s *Session) GPUWarmup() {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s == nil || s.ptr == 0 || s.lib.raw.ds4SessionGPUWarmup == nil {
		return
	}
	s.lib.raw.ds4SessionGPUWarmup(s.ptr)
}

// ReportProgress delivers one event to the session's progress callback
// (ds4_session_report_progress), the hook libds4 itself uses; nothing
// happens without a callback or on libraries without the entry point.
func (s *Session) ReportProgress(event string, current, total int) {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s == nil || s.ptr == 0 || s.lib.raw.ds4SessionReportProgress == nil {
		return
	}
	s.lib.raw.ds4SessionReportProgress(s.ptr, event, int32(current), int32(total))
}

// Sample samples the next token from current logits.
func (s *Session) Sample(temperature float32, topK int, topP, minP float32, rng *uint64) int {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s == nil || s.ptr == 0 {
		return 0
	}
	var seed uint64
	if rng == nil {
		rng = &seed
	}
	return int(s.lib.raw.ds4SessionSample(s.ptr, temperature, int32(topK), topP, minP, rng))
}

// TopLogprobs returns the top k token scores for the current logits.
func (s *Session) TopLogprobs(k int) ([]TokenScore, error) {
	unlock, err := s.require()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if k <= 0 {
		return nil, nil
	}
	raw := make([]cTokenScore, k)
	n := s.lib.raw.ds4SessionTopLogprobs(s.ptr, &raw[0], int32(k))
	if n < 0 {
		return nil, ds4Error("ds4_session_top_logprobs", n)
	}
	out := make([]TokenScore, int(n))
	for i := range out {
		out[i] = TokenScore{ID: int(raw[i].ID), Logit: raw[i].Logit, Logprob: raw[i].Logprob}
	}
	return out, nil
}

// TokenLogprob returns the score for a specific token.
func (s *Session) TokenLogprob(token int) (TokenScore, error) {
	unlock, err := s.require()
	if err != nil {
		return TokenScore{}, err
	}
	defer unlock()
	var raw cTokenScore
	// Unlike ds4's status-code entry points, this one returns 1 on success
	// and 0 when the token is out of range or the logits are not finite.
	if ok := s.lib.raw.ds4SessionTokenLogprob(s.ptr, int32(token), &raw); ok == 0 {
		return TokenScore{}, fmt.Errorf("ds4_session_token_logprob failed for token %d", token)
	}
	return TokenScore{ID: int(raw.ID), Logit: raw.Logit, Logprob: raw.Logprob}, nil
}

// CopyLogits returns a copy of the current logits vector for the session.
// The slice length equals the engine vocabulary size.
func (s *Session) CopyLogits() ([]float32, error) {
	unlock, err := s.requireEngine()
	if err != nil {
		return nil, err
	}
	defer unlock()
	vocab := int(s.lib.raw.ds4EngineVocabSize(s.engine.ptr))
	if vocab <= 0 {
		return nil, fmt.Errorf("ds4_session_copy_logits: engine vocab size unavailable")
	}
	out := make([]float32, vocab)
	n := s.lib.raw.ds4SessionCopyLogits(s.ptr, unsafe.Pointer(&out[0]), int32(vocab))
	runtime.KeepAlive(out)
	if n < 0 {
		return nil, ds4Error("ds4_session_copy_logits", n)
	}
	if int(n) != vocab {
		return out[:int(n)], nil
	}
	return out, nil
}

// Eval evaluates one token and advances the session.
func (s *Session) Eval(token int) error {
	unlock, err := s.require()
	if err != nil {
		return err
	}
	defer unlock()
	buf, ptr, n := errorBuffer()
	code := s.lib.raw.ds4SessionEval(s.ptr, int32(token), ptr, n)
	return errorFromBuffer("ds4_session_eval", code, buf)
}

// CanEvalArgmax reports whether the optimized greedy evaluation path is available.
func (s *Session) CanEvalArgmax() bool {
	unlock, err := s.require()
	if err != nil {
		return false
	}
	defer unlock()
	return s.lib.raw.ds4SessionCanEvalArgmax != nil && s.lib.raw.ds4SessionEvalArgmax != nil && s.lib.raw.ds4SessionCanEvalArgmax(s.ptr)
}

// EvalArgmax evaluates token and returns the next greedy token. The optimized
// path may skip transferring full logits to the host.
func (s *Session) EvalArgmax(token int) (int, error) {
	unlock, err := s.require()
	if err != nil {
		return -1, err
	}
	defer unlock()
	if s.lib.raw.ds4SessionEvalArgmax == nil {
		return -1, errors.New("ds4: loaded library lacks ds4_session_eval_argmax")
	}
	buf, ptr, n := errorBuffer()
	next := s.lib.raw.ds4SessionEvalArgmax(s.ptr, int32(token), ptr, n)
	if next < 0 {
		return -1, errorFromBuffer("ds4_session_eval_argmax", next, buf)
	}
	return int(next), nil
}

// EvalSpeculativeArgmax calls ds4_session_eval_speculative_argmax.
func (s *Session) EvalSpeculativeArgmax(firstToken, maxTokens, eosToken int) ([]int, error) {
	unlock, err := s.require()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if maxTokens <= 0 {
		return nil, nil
	}
	accepted := make([]int32, maxTokens)
	buf, ptr, n := errorBuffer()
	code := s.lib.raw.ds4SessionEvalSpeculativeArgmax(s.ptr, int32(firstToken), int32(maxTokens), int32(eosToken), unsafe.Pointer(&accepted[0]), int32(len(accepted)), ptr, n)
	if code < 0 {
		return nil, errorFromBuffer("ds4_session_eval_speculative_argmax", code, buf)
	}
	count := int(code)
	if count > len(accepted) {
		count = len(accepted)
	}
	out := make([]int, count)
	for i := range out {
		out[i] = int(accepted[i])
	}
	return out, nil
}

// EvalSpeculativeArgmaxIgnoringEOS is [Session.EvalSpeculativeArgmax] with
// draft verification that ignores the stop tokens of mode
// (ds4_session_eval_speculative_argmax_ignoring_eos). It fails on a library
// without the entry point.
func (s *Session) EvalSpeculativeArgmaxIgnoringEOS(firstToken, maxTokens, eosToken int, mode ThinkMode) ([]int, error) {
	unlock, err := s.require()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if s.lib.raw.ds4SessionEvalSpeculativeArgmaxIgnoringEOS == nil {
		return nil, errors.New("ds4_session_eval_speculative_argmax_ignoring_eos: not available in this libds4")
	}
	if maxTokens <= 0 {
		return nil, nil
	}
	accepted := make([]int32, maxTokens)
	buf, ptr, n := errorBuffer()
	code := s.lib.raw.ds4SessionEvalSpeculativeArgmaxIgnoringEOS(s.ptr, int32(firstToken), int32(maxTokens), int32(eosToken), mode, unsafe.Pointer(&accepted[0]), int32(len(accepted)), ptr, n)
	if code < 0 {
		return nil, errorFromBuffer("ds4_session_eval_speculative_argmax_ignoring_eos", code, buf)
	}
	count := int(code)
	if count > len(accepted) {
		count = len(accepted)
	}
	out := make([]int, count)
	for i := range out {
		out[i] = int(accepted[i])
	}
	return out, nil
}

// Invalidate invalidates the live session state.
func (s *Session) Invalidate() {
	if s == nil {
		return
	}
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s.ptr != 0 {
		s.lib.raw.ds4SessionInvalidate(s.ptr)
	}
}

// Rewind rewinds the session to token position pos.
// Rewind calls ds4_session_rewind, keeping the token prefix [0, pos) and
// discarding everything after it. Session.Tokens still reports the retained
// prefix, but since upstream ds4 233eeb8 the checkpoint is only kept valid for
// GLM (5.3 only when pos is its MTP rollback point): on DeepSeek the
// compressor frontier cannot be truncated, so Argmax and Sample return -1,
// Eval fails with "decode requires a synchronized checkpoint", and
// CommonPrefix returns 0 until the retained prefix is synced again. Since
// upstream fc80bd6, a GPU build first tries a cheap restore when pos lies
// inside the most recent DSpark verifier block (ds4_session_rewind_speculative);
// when that succeeds the checkpoint stays valid and no re-sync is needed. Use
// RewindSynced unless you re-sync yourself: it only rebuilds when the fast
// path did not apply. Qwen may defer recurrent-state replay until the next
// eval; use RewindSynced before sampling after a rewind.
func (s *Session) Rewind(pos int) {
	if s == nil {
		return
	}
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s.ptr != 0 {
		s.lib.raw.ds4SessionRewind(s.ptr, int32(pos))
	}
}

// RewindSynced rewinds to pos and then restores a valid checkpoint for the
// retained prefix when the rewind lost it, mirroring upstream's
// agent_worker_rewind / server_generation_rewind. Qwen also syncs after a
// rewind because its retained token checkpoint may still have stale logits;
// libds4 decides whether the recurrent graph needs replay. spans are the image spans
// of the prompt the session was synced with, classified against the retained
// prefix length: a span entirely inside it is kept and passed to the
// multimodal sync, as the header requires for image-bearing sessions; a span
// entirely after it is dropped; a span straddling the cut point is an error,
// since the retained prefix would then contain a partial image. A rewind at
// or past the current position is a no-op. Note that by the time a straddling
// span is detected the session has already been rewound (Rewind is
// unconditional), so on that error the session is left needing a fresh sync.
func (s *Session) RewindSynced(pos int, spans ...VisionSpan) error {
	if s == nil {
		return errors.New("ds4: nil session")
	}
	previousPos := s.Pos()
	s.Rewind(pos)
	retained := s.Tokens()
	if retained == nil {
		return errors.New("ds4: session tokens unavailable after rewind")
	}
	if s.CommonPrefix(retained) == retained.Len() && (pos >= previousPos || !s.engine.IsQwen4()) {
		return nil
	}
	prefix, err := newTokensWithLibrary(s.lib, retained.Slice())
	if err != nil {
		return err
	}
	defer prefix.Free()
	n := prefix.Len()
	var kept []VisionSpan
	for _, sp := range spans {
		end := sp.TokenStart + sp.Embedding.TokenCount()
		switch {
		case end <= n:
			kept = append(kept, sp)
		case sp.TokenStart >= n:
			// Entirely after the retained prefix: dropped.
		default:
			return fmt.Errorf("ds4: rewind position %d splits image span at %d..%d", pos, sp.TokenStart, end)
		}
	}
	return s.SyncMultimodal(prefix, kept)
}

// Pos returns the current session token position.
func (s *Session) Pos() int {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s == nil || s.ptr == 0 {
		return 0
	}
	return int(s.lib.raw.ds4SessionPos(s.ptr))
}

// Power returns ds4_session_power. Sessions share the engine power setting,
// so this returns the engine's current duty-cycle percentage.
func (s *Session) Power() int {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s == nil || s.ptr == 0 {
		return 0
	}
	return int(s.lib.raw.ds4SessionPower(s.ptr))
}

// SetPower calls ds4_session_set_power. powerPercent must be in 1..100.
// This updates the engine-wide setting as well as the session's GPU graph,
// so concurrent sessions sharing the same engine see the new value.
func (s *Session) SetPower(powerPercent int) error {
	unlock, err := s.require()
	if err != nil {
		return err
	}
	defer unlock()
	return ds4Error("ds4_session_set_power", s.lib.raw.ds4SessionSetPower(s.ptr, int32(powerPercent)))
}

// Ctx returns the session context size.
func (s *Session) Ctx() int {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s == nil || s.ptr == 0 {
		return 0
	}
	return int(s.lib.raw.ds4SessionCtx(s.ptr))
}

// PrefillCap returns the session's prefill capacity in tokens
// (ds4_session_prefill_cap), or 0 on libraries without the accessor.
func (s *Session) PrefillCap() int {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s == nil || s.ptr == 0 || s.lib.raw.ds4SessionPrefillCap == nil {
		return 0
	}
	return int(s.lib.raw.ds4SessionPrefillCap(s.ptr))
}

// Tokens returns a borrowed snapshot of ds4_session_tokens.
func (s *Session) Tokens() *Tokens {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s == nil || s.ptr == 0 {
		return nil
	}
	return borrowedTokens(s.lib, s.lib.raw.ds4SessionTokens(s.ptr))
}

// PayloadBytes returns ds4_session_payload_bytes.
func (s *Session) PayloadBytes() uint64 {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s == nil || s.ptr == 0 {
		return 0
	}
	return s.lib.raw.ds4SessionPayloadBytes(s.ptr)
}

// SavePayload writes the DS4-specific session payload to fp.
func (s *Session) SavePayload(fp File) error {
	unlock, err := s.require()
	if err != nil {
		return err
	}
	defer unlock()
	buf, ptr, n := errorBuffer()
	code := s.lib.raw.ds4SessionSavePayload(s.ptr, uintptr(fp), ptr, n)
	return errorFromBuffer("ds4_session_save_payload", code, buf)
}

// SavePayloadFile writes the DS4-specific session payload to path.
func (s *Session) SavePayloadFile(path string) error {
	fp, err := OpenFile(path, "wb")
	if err != nil {
		return err
	}
	defer fp.Close()
	return s.SavePayload(fp)
}

// LoadPayload reads a DS4-specific session payload from fp.
func (s *Session) LoadPayload(fp File, payloadBytes uint64) error {
	unlock, err := s.require()
	if err != nil {
		return err
	}
	defer unlock()
	buf, ptr, n := errorBuffer()
	code := s.lib.raw.ds4SessionLoadPayload(s.ptr, uintptr(fp), payloadBytes, ptr, n)
	return errorFromBuffer("ds4_session_load_payload", code, buf)
}

// LoadPayloadFile reads a DS4-specific session payload from path.
func (s *Session) LoadPayloadFile(path string, payloadBytes uint64) error {
	fp, err := OpenFile(path, "rb")
	if err != nil {
		return err
	}
	defer fp.Close()
	return s.LoadPayload(fp, payloadBytes)
}

// SaveSnapshot serializes a session snapshot to a Go byte slice.
func (s *Session) SaveSnapshot() ([]byte, error) {
	unlock, err := s.require()
	if err != nil {
		return nil, err
	}
	defer unlock()
	buf, ptr, n := errorBuffer()
	var snap cSessionSnapshot
	code := s.lib.raw.ds4SessionSaveSnapshot(s.ptr, &snap, ptr, n)
	if err := errorFromBuffer("ds4_session_save_snapshot", code, buf); err != nil {
		return nil, err
	}
	defer s.lib.raw.ds4SessionSnapshotFree(&snap)
	if snap.Ptr == nil || snap.Len == 0 {
		return nil, nil
	}
	if snap.Len > uint64(maxInt) {
		return nil, fmt.Errorf("ds4_session_save_snapshot returned %d bytes, which exceeds Go's maximum slice length", snap.Len)
	}
	return append([]byte(nil), unsafe.Slice((*byte)(snap.Ptr), int(snap.Len))...), nil
}

// LoadSnapshot restores a session snapshot previously returned by SaveSnapshot.
func (s *Session) LoadSnapshot(data []byte) error {
	unlock, err := s.require()
	if err != nil {
		return err
	}
	defer unlock()
	var ptr unsafe.Pointer
	if len(data) > 0 {
		ptr = unsafe.Pointer(&data[0])
	}
	snap := cSessionSnapshot{Ptr: ptr, Len: uint64(len(data)), Cap: uint64(len(data))}
	buf, errPtr, n := errorBuffer()
	code := s.lib.raw.ds4SessionLoadSnapshot(s.ptr, &snap, errPtr, n)
	runtime.KeepAlive(data)
	return errorFromBuffer("ds4_session_load_snapshot", code, buf)
}

// SetDirectionalSteering dynamically updates the directional steering configurations for this session.
// If the underlying libds4 shared library does not support dynamic steering, this returns an error.
//
// Deprecated: upstream ds4 never exported ds4_session_set_directional_steering,
// so this always returns ErrSteeringNotSupported against upstream builds. Use
// SetDirectionalSteeringFFN, which binds the exported
// ds4_session_set_directional_steering_ffn.
func (s *Session) SetDirectionalSteering(file string, mode SteeringMode, ffn float32, attn float32, threshold float32, scope SteeringScope) error {
	unlock, err := s.require()
	if err != nil {
		return err
	}
	defer unlock()

	if s.lib.raw.ds4SessionSetDirectionalSteering == nil {
		return ErrSteeringNotSupported
	}

	buf, errPtr, n := errorBuffer()
	b, filePtr := cStringPointer(file)
	code := s.lib.raw.ds4SessionSetDirectionalSteering(s.ptr, filePtr, int32(mode), ffn, attn, threshold, int32(scope), errPtr, n)
	runtime.KeepAlive(b)
	return errorFromBuffer("ds4_session_set_directional_steering", code, buf)
}

// DirectionalSteeringFFN calls ds4_session_directional_steering_ffn and
// returns the session's current FFN steering scale. It returns 0 when the
// loaded library predates the symbol.
func (s *Session) DirectionalSteeringFFN() float32 {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s == nil || s.ptr == 0 || s.lib.raw.ds4SessionDirectionalSteeringFFN == nil {
		return 0
	}
	return s.lib.raw.ds4SessionDirectionalSteeringFFN(s.ptr)
}

// SetDirectionalSteeringFFN calls ds4_session_set_directional_steering_ffn,
// changing the FFN steering scale for future evaluation without rebuilding
// the existing KV state. libds4 accepts finite scales in [-100, 100] and
// rejects live changes on distributed or tensor-parallel sessions. It returns
// ErrSteeringNotSupported when the loaded library lacks the symbol.
func (s *Session) SetDirectionalSteeringFFN(scale float32) error {
	unlock, err := s.require()
	if err != nil {
		return err
	}
	defer unlock()
	if s.lib.raw.ds4SessionSetDirectionalSteeringFFN == nil {
		return ErrSteeringNotSupported
	}
	return ds4Error("ds4_session_set_directional_steering_ffn", s.lib.raw.ds4SessionSetDirectionalSteeringFFN(s.ptr, scale))
}

// IsDistributed returns whether the session is operating in distributed mode.
func (s *Session) IsDistributed() bool {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s == nil || s.ptr == 0 || s.lib.raw.ds4SessionIsDistributed == nil {
		return false
	}
	return s.lib.raw.ds4SessionIsDistributed(s.ptr)
}

// DistributedRouteReady returns 1 when the coordinator has a complete worker route,
// 0 when workers are still missing, and -1 for internal errors.
func (s *Session) DistributedRouteReady() (bool, error) {
	unlock, err := s.require()
	if err != nil {
		return false, err
	}
	defer unlock()
	if s.lib.raw.ds4SessionDistributedRouteReady == nil {
		return false, ErrDistributedNotSupported
	}
	buf, ptr, n := errorBuffer()
	code := s.lib.raw.ds4SessionDistributedRouteReady(s.ptr, ptr, n)
	if code < 0 {
		return false, errorFromBuffer("ds4_session_distributed_route_ready", code, buf)
	}
	return code == 1, nil
}

// LayerSliceReset resets the graph and KV cache state of a distributed layer slice.
func (s *Session) LayerSliceReset() error {
	unlock, err := s.require()
	if err != nil {
		return err
	}
	defer unlock()
	if s.lib.raw.ds4SessionLayerSliceReset == nil {
		return ErrDistributedNotSupported
	}
	buf, ptr, n := errorBuffer()
	code := s.lib.raw.ds4SessionLayerSliceReset(s.ptr, ptr, n)
	return errorFromBuffer("ds4_session_layer_slice_reset", code, buf)
}

// EvalLayerSlice runs forward pass computations for a contiguous subset of model layers.
func (s *Session) EvalLayerSlice(
	tokens []int32,
	pos0 uint32,
	layerStart uint32,
	layerEnd uint32,
	inputHC []float32,
	outputHC []float32,
	outputLogits bool,
	logits []float32,
) error {
	unlock, err := s.require()
	if err != nil {
		return err
	}
	defer unlock()
	if s.lib.raw.ds4SessionEvalLayerSlice == nil {
		return ErrDistributedNotSupported
	}

	var tokensPtr *int32
	if len(tokens) > 0 {
		tokensPtr = &tokens[0]
	}
	var inputHCPtr *float32
	if len(inputHC) > 0 {
		inputHCPtr = &inputHC[0]
	}
	var outputHCPtr *float32
	if len(outputHC) > 0 {
		outputHCPtr = &outputHC[0]
	}
	var logitsPtr *float32
	if len(logits) > 0 {
		logitsPtr = &logits[0]
	}

	buf, ptr, n := errorBuffer()
	code := s.lib.raw.ds4SessionEvalLayerSlice(
		s.ptr,
		tokensPtr,
		uint32(len(tokens)),
		pos0,
		layerStart,
		layerEnd,
		inputHCPtr,
		outputHCPtr,
		outputLogits,
		logitsPtr,
		ptr,
		n,
	)
	runtime.KeepAlive(tokens)
	runtime.KeepAlive(inputHC)
	runtime.KeepAlive(outputHC)
	runtime.KeepAlive(logits)
	return errorFromBuffer("ds4_session_eval_layer_slice", code, buf)
}

// EvalOutputHeadFromHC computes vocabulary logits from final hidden activations.
func (s *Session) EvalOutputHeadFromHC(hiddenHC []float32, nTokens uint32, logits []float32) error {
	unlock, err := s.require()
	if err != nil {
		return err
	}
	defer unlock()
	if s.lib.raw.ds4SessionEvalOutputHeadFromHC == nil {
		return ErrDistributedNotSupported
	}

	var hiddenHCPtr *float32
	if len(hiddenHC) > 0 {
		hiddenHCPtr = &hiddenHC[0]
	}
	var logitsPtr *float32
	if len(logits) > 0 {
		logitsPtr = &logits[0]
	}

	buf, ptr, n := errorBuffer()
	code := s.lib.raw.ds4SessionEvalOutputHeadFromHC(s.ptr, hiddenHCPtr, nTokens, logitsPtr, ptr, n)
	runtime.KeepAlive(hiddenHC)
	runtime.KeepAlive(logits)
	return errorFromBuffer("ds4_session_eval_output_head_from_hc", code, buf)
}

// LayerPayloadBytes returns the serialization size of a layer slice KV cache payload.
func (s *Session) LayerPayloadBytes(layerStart uint32, layerEnd uint32) uint64 {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s == nil || s.ptr == 0 || s.lib.raw.ds4SessionLayerPayloadBytes == nil {
		return 0
	}
	return s.lib.raw.ds4SessionLayerPayloadBytes(s.ptr, layerStart, layerEnd)
}

// SaveLayerPayload writes a layer slice KV cache payload to fp.
func (s *Session) SaveLayerPayload(fp uintptr, layerStart uint32, layerEnd uint32) error {
	unlock, err := s.require()
	if err != nil {
		return err
	}
	defer unlock()
	if s.lib.raw.ds4SessionSaveLayerPayload == nil {
		return ErrDistributedNotSupported
	}
	buf, ptr, n := errorBuffer()
	code := s.lib.raw.ds4SessionSaveLayerPayload(s.ptr, fp, layerStart, layerEnd, ptr, n)
	return errorFromBuffer("ds4_session_save_layer_payload", code, buf)
}

// LoadLayerPayload reads a layer slice KV cache payload from fp.
func (s *Session) LoadLayerPayload(fp uintptr, payloadBytes uint64, tokens []int32, layerStart uint32, layerEnd uint32) error {
	unlock, err := s.require()
	if err != nil {
		return err
	}
	defer unlock()
	if s.lib.raw.ds4SessionLoadLayerPayload == nil {
		return ErrDistributedNotSupported
	}

	var tokensPtr *int32
	if len(tokens) > 0 {
		tokensPtr = &tokens[0]
	}

	buf, ptr, n := errorBuffer()
	code := s.lib.raw.ds4SessionLoadLayerPayload(s.ptr, fp, payloadBytes, tokensPtr, uint32(len(tokens)), layerStart, layerEnd, ptr, n)
	runtime.KeepAlive(tokens)
	return errorFromBuffer("ds4_session_load_layer_payload", code, buf)
}

// SpeculativeOptions carries the sampling parameters for [Session.EvalSpeculative].
// They mirror [Session.Sample]: a non-positive Temperature makes the verifier
// greedy, in which case [Session.EvalSpeculativeArgmax] is the cheaper call.
type SpeculativeOptions struct {
	Temperature float32
	TopK        int
	TopP        float32
	MinP        float32
	// RNG seeds and advances ds4's sampler. Passing nil uses a zero seed,
	// which is valid and deterministic.
	RNG *uint64
}

// EvalSpeculative evaluates an already-sampled token and speculatively extends
// it under the given sampling parameters (ds4_session_eval_speculative), the
// positive-temperature counterpart to [Session.EvalSpeculativeArgmax]. It
// returns the accepted tokens, beginning with firstToken.
//
// Returns ErrSpeculativeSamplingNotSupported on libds4 builds that predate the
// entry point; callers can check [Library.SupportsSampledSpeculative] first.
func (s *Session) EvalSpeculative(firstToken, maxTokens, eosToken int, opts SpeculativeOptions) ([]int, error) {
	unlock, err := s.require()
	if err != nil {
		return nil, err
	}
	defer unlock()
	if maxTokens <= 0 {
		return nil, nil
	}
	if s.lib.raw.ds4SessionEvalSpeculative == nil {
		return nil, ErrSpeculativeSamplingNotSupported
	}
	rng := opts.RNG
	if rng == nil {
		var zero uint64
		rng = &zero
	}
	accepted := make([]int32, maxTokens)
	buf, ptr, n := errorBuffer()
	code := s.lib.raw.ds4SessionEvalSpeculative(s.ptr, int32(firstToken), int32(maxTokens),
		int32(eosToken), opts.Temperature, int32(opts.TopK), opts.TopP, opts.MinP, rng,
		unsafe.Pointer(&accepted[0]), int32(len(accepted)), ptr, n)
	if code < 0 {
		return nil, errorFromBuffer("ds4_session_eval_speculative", code, buf)
	}
	count := int(code)
	if count > len(accepted) {
		count = len(accepted)
	}
	out := make([]int, count)
	for i := range out {
		out[i] = int(accepted[i])
	}
	return out, nil
}

// BeginSampling resets output-token tracking for a new completion on libraries
// that support presence penalties.
func (s *Session) BeginSampling(presencePenalty float32) {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s != nil && s.ptr != 0 && s.lib.raw.ds4SessionBeginSampling != nil {
		s.lib.raw.ds4SessionBeginSampling(s.ptr, presencePenalty)
	}
}

// NoteOutput records an emitted token for presence penalties on libraries
// that support output-token tracking.
func (s *Session) NoteOutput(token int) {
	libCallMu.Lock()
	defer libCallMu.Unlock()
	if s != nil && s.ptr != 0 && s.lib.raw.ds4SessionNoteOutput != nil {
		s.lib.raw.ds4SessionNoteOutput(s.ptr, int32(token))
	}
}
