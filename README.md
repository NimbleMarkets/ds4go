# ds4go

<p>
    <a href="https://github.com/NimbleMarkets/ds4go/tags"><img src="https://img.shields.io/github/tag/NimbleMarkets/ds4go.svg" alt="Latest Release"></a>
    <a href="https://pkg.go.dev/github.com/NimbleMarkets/ds4go?tab=doc"><img src="https://pkg.go.dev/badge/github.com/NimbleMarkets/ds4go?utm_source=godoc" alt="GoDoc"></a>
    <a href="https://github.com/NimbleMarkets/ds4go/blob/main/CODE_OF_CONDUCT.md"><img src="https://img.shields.io/badge/Contributor%20Covenant-2.1-4baaaa.svg"  alt="Code Of Conduct"></a>
</p>


`ds4go` is a zero-CGO Go wrapper for the [`ds4` inference engine](https://github.com/antirez/ds4). Applications using `ds4go` loads a pre-built `libds4` shared library at runtime with [`github.com/ebitengine/purego`](https://github.com/ebitengine/purego).  The shared library owns hardware acceleration. Use a Metal, CUDA, or CPU build of ds4 that matches your machine and model.

[`ds4`](https://github.com/antirez/ds4) itself is an inference engine focused on
large mixture-of-experts models, including
[*DeepSeek V4 Flash*](https://huggingface.co/deepseek-ai/DeepSeek-V4-Flash),
[*GLM 5.3 Flash*](https://huggingface.co/antirez/glm-5.3-flash-gguf),
[*GLM 5.2*](https://huggingface.co/antirez/glm-5.2-gguf),
[*Mistral 5 Nano*](https://huggingface.co/antirez/mistral-5-nano-gguf),
[*Mistral 5 Flash*](https://huggingface.co/antirez/mistral-5-flash-gguf),
[*Qwen4-35B-A3B*](https://huggingface.co/antirez/qwen4-35b-a3b-gguf), and
[*Qwen3.8 Flash Next*](https://huggingface.co/antirez/qwen3.8-flash-next-gguf).
These models target machines with substantial GPU-accessible memory.

We try to maintain parity with the upstream `ds4` library, wrapping its C API.  We build slightly-opinionated tools to facilitate using `ds4`.

## Motivation

`C` is a wonderful language for low-level, high-performance, portable code; a clean C API can be wrapped and used by other laguages.    `Golang` is a wonderful language for systems and tools development, and generally more friendly for developers, esepecially when creating networked applications.  LLMs are great at programming both.   We take the high-performance `C` engine of `ds4` and allow Golang to directly utilize it, simplifying local LLM application development.

## Install

Install the `ds4go` CLI with the quick-install script, Homebrew, or the Go toolchain:

```sh
# Quick install script (Linux/macOS)
curl -fsSL https://nimblemarkets.github.io/ds4go/install.sh | sh

# Homebrew (macOS/Linux)
brew install --cask nimblemarkets/tap/ds4go

# or with the Go toolchain
go install github.com/NimbleMarkets/ds4go/cmd/ds4go@latest
```

To use ds4go as a library:

```sh
go get github.com/NimbleMarkets/ds4go
```

Once the CLI is installed, fetch a prebuilt native `libds4` from GitHub Releases:

```sh
ds4go install --backend auto
```

The installer downloads from `github.com/NimbleMarkets/ds4` by default. Use
`--repo`, `--version`, `--backend`, or `--url` to select a fork, release, build,
or direct archive. It installs into `$DS4_DIR/lib`, defaulting to `~/.ds4/lib`.
`--backend auto` selects `metal` on macOS arm64, `cuda` or `rocm` on Linux when detected, and `cpu` elsewhere.
On a DGX Spark (GB10) the installer picks the `linux-arm64-gb10-cuda` asset, whose sm_121a kernels
the generic arm64 build lacks; `--variant gb10|sbsa` overrides that detection.
The ROCm asset is a single fat binary for these AMD GPU architectures:

| Architecture | GPUs | Status |
| --- | --- | --- |
| `gfx1151` | Strix Halo | supported |
| `gfx942` | Instinct MI300X / MI300A / MI325X | supported |
| `gfx1100`, `gfx1101`, `gfx1102` | Radeon RX 7000 (RDNA3) | experimental |
| `gfx1200`, `gfx1201` | Radeon RX 9000 (RDNA4) | experimental |

ds4go refuses to load a ROCm library that was not built for the host GPU. For
any other GPU, see [AMD GPUs (ROCm)](INSTALL.md#amd-gpus-rocm) for how to build
and pin your own `libds4`.
Use `ds4go install catalog` to list release assets before choosing a build;
add `--json` for machine-readable output.
If the library is already installed and up-to-date, the installer exits successfully
without re-downloading. If a different version is present, it will prompt to replace it
(or require `--force` in non-interactive environments).

`DS4_DIR` is the ds4 home directory used by ds4go tooling:

```text
$DS4_DIR/lib/      native shared libraries
$DS4_DIR/models/   GGUF model files
```

Manage curated DeepSeek V4 Flash, GLM 5.3, and GLM 5.2 models with:

```sh
ds4go model list                 # --installed, --available, or --json
ds4go model download q2-imatrix
ds4go model set q2-imatrix

# GLM 5.3 Flash fits one 128 GB machine; glm53-q4 and glm53-full-q2 need more
ds4go model download glm53-q2
ds4go model set glm53-q2

# GLM 5.2 catalog aliases include glm-iq2xxs, glm-q2, and glm-q4
ds4go model download glm-iq2xxs
ds4go model set glm-iq2xxs
```

The default model path for commands and examples is
`$DS4_DIR/models/ds4flash.gguf`.

### Model selectors in Go

`ListModels()` exposes the curated catalog with local installation/default state,
paths, descriptions, size/RAM guidance, model-family and vision metadata, and
companion aliases. It reads local metadata without loading libds4 or downloading
anything. Use `Installed && IsChatModel()` for a selector of available standalone
chat models; retain `Path` as each option's value and `Default` for its initial
selection. Encoder and speculative-draft files, and distributed pieces, are
excluded by `IsChatModel()`. Group options by `Family` to collect quantization
variants of the same checkpoint (for example, `q2-imatrix` and `q2-q4-imatrix`
share `deepseek-v4-flash`). Companion entries have an empty `Family`.

```go
catalog, err := ds4.ListModels()
if err != nil {
    return err
}
for _, model := range catalog {
    if model.Installed && model.IsChatModel() {
        fmt.Printf("%s — %s (%s)\n", model.Alias, model.Notes, model.Path)
    }
}
```

`Vision` describes the checkpoint's capability. Look up its `Encoder` alias in
that same catalog and check `Installed` to tell whether its companion is present;
use `ApplyVisionDefaults(&opts)` after assigning the selected `Path` to
`opts.ModelPath`. Hardware/runtime compatibility still depends on the engine.
Keep unavailable entries to offer download choices, using `Partial` and
`PartialBytes` to display unfinished downloads. Custom GGUFs are not catalog
entries, so offer a file picker separately if your app supports them.

For a flag or text field, `ResolveModelPath("vision-q2")` resolves an installed
alias to its GGUF path. Paths, unknown aliases, and uninstalled aliases pass
through unchanged for the app to validate. `ResolveModelInfo(path)` provides the
same metadata for an installed file, including the default hard link. Selecting
an entry in your application does not change ds4go's global default.

### Vision

DeepSeek Flash Vision-Exp, GLM 5.3 Flash, DeepSeek V4.1 Flash, and Qwen3.8
Flash Next accept images in conversations. Qwen4-35B-A3B and Mistral 5 include their vision encoders in every catalog GGUF.
Download a vision model together with its encoder, then attach an image to a
prompt:

```sh
ds4go model download glm53-q2   # also fetches glm53-vision, its encoder
ds4go prompt -m glm53-q2 --image photo.png -p "What is this?"
```

`model status` shows which processes have an engine loaded and the models,
MTP/DSpark companions, and vision encoders they hold open, by catalog alias
and role, then every partial download with its state (downloading, stalled,
interrupted), the downloader's PID, progress, a sampled rate, and an ETA;
`--watch 10s` refreshes and `--json` reports both sections with
seconds-based fields.
`model download` adds a vision model's encoder when it is not installed
(`--no-encoder` skips that), accepts several aliases, and fetches them one
after another, checking the combined size against free space before the
first byte moves.

Mistral 5 Nano (95B, 7B active) and Flash (422B, 24B active) require
libds4 v0.12 or later. Each GGUF includes vision and MTP. On a 64 GB Mac,
start with `ds4go model download mistral5-nano-balanced`. For Flash on a
128 GB machine, use `mistral5-flash-balanced` with `--ssd-streaming` and
an 8192-token context. The server advertises `mistral-5-nano` or
`mistral-5-flash` with `-chat` and `-reasoner` aliases. Tool calls use
`dsml.SyntaxMistral5`. See [all seven downloads](MODELS.md).

libds4 v0.12 defaults to `min-p` 0.05 on Nano
and Flash to reduce unexpected language switches. For the earlier behavior,
pass `--min-p 0.005` or set `"min_p": 0.005` in a server request.

DeepSeek V4.1 Flash (`v41-q2-0912`, `v41-q2-1017`, `v41-q2-1214`, `v41-q4`, `v41-mxfp4-1017`, `v41-mxfp4-1214`) is a separate
model family: Metal upstream, with text inference on CUDA and ROCm; its own
DSpark drafter (a separate V4.1 support GGUF built with upstream's conversion
tools, passed as `--mtp` with `--dspark`; the V4 Flash drafter is rejected,
so `--mtp` has no default for V4.1); and thinking as a numeric reasoning
effort. Q2 and MXFP4 aliases carry their checkpoint date: `v41-q2-1214` and
`v41-mxfp4-1214` are upstream's current `ds41f-q2` and `ds41f-mxfp4`
(`v41-q2-1017`, `v41-mxfp4-1017`, and `v41-q2-0912` remain in the catalog so
existing installs stay recognized).

V4.1 vision on Metal requires an encoder from the same checkpoint. For an
existing 1214 installation, run `ds4go model download v41-vision-1214`.
Use `v41-vision-1017` for 1017 and `v41-vision` for 0912 Q2 or Q4.
ds4go selects the matching installed encoder automatically.

`--think-level 25` (or `/think 25` in chat) sets
1 to 100, 0 disables thinking, `--think` is 75 and `--think-max` 100. Q2 runs
on one 128 GB Mac or DGX Spark with `--ssd-streaming`; Q4 is published in two parts that
`model download` fetches, joins, and verifies (allow 37 GiB extra while
joining). GLM 5.3 Flash FP8 is `glm53-fp8`. V4.1 speaks a spaced DSML
dialect for tool calls; `ToolSyntax` picks it automatically, so tool loops
need no changes.

The V4.1 MXFP4 checkpoint can be installed with
`ds4go model download v41-mxfp4-1214`. Its nine GGUF shards are verified and
merged into a single file with 16 KiB tensor alignment. Downloads and merging
can resume; source shards are retained. Allow about **935 GiB** for shards plus
the merged model. `ds4go model download v41-mxfp4-1214 --dry-run` shows the
sources and disk budget before downloading.

Qwen4-35B-A3B runs on Metal, CUDA, and ROCm with libds4 v0.11. Download
`qwen4-35b-q4k` (61.70 GiB) or `qwen4-35b-bf16` (105.91 GiB). Both include
vision and MTP. The 38.15 GiB BF16 n-gram table stays on disk by default.
Use `--ngrams-in-ram` to preload it. For an older text-only file, repeat the
download on a private, unlinked copy to fetch just the missing encoder bytes.

To enable the embedded predictor in ds4go, run
`ds4go prompt -m qwen4-35b-q4k --mtp-timing -p "Explain how a trie works."`
This also prints acceptance and timing counters. The upstream CLI calls its
enable flag `--mtp`. In ds4go, `--mtp PATH` selects an external support GGUF.
Go callers can enable the embedded predictor quietly with
`EngineOptions.GLMMTP = true`. Qwen4-35B automatically uses exact sampling
when MTP is enabled at positive temperature.

`ds4go serve -m qwen4-35b-q4k` advertises `qwen4-35b-a3b`, its `-chat`
alias for direct answers, and its `-reasoner` alias. Thinking mode defaults
to temperature 1, top-p 0.95 and presence penalty 0. Direct answers use
0.7, 0.8 and 1.5 respectively. Both use top-k 20 and min-p 0. Explicit
sampling options override each default, including zero.

Qwen3.8 Flash Next (`qwen38-q2`, `qwen38-q4k`, encoder `qwen38-vision`) runs
on Metal and CUDA. Each GGUF holds the main weights, the built-in MTP, and a
95 GiB BF16 n-gram table that stays on disk, so keep it on a fast local SSD;
`qwen38-q2` fits a 64 GB Mac started with `--ctx 8192 --prefill-chunk 1024`.
Its reasoning effort is an instruction at the head of the system turn rather
than a think prefix, and `ThinkLow` / `ThinkMedium` (the OpenAI `low`,
`minimal`, and `medium` efforts) map onto it; `BuildChatPrompt` handles that
through `Engine.IsQwen4` and `Engine.Qwen4ReasoningEffortText`. Speculation
is built in: `--mtp-timing` enables it and prints acceptance/timing counters,
as for GLM. In Go, set `EngineOptions.GLMMTP` to enable it without counters.
With the updated libds4, Qwen Q2 and Q4 also support **Metal SSD expert
streaming**, including prefill, decode and MTP. Start with `--ssd-streaming
--ctx 4096 --prefill-chunk 128` and leave the expert-cache budget automatic.
Compare generation with and without `--mtp-timing`: loading predictor experts
can outweigh speculation's savings. This streaming support is specific to
Metal; do not assume it applies to every backend.

`DS4_QWEN4_MTP_PREFILL=auto` (default) prepares predictor history for new
prompt rows when streaming, and skips historical predictor projections with
resident weights. Set it to `on` to prepare history in both modes, or `off`
to skip it in both. Target verification remains enabled. The setting applies
to newly prefilled rows; reused checkpoints retain their existing state.
New Qwen checkpoints store predictor history and the retained hidden row;
version 2 and plain checkpoints can require a one-time token replay when
resumed with MTP enabled.

For positive-temperature speculation, `--mtp-exact-sampling` preserves the
target sampling distribution for DSpark, GLM and Qwen. For DeepSeek,
`--quality` or `--dspark-strict` disables speculative acceptance and uses the
target-only path; neither promises identical output across hardware.

Qwen's XML tool-call
dialect (`<tool_call><function=...><parameter=...>`) is `dsml.SyntaxQwen`;
`ToolSyntax` selects it for a Qwen engine, so tool loops need no changes.

Vision here means image understanding: the encoder turns a PNG or JPEG into
embedding rows that are spliced into the prompt, and the model answers in
text. Nothing generates or edits images.

In chat mode, `/read photo.png` sends an image as the next turn (the bytes are
kept, so the file may change or disappear afterwards); `/read notes.txt` still
reads a text prompt. Vision-Exp is a different DeepSeek checkpoint from Flash
0731 and pins its own DSpark drafter, `vision-dspark-support`. Image prompts
think before answering, so give them a few hundred tokens of budget.

From Go, an image is a content part holding encoded PNG or JPEG bytes (or a
path). `ImageInputPNG` and `ImageInputJPEG` encode an `image.Image` for you.
The prompt is built with the multimodal builder and run through
`GeneratePrompt`, which syncs the image spans; free the `Prompt` afterwards:

```go
images := ds4.NewImageEncoder(engine) // caches embeddings by image bytes
in, err := ds4.ImageInputPNG(img)     // or ds4.ImageInputJPEG(img, 85) for photos
parts := []ds4.ContentPart{
	{Text: "What is this?"},
	{Image: &in},
}
history := []ds4.ChatMessage{
	{Role: "user", Parts: parts},
}
prompt, err := ds4.BuildChatPromptMultimodal(engine, images, "You are a helpful assistant", nil, history, ds4.ThinkHigh)
defer prompt.Free()
_, err = (ds4.Generator{Engine: engine, Session: session}).GeneratePrompt(prompt, ds4.GenerateOptions{
	MaxTokens: 1024, StopOnEOS: true, ThinkMode: ds4.ThinkHigh,
})
```

Only user and tool messages may carry images. A `ToolLoop` handles them the
same way once its `Images` field is set to the encoder; `workspacetool`'s
`view_image` returns an image observation the loop feeds back to the model.

Over HTTP, `ds4go serve` and `examples/openai-compatible` accept images the way upstream
`ds4-server` does: `image_url` parts carrying inline `data:image/png;base64,...`
or `data:image/jpeg;base64,...` URIs in user and tool messages, at most 256
images per request and a 64 MiB body. Remote URLs and file paths are rejected.
`ds4.ParseOpenAIContent` is the reusable parser behind it.

DeepSeek speculative decoding uses a separate MTP support-model GGUF. GLM's
optional next-token predictor is embedded in the base model instead, and
`libds4` rejects an external MTP path for GLM. When a curated GLM model is
selected directly or through the active-model link, ds4go therefore suppresses
`--mtp` / `EngineOptions.MTPPath`; DeepSeek models keep the configured external
MTP model.

Place the shared library in `~/.ds4/lib/`, `$DS4_DIR/lib/`, next to your
executable, or in a `lib/` directory next to your executable. You can also point
at it explicitly. The current working directory and the repository root are not
searched, to avoid loading a planted library:

```sh
export DS4_LIB=/absolute/path/to/libds4.dylib
# or
export DS4_DIR=/opt/ds4
```

Platform defaults are:

| Platform | Library |
| --- | --- |
| macOS | `libds4.dylib` |
| Linux | `libds4.so` |
| Windows | `libds4.dll` (not a current target) |

Windows is not a supported target at present: the loader's optional symbol
lookups use `purego.Dlsym`, which purego does not provide on Windows, so the
tree does not build there, and stderr redirection has no Windows path either.
The `libds4.dll` name and the Windows-specific files are placeholders for a
future port, not a working configuration.

### Side-by-side CUDA and ROCm libraries

CUDA and ROCm are separate `libds4` build flavors. Upstream `ds4.h` has no ROCm
entry: a ROCm build serves `DS4_BACKEND_CUDA` and names it `rocm` through
`ds4_backend_name()`. ds4go hides that from Go callers.

- `ds4.BackendROCm` is its own Go value, distinct from `ds4.BackendCUDA`.
  ds4go translates it to `DS4_BACKEND_CUDA` at the ABI boundary (engine options
  and context-memory estimates). It never sends a value libds4 does not know.
- `lib.GPUFlavor()` reports what a loaded library serves in that slot:
  `ds4.GPUFlavorROCm`, `ds4.GPUFlavorCUDA` (not ROCm; Metal and CPU-only builds
  report this too), or `ds4.GPUFlavorUnknown`. It is read once at load.
- `lib.NewEngine` rejects `BackendROCm` on a library that is not ROCm. The
  `*ds4.BackendMismatchError` it returns names the library path and the build to
  load instead.
- **Transition:** `BackendCUDA` on a ROCm library still works in this release.
  It logs a one-time deprecation warning, and a future release will reject it.
  Code written before `BackendROCm` existed had to pass `BackendCUDA` for ROCm.
- `ds4.Load` also checks that a ROCm library was compiled for the host's AMD GPU
  (see [AMD GPUs (ROCm)](INSTALL.md#amd-gpus-rocm)). `ds4.CheckBackend(lib, b)`
  runs both checks up front, before any model is loaded.
- `Backend.String()` gives a fixed name (`metal`, `cuda`, `rocm`, `cpu`) without
  a library. `ds4.DetectLibraryBackend(lib)` picks `BackendROCm` or
  `BackendCUDA` from what the library actually is. `ds4.DetectDefaultBackend`
  does the same when that library is the loaded default; otherwise it falls back
  to install metadata and host probes (`/dev/kfd`, `/opt/rocm` select ROCm).

Load distinct shared-library files explicitly and create engines from those
`Library` handles:

```go
cudaLib, err := ds4.Load("/opt/ds4/cuda/libds4.so")
if err != nil {
    panic(err)
}
rocmLib, err := ds4.Load("/opt/ds4/rocm/libds4.so") // fails here if built for another AMD GPU
if err != nil {
    panic(err)
}

cudaEngine, err := cudaLib.NewEngine(ds4.EngineOptions{
    ModelPath: "/models/ds4flash.gguf",
    Backend:   ds4.BackendCUDA,
})
if err != nil {
    panic(err)
}
defer cudaEngine.Close()

rocmEngine, err := rocmLib.NewEngine(ds4.EngineOptions{
    ModelPath: "/models/ds4flash.gguf",
    Backend:   ds4.BackendROCm, // a *ds4.BackendMismatchError if rocmLib is not ROCm
})
if err != nil {
    panic(err)
}
defer rocmEngine.Close()
```

Use explicit `Library` handles for side-by-side builds; package-level helpers
such as `ds4.NewEngine` use the singleton default library. Keep engines,
sessions, and token vectors with the library that created them. ds4go currently
serializes calls into libds4 across the process, so multiple engines can be
loaded independently but inference is not run concurrently by the Go binding.

In the CLI, `--rocm` / `--backend rocm` select `BackendROCm` and `--cuda` /
`--backend cuda` select `BackendCUDA`. Without a backend flag, the CLI uses
whichever flavor the loaded library is.

Tests can fake either flavor with `ds4api.NewMockLibraryWithControls()` and
`ctl.SetGPUFlavor(ds4api.GPUFlavorROCm)`.

## Usage

```go
import ds4 "github.com/NimbleMarkets/ds4go"

engine, err := ds4.NewEngine(ds4.EngineOptions{
    ModelPath: "/models/ds4flash.gguf",
    Backend:   ds4.BackendMetal,
})
if err != nil {
    panic(err)
}
defer engine.Close()

session, err := engine.NewSession(32768)
if err != nil {
    panic(err)
}
defer session.Close()

prompt, err := engine.EncodeChatPrompt("", "Explain Redis streams briefly.", ds4.ThinkHigh)
if err != nil {
    panic(err)
}
defer prompt.Free()

_, err = ds4.Generator{Engine: engine, Session: session}.GenerateTokens(prompt, ds4.GenerateOptions{
    MaxTokens: 128,
    StopOnEOS: true,
    OnToken: func(token int) {
        text, _ := engine.TokenText(token)
        fmt.Print(text)
    },
})
```

## CLI

```sh
go run ./cmd/ds4go prompt --model ./ds4flash.gguf -p "Explain Redis streams in one paragraph."
go run ./cmd/ds4go prompt --model ./ds4flash.gguf
```

`cmd/ds4go prompt` and the examples share upstream-style model and runtime
flags, parsed with [`pflag`](https://github.com/spf13/pflag). The HTTP server
implements a subset of upstream serving behavior; see the [server guide](docs/SERVER.md)
for supported requests and remaining limitations. Run each command with `--help`
for its flags.

The Go-specific `--lib` option points at the `libds4` shared library the pure-Go wrapper loads at runtime. When empty, ds4go searches `DS4_LIB`, `$DS4_DIR/lib` (or `~/.ds4/lib`), and executable-local paths; it never hands a bare name to the OS loader, whose search includes the working directory on macOS and Windows.

```text
$ ds4go help cheat
ds4go — command cheat sheet

  ├── completion      Generate the autocompletion script for the specified shell
  │   ├── bash        Generate the autocompletion script for bash
  │   ├── fish        Generate the autocompletion script for fish
  │   ├── powershell  Generate the autocompletion script for powershell
  │   └── zsh         Generate the autocompletion script for zsh
  │
  ├── install  Download a prebuilt libds4 shared library
  │   └── catalog  List available libds4 release assets
  │
  ├── model         Browse, download, and manage curated ds4 models
  │   ├── status    Show loaded engines and in-progress, stalled, or interrupted downloads
  │   ├── delete    Delete a downloaded model from disk
  │   ├── download  Download a curated model from Hugging Face
  │   ├── info      Show details for a curated model
  │   ├── list      List installed and available models
  │   └── set       Set the default chat model
  │
  ├── prompt  Run prompt or interactive chat inference
  │
  ├── status  Find processes holding or using the libds4 shared library
  │
  ├── uninstall  Uninstall the installed libds4 shared library
  │
  ├── validate  Validate the installed libds4 shared library
  │
  └── web         Test browser-backed web tools
      ├── search  Execute Google search and print Markdown links
      └── visit   Visit a web page and print extracted Markdown

Run 'ds4go help <command>' for detailed usage.
```

## Tool Libraries

`ds4go` includes optional tool packages that can be registered on a
`ToolRegistry` for model-driven workflows:

- [`workspacetool`](./workspacetool/README.md) exposes local workspace tools:
  `read`, `more`, `list`, `search`, `view_image` (with a vision encoder),
  opt-in `write` / `edit`, and opt-in shell jobs.
- [`scratchtool`](./scratchtool/README.md) exposes a session-scoped key/value
  scratchpad (`scratch_list/get/set/append/delete`): durable private working
  memory for plans and intermediate notes, persisted under
  `$DS4_DIR/scratch/<session>/`.
- [`webtool`](./webtool/README.md) exposes browser-backed `google_search` and
  `visit_page` tools, and `fetch_image` for pulling a web image into a vision
  model's context.
- [`lsp/lsptool`](./lsp/README.md#tool-loop) adapts a language-server client as
  diagnostics, hover, symbols, and completion tools.

Workspace tools are conservative by default: paths are confined to the
configured root, symlink traversal is rejected, writes require `AllowWrite`, and
shell commands require `AllowShell`.

## Examples

```sh
go run ./examples/simple --model ./ds4flash.gguf
go run ./examples/chat --model ./ds4flash.gguf
go run ./examples/toolloop --mock
go run ./examples/toolloop --mock --scratch   # add the scratchpad tools
go run ./examples/toolloop --model ./ds4flash.gguf --nothink --tokens 512
ds4go serve --model ./ds4flash.gguf --host 127.0.0.1 --port 8000
# Or run the same server from source:
go run ./examples/openai-compatible --model ./ds4flash.gguf --host 127.0.0.1 --port 8000
```

The `toolloop` example registers a Go `add` tool and exercises model-native
tool-call parsing (DeepSeek DSML or GLM `<tool_call>` markup), tool dispatch,
tool-result rendering, and replay. Use `--mock` for a no-model smoke test. The
HTTP implementation is shared by `ds4go serve` and the OpenAI-compatible
example; see the [server guide](docs/SERVER.md). It exposes model discovery and four inference endpoints:

| Endpoint | Request/response protocol |
| --- | --- |
| `GET /v1/models`, `GET /v1/models/{id}` | Loaded-model metadata |
| `POST /v1/chat/completions` | OpenAI chat, including reasoning and function calls |
| `POST /v1/responses` | Responses input/output items and function-call replay |
| `POST /v1/messages` | Anthropic text, thinking, tool-use and tool-result blocks |
| `POST /v1/completions` | Raw text completion |

All inference endpoints accept `stream: true`. Chat and Completions emit
OpenAI data chunks followed by `[DONE]`; Responses and Messages emit their
named SSE lifecycle events. Function-call IDs remain stable through streaming
and replay. Usage and finish/stop reasons accompany the completed response.

```sh
ds4go serve -m qwen38-q2 --ctx 4096 --batched-session 2
```

`--batched-session N` keeps up to N resident sessions and groups ready decode
tokens through `Engine.EvalBatch`. libds4 uses native batching where supported,
with sequential fallback otherwise (including older libraries). Text prefills
yield between 128-token chunks; image prompts use whole multimodal syncs to
preserve image boundaries. Batched mode currently uses ordinary target decode;
single-session mode retains the existing MTP/DSpark generation path. Requests
waiting for a slot can be cancelled, and cancelled/failed sessions are discarded.

```sh
curl -N http://127.0.0.1:8000/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"qwen3.8-flash-next-chat","messages":[{"role":"user","content":"Hello"}],"temperature":0,"max_tokens":64,"stream":true}'
```

Discovery examples:

```sh
curl http://127.0.0.1:8000/v1/models
curl http://127.0.0.1:8000/v1/models/qwen3.8-flash-next
```

Model discovery follows upstream's family aliases and reports the loaded
engine's name, context length, completion-token ceiling, and
`architecture.input_modalities` / `output_modalities`. Image input is advertised
only when the engine has a vision encoder loaded. All aliases describe the
same engine; requesting an alias does not switch models. Qwen and GLM `-chat`,
`-no-think`, and `-nothink` aliases disable thinking unless explicitly enabled
through `chat_template_kwargs.enable_thinking`; `-reasoner` keeps thinking on
unless the request disables it. Assistant `reasoning_content` is returned and
preserved when the client sends it back in conversation history.

The model metadata schema follows upstream, with `owned_by: "ds4go"` and
`supported_parameters` restricted to this server's implemented request fields.
Sampling controls include `temperature`, `top_k`, `top_p`, `min_p`, and `seed`. libds4 v0.11 also supports `presence_penalty`.
An explicit zero is preserved, including seed zero; omitted seeds are randomized.
`stop` strings are withheld across token boundaries. `ignore_eos` requires an
explicit `temperature: 0`. Tool choice supports `auto` and `none`; unsupported
forced choices return an error. Tool arguments use the registered JSON schema
for GLM/Qwen scalar conversion. A bounded, shared replay store preserves exact
DeepSeek tool markup (`--tool-memory-max-ids`, or disable with
`--disable-exact-dsml-tool-replay`).

Responses clients replay prior output items and function-call outputs in
`input`; Messages clients replay assistant blocks and user `tool_result` blocks.
Text-only prompt prefixes can persist across restarts with `--kv-disk-dir DIR`;
see [disk checkpoints](docs/SERVER.md#disk-checkpoints) for policy and limits.
`previous_response_id`, background Responses, built-in hosted tools, and trace
files are not implemented and are rejected when requested.
Native mixed prefill/decode and batched speculative decoding remain upstream
performance features; the Go scheduler uses the fallbacks described above.

## API Coverage

Most users should import the root package `ds4` from `github.com/NimbleMarkets/ds4go`. It provides Go-native runtime policy and convenience helpers on top of the raw API. This includes `DetectDefaultBackend(libPath)`, which queries backend preferences from installation metadata (`ds4go-install.json`) or falls back to system checks (probes for `/dev/nvidia0` or `nvidia-smi` on Linux to select CUDA; defaults to Metal on macOS arm64, and CPU reference otherwise).

The strict binding layer lives in package `ds4api`, imported as `github.com/NimbleMarkets/ds4go/ds4api`. It mirrors the public `ds4.h` API: engines, sessions, token vectors, chat prompt rendering, tokenization, logprob helpers, MTP metadata, GLM model-family helpers, engine context and placement hints, directional steering options, snapshot/payload save-load, and DS4 context-memory helpers. APIs that take `FILE *` use the package's opaque `ds4api.File` wrapper around a C `FILE*`.

`EngineOptions.ContextSize` communicates the largest planned session context to
the engine. `PlacementCtxHint`, `PlacementSessionCountHint`, and
`ShareSessionPrefillWorkspace` provide the corresponding GPU-placement planning
hints. The CLI maps `--ctx` to both `ContextSize` and `PlacementCtxHint`.

`ds4_log` is exposed as `LogString`, which safely calls it with a fixed `"%s"` format. Arbitrary C varargs are intentionally not surfaced as a Go variadic API. `SetStderr`/`SetStderrFd` redirect libds4's diagnostic stream to a file or descriptor (see below). `SetAbortFunc` exposes libds4's fatal-invariant hook, which fires immediately before libds4 aborts the process.

## Native stderr

`libds4` writes its diagnostics — including Metal/CUDA backend messages — to its
own `stderr` stream. ds4go redirects that stream to a file or descriptor with
`SetStderr`, `SetStderrFd`, and `DiscardLogs`:

```go
f, _ := os.Create("ds4.log")
err := ds4.SetStderr(f)   // redirect libds4 diagnostics to f
err = ds4.DiscardLogs()   // or send them to the null device
err = ds4.SetStderr(nil)  // restore the native stderr
```

libds4 dups the descriptor internally and writes unbuffered, so you may close
your file once it is no longer the active target. The redirect target is
process-global inside libds4, not per engine, so install it once during startup,
before `NewEngine`. It is targeted at libds4's own output — not a process-wide
`dup2` — so anything other libraries write directly to file descriptor 2 is
unaffected. Diagnostics are redirected as plain text; libds4 uses log levels only
to colorize TTY output, so no per-message level is surfaced to Go.

To capture diagnostics into an in-process `io.Writer` — a TUI log overlay, a ring
buffer, or an `slog` adapter — use `CaptureStderr`, which bridges the descriptor
redirect to a writer with an internal pipe and pump goroutine:

```go
cap, err := ds4.CaptureStderr(myWriter) // libds4 diagnostics stream into myWriter
defer cap.Close()                       // restore native stderr and drain on exit
```

Redirection is **not supported on Windows**: `os.File.Fd` returns a Win32
`HANDLE`, which libds4's CRT-based `ds4_set_stderr_fd` cannot accept, so these
calls return `ErrStderrUnsupportedOnWindows` there.

For CLI use, you can also redirect stderr with your shell:

```sh
ds4go prompt ... 2>ds4.log
ds4go prompt ... 2>/dev/null
```

## Fatal abort hook

Recent `libds4` builds expose `ds4_abort_set`, and ds4go wraps it as
`SetAbortFunc`. This is a last-chance fatal-invariant hook: libds4 calls it
after logging the fatal message at `LogError` and immediately before native
`abort()`.

```go
err := ds4.SetAbortFunc(func(msg string) {
    crashReporter.Record("libds4 fatal invariant", msg)
})
```

Returning from the callback does not recover the engine. The native library
still calls `abort()` because the invariant is already broken. Use the hook for
crash telemetry, flushing logs, or deliberate process termination. Do not call
back into ds4go/libds4 from the callback; it can run from native worker threads
while an FFI call is active.

## Signal Safety

**Do not use `signal.NotifyContext` around C FFI calls.** `SIGINT` (Ctrl+C) can be delivered to any OS thread, including C worker threads inside `libds4` (Metal, CUDA, or CPU). When that happens the C runtime aborts and the process segfaults.

Safe cancellation is **programmatic only** — pass a `context.Context` to `GenerateOptions.Context` and cancel it from Go code. The generator checks `ctx.Done()` between tokens, so cancellation never interrupts an active FFI call:

```go
ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
defer cancel()

_, err = ds4.Generator{Engine: engine, Session: session}.GenerateTokens(prompt, ds4.GenerateOptions{
    MaxTokens: 128,
    Context:   ctx,
    OnToken: func(token int) {
        text, _ := engine.TokenText(token)
        fmt.Print(text)
    },
})
```

This is exactly how `examples/openai-compatible` handles client disconnects — it wires `r.Context()` into generation so the engine stops cleanly when the HTTP connection drops.

## Notes

Bindings are generated by hand against the public ds4 header at [`https://github.com/antirez/ds4/blob/main/ds4.h`](https://github.com/antirez/ds4/blob/main/ds4.h).

Inference runs in-process. The Golang wrapper adds FFI calls but does not proxy tokens through a server or copy model weights. Prefill, generation, Metal/CUDA/CPU execution, MTP, KV reuse, and disk KV payload serialization are all handled by the loaded `ds4` shared library.

## Open Collaboration

We welcome contributions and feedback.  Please adhere to our [Code of Conduct](./CODE_OF_CONDUCT.md) when engaging our community.

 * [GitHub Issues](https://github.com/NimbleMarkets/ds4go/issues)
 * [GitHub Pull Requests](https://github.com/NimbleMarkets/ds4go/pulls)

## Acknowledgements

Thanks to [@antirez](https://github.com/antirez) for his work on [`ds4`](https://github.com/antirez/ds4) and for his local-LLM advocacy.  Thanks to [DeepSeek](https://www.deepseek.com/) for their public contributions.

## License

Released under the [MIT License](https://en.wikipedia.org/wiki/MIT_License), see [LICENSE.txt](./LICENSE.txt).

Copyright (c) 2026 [Neomantra Corp](https://www.neomantra.com).   

----
Made with :heart: and :fire: by the team behind [Nimble.Markets](https://nimble.markets).
