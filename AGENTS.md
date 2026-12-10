# ds4go Agent Notes

`ds4go` is a pure-Go wrapper around the ds4 inference engine. It uses
`github.com/ebitengine/purego` to load a user-supplied `libds4` shared library at
runtime, so normal Go builds must remain zero-CGO and must not require a C
compiler.

## Package Boundaries

- `ds4api/` is the strict binding layer over `ds4.h`: FFI loading, 1:1 symbol
  bindings, thin safe wrappers, callback plumbing, and direct helpers that map
  to the C API.
- The module root package, `ds4`, owns Go-native runtime policy and reusable
  conveniences: default paths, friendly diagnostics, generation helpers,
  prompt/session/tool helpers, model management integration, and CLI-facing
  behavior.
- `dsml/` is pure text processing for ds4's tool-calling markup. It must stay
  independent of FFI and engine state. It covers both grammars ds4 emits,
  selected by `dsml.Syntax`: DeepSeek's DSML (`SyntaxDSML`, the zero value),
  V4.1's spaced DSML (`SyntaxDSML41`), GLM DSA's `<tool_call>` markup
  (`SyntaxGLM`), and Qwen3.8's `<tool_call><function=...>` XML (`SyntaxQwen`).
  This mirrors upstream ds4, which
  drives both through one parser and one streaming renderer via
  `agent_dsml_parser.syntax`; prefer that parity over splitting the package.
  Callers resolve the syntax from the engine with `ds4.ToolSyntax`, mirroring
  `agent_tool_syntax_for_engine`.
  GLM `<arg_value>` elements carry no scalar type information, so `dsml` parses
  their values as JSON strings. Schema-aware conversion to integer, number,
  boolean, array, object, or null belongs in the root `ToolRegistry`, where the
  registered tool schema is available; do not add schema knowledge to `dsml`.
- `cmd/ds4go/` and `cmd/internal/` (CLI/TUI components: `cli`, `tui`) live in the nested `cmd` module.
- `internal/` (core library-internal packages: `install`, `models`, `cliopts`) live in the root module.
- `examples/` and root packages may use the library packages where appropriate.

## Runtime Paths

Shared libraries are not stored in this repository. The supported locations are:

- `DS4_LIB` for an explicit shared-library file.
- `$DS4_DIR/lib`, defaulting to `~/.ds4/lib`, for installed `libds4` builds.
- The executable directory or a `lib/` directory next to the executable.

A bare `libds4.*` name is never handed to the OS loader: on macOS and Windows
that search includes the working directory.

Windows is not a current target. The tree does not build with `GOOS=windows`
(`purego.Dlsym` is unavailable there), CI does not cross-compile it, and the
`*_windows.go` files exist only to keep the build tags honest for a future
port. Do not spend effort on Windows parity unless asked.

The current working directory and repository root are intentionally not searched
to avoid binary planting.

## Development Rules

- Keep public APIs backward compatible unless a task explicitly says otherwise.
- Keep `unsafe` isolated to binding code and document why it is needed.
- Add godoc comments for exported Go APIs.
- Preserve signal safety: do not wire `signal.NotifyContext` around FFI calls.
  Programmatic `context.Context` cancellation is safe only at Go-side control
  points between tokens.
- Prefer focused tests near the package being changed. For cross-package prompt,
  generation, or tool behavior, add root package tests.
- **macOS Code Signing**: macOS on Apple Silicon (arm64) requires all binaries to be signed. Foreign ad-hoc signed libraries (built on remote CI runners) will trigger a kernel `SIGKILL` on load. The validator and installer must verify code signature status and refuse loading invalid or foreign ad-hoc signed libraries, directing users to sign locally via `codesign -s - --force <libPath>`.
- **Stderr Logging Redirection**: Logging is redirected via process-global file descriptors using `SetStderr`, `SetStderrFd`, `DiscardLogs`, and `CaptureStderr`. Do not use or reintroduce callback-based logging (`SetLogFunc`). Redirection is not supported on Windows.
- **Backend Detection**: Use `DetectDefaultBackend(libPath)` to query preferred backends from the `ds4go-install.json` metadata sidecar file or fall back to system capability checks (e.g. checking `/dev/nvidiactl` or `nvidia-smi` on Linux).
- **ROCm GPU architectures**: a HIP library only runs on the GPU archs it was
  compiled for, and a mismatch fails at the first kernel launch, not at load.
  `internal/rocmarch` (pure Go) reads the library's list from the ELF
  (`ds4_rocm_offload_archs` symbol, else `.hip_fatbin` bundle IDs) and the
  host's from `HSA_OVERRIDE_GFX_VERSION`/`rocminfo`/KFD sysfs; root `Load` and
  `install.Validate` refuse a mismatch, and never block when either side is
  unknown. Keep this out of `ds4api`.
- **ROCm backend value**: libds4 has no ROCm enum; ROCm builds serve
  `DS4_BACKEND_CUDA`. `ds4api.BackendROCm` (3) is Go-only and must cross the ABI
  through `Backend.abi()`. The raw bindings take `int32` to force that.
  `Library.CheckBackend` rejects ROCm on a non-ROCm library; `BackendCUDA` on a
  ROCm library only warns during the transition release. Adopt a real enum value
  only if upstream adds one.
- **Model-family MTP Policy**: DeepSeek may use a separate external MTP support
  model. GLM 5.2's optional next-token predictor is embedded in the base GGUF,
  and libds4 rejects an external `mtp_path` for GLM. Root-package and CLI policy
  must suppress `MTPPath` for catalog-recognized `Model.GLM` models, including
  the active-model hard link. Keep `ds4api` a strict binding that passes explicit
  engine options through unchanged.
- Vision: image embeddings are libds4-owned C memory. `ChatAppendMultimodalMessage`
  moves them into spans; a `Prompt` owns its spans and may be freed once synced
  (libds4 keeps only fingerprints). Only user and tool messages carry images;
  image-bearing tool results render under the user role except for Qwen4-35B,
  which uses its native tool role for text and image observations.
- Under DSML, an image-bearing tool observation renders under the user role with
  its text wrapped in `<tool_result>` markers. That wrapping is deliberate and
  differs from upstream ds4, which passes such observations bare under the user
  role: without the markers the model cannot tell an observation from user input
  once the tool role is gone. A future upstream sync must not "fix" it.
  (GLM keeps its own per-result `<|observation|>` element and stays unwrapped.)
- After syncing the upstream ds4 checkout, run `task ds4:sync`
  (`scripts/check-ds4-sync.sh`). `ds4api` mirrors C structs that libds4 reads by
  byte offset, so an upstream field insertion breaks the ABI with no compile or
  load error, and the Go layout test cannot catch it: its expectations are a
  recorded snapshot that goes stale alongside the Go struct. The script
  recompiles the real header and diffs it against those expectations.
- Before committing or handing off substantial code changes, run:

```sh
go test ./... ./cmd/...
go vet ./... ./cmd/...
```

Use `go test ./... ./cmd/... -race` for changes that touch shared state, callbacks,
streaming, sessions, or prompt/tool orchestration.
