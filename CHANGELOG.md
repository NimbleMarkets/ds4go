# `ds4go` CHANGELOG

NOTE: This currently needs a patched `ds4` to make a shared library and route logging and aborts; we also embed the `.metal` files.   See https://github.com/NimbleMarkets/ds4/tree/nm-shared

## v0.14.0 (2026-12-20)

Compatible with libds4 **v0.12.20261220** (nm-shared `4c49390`, upstream
`dd23541`). The five new functions are optional. Older libraries still load
with unchanged struct layouts.

* Add four Mistral 5 Nano and three Flash checkpoints with embedded vision
  and MTP. Support native chat, reasoning, tool calls, and server aliases.
  Mistral 5 requires libds4 v0.12.
* Match the Mistral 5 sampling defaults in the mock. libds4 v0.12 uses
  min-p 0.05 for Nano and Flash and keeps 0.005 for Mini. It also rejects
  non-finite vision embeddings and stops generation if no logits are finite.
* Add `v41-q2-1214` and `v41-mxfp4-1214` for the December 14 DeepSeek V4.1
  Flash calibrated Q2 and nine-shard MXFP4 checkpoints. Existing 1017 and
  0912 installs and retained shards remain recognized.
* Pair V4.1 Flash Q2 and MXFP4 with `v41-vision-1214` or `v41-vision-1017`
  by checkpoint. Keep `v41-vision` for 0912 Q2 and Q4. libds4 v0.12 rejects
  mismatched encoders. For an existing 1214 install, run
  `ds4go model download v41-vision-1214` to enable vision.

## v0.13.0 (2026-12-13)

Compatible with libds4 **v0.11.20261210**. Upgrade ds4go when upgrading
libds4 from v0.10 to v0.11. The native engine options struct kept its size,
but the new `ngrams_in_ram` field shifted the SSD streaming and inspect flags.
Updated ds4go selects the correct flag layout for either library version.

* Add `qwen4-35b-q4k` and `qwen4-35b-bf16` to the model library. Both
  include vision and MTP. Existing text-only downloads can be upgraded by
  fetching the missing encoder bytes. Use `--ngrams-in-ram` to preload the
  n-gram table with libds4 v0.11.
* Match Qwen4-35B chat formatting, tool-call replay, and model-specific
  sampling defaults. The server exposes chat and reasoner aliases and
  accepts an explicit `presence_penalty`, including zero.
* Match libds4 v0.11 in the DeepSeek V4.1 mock. The OpenAI `low` and
  `minimal` reasoning efforts render the same instruction as numeric level 50.

## v0.12.0 (2026-11-08)

Matches libds4 **v0.10.20261108** (nm-shared 495e39a). Older libraries keep
working.

* Add `ds4go serve`, sharing its implementation with the OpenAI-compatible
  example. Support chat, raw Completions, Responses, and Anthropic Messages
  endpoints with JSON and SSE, token usage, stop reasons, and tool/reasoning replay.
* Honor per-request sampling parameters, explicit seed zero, stop strings, and
  greedy ignore-EOS. Preserve schema-aware GLM/Qwen tool argument conversion and
  bounded exact DeepSeek tool replay across requests.
* Add `Engine.EvalBatch` / `DecodeItem`, with an optional native binding and
  sequential fallback for older libraries. The ABI check now covers 81 fields
  across six structures. `--batched-session N` bounds resident sessions, batches
  ready decoders, and chunks text prefill; failed/cancelled sessions are discarded.
* Add opt-in text-prefix disk KV checkpoints with bounded LRU eviction, atomic
  publication, payload checksums, and model/runtime isolation. Restore exact token
  prefixes across server restarts; skip image requests. Continued-generation
  checkpoints and cross-quantization reuse remain unsupported. Reject ineffective
  cache flags and unsupported trace options before loading the engine.
* Honor cancellation during the final buffered streaming output and discard the
  affected session. Add an opt-in real-model cache/concurrency/tool-replay test.
* Add model discovery to `ds4go serve` and the OpenAI-compatible example: `/v1/models` and
  `/v1/models/{id}` report loaded-engine modalities and limits with upstream
  compatibility aliases. Advertise only implemented request parameters.
* Honor chat/no-think model aliases, round-trip assistant `reasoning_content`,
  and raise the HTTP image limit to upstream's 256 images per request.
* Document server setup, supported request controls, replay, and remaining parity
  gaps. Trace files, stateful/background Responses, hosted tools,
  forced tool choices, and batched speculation are not implemented.
* Upstream sync at nm-shared `495e39a` (libds4 v0.10.20261108). The public
  header is unchanged from `262d8ab`; the expanded binding checks all 81
  mirrored fields, including the two newly bound batch-decode fields.
  Updated libds4 supplies Qwen Metal SSD expert streaming and predictor/checkpoint
  improvements, V4.1 performance and DSpark improvements, and image-decoding fixes.
* Re-sync Qwen after rewind before sampling: a retained token checkpoint can
  still have stale logits until libds4 replays the recurrent state.
* Treat whitespace-only assistant reasoning as absent during DeepSeek and GLM
  history replay, preserving prompt prefixes. Meaningful reasoning is unchanged.
* Document Qwen streaming and predictor-prefill controls; clarify target-only
  DeepSeek strict mode and exact sampling for DSpark, GLM and Qwen.
* Release checks now build both Go modules without CGO, vet and race-test both,
  and check the ABI against the immutable revision in `.github/ds4-revision`.
  GoReleaser tidies both modules before building.

## v0.11.0 (2026-10-29)

Matches libds4 **v0.10.20261029** (nm-shared 262d8ab). Older libraries keep
working.

* Add `v41-mxfp4-1017` for DeepSeek V4.1 Flash 1017 MXFP4 experts.
  The pure-Go downloader verifies nine standard GGUF shards and merges them
  with 16 KiB alignment, preserving metadata and checking the final checksum.
  Downloads and interrupted merges resume; shards are retained (about 935 GiB
  peak disk space). Existing raw split-file downloads keep their byte-join path.
