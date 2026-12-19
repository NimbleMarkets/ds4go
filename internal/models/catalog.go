// Package models manages ds4go's curated model catalog.
package models

import (
	"os"
	"path/filepath"
	"strings"
)

// ModelPart is one published piece or standard GGUF shard (see Model.Parts).
type ModelPart struct {
	FileName string  `json:"fileName"`
	SizeGB   float64 `json:"sizeGB"`
	// Bytes is the part's exact published size; the joiner truncates an
	// interrupted join back to the first part's boundary with it.
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// Model describes a curated ds4 GGUF model.
type Model struct {
	// Family groups quantization variants of the same checkpoint for selectors.
	// Empty for companion files such as vision encoders and speculative drafters.
	Family         string  `json:"family,omitempty"`
	Alias          string  `json:"alias"`
	GGUFPath       string  `json:"ggufPath"`
	FileName       string  `json:"fileName"`
	SizeGB         float64 `json:"sizeGB"`
	RecommendedRAM string  `json:"recommendedRAM"`
	SHA256         string  `json:"sha256,omitempty"`
	// Repo is the Hugging Face repo hosting this model. Empty means the default
	// DeepSeek repo, so existing entries and saved state stay valid.
	Repo string `json:"repo,omitempty"`
	// GLM marks a GLM DSA model. Its tool-calling markup, stop tokens, and
	// reasoning-effort prompt differ from DeepSeek's; libds4 selects the
	// behaviour from the GGUF, and ds4go exposes it via Engine.IsGLMDSA.
	GLM bool `json:"glm,omitempty"`
	// Vision marks a checkpoint that accepts images once its encoder is
	// loaded. Encoder is the catalog alias of that encoder GGUF; ds4go pairs
	// it automatically when installed (ds4.ApplyVisionDefaults). A vision
	// checkpoint with an empty Encoder includes the encoder in its GGUF.
	Vision  bool   `json:"vision,omitempty"`
	Encoder string `json:"encoder,omitempty"`
	// DSpark is the catalog alias of the DSpark support model this checkpoint
	// requires, when it is not the default one (Vision-Exp has its own).
	DSpark string `json:"dspark,omitempty"`
	// DeepSeek41 marks a DeepSeek V4.1 Flash checkpoint: Metal, or CUDA and
	// ROCm for text, upstream; its own DSpark drafter (a separate V4.1 support
	// GGUF with no published download; the V4 Flash drafter is rejected);
	// thinking as an effort level (--think-level).
	DeepSeek41 bool `json:"deepseek41,omitempty"`
	// Qwen marks a Qwen-family file (checkpoint or its encoder): a
	// ChatML template with the reasoning effort in the system turn, an XML
	// <tool_call> dialect, built-in MTP enabled with --mtp-timing (no external
	// support model), and an on-disk n-gram table that stays on the SSD.
	Qwen bool `json:"qwen,omitempty"`
	// Mistral5 marks NemoChonk checkpoints with embedded vision and MTP.
	Mistral5 bool `json:"mistral5,omitempty"`
	// Parts lists the pieces a GGUF is published as when Hugging Face's single
	// file limit splits it. The downloader fetches each part, joins them into
	// FileName, and verifies the joined file against SHA256.
	Parts []ModelPart `json:"parts,omitempty"`
	// MergeGGUF selects standard GGUF shard merging instead of byte concatenation.
	MergeGGUF bool `json:"mergeGGUF,omitempty"`
	// MergedBytes is the exact output size required for a GGUF shard merge.
	MergedBytes int64 `json:"mergedBytes,omitempty"`
	Imatrix     bool  `json:"imatrix"`
	Legacy      bool  `json:"legacy"`
	Optional    bool  `json:"optional"`
	Distributed bool  `json:"distributed"`
	// DistributedRole and LayerRange describe a distributed split half. LayerRange
	// is in upstream ds4 --layers form (e.g. "0:30", "31:output"); DistributedRole
	// is "coordinator" or "worker". Both empty for non-distributed models.
	DistributedRole string `json:"distributedRole,omitempty"`
	LayerRange      string `json:"layerRange,omitempty"`
	Notes           string `json:"notes,omitempty"`
	// (fields below are populated at runtime, not part of the curated definition)
	Installed    bool  `json:"installed"`
	Partial      bool  `json:"partial"`
	PartialBytes int64 `json:"partialBytes,omitempty"`
	Default      bool  `json:"default"`
}

const (
	hfRepo = "antirez/deepseek-v4-gguf"

	// glmRepo hosts the GLM 5.2 quants ds4's download_model.sh offers as
	// glm-antirez-*. ds4 spells it "antirez/GLM-5.2-GGUF" because it fetches
	// GLM with the Hugging Face CLI, which follows redirects; ds4go reads
	// x-linked-size/x-linked-etag off the resolve response and so must use the
	// canonical lower-case name that answers directly.
	glmRepo = "antirez/glm-5.2-gguf"

	// glm53FlashRepo hosts the GLM 5.3 Flash quants (ds4's glm53-q2 / glm53-q4
	// targets); glm53FullRepo hosts the full GLM 5.3 checkpoint (glm53-full-q2).
	glm53FlashRepo = "antirez/glm-5.3-flash-gguf"
	glm53FullRepo  = "antirez/glm-5.3-gguf"

	// ds41Repo hosts DeepSeek V4.1 Flash (ds4's ds41f-* targets): a different
	// model family from V4 Flash with its own GGUFs, tokenizer, and encoder.
	ds41Repo = "antirez/deepseek-v4.1-flash-gguf"

	// qwen38Repo hosts Qwen3.8 Flash Next (ds4's qwen38-* targets): one GGUF
	// per quant holding the main model, its MTP, and the on-disk BF16
	// n-gram table. qwen38MMProjRepo hosts its vision encoder; the spelling
	// is the published one, since the resolve URL for any other casing is a
	// redirect that carries none of the x-linked-* metadata headers.
	qwen38Repo       = "antirez/qwen3.8-flash-next-gguf"
	qwen38MMProjRepo = "ggml-org/Qwen3.8-Flash-Next-GGUF"

	// DefaultModelSymlink is the name of the active-model symlink in ModelsDir.
	DefaultModelSymlink = "ds4flash.gguf"

	// ConfigFileName is the ds4go configuration file name.
	ConfigFileName = "ds4go.json"

	// MTPAlias is the curated alias for the MTP companion model.
	MTPAlias = "mtp"

	// RecommendedModelAlias is the suggested default model for first-time users.
	RecommendedModelAlias = "q2-imatrix"
)

var hfRepoBase = "https://huggingface.co/" + hfRepo + "/resolve/main"

// modelDownloadURL returns the resolve URL for a curated model. Entries without
// an explicit Repo use hfRepoBase, which tests override to point at a local
// server.
func modelDownloadURL(m Model) string {
	return repoDownloadBase(m.Repo) + "/" + m.FileName
}

// partDownloadURL returns the resolve URL of one piece of a split model.
func partDownloadURL(m Model, part ModelPart) string {
	return repoDownloadBase(m.Repo) + "/" + part.FileName
}

// repoDownloadBase derives a repo's resolve base from hfRepoBase by swapping
// the default repo name, so a test that points hfRepoBase at a local server
// captures every repo's downloads.
func repoDownloadBase(repo string) string {
	base := strings.TrimRight(hfRepoBase, "/")
	if repo != "" && repo != hfRepo {
		base = strings.Replace(base, hfRepo, repo, 1)
	}
	return base
}

var curated = []Model{
	{
		Alias:          "q2-imatrix",
		Family:         "deepseek-v4-flash",
		FileName:       "DeepSeek-V4-Flash-IQ2XXS-w2Q2K-AProjQ8-SExpQ8-OutQ8-chat-v2-imatrix.gguf",
		SizeGB:         80.8,
		RecommendedRAM: "96-128 GB",
		SHA256:         "efc7ed607ff27076e3e501fc3fefefa33c0ed8cf1eff483a2b7fdc0c2e616668",
		Imatrix:        true,
		Notes:          "preferred imatrix-tuned default",
	},
	{
		Alias:          "q2-q4-imatrix",
		Family:         "deepseek-v4-flash",
		FileName:       "DeepSeek-V4-Flash-Layers37-42Q4KExperts-OtherExpertLayersIQ2XXSGateUp-Q2KDown-AProjQ8-SExpQ8-OutQ8-chat-v2-imatrix-fixed.gguf",
		SizeGB:         90.9,
		RecommendedRAM: "128-192 GB",
		SHA256:         "edabc92af63ad8b139f00087fbfc10a4072f37b7597f4fd9ad1dfa6f83002396",
		Imatrix:        true,
		Notes:          "mixed q2/q4 imatrix: q2 routed experts with last 6 layers q4",
	},
	{
		Alias:          "q4-imatrix",
		Family:         "deepseek-v4-flash",
		FileName:       "DeepSeek-V4-Flash-Q4KExperts-F16HC-F16Compressor-F16Indexer-Q8Attn-Q8Shared-Q8Out-chat-v2-imatrix.gguf",
		SizeGB:         153.3,
		RecommendedRAM: ">=256 GB",
		SHA256:         "a2a3b31eca06344b93d32b2095511c4d36f92739a68a599b22047b4b2335d859",
		Imatrix:        true,
		Notes:          "higher quality, much larger memory footprint",
	},
	{
		Alias:          "pro-q2-imatrix",
		Family:         "deepseek-v4-pro",
		FileName:       "DeepSeek-V4-Pro-IQ2XXS-w2Q2K-AProjQ8-SExpQ8-OutQ8-Instruct-imatrix.gguf",
		SizeGB:         432.7,
		RecommendedRAM: ">=512 GB",
		SHA256:         "a0314d9c0e16122cd60071079124a2d17185d317c55a8f95ecb3ed3506278a96",
		Imatrix:        true,
		Notes:          "DeepSeek V4 Pro q2 imatrix quant; 512 GB RAM machines",
	},
	{
		Alias:           "pro-q4-layers00-30",
		Family:          "deepseek-v4-pro",
		FileName:        "DeepSeek-V4-Pro-Q4K-Layers00-30.gguf",
		SizeGB:          426.1,
		RecommendedRAM:  "distributed, 2 hosts",
		SHA256:          "3c4526735ce204a99174059b216db155846b729bf5014c6b86d573323daa3cfa",
		Distributed:     true,
		DistributedRole: "coordinator",
		LayerRange:      "0:30",
		Notes:           "DeepSeek V4 Pro Q4 distributed split: coordinator half; run with --role coordinator --layers 0:30",
	},
	{
		Alias:           "pro-q4-layers31-output",
		Family:          "deepseek-v4-pro",
		FileName:        "DeepSeek-V4-Pro-Q4K-Layers-31-output.gguf",
		SizeGB:          411.6,
		RecommendedRAM:  "distributed, 2 hosts",
		SHA256:          "41d14e4ccf9a9b777899887ac4d6115b11e5a5125f051e9fa5e727656ad5179b",
		Distributed:     true,
		DistributedRole: "worker",
		LayerRange:      "31:output",
		Notes:           "DeepSeek V4 Pro Q4 distributed split: worker half; run with --role worker --layers 31:output",
	},
	{
		Alias:          "glm-iq2xxs",
		Family:         "glm-5.2-flash",
		FileName:       "GLM-5.2-UD-IQ2_XXS_RoutedIQ2XXS_blk78Q2K.gguf",
		Repo:           glmRepo,
		GLM:            true,
		SizeGB:         196.6,
		RecommendedRAM: ">=256 GB",
		SHA256:         "a49de64c5020432bdae23de36a423a9660a5621bc0db8d12b66bd8814b07fea0",
		Notes:          "GLM 5.2 routed IQ2_XXS with Q2_K block 78; reduced-memory testing",
	},
	{
		Alias:          "glm-q2",
		Family:         "glm-5.2-flash",
		FileName:       "GLM-5.2-UD-Q2_K_RoutedQ2K.gguf",
		Repo:           glmRepo,
		GLM:            true,
		SizeGB:         244.0,
		RecommendedRAM: ">=320 GB",
		SHA256:         "b9fa49d010dad35b96418c45831c212a746715b0646c1121ccfc414455bd6fe5",
		Notes:          "GLM 5.2 routed Q2_K",
	},
	{
		Alias:          "glm-q4",
		Family:         "glm-5.2-flash",
		FileName:       "GLM-5.2-UD-Q4_K_RoutedQ4K.gguf",
		Repo:           glmRepo,
		GLM:            true,
		SizeGB:         404.4,
		RecommendedRAM: ">=512 GB",
		SHA256:         "7160879c87756236eea16ec6bfeb19288d16fa94dcfcef3a5ed5f38b1383d3a5",
		Notes:          "GLM 5.2 routed Q4_K; highest quality, largest footprint",
	},
	{
		Alias:          "glm53-q2",
		Family:         "glm-5.3-flash",
		FileName:       "GLM-5.3-Flash-Q2.gguf",
		Repo:           glm53FlashRepo,
		GLM:            true,
		SizeGB:         89.9,
		RecommendedRAM: "128 GB",
		SHA256:         "e81fd6241c6e55a64e1e14e47a3eab61a173fa8d7e4b5c1d1848827119705b32",
		Vision:         true,
		Encoder:        "glm53-vision",
		Notes:          "GLM 5.3 Flash imatrix IQ2_XXS/Q2_K experts; one 128 GB Mac or DGX Spark, embedded MTP",
	},
	{
		Alias:          "glm53-q4",
		Family:         "glm-5.3-flash",
		FileName:       "GLM-5.3-Flash-Q4_K.gguf",
		Repo:           glm53FlashRepo,
		GLM:            true,
		SizeGB:         177.8,
		RecommendedRAM: ">=192 GB",
		SHA256:         "c7a0d950363238dd7804782c88340d737775aba53a15f8d4fdcc34e984f25221",
		Vision:         true,
		Encoder:        "glm53-vision",
		Notes:          "GLM 5.3 Flash Q4_K; larger Mac, two 128 GB Macs, or SSD streaming",
	},
	{
		Alias:          "glm53-full-q2",
		Family:         "glm-5.3",
		FileName:       "GLM-5.3-UD-IQ2_XXS_RoutedIQ2XXS_blk78Q2K.gguf",
		Repo:           glm53FullRepo,
		GLM:            true,
		SizeGB:         196.6,
		RecommendedRAM: ">=256 GB",
		SHA256:         "059b36accd4c9acf73099da9f703b574d627869d619b7c4c316aa856e33d472e",
		Notes:          "full GLM 5.3 routed IQ2_XXS with Q2_K block 78; large machine or --ssd-streaming",
	},
	{
		Alias:          "vision-q2",
		Family:         "deepseek-flash-vision",
		FileName:       "DeepSeek-V4-Flash-Vision-Exp-IQ2XXS-w2Q2K-AProjQ8-SExpQ8-OutQ8.gguf",
		SizeGB:         80.8,
		RecommendedRAM: "96-128 GB",
		SHA256:         "8f2d42c0071ccf8a98f391cc2b835fd123f12330690b3059dbb7707920e5ad9e",
		Vision:         true,
		Encoder:        "vision-encoder",
		DSpark:         "vision-dspark-support",
		Notes:          "DeepSeek V4 Flash Vision-Exp q2; a different checkpoint from Flash 0731, pairs with vision-encoder",
	},
	{
		Alias:          "vision-q2-q4",
		Family:         "deepseek-flash-vision",
		FileName:       "DeepSeek-V4-Flash-Vision-Exp-Layers37-42Q4KExperts-OtherExpertLayersIQ2XXSGateUp-Q2KDown-AProjQ8-SExpQ8-OutQ8.gguf",
		SizeGB:         90.9,
		RecommendedRAM: "128-192 GB",
		SHA256:         "cded4517bb9d033e778e8bc4ccf1e79ba96d1c2d2b9f1c071c1d4a9037c51b02",
		Vision:         true,
		Encoder:        "vision-encoder",
		DSpark:         "vision-dspark-support",
		Notes:          "Vision-Exp mixed q2/q4",
	},
	{
		Alias:          "vision-mxfp4",
		Family:         "deepseek-flash-vision",
		FileName:       "DeepSeek-V4-Flash-Vision-Exp-MXFP4Experts-F16HC-F16Compressor-F16Indexer-Q8Attn-Q8Shared-Q8Out.gguf",
		SizeGB:         145.3,
		RecommendedRAM: ">=192 GB",
		SHA256:         "fc1efb96fa26e654b3530ce5f4b926b189a936d41d94dc1903c832f1e18eb3e7",
		Vision:         true,
		Encoder:        "vision-encoder",
		DSpark:         "vision-dspark-support",
		Notes:          "Vision-Exp MXFP4 experts",
	},
	{
		Alias:          "vision-encoder",
		FileName:       "DeepSeek-V4-Flash-Vision-Encoder.gguf",
		SizeGB:         0.9,
		RecommendedRAM: "optional",
		SHA256:         "00cd4d81a435364967400a95c42703343e11da6b6f18c5143fe76e1d94d5035f",
		Optional:       true,
		Notes:          "vision encoder for the Vision-Exp checkpoints; loaded with --vision",
	},
	{
		Alias:          "vision-dspark-support",
		FileName:       "DeepSeek-V4-Flash-Vision-Exp-DSpark-support.gguf",
		SizeGB:         5.6,
		RecommendedRAM: "optional",
		SHA256:         "0807a67fd9ce5874bfc60d8d2461f50e11657e3dd94913d3473f85aa679bc877",
		Optional:       true,
		Notes:          "DSpark drafter for the Vision-Exp checkpoints only; the 0731 drafter is rejected",
	},
	{
		Alias:          "v41-q2-0912",
		Family:         "deepseek-v4.1-flash",
		FileName:       "DeepSeek-V4.1-Flash-Q2.gguf",
		Repo:           ds41Repo,
		SizeGB:         340.6,
		RecommendedRAM: "128 GB + SSD streaming; Metal, or CUDA/ROCm for text",
		SHA256:         "1ce6a8f8806205c13330d7ca287bd198331dc5ca35ccc5d8a9a92a188a6f6f42",
		DeepSeek41:     true,
		Vision:         true,
		Encoder:        "v41-vision",
		Imatrix:        true,
		Notes:          "original (September 12) DeepSeek V4.1 Flash q2 (152 GiB main weights + 189 GiB on-disk Engram tables); one 128 GB Mac with --ssd-streaming, or two over RDMA; keep it on a fast local SSD",
	},
	{
		Alias:          "v41-q4",
		Family:         "deepseek-v4.1-flash",
		FileName:       "DeepSeek-V4.1-Flash-Q4.gguf",
		Repo:           ds41Repo,
		SizeGB:         483.0,
		RecommendedRAM: ">=512 GB, or SSD streaming; Metal, or CUDA/ROCm for text",
		SHA256:         "a5e2e2c3ada4b2e98d9f9e4b50f6d9c2a12c2c96f5da165c07e13aff9264984e",
		DeepSeek41:     true,
		Vision:         true,
		Encoder:        "v41-vision",
		Imatrix:        true,
		Parts: []ModelPart{
			{FileName: "DeepSeek-V4.1-Flash-Q4.gguf.part1", SizeGB: 447.0, Bytes: 480000000000, SHA256: "6442b1f9224079662c02003c0ef9ef6be6e2aff509510f681dab9e6cc41df246"},
			{FileName: "DeepSeek-V4.1-Flash-Q4.gguf.part2", SizeGB: 35.9, Bytes: 38596067328, SHA256: "7c3e10646c918eeaffbc39305a75ec96117450262c61454ff194cef00d7617f0"},
		},
		Notes: "DeepSeek V4.1 Flash q4 (294 GiB main weights); published in two parts that are joined after download, allow 37 GiB extra while joining",
	},
	{
		Alias:          "v41-mxfp4-1017",
		Family:         "deepseek-v4.1-flash",
		FileName:       "DeepSeek-V4.1-Flash-1017-MXFP4-experts.gguf",
		Repo:           ds41Repo,
		SizeGB:         467.2,
		RecommendedRAM: "128 GB + SSD streaming; Metal, or CUDA/ROCm for text",
		SHA256:         "79608a69cd5bb919d8140c37105edc3a33419692d4e6caf4e68c901e4b359141",
		DeepSeek41:     true,
		Vision:         true,
		Encoder:        "v41-vision-1017",
		MergeGGUF:      true,
		MergedBytes:    501609136128,
		Notes:          "1017 MXFP4 experts; merges nine GGUF shards with 16 KiB alignment; retains shards, allow about 935 GiB disk space",
		Parts: []ModelPart{
			{FileName: "DeepSeek-V4.1-Flash-1017-MXFP4-experts-00001-of-00009.gguf", Bytes: 49353784544, SizeGB: 45.964294, SHA256: "636918b09de6253bf41af29f06aac3ceeda220e46379d8a2058ef92c4e433ed8"},
			{FileName: "DeepSeek-V4.1-Flash-1017-MXFP4-experts-00002-of-00009.gguf", Bytes: 49412635712, SizeGB: 46.019103, SHA256: "b26d3fc1e6ae1be6c52665542f3c1fee6a33791478f26e6cd90b5a75940a9f96"},
			{FileName: "DeepSeek-V4.1-Flash-1017-MXFP4-experts-00003-of-00009.gguf", Bytes: 49582960352, SizeGB: 46.177730, SHA256: "20c7fe7adb0578336d8a5e5f9eed521aeb88e8c119ba46e0916cdaab28931c80"},
			{FileName: "DeepSeek-V4.1-Flash-1017-MXFP4-experts-00004-of-00009.gguf", Bytes: 49418206432, SizeGB: 46.024291, SHA256: "67592ba15870c4292a615666adcc2736b53cc345b2cccb1c36710a0a6caf15b4"},
			{FileName: "DeepSeek-V4.1-Flash-1017-MXFP4-experts-00005-of-00009.gguf", Bytes: 49412829632, SizeGB: 46.019284, SHA256: "ecd04e0aa71bfab8cfe79ea7fef7f35b6be0b6772455139e2081d6ce1dcc18ed"},
			{FileName: "DeepSeek-V4.1-Flash-1017-MXFP4-experts-00006-of-00009.gguf", Bytes: 49257603776, SizeGB: 45.874718, SHA256: "88214e0cc80fbae578b80c114527e6ce725199684e0b6849475c7d00b3d0f54c"},
			{FileName: "DeepSeek-V4.1-Flash-1017-MXFP4-experts-00007-of-00009.gguf", Bytes: 2406482112, SizeGB: 2.241211, SHA256: "38939faf3e4258f3ae333f0fa1954ce89515b75ceee90d37bf4ebe5fafe285e6"},
			{FileName: "DeepSeek-V4.1-Flash-1017-MXFP4-experts-00008-of-00009.gguf", Bytes: 101377628544, SizeGB: 94.415274, SHA256: "a9d1634da2ac57459a64b10b69ddedfadda7dcde0e71ca6e55bea7c293c4a9f0"},
			{FileName: "DeepSeek-V4.1-Flash-1017-MXFP4-experts-00009-of-00009.gguf", Bytes: 101380404256, SizeGB: 94.417859, SHA256: "b9832b355288c005da6ef444d02424464dd27f6ebdefeadbec2244264eb65285"},
		},
	},
	{
		Alias:          "v41-mxfp4-1214",
		Family:         "deepseek-v4.1-flash",
		FileName:       "DeepSeek-V4.1-Flash-1214-MXFP4-experts.gguf",
		Repo:           ds41Repo,
		SizeGB:         467.2,
		RecommendedRAM: "128 GB + SSD streaming; Metal, or CUDA/ROCm for text",
		SHA256:         "07a977bdf3306897096716567312682c7fa89a4592b65e292c78a4dce2b08a0e",
		DeepSeek41:     true,
		Vision:         true,
		Encoder:        "v41-vision-1214",
		MergeGGUF:      true,
		MergedBytes:    501609136128,
		Notes:          "refreshed 1214 MXFP4 experts (upstream's current ds41f-mxfp4); merges nine GGUF shards with 16 KiB alignment; retains shards, allow about 935 GiB disk space",
		Parts: []ModelPart{
			{FileName: "DeepSeek-V4.1-Flash-1214-MXFP4-experts-00001-of-00009.gguf", Bytes: 49353784352, SizeGB: 45.964294, SHA256: "1eefdc99f71994d1b45ac300e8e882aa026fb01bf74d0964ff4e5c0248d258e1"},
			{FileName: "DeepSeek-V4.1-Flash-1214-MXFP4-experts-00002-of-00009.gguf", Bytes: 49412635712, SizeGB: 46.019103, SHA256: "e10d4e1e250d4f23f07b4b6d36b487221fcc7409aa7d3a41b270574b305484f3"},
			{FileName: "DeepSeek-V4.1-Flash-1214-MXFP4-experts-00003-of-00009.gguf", Bytes: 49582960352, SizeGB: 46.177730, SHA256: "e29843ae187d056d4e179b0d9eb8c6dfb6a5727c3e4d7d99adb15d61a5954dd1"},
			{FileName: "DeepSeek-V4.1-Flash-1214-MXFP4-experts-00004-of-00009.gguf", Bytes: 49418206432, SizeGB: 46.024291, SHA256: "33e779414347972c43cd6cc898e3394ff983d9453ade279cd0281a4c6783a64b"},
			{FileName: "DeepSeek-V4.1-Flash-1214-MXFP4-experts-00005-of-00009.gguf", Bytes: 49412829632, SizeGB: 46.019284, SHA256: "322d2b98d3a46cf022bcff4da4e54bfec751d7ccd51e6366504020aeedacbeba"},
			{FileName: "DeepSeek-V4.1-Flash-1214-MXFP4-experts-00006-of-00009.gguf", Bytes: 49257603776, SizeGB: 45.874718, SHA256: "e9085d165311df587d975c5494cf1fd8c03259a80ffefd8b4d068babc0563f29"},
			{FileName: "DeepSeek-V4.1-Flash-1214-MXFP4-experts-00007-of-00009.gguf", Bytes: 2406482112, SizeGB: 2.241211, SHA256: "3b31c3b5537efcb02e5f54d3bd509a8adef25f2fad9e17ae6d4c57a7aca4cc06"},
			{FileName: "DeepSeek-V4.1-Flash-1214-MXFP4-experts-00008-of-00009.gguf", Bytes: 101377628544, SizeGB: 94.415274, SHA256: "e239ba18b632586f592f41509d9e0ae2714481d08b54a9192fb64857dc72f622"},
			{FileName: "DeepSeek-V4.1-Flash-1214-MXFP4-experts-00009-of-00009.gguf", Bytes: 101380404256, SizeGB: 94.417859, SHA256: "80f47e952b96c8e62f8c7baeac35f292fc1c506a4775d259c82ec2e6b43c03c5"},
		},
	},

	{
		Alias:          "v41-vision",
		FileName:       "DeepSeek-V4.1-Flash-Vision.gguf",
		Repo:           ds41Repo,
		SizeGB:         0.9,
		RecommendedRAM: "optional",
		SHA256:         "cc283f032b3e8b8d78aeb5fccaa14e97b859b0c53aae3cd6bffa690ddf0e9e15",
		DeepSeek41:     true,
		Optional:       true,
		Notes:          "vision encoder for DeepSeek V4.1 Flash original release (0912 Q2 and Q4)",
	},
	{
		Alias:          "v41-vision-1017",
		FileName:       "DeepSeek-V4.1-Flash-1017-Vision.gguf",
		Repo:           ds41Repo,
		SizeGB:         0.9,
		RecommendedRAM: "optional",
		SHA256:         "861f1097e8686111fa23dc4a6bf139fd0c4cc114db2f1b4090a267f7683c0dbf",
		DeepSeek41:     true,
		Optional:       true,
		Notes:          "vision encoder for DeepSeek V4.1 Flash 1017 Q2 and MXFP4",
	},
	{
		Alias:          "v41-vision-1214",
		FileName:       "DeepSeek-V4.1-Flash-1214-Vision.gguf",
		Repo:           ds41Repo,
		SizeGB:         0.9,
		RecommendedRAM: "optional",
		SHA256:         "3e31d657b6c4a45ecabc46a836abaaa32b8ef0700e6d467f3f5de04ffe968ee8",
		DeepSeek41:     true,
		Optional:       true,
		Notes:          "vision encoder for DeepSeek V4.1 Flash 1214 Q2 and MXFP4",
	},
	{
		Alias:          "glm53-fp8",
		Family:         "glm-5.3-flash",
		FileName:       "GLM-5.3-Flash-FP8.gguf",
		Repo:           glm53FlashRepo,
		SizeGB:         304.7,
		RecommendedRAM: ">=384 GB",
		SHA256:         "59275e79a5246835226230616b3865fb599c661f242c38316b1cf82869bd14c9",
		GLM:            true,
		Vision:         true,
		Encoder:        "glm53-vision",
		Notes:          "GLM 5.3 Flash FP8, the unquantized reference",
	},
	{
		Alias:          "glm53-vision",
		FileName:       "GLM-5.3-Flash-Vision-Encoder.gguf",
		Repo:           glm53FlashRepo,
		SizeGB:         1.0,
		RecommendedRAM: "optional",
		SHA256:         "ae23e14c6979e889051b2e4a39351abcdafb161e18e606fae4d8c40095a4bf3a",
		Optional:       true,
		Notes:          "vision encoder for GLM 5.3 Flash; loaded with --vision",
	},
	{
		Alias:          "mistral5-nano-best",
		Family:         "mistral-5-nano",
		FileName:       "NemoChonk-Nano-95B-A7B-Preview-Q8_0-MXFP4.gguf",
		Repo:           "antirez/mistral-5-nano-gguf",
		SizeGB:         54.49,
		SHA256:         "e48b54426894d4eb86e13927a19609d6bfef94aacf197681c86a90a049e66d6b",
		RecommendedRAM: "128 GB",
		Mistral5:       true,
		Vision:         true,
		Notes:          "Mistral 5 Nano with MXFP4 up and down experts, Q8_0 dense weights, embedded BF16 vision and MTP",
	},
	{
		Alias:          "mistral5-nano-balanced",
		Family:         "mistral-5-nano",
		FileName:       "NemoChonk-Nano-95B-A7B-Preview-Q8_0-MXFP4-Q2_K.gguf",
		Repo:           "antirez/mistral-5-nano-gguf",
		SizeGB:         45.66,
		SHA256:         "e935991be58f1984d767266063a83bf953249ddfc07d1a5d473ca23afb7dd42a",
		RecommendedRAM: "64 GB",
		Mistral5:       true,
		Vision:         true,
		Notes:          "Mistral 5 Nano with MXFP4 up, Q2_K down experts, Q8_0 dense weights, embedded BF16 vision and MTP",
	},
	{
		Alias:          "mistral5-nano-compact",
		Family:         "mistral-5-nano",
		FileName:       "NemoChonk-Nano-95B-A7B-Preview-Q8_0-Q2_K.gguf",
		Repo:           "antirez/mistral-5-nano-gguf",
		SizeGB:         36.82,
		SHA256:         "24db6b0a66070b27be69cdd73a6a8604e86de53a7bc2af3f26129d45223ba2b2",
		RecommendedRAM: "64 GB",
		Mistral5:       true,
		Vision:         true,
		Notes:          "Mistral 5 Nano with Q2_K up and down experts, Q8_0 dense weights, embedded BF16 vision and MTP",
	},
	{
		Alias:          "mistral5-nano-smallest",
		Family:         "mistral-5-nano",
		FileName:       "NemoChonk-Nano-95B-A7B-Preview-Q8_0-IQ2_XXS-Q2_K.gguf",
		Repo:           "antirez/mistral-5-nano-gguf",
		SizeGB:         33.76,
		SHA256:         "9c5a7cecf1d1e9fa289a086d7d9408991cb4bfe457b981a2d6983582dfe2d6cb",
		RecommendedRAM: "64 GB",
		Mistral5:       true,
		Vision:         true,
		Notes:          "Mistral 5 Nano with IQ2_XXS up, Q2_K down experts, Q8_0 dense weights, embedded BF16 vision and MTP",
	},
	{
		Alias:          "mistral5-flash-best",
		Family:         "mistral-5-flash",
		FileName:       "NemoChonk-Flash-422B-A24B-Preview-Q8_0-MXFP4.gguf",
		Repo:           "antirez/mistral-5-flash-gguf",
		SizeGB:         226.32,
		SHA256:         "2014790432c82d61df1ee5089be0dfc91ac8685097d6c4e8cdfa54726241b519",
		RecommendedRAM: "128 GB + SSD streaming",
		Mistral5:       true,
		Vision:         true,
		Notes:          "Mistral 5 Flash with MXFP4 up and down experts, Q8_0 dense weights, embedded BF16 vision and MTP",
	},
	{
		Alias:          "mistral5-flash-balanced",
		Family:         "mistral-5-flash",
		FileName:       "NemoChonk-Flash-422B-A24B-Preview-Q8_0-Q2_K.gguf",
		Repo:           "antirez/mistral-5-flash-gguf",
		SizeGB:         147.41,
		SHA256:         "83381daff64de58265787abe2f41cb5ce6aac0e5bd5daba342931fcb008ea470",
		RecommendedRAM: "128 GB + SSD streaming",
		Mistral5:       true,
		Vision:         true,
		Notes:          "Mistral 5 Flash with Q2_K up and down experts, Q8_0 dense weights, embedded BF16 vision and MTP",
	},
	{
		Alias:          "mistral5-flash-smallest",
		Family:         "mistral-5-flash",
		FileName:       "NemoChonk-Flash-422B-A24B-Preview-Q8_0-IQ2_XXS-Q2_K.gguf",
		Repo:           "antirez/mistral-5-flash-gguf",
		SizeGB:         133.75,
		SHA256:         "82751e3a9b1fb5b5f7520e633ebb6ec414adb2e40539d7017aecdfc0e2b7e5f6",
		RecommendedRAM: "128 GB + SSD streaming",
		Mistral5:       true,
		Vision:         true,
		Notes:          "Mistral 5 Flash with IQ2_XXS up, Q2_K down experts, Q8_0 dense weights, embedded BF16 vision and MTP",
	},
	{
		Alias:          "qwen4-35b-q4k",
		Family:         "qwen4-35b-a3b",
		FileName:       "Qwen4-35B-A3B-Q4_K-Routed-BF16.gguf",
		Repo:           "antirez/qwen4-35b-a3b-gguf",
		SizeGB:         61.7,
		SHA256:         "9f4ec1d7a5d00d838ff14ba914076367dd5fa9e58bcb502d0b958de1673ba956",
		RecommendedRAM: "23.56 GiB of weights plus context and runtime buffers; Metal, CUDA and ROCm",
		Qwen:           true,
		Vision:         true,
		Imatrix:        true,
		Notes:          "Embedded vision encoder and MTP; the 38.15 GiB n-gram table stays on disk unless --ngrams-in-ram is set",
	},
	{
		Alias:          "qwen4-35b-bf16",
		Family:         "qwen4-35b-a3b",
		FileName:       "Qwen4-35B-A3B-BF16.gguf",
		Repo:           "antirez/qwen4-35b-a3b-gguf",
		SizeGB:         105.91,
		SHA256:         "deff0ff86733e9eb9e30b289eb2a499733318d1aed88dd5a696f495584d7ded6",
		RecommendedRAM: "67.76 GiB of weights plus context and runtime buffers; Metal, CUDA and ROCm",
		Qwen:           true,
		Vision:         true,
		Notes:          "Embedded vision encoder and MTP; the 38.15 GiB n-gram table stays on disk unless --ngrams-in-ram is set",
	},
	{
		Alias:          "qwen38-q2",
		Family:         "qwen3.8-flash-next",
		FileName:       "Qwen3.8-Flash-Next-Q2.gguf",
		Repo:           qwen38Repo,
		SizeGB:         137.1,
		RecommendedRAM: "64 GB (start with --ctx 8192 --prefill-chunk 1024); Metal and CUDA",
		SHA256:         "b1b93fa69aca5f187b0fb813aca8f3ec1beb5cf8cf0bd38cf041b93e0b6ccac9",
		Qwen:           true,
		Vision:         true,
		Encoder:        "qwen38-vision",
		Imatrix:        true,
		Notes:          "Qwen3.8 Flash Next q2 (41.7 GiB main+MTP weights; the 95 GiB BF16 n-gram table stays on disk); IQ2_XXS gate/up and Q2_K down experts; keep it on a fast local SSD; Metal supports --ssd-streaming; --mtp-timing enables built-in speculation with timing counters",
	},
	{
		Alias:          "qwen38-q4k",
		Family:         "qwen3.8-flash-next",
		FileName:       "Qwen3.8-Flash-Next-Q4.gguf",
		Repo:           qwen38Repo,
		SizeGB:         165.1,
		RecommendedRAM: "128 GB; Metal and CUDA",
		SHA256:         "680944460a8cbe93ba8b6d7b6107213ffb7e22320bd913000e563ca0a0f25a8a",
		Qwen:           true,
		Vision:         true,
		Encoder:        "qwen38-vision",
		Imatrix:        true,
		Notes:          "Qwen3.8 Flash Next q4 (69.7 GiB main+MTP weights; n-grams on disk); Q4_K gate/up and MXFP4 down experts; Metal supports --ssd-streaming; --mtp-timing enables built-in speculation with timing counters",
	},
	{
		Alias:          "qwen38-vision",
		FileName:       "mmproj-Qwen3.8-Flash-Next-Q8_0.gguf",
		Repo:           qwen38MMProjRepo,
		SizeGB:         0.6,
		RecommendedRAM: "optional",
		SHA256:         "b2e9b5e4a44c107f8867e67dbf09b607fd99ae33c1a97a60a6720aeb252a9dad",
		Qwen:           true,
		Optional:       true,
		Notes:          "vision encoder for Qwen3.8 Flash Next (ggml-org mmproj); loaded with --vision",
	},
	{
		Alias:          "q2-imatrix-0731",
		Family:         "deepseek-v4-flash",
		FileName:       "DeepSeek-V4-Flash-IQ2XXS-w2Q2K-AProjQ8-SExpQ8-OutQ8-chat-v2-imatrix-0731.gguf",
		SizeGB:         80.8,
		RecommendedRAM: "96-128 GB",
		SHA256:         "ca22ae2f838e14077c22bc1c1417b71b45b5e5a3687bd96c2ac6e17fdb6261c0",
		Imatrix:        true,
		Notes:          "refreshed 0731 build of the preferred imatrix default",
	},
	{
		Alias:          "q2-q4-imatrix-0731",
		Family:         "deepseek-v4-flash",
		FileName:       "DeepSeek-V4-Flash-Layers37-42Q4KExperts-OtherExpertLayersIQ2XXSGateUp-Q2KDown-AProjQ8-SExpQ8-OutQ8-chat-v2-imatrix-fixed-0731.gguf",
		SizeGB:         90.9,
		RecommendedRAM: "128-192 GB",
		SHA256:         "659e22fbd01c9e13ea37a57c8d9c41e0a8819dffa3473d3c5286ee44b2d3398f",
		Imatrix:        true,
		Notes:          "refreshed 0731 mixed q2/q4 imatrix",
	},
	{
		Alias:          "q4-imatrix-0731",
		Family:         "deepseek-v4-flash",
		FileName:       "DeepSeek-V4-Flash-Q4KExperts-F16HC-F16Compressor-F16Indexer-Q8Attn-Q8Shared-Q8Out-chat-v2-imatrix-0731.gguf",
		SizeGB:         153.3,
		RecommendedRAM: ">=256 GB",
		SHA256:         "6bb77b5ddcbc2d974c687cfb63d644ecfb295581b4a53fa4c1d810aea538254a",
		Imatrix:        true,
		Notes:          "refreshed 0731 q4 imatrix",
	},
	{
		Alias:          "mxfp4-0731",
		Family:         "deepseek-v4-flash",
		FileName:       "DeepSeek-V4-Flash-MXFP4Experts-F16HC-F16Compressor-F16Indexer-Q8Attn-Q8Shared-Q8Out-chat-v2-mxfp4-0731.gguf",
		SizeGB:         145.3,
		RecommendedRAM: ">=192 GB",
		SHA256:         "0e3a161b670f686128ec5f92a601dfde616a37bf5e7e48999fa2d32471b57ec6",
		Notes:          "MXFP4 experts; Metal has exact fast paths for this format",
	},
	{
		Alias:          "v41-q2-1017",
		Family:         "deepseek-v4.1-flash",
		FileName:       "DeepSeek-V4.1-Flash-1017-IQ2_XXS-Q2_K-imatrix.gguf",
		Repo:           ds41Repo,
		SizeGB:         340.6,
		RecommendedRAM: "128 GB + SSD streaming; Metal, or CUDA/ROCm for text",
		SHA256:         "5296e85ff64b42ecb62c8d0c0c54e1caa07e3df8e93112f2365ebbaed62ce93a",
		DeepSeek41:     true,
		Vision:         true,
		Encoder:        "v41-vision-1017",
		Imatrix:        true,
		Notes:          "1017 DeepSeek V4.1 Flash q2 imatrix; same footprint as v41-q2-0912",
	},
	{
		Alias:          "v41-q2-1214",
		Family:         "deepseek-v4.1-flash",
		FileName:       "DeepSeek-V4.1-Flash-1214-IQ2_XXS-Q2_K-imatrix.gguf",
		Repo:           ds41Repo,
		SizeGB:         340.6,
		RecommendedRAM: "128 GB + SSD streaming; Metal, or CUDA/ROCm for text",
		SHA256:         "72090daaef7e4337a7a2800cb9cc5a4293feadac97215a7bae8746ee4bc474c9",
		DeepSeek41:     true,
		Vision:         true,
		Encoder:        "v41-vision-1214",
		Imatrix:        true,
		Notes:          "refreshed 1214 DeepSeek V4.1 Flash q2 imatrix (upstream's current ds41f-q2); one 128 GB Mac or DGX Spark with --ssd-streaming, or two over RDMA",
	},
	{
		Alias:          "pro-q2-imatrix-0813",
		Family:         "deepseek-v4-pro",
		FileName:       "DeepSeek-V4-Pro-IQ2XXS-w2Q2K-AProjQ8-SExpQ8-OutQ8-Instruct-imatrix-0813.gguf",
		SizeGB:         432.7,
		RecommendedRAM: ">=512 GB",
		SHA256:         "c4d997ab9894b6c78b759f7869fe1726b6314b6515f6ff82607df3797c5eb193",
		Imatrix:        true,
		Notes:          "refreshed 0813 DeepSeek V4 Pro q2 imatrix",
	},
	{
		Alias:          "dspark-support",
		FileName:       "DeepSeek-V4-Flash-DSpark-support-0731.gguf",
		SizeGB:         5.6,
		RecommendedRAM: "optional",
		SHA256:         "7e319924541db3f7a163ed7e11d7532a70d48228ab59d36cb81e1d4511885360",
		Optional:       true,
		Notes:          "DSpark speculative decoding support model; pair with --mtp",
	},
	{
		Alias:          "mtp",
		FileName:       "DeepSeek-V4-Flash-MTP-Q4K-Q8_0-F32.gguf",
		SizeGB:         3.5,
		RecommendedRAM: "optional",
		SHA256:         "afd481ee689dce9037f70f39085fcdae5a5b096d521cdad43b19fa52bf8f4083",
		Optional:       true,
		Notes:          "speculative decoding companion model",
	},
}

// Curated returns a copy of the curated ds4 model catalog.
func Curated() []Model {
	out := make([]Model, len(curated))
	copy(out, curated)
	for i := range out {
		out[i].GGUFPath = "models/" + out[i].FileName
	}
	return out
}

// ModelForPath returns the curated model whose GGUF file is selected by path.
// It follows a final-model symlink such as ds4flash.gguf before matching, while
// also accepting a direct path to a curated file.
func ModelForPath(path string) (Model, bool) {
	if path == "" {
		return Model{}, false
	}
	base := filepath.Base(filepath.Clean(path))
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		base = filepath.Base(resolved)
	}
	models := Curated()
	for _, model := range models {
		if model.FileName == base {
			return model, true
		}
	}
	// The active ds4flash.gguf is normally a hard link, not a symlink. Match
	// its file identity against curated files beside it so model-family policy
	// still follows the selected catalog entry.
	selected, err := os.Stat(path)
	if err != nil {
		return Model{}, false
	}
	dir := filepath.Dir(filepath.Clean(path))
	for _, model := range models {
		candidate, err := os.Stat(filepath.Join(dir, model.FileName))
		if err == nil && os.SameFile(selected, candidate) {
			return model, true
		}
	}
	return Model{}, false
}

// Upstream's original Qwen4 files are exact prefixes of the same-named
// vision releases. Pin both identities before extending a working model.
type qwenUpgrade struct {
	prefixSize, finalSize int64
	prefixSHA             string
}

var qwenVisionUpgrades = map[string]qwenUpgrade{
	"qwen4-35b-q4k":  {65350746112, 66253568128, "53075caab1fd45822600dddcfe3ffcf9ba4de7b10ebcafacf9b69a1e47bb64b3"},
	"qwen4-35b-bf16": {112813490176, 113716312192, "7a56f6d18788f3a02e300ad8ab256e0f3823c139ce8b9acffb407cfdef0fcac7"},
}

func (u qwenUpgrade) remaining(size int64) int64 {
	if size < u.prefixSize || size >= u.finalSize {
		return 0
	}
	return u.finalSize - size
}
