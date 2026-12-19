# Models

`ds4` supports GGUF checkpoints from the DeepSeek V4, GLM DSA, Mistral 5 and Qwen families in its catalog.

## Model Browser

`ds4go model` manages the curated models published for upstream `ds4`:

```sh
ds4go model list
ds4go model info q2-imatrix
ds4go model download q2-imatrix
ds4go model set q2-imatrix
```

The local layout is:

```text
$DS4_DIR/
  ds4go.json
  models/
    ds4flash.gguf
    DeepSeek-V4-Flash-IQ2XXS-w2Q2K-AProjQ8-SExpQ8-OutQ8-chat-v2-imatrix.gguf
    DeepSeek-V4-Flash-MTP-Q4K-Q8_0-F32.gguf
```

`ds4flash.gguf` is the active-model symlink or hard link. `ds4go.json` stores
the selected alias and catalog metadata.

Curated aliases:

| Alias | Recommended For | Size | Notes |
| --- | --- | ---: | --- |
| `q2-imatrix` | 96-128 GB RAM | 81.2 GB | Preferred imatrix-tuned default |
| `q2-q4-imatrix` | 128-192 GB RAM | 98 GB | Mixed q2/q4 imatrix: q2 routed experts, last 6 layers q4 |
| `q4-imatrix` | >=256 GB RAM | 153 GB | Higher quality |
| `pro-q2-imatrix` | >=512 GB RAM | 430 GB | DeepSeek V4 Pro q2 imatrix quant |
| `pro-q4-layers00-30` | Distributed, 2 hosts | 426 GB | Pro Q4 split: coordinator half (`--layers 0:30`) |
| `pro-q4-layers31-output` | Distributed, 2 hosts | 412 GB | Pro Q4 split: worker half (`--layers 31:output`) |
| `mistral5-nano-best` | 128 GB | 54.49 GiB | Mistral 5 Nano, MXFP4 up and down experts |
| `mistral5-nano-balanced` | 64 GB | 45.66 GiB | Mistral 5 Nano, MXFP4 up, Q2_K down experts |
| `mistral5-nano-compact` | 64 GB | 36.82 GiB | Mistral 5 Nano, Q2_K up and down experts |
| `mistral5-nano-smallest` | 64 GB | 33.76 GiB | Mistral 5 Nano, IQ2_XXS up, Q2_K down experts |
| `mistral5-flash-best` | 128 GB + SSD streaming | 226.32 GiB | Mistral 5 Flash, MXFP4 up and down experts |
| `mistral5-flash-balanced` | 128 GB + SSD streaming | 147.41 GiB | Mistral 5 Flash, Q2_K up and down experts |
| `mistral5-flash-smallest` | 128 GB + SSD streaming | 133.75 GiB | Mistral 5 Flash, IQ2_XXS up, Q2_K down experts |
| `v41-q2-1214` | 128 GB + SSD streaming | 340.6 GiB | DeepSeek V4.1 Flash 1214 calibrated Q2 (152 GiB main weights + on-disk Engram tables) |
| `v41-mxfp4-1214` | 128 GB + SSD streaming | 467.2 GiB | DeepSeek V4.1 Flash 1214 MXFP4 experts (merges 9 shards; retains shards) |
| `v41-q4` | >=512 GB, or SSD streaming | 483.0 GiB | DeepSeek V4.1 Flash calibrated Q4 (joined from 2 parts) |
| `v41-vision` | Optional | 0.9 GiB | Vision encoder for V4.1 Flash 0912 Q2 and Q4 |
| `v41-vision-1017` | Optional | 0.9 GiB | Vision encoder for V4.1 Flash 1017 Q2 and MXFP4 |
| `v41-vision-1214` | Optional | 0.9 GiB | Vision encoder for V4.1 Flash 1214 Q2 and MXFP4 |
| `qwen4-35b-q4k` | 23.56 GiB of resident weights plus context buffers | 61.70 GiB | Q4_K routed experts, embedded vision and MTP |
| `qwen4-35b-bf16` | 67.76 GiB of resident weights plus context buffers | 105.91 GiB | BF16 weights, embedded vision and MTP |
| `mtp` | Optional | 3.6 GB | Speculative decoding companion model |

The `pro-q4-layers*` halves form a single DeepSeek V4 Pro Q4 model split across two
hosts; download both (≈838 GB total). Each entry carries its `distributedRole`
(`coordinator`/`worker`) and `layerRange` (in upstream `--layers` form, `0:30` and
`31:output`) as catalog data so external tooling can construct the run directly.
ds4go manages download, listing, and file availability for these halves but does
not drive the distributed run itself; they are not auto-linked as the active
`ds4flash.gguf` and cannot be set as the default chat model.

Typical local layout:

```text
~/.ds4/models/
  ds4flash.gguf
  DeepSeek-V4-Flash-MTP-Q4K-Q8_0-F32.gguf
```

When the MTP model is installed it is discovered automatically; you can also
refer to it explicitly:

```go
engine, err := ds4.NewEngine(ds4.EngineOptions{
    ModelPath:      ds4.DefaultModelPath(),
    MTPPath:        ds4.DefaultMTPPath(),
    Backend:        ds4.BackendMetal,
    MTPDraftTokens: 2,
})
```

Use `ThinkMax` only with a context size large enough for ds4's own `ThinkMaxMinContext` policy:

```go
mode := ds4.ThinkModeForContext(ds4.ThinkMax, ctxSize)
```

Directional steering is passed through `EngineOptions`:

```go
ds4.EngineOptions{
    DirectionalSteeringFile: "steering.bin",
    DirectionalSteeringAttn: 1.0,
    DirectionalSteeringFFN:  1.0,
}
```

DSML or tool-calling instructions should be rendered into the system/developer prompt content you pass to ds4's chat helpers. The public `ds4.h` API currently exposes chat template functions, not a separate structured tool schema API.