* Upstream sync at nm-shared `262d8ab`: no header or ABI changes; CUDA SSD
  prefill improvements are supplied by the updated library.

## v0.10.0 (2026-10-20)

Matches libds4 **v0.10.20261020** (nm-shared ac82f40). Older libraries keep
working.

* DeepSeek V4.1 Flash can use DSpark speculative decoding: pass its own
  V4.1 support GGUF with `--mtp FILE --dspark` (or `MTPPath` in Go). ds4go
  previously dropped every `--mtp` for V4.1.
* V4.1 Q2 catalog aliases now carry their checkpoint date. **`v41-q2` is
  renamed to `v41-q2-0912`**, and the refreshed 1017 checkpoint is
  `v41-q2-1017`. Installed files are still recognized by name; scripts and a
  saved `defaultModel` that say `v41-q2` must switch.
* ROCm runs V4.1 text inference with SSD streaming.

<details>
<summary>Details</summary>

* **Upstream sync (nm-shared ac82f40)**: `scripts/check-ds4-sync.sh` reports
  all 79 mirrored struct fields in sync; the only header change is a
  `DS4_TEST_HOOKS` verify helper that ds4go does not bind.

* **DeepSeek V4.1 DSpark**: upstream now runs V4.1 speculative decoding from
  a separate V4.1 support GGUF (`--dspark --mtp FILE`) on Metal, CUDA and
  ROCm (single host; network TP on Metal and CUDA). ds4go no longer strips
  `--mtp` / `MTPPath` for V4.1 catalog models: the CLI flag sets keep an
  explicit path and drop only the installed V4 Flash drafter that `--mtp`
  defaults to, and root `ApplyMTPDefaults` / `NewEngine` keep an explicit
  path and never fill in the default, since libds4 rejects the V4 drafter for
  V4.1 ("support model and target checkpoint families differ"). There is no
  published download for the V4.1 drafter (upstream converts it with
  `gguf-tools/deepseek41_dspark.py`), so no catalog entry pins it.

* **V4.1 Q2 1017 checkpoint**: new catalog entry `v41-q2-1017` for upstream's
  refreshed default `DeepSeek-V4.1-Flash-1017-IQ2_XXS-Q2_K-imatrix.gguf`
  (same 340.6 GiB, new hash). The original `DeepSeek-V4.1-Flash-Q2.gguf` is
  `v41-q2-0912`, renamed from `v41-q2`. V4 Flash aliases keep their existing
  names.

* **ROCm runs V4.1 text** with SSD streaming; catalog `RecommendedRAM` and
  README text updated.

* **Tests**: the `internal/models` download tests no longer depend on the
  machine's real free space. The free-space check sizes a download from the
  catalog when the mock server sends no `X-Linked-Size`, so on a CI runner
  with a small `/tmp` two of them failed with "not enough free space"; a
  package `TestMain` now stubs the check, and the one test of the real
  syscall walk-up restores it.

* **Upstream sync (nm-shared 597874f, libds4 v0.9.20261005 + 10)**:
  `scripts/check-ds4-sync.sh` reports all 79 mirrored struct fields in sync. The
  new header entries are TP-worker and test internals that ds4go does not bind,
  plus the stderr/abort hooks already bound. `Session.Rewind` now benefits from
  upstream's DSpark boundary fast restore automatically: `RewindSynced` only
  rebuilds when the checkpoint was actually lost. Godoc updated; no code change.

</details>

## v0.9.0 (2026-10-05)

Matches libds4 **v0.9.20261005**. Older libraries keep working.

* ROCm: the release asset now supports `gfx1151`, `gfx1100`, `gfx1101`,
  `gfx1102`, `gfx1200`, `gfx1201` and `gfx942` (MI300). RDNA3 and RDNA4 are
  experimental.
* ds4go refuses to load a ROCm library that has no code for the host GPU, with
  an error naming both. Before, it failed at the first kernel launch. Set
  `DS4_SKIP_GPU_ARCH_CHECK=1` to skip the check.
* ROCm is now its own backend: use `ds4.BackendROCm`. `BackendCUDA` on a ROCm
  library still works in this release with a deprecation warning, and will be
  rejected in a future one.
* The example server accepts numeric `reasoning_effort` strings such as `"50"`.
* Dependencies updated.

<details>
<summary>Details</summary>

* **Upstream sync (libds4 v0.9.20261005)**: `scripts/check-ds4-sync.sh` reports
  all 79 mirrored struct fields in sync. Upstream's GLM tool-call replay
  (inline `<tool_call>` block, no surrounding newlines), the `--inspect`
  run-lock skip, and the Qwen streaming fixes were already mirrored or do not
  apply to the library.

* **`ds4api.BackendROCm` (Go value 3)** is translated to the C CUDA value in
  engine options and context-memory estimates. The raw bindings now take
  `int32`, so an untranslated `Backend` no longer compiles. `Backend.String()`
  returns fixed names, and `BackendName(BackendROCm)` is `"rocm"` without a
  library.

* **`Library.GPUFlavor()`** reports `rocm`, `cuda` or unknown from
  `ds4_backend_name(DS4_BACKEND_CUDA)`, cached at load.
  **`Library.CheckBackend`** returns a `*BackendMismatchError` naming the
  library path and the build to load. Root **`ds4.CheckBackend`** also runs the
  GPU arch check for ROCm.

* **Detection:** `DetectDefaultBackend` returns `BackendROCm` for `rocm` install
  metadata and for `/dev/kfd` or `/opt/rocm` hosts, and defers to the loaded
  default library's flavor. New `DetectLibraryBackend(lib)` does the same for a
  given library. The CLI loads the library first and uses its flavor when no
  backend flag is given.

* **Mock:** `MockControls.SetGPUFlavor`, `SetPath` and `LastEstimateBackend`.

