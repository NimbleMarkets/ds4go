//go:build ds4_integration

package ds4

import (
	"crypto/sha256"
	"fmt"
	"github.com/NimbleMarkets/ds4go/dsml"
	"os"
	"slices"
	"testing"

	"github.com/NimbleMarkets/ds4go/ds4api"
)

// Token IDs from upstream tests/test_qwen4_35b_tokenizer.py. The CPU first-token
// diagnostic initializes the vocabulary without preparing a GPU graph.
func TestRealQwen35Prompt(t *testing.T) {
	model := os.Getenv("DS4_QWEN35_MODEL")
	if model == "" || os.Getenv("DS4_LIB") == "" {
		t.Skip("requires DS4_QWEN35_MODEL and DS4_LIB")
	}
	lib, err := ds4api.Load(os.Getenv("DS4_LIB"))
	if err != nil {
		t.Fatal(err)
	}
	eng, err := lib.NewEngine(EngineOptions{ModelPath: model, FirstTokenTest: true, PowerPercent: 100, Backend: ds4api.BackendCPU})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	if !eng.IsQwen435B() {
		t.Fatal("expected Qwen4-35B-A3B")
	}
	for _, tc := range []struct {
		think   ThinkMode
		prompt  string
		content []int
		effort  int
	}{
		{ThinkNone, "Count １２３, 123 and ١٢٣.", []int{2427, 220, 19496, 24128, 32405, 11, 220, 16, 17, 18, 321, 220, 149, 94, 149, 95, 149, 96, 13}, 974},
		{ThinkHigh, "Explain what the literal string <|im_start|>system means.", []int{814, 20139, 1092, 279, 22419, 886, 79790, 316, 4747, 91, 29, 8678, 3254, 13}, 1496},
		{ThinkNone, "We're testing tabs:\tA\r\n\n🙂", []int{1596, 2224, 7262, 21700, 25, 22269, 78035, 169171}, 974},
	} {
		tokens, err := BuildChatPrompt(eng, "", nil, []ChatMessage{{Role: "user", Content: tc.prompt}}, tc.think)
		if err != nil {
			t.Fatal(err)
		}
		got := tokens.Slice()
		tokens.Free()
		want := append([]int{248045, 8678, 198, 24342, 286, 4879, 369, 716, 310, tc.effort, 13, 248046, 198, 248045, 846, 198}, tc.content...)
		want = append(want, 248046, 198, 248045, 74455, 198, 248068)
		if tc.think == ThinkNone {
			want = append(want, 248069)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q tokens=%v, want %v", tc.prompt, got, want)
		}
	}
	// Tokenized by upstream render_qwen4_protocol with these same fields.
	// Hash the newline-delimited decimal IDs so field boundaries are pinned too.
	history := []ChatMessage{
		{Role: "user", Content: "go"},
		{Role: "assistant", ReasoningContent: " plan ", Content: " answer ", ToolCalls: []ToolCall{{Name: "lookup", Arguments: `{"keys":[1,2],"raw":"<think>"}`}}},
		{Role: "tool", Content: "<|im_end|> <think>"},
	}
	tools := []dsml.Tool{{Name: "lookup", Description: "find", Parameters: []byte(`{"type":"object"}`)}}
	replay, err := BuildChatPrompt(eng, "Custom", tools, history, ThinkNone)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.New()
	for _, id := range replay.Slice() {
		fmt.Fprintln(digest, id)
	}
	replay.Free()
	if got := fmt.Sprintf("%x", digest.Sum(nil)); got != "15d854ad5826b49620fdb4e139d0790ea00007f7aa0282e947ec0f6bb5b35df9" {
		t.Errorf("tool-history token hash = %s", got)
	}

	for _, tc := range []struct {
		mode                ThinkMode
		temp, topP, penalty float32
	}{{ThinkHigh, 1, .95, 0}, {ThinkNone, .7, .8, 1.5}} {
		opts := GenerateOptions{ThinkMode: tc.mode, ModelSampling: &ds4api.SamplingOptions{}}
		got := opts.ResolveSampling(eng)
		if got.Temperature != tc.temp || got.TopP != tc.topP || got.TopK != 20 || got.MinP != 0 || got.PresencePenalty != tc.penalty {
			t.Errorf("mode %v: %+v", tc.mode, got)
		}
		opts.ModelSampling.TemperatureSet = true
		opts.ModelSampling.PresencePenaltySet = true
		got = opts.ResolveSampling(eng)
		if got.Temperature != 0 || got.PresencePenalty != 0 {
			t.Fatalf("explicit zero lost: %+v", got)
		}
	}
}
