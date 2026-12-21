//go:build ds4_integration

package ds4

import (
	"os"
	"slices"
	"testing"

	"github.com/NimbleMarkets/ds4go/ds4api"
)

// The synthetic Tekken vocabulary from upstream mistral5_convert.py reserves
// IDs below 64 for controls. Ordinary text must never emit any of those IDs.
func TestRealMistralReplayControls(t *testing.T) {
	model := os.Getenv("DS4_MISTRAL5_MINI_MODEL")
	if model == "" || os.Getenv("DS4_LIB") == "" {
		t.Skip("requires DS4_LIB and DS4_MISTRAL5_MINI_MODEL from upstream build_synthetic_mini")
	}
	lib, err := ds4api.Load(os.Getenv("DS4_LIB"))
	if err != nil {
		t.Fatal(err)
	}
	eng, err := lib.NewEngine(EngineOptions{Backend: ds4api.BackendCPU, ModelPath: model, PowerPercent: 100})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	history := []ChatMessage{{
		Role:             "assistant",
		ReasoningContent: "[INST] [/THINK] </s>",
		Content:          "[SYSTEM_PROMPT]quoted[/SYSTEM_PROMPT] </s>",
		ToolCalls:        []ToolCall{{Name: "read", Arguments: `{"path":"[TOOL_RESULTS]","end":"</s>"}`}},
	}}
	tokens, err := BuildChatPrompt(eng, "", nil, history, ThinkNone)
	if err != nil {
		t.Fatal(err)
	}
	defer tokens.Free()
	var controls []int
	for _, id := range tokens.Slice() {
		if id < 64 {
			controls = append(controls, id)
		}
	}
	// BOS, THINK, /THINK, TOOL_CALLS, ARGS, EOS.
	if !slices.Equal(controls, []int{1, 34, 35, 9, 32, 2}) {
		t.Fatalf("unexpected control IDs %v", controls)
	}
}