* **New `internal/rocmarch` package** (pure Go, no cgo). It reads the
  `ds4_rocm_offload_archs` symbol libds4 now exports from the ELF file, falling
  back to the HIP offload-bundle IDs in `.hip_fatbin`. It detects host GPUs from
  `HSA_OVERRIDE_GFX_VERSION`, `rocminfo`, or the KFD sysfs topology, and it
  understands LLVM generic targets such as `gfx9-4-generic` and `gfx11-generic`.

* **`ds4.Load` checks the GPU architecture first.** It also exports
  `CheckGPUArch` and `GPUArchError`. CUDA, Metal, and CPU libraries are not
  affected. The check passes whenever either list is unknown.

* **`ds4go-install.json` has a new `rocm_archs` field.** The installer and
  `install --pin` write it, and the loader uses it when the library file does
  not record its own list.

* **Docs**: INSTALL.md has a new "AMD GPUs (ROCm)" section. It covers the
  supported architectures, building with `ROCM_ARCHS`, the ROCm runtime
  sonames, and an `ld.so.conf.d` entry for `/opt/rocm/core-*/lib`.

* **`reasoning_effort` think levels**: the example server falls back to
  `ds4.ParseThinkLevel` when the effort is not a named level, as ds4-server's
  `parse_reasoning_effort_value` does. Out-of-range, signed, and non-numeric
  strings are still rejected.

</details>

## v0.8.0 (2026-09-23)

Qwen3.8 Flash Next and low or medium reasoning modes require libds4
**v0.7.20260918** or newer. Other models keep their existing library requirements.

This release adds Qwen3.8 Flash Next models and tool calls. Low and medium
reasoning modes give applications more control over model output.

This release adds a `scratchtool` scratchpad for agents to store small text values for each session.

Applications can list models and read model information without loading the inference library.

The command-line programs use one set of engine options. Invalid values
produce consistent error messages. Both Go packages use the same default
library.

Applications that import only `ds4api` must now provide their own model-lock
policy. The root `ds4` package installs the existing policy automatically.

Qwen conversations keep recorded reasoning between turns. GLM conversations
include reasoning and tool calls when they reuse earlier messages. The Qwen
parser keeps invalid JSON values as strings so tools can read their arguments.

Logging now writes text correctly on macOS arm64. A log capture restores its
original library if the default library changes. Automatic session cleanup
keeps the engine available until the session is released.

The library search no longer checks `.ds4/lib` in the current directory when
no home directory or explicit data directory is set. Web page extraction
checks the final address before it returns content. It refuses content from
private addresses unless the configuration permits that access.

<details>
<summary>Details</summary>

* **Run-lock policy moved to the root layer**: `ds4api` no longer imports
  `internal/models` or writes `<model>.run.lock` files; it exposes a policy
  hook (`ds4api.SetEngineOpenGuard`) that the root package installs on
  import, preserving the single-runner behavior for every ds4go binary while
  keeping the binding layer strict. Applications that import only `ds4api`
  must install their own guard if they need model run locks.

* **Open-guard hardening**: `ds4api.SetEngineOpenGuard` returns the
  previously installed guard so a caller layering policy chains to it instead
  of silently replacing the run-lock, and a guard returning both a release
  and an error has the release called immediately — the open never happens,
  so nothing else would free what the guard acquired.

* **One default-library authority**: `ds4api` owns the single mutable default
  library; the root package no longer keeps its own copy, so
  `ds4.SetDefaultLibrary` and `ds4api.SetDefaultLibrary` can no longer
  diverge, and root callback installers see a default set through either. New
  `ds4api.CurrentDefaultLibrary()` peeks without lazy-loading.

* **cliopts refactor**: the engine and runtime flags shared by the `ds4` CLI
  and `ds4-server` surfaces now live on one embedded `EngineFlags` struct with
  a single registration and resolver, and `EngineOptions()` returns an error
  for invalid values instead of exiting the process from inside configuration
  code; the command boundary still reports them upstream-style — `ds4: ...` /
  `ds4-server: ...` on stderr with exit status 2 (`cliopts.ReportUsage`). The
  flag surface (names, shorthands, defaults, per-program help text) is
  unchanged.

* Engine-open errors carry the lock-holder details line once:
  `EnrichEngineOpenError` is now idempotent, so the CLI no longer repeats
  `Lock holder details: ...` when the root `NewEngine` already enriched the
  error.

* **New `scratchtool` package**: a session-scoped key/value scratchpad tool
  (`scratch_list/get/set/append/delete`) giving the model small, durable
  working memory under `$DS4_DIR/scratch/<session>/`, with per-key atomic
  writes, size limits, and an optional read-only registration.

* **Qwen chat fixes**: assistant history uses ChatML and preserves recorded
  reasoning across turns; null `chat_template_kwargs.reasoning_effort` keeps
  the existing effort. README and catalog instructions use `--mtp-timing` to
  enable embedded speculation with counters (`EngineOptions.GLMMTP` in Go).

* `ModelInfo.Qwen` marks Qwen3.8 Flash Next entries so selectors and serving layers can apply its family rules without loading an engine.

* **Fixes**: GLM assistant history replays `<think>{reasoning}</think>` when
  thinking is on and renders the `<tool_call>` block inline with trimmed
  content, byte-for-byte with ds4-server (upstream fff391e), so a tool loop
  no longer re-prefills every round; the Qwen parser treats a bracketed
  value that is not valid JSON as a string instead of emitting unparseable
  arguments; `ds4api.LogString` passes the message as the format string
  (purego cannot pass C variadics, so it printed `(null)` on macOS arm64);
  a leaked `Session` keeps its `Engine` reachable until the session cleanup
  has run, and `SetLogits`/`CopyLogits` report a closed engine instead of
  dereferencing it; `StderrCapture.Close` restores the library it originally
  redirected, even after the default library is cleared or replaced; the
  libds4 search skips the working-directory-relative `.ds4/lib` fallback when
  neither `DS4_DIR` nor a home directory is set; `visit_page` re-checks the
  destination policy in the same evaluation as extraction, so a page that
  moves itself to a private address after landing is refused.

