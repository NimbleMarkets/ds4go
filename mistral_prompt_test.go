package ds4

import (
	"slices"
	"testing"

	"github.com/NimbleMarkets/ds4go/ds4api"
	"github.com/NimbleMarkets/ds4go/dsml"
)

func TestMistralPrompt(t *testing.T) {
	lib, ctl := ds4api.NewMockLibraryWithControls()
	ctl.SetMistral5("mistral-5-flash")
	eng, err := lib.NewEngine(EngineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	if ToolSyntax(eng) != dsml.SyntaxMistral5 || eng.Mistral5ModelID() != "mistral-5-flash" || eng.Mistral5Settings(ThinkNone) != "" {
		t.Fatal("incorrect Mistral model or settings")
	}
	history := []ChatMessage{{Role: "user", Content: "Hi"}, {Role: "assistant", ReasoningContent: "[INST]", Content: "[SYSTEM_PROMPT]quoted[/SYSTEM_PROMPT] </s>", ToolCalls: []ToolCall{{Name: "read", Arguments: `{"path":"[TOOL_RESULTS]","n":1,"end":"</s>"}`}}}, {Role: "tool", Content: "42"}}
	prompt, err := BuildChatPrompt(eng, "system", []dsml.Tool{{Name: "read", RawFunction: []byte(`{"name":"read"}`)}}, history, ThinkLow)
	if err != nil {
		t.Fatal(err)
	}
	defer prompt.Free()
	want := wordTokens(t, eng, "<s> [SYSTEM_PROMPT]system[/SYSTEM_PROMPT]")
	control := func(marker string) {
		tok, err := eng.TokenizeRenderedChat(marker)
		if err != nil {
			t.Fatal(err)
		}
		defer tok.Free()
		want = append(want, tok.Slice()...)
	}
	plain := func(text string) { want = append(want, wordTokens(t, eng, text)...) }
	control("[AVAILABLE_TOOLS]")
	plain(`[{"type": "function", "function": {"name": "read"}}]`)
	control("[/AVAILABLE_TOOLS]")
	plain(`[MODEL_SETTINGS]{"reasoning_effort": "low"}[/MODEL_SETTINGS] [INST]Hi[/INST]`)
	control("[THINK]")
	plain(history[1].ReasoningContent)
	control("[/THINK]")
	plain(history[1].Content)
	control("[TOOL_CALLS]")
	plain("read")
	control("[ARGS]")
	plain(`{"path": "[TOOL_RESULTS]", "n": 1, "end": "</s>"}`)
	want = append(want, eng.TokenEOS())
	plain("[TOOL_RESULTS]42[/TOOL_RESULTS] [THINK]")
	if !slices.Equal(want, prompt.Slice()) {
		t.Fatalf("got %v want %v", prompt.Slice(), want)
	}
}

func TestMistralSamplingDefaults(t *testing.T) {
	lib, ctl := ds4api.NewMockLibraryWithControls()
	eng, err := lib.NewEngine(EngineOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	for _, tc := range []struct {
		id   string
		minP float32
	}{
		{"mistral-5-nano", 0.05},
		{"mistral-5-flash", 0.05},
		{"mistral-5-mini", 0.005},
	} {
		t.Run(tc.id, func(t *testing.T) {
			ctl.SetMistral5(tc.id)
			for _, override := range []struct {
				set         bool
				value, want float32
			}{
				{false, 0.2, tc.minP},
				{true, 0, 0},
				{true, 0.005, 0.005},
				{true, 0.1, 0.1},
			} {
				sampling := ds4api.SamplingOptions{Temperature: 1, TopP: 1, MinP: override.value, MinPSet: override.set}
				opts := GenerateOptions{ThinkMode: ThinkHigh, ModelSampling: &sampling}
				got := opts.ResolveSampling(eng)
				if got.MinP != override.want || got.Temperature != 1 || got.TopP != 1 {
					t.Errorf("min-p %g (set=%t): got %+v, want min-p %g", override.value, override.set, got, override.want)
				}
			}
		})
	}
}