* **Public model selection API**: `ListModels()` returns curated entries with paths,
  installed/default/partial state, display metadata, model capabilities, and
  companion aliases. `ModelInfo.Family` groups quantization variants of the same
  checkpoint. `ModelInfo.IsChatModel()` filters companion files and
  distributed pieces out of standalone chat selectors. `ResolveModelInfo` returns
  the same enriched metadata, and `ResolveModelPath` resolves installed aliases
  without downloading or loading the inference library.

* **Qwen3.8 Flash Next (upstream ds4 8db1d1d)**: catalog entries `qwen38-q2` (137.1 GiB, 41.7 GiB resident; 64 GB Macs with `--ctx 8192 --prefill-chunk 1024`), `qwen38-q4k` (165.1 GiB, 69.7 GiB resident; 128 GB), and `qwen38-vision` (ggml-org's mmproj, auto-added), with a `Qwen` catalog flag; the encoder repo keeps its published mixed-case spelling because the metadata probe reads the linked-size headers from the first response and a case redirect carries none. `ds4api` binds `ds4_engine_is_qwen4` and `ds4_qwen4_reasoning_effort_text` as an optional group (`Library.SupportsQwen4`); the mock gains `SetQwen4` and the upstream instruction strings. `ThinkLow` and `ThinkMedium` are upstream's `DS4_THINK_LOW` / `DS4_THINK_MEDIUM`: enabled like High, rendered by GLM as its High line, by V4.1 as no effort line, and by Qwen as the low instruction or nothing for medium. `BuildChatPrompt` skips the think prefix on Qwen engines and prepends `Qwen4ReasoningEffortText` to the system turn, matching `agent_worker_build_system_tokens`. Root `NewEngine` / `ApplyMTPDefaults` and both CLI flag sets suppress an external MTP path for Qwen. The example server's `reasoning_effort` no longer collapses `low`, `minimal`, and `medium` to High, and `chat_template_kwargs` is honoured: `enable_thinking: false` forces ThinkNone and an effort inside it overrides the top-level field. V4.1 catalog and README text now say Metal, or CUDA for text.

* **Small optional bindings**: `Engine.IsGLM53`, `Session.ArgmaxIgnoringEOS`, `Session.EvalSpeculativeArgmaxIgnoringEOS`, `Session.SetLogits`, `Session.GPUWarmup`, `Session.ReportProgress`, `Library.SampleLogits`, and `Library.DumpChatTokenization` bind the matching `ds4_*` entry points, each guarded so an older library degrades to the documented fallback (false, -1, or an error naming the symbol). The mock models them: installed logits are read back by `CopyLogits`, the ignoring-EOS argmax skips EOS, stop tokens, and thinking controls when thinking is off, `ReportProgress` reaches the registered callback. `TestRealLibrarySmallBindings` checks them against a real library.

* **Qwen tool-call dialect**: `dsml.SyntaxQwen` ports upstream's `agent_qwen_tool_parse` and ds4-server's `append_qwen_tool_calls_text`: `<tool_call><function=NAME><parameter=KEY>` blocks with values on their own lines (one framing newline stripped each side), a value that reads as a JSON object, array, boolean, null, or number typed as JSON and everything else a string with only the escaped `</parameter>` decoded, adjacent calls repeated, no wrapper block and so nothing to repair or replay exactly, a structural `</think>` inside a parameter body treated as data, the verbatim tools prompt and syntax reminder, and the "invalid Qwen tool call" error form. The streaming decoder gains the matching states (greedy sampling over the structure, values held whole). `ToolSyntax` returns it for Qwen engines; tool results go back under the "tool" role for libds4's `<tool_response>` wrapper, each its own turn; assistant calls render after the content with a blank line between; and the registry coerces argument types from the tool schema in both directions, so a schema-declared string stays a string when its value looks numeric. Still not done: batched speculative eval and the example server's Qwen model aliases.

* **Release builds**: `-trimpath` removes local source and module-cache paths
  from the published binaries.

</details>

## v0.7.0 (2026-09-13)

Requires libds4 **v0.5.20260910** or newer; DeepSeek V4.1 Flash and think
levels need **v0.6.20260912**, and a DGX Spark (GB10) needs the
**v0.6.20260913** `linux-arm64-gb10-cuda` asset, which `ds4go install` now
selects automatically. Older libraries keep working with the named think
modes.

 * **DeepSeek V4.1 Flash**: catalog entries, think levels, split downloads, and its DSML41 tool-call dialect; `webtool` gains `fetch_image`.
 * **Vision**: images in conversations for DeepSeek Flash Vision-Exp and GLM 5.3 Flash, from the CLI (`--image`, `/read`), from Go (`ChatMessage.Parts`, `BuildChatPromptMultimodal`, `ImageInputPNG`/`JPEG`), in the tool loop (`ToolLoop.Images`, `workspacetool` `view_image`), and over HTTP (inline data URIs in `examples/openai-compatible`).
 * **Model management**: `--model` takes an installed catalog alias; `model download` takes several aliases and adds a vision model's encoder; `model delete --partial` clears stalled downloads.
 * **Upstream flag parity**: DSpark decode, hardware and placement, raw and prefix prompts, logits/perplexity/decode-consistency diagnostics, and server `--chdir` / `--batched-session`.
 * **Upstream sync (libds4 v0.6.20260912)**: DeepSeek V4.1 Flash in the catalog (`v41-q2`, `v41-q4` as a joined two-part download, `v41-vision`) plus `glm53-fp8`; think levels (`--think-level N`, `/think N`, `ThinkLevel`/`ParseThinkLevel`, `reasoning_effort` on the example server); the unified think prefix (`Engine.ChatAppendThinkPrefix`) with a fallback for older libraries; `--mtp-model`.
 * **DSML41**: DeepSeek V4.1's tool-call dialect (`dsml.SyntaxDSML41`, selected automatically for V4.1 engines): spaced tags (`<｜DSML｜ calls>`, `<｜DSML｜ invoke>`, `<｜DSML｜ parameter>`), ds4-server's V4.1 tools prompt and escape rule (a literal escaped close tag is double-escaped), strict per-dialect parsing, streaming, repair, replay validation, and parallel tool results rendered in call order as ds4-server does.
 * **`webtool` fetch_image**: download a PNG/JPEG over http(s) as a visual observation, the web counterpart of `view_image`; signature-checked, capped at 64 MiB, private/loopback/link-local destinations refused on every hop unless `AllowPrivateFetch`. The toolloop example gains `--fetch-image`; all examples resolve catalog aliases for `--model`.
 * **Fixes**: a double free after a failed multi-image append, `/read` history tied to the file path, a zero-entry encoder cache that still cached, `Session.TokenLogprob` failing on every real call, and empty completions from the example server; the example server parses completions under the request's `reasoning_effort` and the engine's tool syntax; prompt replay asks the engine (`Engine.ThinkModeEnabled`) rather than the default library whether reasoning is on; `model delete` and `--partial` remove a split download's parts, resume files, and interrupted join; `NewEngine` / `ApplyMTPDefaults` suppress external MTP for DeepSeek V4.1 as the CLI does.
 * **Security**: `visit_page` now applies `fetch_image`'s destination policy (http(s) only; no loopback, private, or link-local hosts unless `AllowPrivateFetch`), checked again on the page it lands on; `fetch_image` enforces that policy on the address it dials, closing a DNS-rebinding bypass; and the library search never falls back to a bare `libds4.*` name, which dyld and Windows resolve through the working directory.

<details>
<summary>Full changelog</summary>

 * **Vision**: images in conversations for DeepSeek Flash Vision-Exp and GLM 5.3 Flash. `ds4api` binds the vision API; `ChatMessage.Parts` carries ordered text and image parts; `BuildChatPromptMultimodal` returns a `Prompt` with image spans; `Generator.GeneratePrompt` and `ToolLoop.Images` sync it; an `ImageEncoder` caches embeddings by image bytes. CLI: `--vision`, `--image`, and `/read` with PNG/JPEG; catalog entries `vision-q2`, `vision-q2-q4`, `vision-mxfp4`, `vision-encoder`, `vision-dspark-support`, `glm53-vision`, with the encoder paired automatically when installed. `workspacetool` gains `view_image`. A catalog vision model auto-loads its installed encoder at startup (about 1 GiB of extra mapped weights); `--vision ""` is the unset default, not a way to switch that off, so remove or rename the encoder GGUF to run such a model text-only. Vision-Exp checkpoints pin their own DSpark drafter (`vision-dspark-support`): `--mtp` resolves to that drafter or to none, never to the 0731 support model, which libds4 rejects against them.
 * **Vision from Go**: `ImageInputPNG` / `ImageInputJPEG` encode an `image.Image` into an `ImageInput`; `ParseOpenAIContent` decodes an OpenAI-wire `content` field (string, or text and inline data-URI `image_url` parts) into `ContentPart`s, with `MaxHTTPImages` (16) as upstream's per-request cap.
 * **HTTP images**: `examples/openai-compatible` accepts inline PNG/JPEG data URIs in user and tool messages, caps requests at 16 images and a 64 MiB body, and rejects remote URLs and file paths, matching `ds4-server`. Images against a text-only engine answer 400 with the `--vision` hint.
 * **`--model` aliases**: `ds4go prompt --model glm53-q2` resolves an installed catalog alias to its GGUF (also in the example server); an alias that is not installed now hints `ds4go model download <alias>`.
 * **`model download`**: several aliases in one command, fetched in order with the combined size checked against free space first; a vision model's encoder is added automatically when missing (`--no-encoder` opts out); a failure stops the run and reports what was installed.
 * **`ds4go install --variant`**: libds4 v0.6.20260913 publishes two arm64 CUDA builds; the installer detects a GB10 (DGX Spark) and installs `linux-arm64-gb10-cuda` (sm_121a plus MXFP4 kernels), falling back to the generic asset on older releases. `--variant gb10|sbsa` overrides detection; the catalog, install metadata, and `validate` show the variant. The generic arm64 build lacks the fused MoE prefill path on GB10 and libds4 then falls back to one that is wrong above ~128 prompt tokens.
 * **`model status`**: processes with an engine loaded and the models, MTP/DSpark companions, and vision encoders they hold open, mapped to catalog aliases and roles (from open files and run locks, nothing the engine writes); then every catalog model with partial data on disk, with state (downloading / stalled / interrupted, from the download lock and the part file's growth), the downloader's PID, progress, a sampled rate, and an ETA; `--watch` and `--json`. Downloads also resume after transient network errors with backoff, and the retry budget resets on progress.
 * **`model delete --partial`**: removes stalled `.part` downloads, quarantined `.bad-*` files, and stale lock files without touching installed models, per alias or as a sweep with a confirmation listing; in-progress downloads are kept.
 * **Upstream flag parity**: `--dspark`, `--dspark-confidence`, `--dspark-strict`, `--mtp-exact-sampling`; `--power`, `--mtp-timing`, `--cuda-tensor-parallel`, `--ssd-streaming-full-layers` (both flag sets; the last two gain `EngineOptions` fields); `--raw` / `--raw-prompt`, `--prefix-file` (parser ported from `ds4_prompt_prefix.c`, seeds chat too), `--dump-logits`, `--decode-consistency`, `--perplexity-file`, `--imatrix-min-expert-samples`; server `--chdir` and `--batched-session`. Still absent: `--gpu-devices` / `--gpu-vram` (needs the GPU-config engine entry point and a VRAM probe libds4 does not export) and `--mixed-prefill-quantum` (a scheduler knob with nothing to drive in the example server).
 * **Fixes**: a failed multi-image `ChatAppendMultimodalMessage` left Go handles pointing at buffers libds4 had already replaced and freed (double free on cleanup); `/read` kept the image path instead of its bytes, so re-rendered history broke if the file moved; `ImageEncoder.SetLimits(0, ...)` still cached one entry; `Session.TokenLogprob` read `ds4_session_token_logprob`'s success return (1) as an error, so it failed on every real call; the example server rendered prompts in thinking mode but stop-detected as if thinking were off, so every completion came back empty. The example server also parsed every completion as a thinking, DSML-V4 reply, so with `reasoning_effort: "none"` the answer was filed as reasoning and returned empty, and a V4.1 engine's DSML41 tool calls were dropped; it now parses under the request's think mode and `ToolSyntax(engine)`. `BuildChatPrompt` and the tool loop asked the process-wide default library whether a think mode replays reasoning, so an explicitly loaded library with no default silently dropped assistant reasoning from replayed turns; `Library.ThinkModeEnabled` and `Engine.ThinkModeEnabled` bind `ds4_think_mode_enabled` on the library in hand (V4.1 level 0 counts as off) and the prompt builders use the engine's. `model delete` and `model delete --partial` removed only `<model>.part`, so a split download's published parts, their resume files, and an interrupted `.assembling` join survived (and `--partial` failed outright); both now remove every piece under the same download lock, and `delete` still clears the default when the model was it. Root `NewEngine` and `ApplyMTPDefaults` suppressed an external MTP path only for GLM; they now do so for catalog DeepSeek V4.1 models too, including through the active-model hard link, matching the CLI; explicit `ds4api.EngineOptions` are untouched.
 * **DeepSeek V4.1 Flash and think levels (libds4 v0.6.20260912)**: catalog entries `v41-q2` (341 GiB, Metal-only, `--ssd-streaming` on a 128 GB Mac), `v41-q4` (483 GiB, published as two parts the downloader joins and verifies, resuming an interrupted join), `v41-vision` (its encoder, auto-added), and `glm53-fp8` (305 GiB). A `DeepSeek41` catalog flag suppresses `--mtp` the way GLM does. `ds4api` binds `ds4_engine_is_deepseek41`, `ds4_deepseek41_reasoning_effort_text`, `ds4_chat_append_think_prefix`, `ds4_think_mode_level`, and `ds4_think_mode_parse_level` as an optional group; `ThinkLevel(n)`, `ThinkMode.Level()`, and `ParseThinkLevel` encode V4.1 effort as ThinkLevelBase+n; `Engine.ChatAppendThinkPrefix` replaces the GLM-effort/ThinkMax special cases in the prompt builders (falling back to them on older libraries); `ThinkModeEnabled` treats level 0 as off. CLI: `--think-level N`, `/think N` (V4.1 only), `--mtp-model` as another spelling of `--mtp`. Example server: `reasoning_effort` ("max", the OpenAI names, "none") per request. `model delete --partial` also sweeps split parts and interrupted joins.
 * **Security**: `webtool.VisitPage` refused `file://`, `chrome://`, and other non-http(s) URLs and, unless `AllowPrivateFetch`, loopback, private, and link-local destinations, including the page a redirect lands on; a model steered by page content could otherwise read local files or reach internal services through the browser. `fetch_image` resolves the host itself and dials the vetted address, so a DNS answer that changes between the check and the connect no longer bypasses the policy; a custom `HTTPClient` must use an `*http.Transport` unless `AllowPrivateFetch` is set. `DefaultLibraryPath` and `ds4api.Load("")` return "not found" instead of the bare platform library name, and `ds4api.Load` refuses a bare name: dyld and Windows `LoadLibrary` search the working directory for a leaf name, so an uninstalled ds4go run from a directory holding a planted `libds4` would have loaded it with every integrity check skipped.
 * **Chat mode prompt rendering**: `ds4go prompt` chat turns now render through the shared tool-aware prompt builder, so Think Max's prefix and GLM's reasoning-effort line appear in chat mode as upstream's CLI emits them, and assistant turns replay through the rendered-chat tokenizer.

</details>

## v0.6.0 (2026-09-10)

Requires libds4 **v0.5.20260910** or newer (NimbleMarkets/ds4 `nm-shared`, rebased on upstream ds4 6289c51). The engine options struct changed shape upstream, and older libraries misread it; `ds4go install` picks up the current release.

**Highlights**

 * **GLM 5.2 and GLM 5.3 Flash support**: catalog entries, GLM tool-call markup, stop tokens, reasoning effort, and the embedded MTP draft block (`EngineOptions.GLMMTP`) for speculative decoding without an external support model.
 * **`workspacetool` package**: local read/list/search tools for `ToolLoop`, with opt-in write, edit, and shell jobs confined to a workspace root.
 * **Tool-call parity with upstream ds4**: literal tool bodies (no HTML unescaping), structural markers quoted inside arguments no longer split a call, wrapper-only repair, greedy grammar sampling across speculative blocks, and schema-typed GLM arguments.
 * **Sessions**: rewinds now follow upstream's checkpoint semantics via `Session.RewindSynced`, and the generator discards draft tokens past a stop, a cancel, or a resampled boundary.
 * **CLI**: `ds4go --version`, `ds4go model list --installed|--available|--json`, a download progress line that survives terminal resizes and shows a live rate and ETA, and downloads refused when the volume cannot hold them.
 * **Build**: root module is self-contained for `go get`, `task ds4:sync` catches upstream ABI drift, and dependencies are current (purego 0.11).

<details>
<summary>Full changelog</summary>

 * **`ds4go --version`**: release builds report the tag; `go install` builds report the module version, and plain builds the VCS revision.
 * **`ds4go model list` filters and JSON**: `--installed` and `--available` show one group, `--all` (the default) shows both, and `--json` emits one object with `modelsDir`, `libraryDir`, `default` (null when nothing is active), and the filtered `models` array in the same per-model shape as `model info --json`.
 * **Model download progress reads as live**: the speed is a moving average over the last five seconds instead of the average since start, the downloaded figure shows two decimals from GiB upward, and an ETA from the moving rate is appended. On a 90 GiB file at 10 MiB/s the line used to change every 5-10 seconds; it now changes every frame.
 * **fix: download progress survives terminal resizes.** The installer and model-download progress lines padded each frame to the terminal width and redrew with a bare carriage return; shrinking the window reflowed the padded row onto two rows and left the old frame's head orphaned above every later redraw. Both now draw through a shared `internal/termline` renderer that erases rather than pads, parks the cursor at column 0, and keeps frames under the width, re-read per frame.
 * **build**: the root module is self-contained again (it no longer needs the workspace to resolve lipgloss), CI covers the `cmd` module, and dependencies are updated (purego 0.11, x/sys 0.48, bubbletea 2.0.9, lipgloss 2.0.6).
 * **GLM embedded MTP and speculative boundaries**: expose `EngineOptions.GLMMTP` / `GLMMTPTiming` (upstream `--mtp` / `--mtp-timing` on GLM) and gate speculative decoding on `Engine.MTPDraftTokens() > 1` alone, as upstream's clients do, so GLM's built-in draft block can engage without an external MTP model. Bind `ds4_engine_mtp_exact_sampling` as `Engine.MTPExactSampling`. `Generator.Continue` now discards draft tokens evaluated past a stop token or a mid-block cancel, and under exact sampling at positive temperature re-evaluates the boundary token and resamples when `SampleControl` flips (upstream 5b3cc8b, 930ab73).
 * **Session rewind semantics (upstream 233eeb8)**: `Session.Rewind` no longer leaves a usable checkpoint on DeepSeek (`Argmax`/`Sample` return -1, `Eval` fails until the retained prefix is synced). Add `Session.RewindSynced`, which mirrors upstream's rewind-then-resync protocol, and make `Generator` report a missing checkpoint as an error instead of evaluating -1. The mock library models the invalidation.
 * **GLM 5.3 model catalog**: add `glm53-q2` and `glm53-q4` (GLM 5.3 Flash, `antirez/glm-5.3-flash-gguf`) and `glm53-full-q2` (full GLM 5.3, `antirez/glm-5.3-gguf`) with pinned sizes and SHA256s, mirroring upstream `download_model.sh`. They share GLM 5.2's tool syntax, stop tokens, and embedded-MTP policy.
 * **Tool-call parsing parity with upstream ds4 (d108ae4, fc6414c, 759dd7c)**: tool bodies are no longer HTML-unescaped. DSML parameter values, GLM `<arg_key>`/`<arg_value>` bodies, and tool results escape only their own closing delimiter (plus the already-escaped spelling that would collide with it), and decoding reverses exactly that, so `&amp;`, `&lt;`, and friends in file contents or shell commands survive verbatim. `</think>` and `</tool_call>` quoted inside an argument body no longer end thinking or split the call. `dsml.RepairCompletion` now supplies only a missing `</tool_calls>` wrapper; a truncated parameter or invoke is left raw rather than closed into an executable action.
 * **Upstream ABI sync (ds4 6289c51)**: `ds4_engine_options` gained `vision_path` (exposed as `EngineOptions.VisionPath`), and `ds4_engine_collect_imatrix` gained `min_expert_samples` (exposed as `Engine.CollectIMatrixWithMinExpertSamples`; `CollectIMatrix` passes 0). Both changes silently corrupted the call ABI against a current libds4 without them. Bind `ds4_session_directional_steering_ffn` / `ds4_session_set_directional_steering_ffn` as `Session.DirectionalSteeringFFN` / `SetDirectionalSteeringFFN` for live steering changes; the old `SetDirectionalSteering` bound a symbol upstream never exported and is deprecated.
 * Add [`workspacetool` package](./workspacetool/README.md) providing local workspace tools for `ds4go.ToolLoop`: `read`, `more`, `list`, `search`, plus opt-in `write`/`edit` and shell job tools (`bash`, `bash_status`, `bash_stop`). Conservative by default: paths are confined to the workspace root, symlink traversal is rejected, and writes and shell require explicit `AllowWrite`/`AllowShell` opt-in, with an optional `Confirm` callback for application-level approval.
 * **GLM 5.2 support**: bind libds4's GLM model-family, stop-token, and reasoning-effort helpers; select prompting, stop detection, assistant/tool replay, and tool syntax from the loaded engine; and add parsing, rendering, canonicalization, and incremental streaming for GLM's `<tool_call>` markup alongside DeepSeek DSML.
 * **GLM tool-call correctness**: restore JSON scalar and container types from registered tool schemas because GLM `<arg_value>` markup carries values as strings; if trailing prose invalidates a streamed GLM tool-call block, consistently degrade the whole completion to raw content without publishing tool events.
 * **GLM model catalog and MTP policy**: add `glm-iq2xxs`, `glm-q2`, and `glm-q4` catalog entries from `antirez/glm-5.2-gguf`. Curated GLM models suppress an external `MTPPath` because their optional next-token predictor is embedded in the base GGUF; DeepSeek models retain their separate MTP support model.
 * **Engine context and placement hints**: expose `EngineOptions.ContextSize`, `PlacementCtxHint`, `PlacementSessionCountHint`, and `ShareSessionPrefillWorkspace`, and map CLI/server `--ctx` to the engine context size and placement-context hint.
 * **Model download safety**: estimate required temporary and final storage and refuse downloads that cannot fit on the destination volume. Download progress now uses the real terminal width in both installer and model TUI paths.
 * **Upstream ABI synchronization**: add `task ds4:sync` / `scripts/check-ds4-sync.sh` to compile the real upstream header and detect stale Go snapshots of byte-offset-sensitive C structs.
 * **DSML parsing hardening** (ported from `ds4` upstream): a bare `<｜DSML｜invoke>` with no `<｜DSML｜tool_calls>` wrapper is now accepted as an implicit single-call block; stray DSML markers in plain assistant output are reported as malformed so the tool loop asks the model to retry; and `invoke`/`parameter` openers require a tag delimiter, so `<｜DSML｜invokeX` no longer false-matches `invoke`.
 * **Structure-aware greedy sampling**: tool turns now sample DSML grammar greedily (argmax) while keeping the configured sampling for parameter values, improving tool-call reliability. It is a no-op at temperature <= 0, so speculative decoding is unaffected. Exposed as `GenerateOptions.SampleControl` and `StreamDecoder.WantsGreedySampling`.

</details>

## v0.5.1 (2026-06-10)

 * Add `ds4go install catalog` command
 * Add AMD ROCm support
 * Add `ds4` [SSD streaming support](https://github.com/antirez/ds4#pro-on-128gb-macbooks)
 * Add session cancellation with `session.SetCancel`
 * Tool loops now replay assistant reasoning across turns (preserving KV-cache reuse) and recover tool calls the model starts inside an unclosed `<think>` block.

## v0.5.0 (2026-06-05)

 * **BREAKING** We changed how logging works in our `nm-shared` branch of `ds4`, so there is now `SetStderrFd` rather than `SetLogFunc`.
 * Add [`lsp` package](./lsp/README.md) for Language Server Protocol (LSP) support
 * Add [`webtool` package](./webtool/README.md) for searching and querying web pages using Google Chrome.
 * Add `ds4go web search` and `ds4go web visit` CLI tools
 * Add `ds4.DetectDefaultBackend`
 * Add `ds4.CaptureStderr(io.Writer)` helper 

## v0.4.0 (2026-05-27)

 * **Quick install script**: `curl -fsSL https://nimblemarkets.github.io/ds4go/install.sh | sh` lands the CLI in `/usr/local/bin` with checksum verification
 * Added `ds4go install --pin` to use custom `ds4` dynamic libraries.
 * Rearraged CLI with `ds4go validate` and `ds4go status`
 * **libds4 power throttling**: bind `ds4_engine_power`, `ds4_engine_set_power`, `ds4_session_power`, `ds4_session_set_power`, plus the new `EngineOptions.PowerPercent` field, for runtime GPU duty-cycle control (libds4 >= upstream commit 444afce / f398aa3)
 * **libds4 display progress**: bind `ds4_session_set_display_progress` as `Session.SetDisplayProgress` for UI-only fine-grained prefill progress (libds4 >= upstream commit fc1450d); distinct from `SetProgress`, must not be treated as a durable KV checkpoint boundary
 * **libds4 vocab and logits**: bind `ds4_engine_vocab_size` as `Engine.VocabSize` and `ds4_session_copy_logits` as `Session.CopyLogits`, both present in `ds4.h` since earlier releases but not previously bound
 * **libds4 model identity & inspect**: bind `ds4_engine_model_name` / `ds4_engine_model_id` as `Engine.ModelName` / `Engine.ModelID`, and add the `EngineOptions.InspectOnly` field (libds4 upstream commit 04f151d, DeepSeek V4 PRO support). `ds4_context_memory_estimate` now uses the active model shape, so an `Engine.ContextMemoryEstimate` method is provided alongside the package-level function
 * `ds4go prompt --inspect` now prints a `Model: <name> (id=<id>)` line after the libds4 summary, and passes `InspectOnly=true` so the engine open skips full generation-path prep
 * `ds4go-steer` status bar shows the active model name and id; startup also writes a `Loaded model: …` entry to the steer log file
 * **PRO model catalog**: add `pro-imatrix`, `pro`, and `q2-q4-imatrix` entries to the curated installer catalog, SHA256s pinned from Hugging Face `X-Linked-Etag`
 * **fix**: model downloads were returning HTTP 400 from HF's Xet CDN (`cas-bridge.xethub.hf.co`, which serves PRO and now all files in the repo). The CDN rejects open-ended (`Range: bytes=N-` or missing `Range`) GETs on large objects, and refuses any single Range that spans more than roughly 200 GiB. The downloader now always sends a closed Range and chunks fetches at 16 GiB so the 432 GiB PRO file streams successfully; resume from a `.part` file still works at any byte offset
 * **fix**: `cEngineOptions` was missing the `power_percent` field added in libds4 upstream commit 444afce; loading any libds4 built at or after that commit could silently corrupt the `WarmWeights` and `Quality` flags. The struct now matches `ds4.h` exactly
 * **test**: add gated (`-tags ds4_integration`) `TestRealLibraryPowerRoundTrip` that loads a real libds4 and round-trips a `PowerPercent` value — catches `cEngineOptions` ABI drift that mock-based tests cannot detect

## v0.3.0 (2026-05-20)

 * **DSML tool calling**: end-to-end DSML encoder/decoder/dispatch, with an
   incremental `StreamDecoder` for live tool-call streaming and access to
   the final stream tool arguments
 * **Install lifecycle**: `ds4go install` now writes `ds4go-install.json`
   metadata, detects upgrades/replacements, and supports a new `validate`
   subcommand that checks permissions, SHA256, and dynamic `dlopen`
 * **Uninstall command**: `ds4go uninstall` cleanly removes the library,
   `.sha256` sidecar, and metadata; reuses a new shared TUI confirm dialog
 * **Engine logging**: root logging helpers plus a libds4 log callback
   exposed through `ds4api`, with `SetAbortFunc` for fatal-invariant
   callbacks
 * `ds4api` serializes libds4 calls to avoid concurrent-entry hazards
 * CI now runs the full test suite under `-race`

## v0.2.3 (2026-05-17)

 * feat: add Context for cancelation
 * feat: Access to Engine calls are syncronized by mutex, making access thread-safe

## v0.2.0 (2026-05-17)

 * Developer ergonomic, module and package renaming!
 * Securty hardening
 * TUI love
 * GoReleaser-based releases with Homebrew tap (`brew install nimblemarkets/tap/ds4go`)

## v0.1.0 (2026-05-16)

 * Initial release.
