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
	history := []ChatMessage{{Role: "user", Content: "Hi"}, {Role: "assistant", ReasoningContent: "plan", Content: "ok", ToolCalls: []ToolCall{{Name: "read", Arguments: "{}"}}}, {Role: "tool", Content: "42"}}
	prompt, err := BuildChatPrompt(eng, "system", []dsml.Tool{{Name: "read", RawFunction: []byte(`{"name":"read"}`)}}, history, ThinkLow)
	if err != nil {
		t.Fatal(err)
	}
	defer prompt.Free()
	want := wordTokens(t, eng, `<s> [SYSTEM_PROMPT]system[/SYSTEM_PROMPT] [AVAILABLE_TOOLS] [{"type": "function", "function": {"name": "read"}}] [/AVAILABLE_TOOLS] [MODEL_SETTINGS]{"reasoning_effort": "low"}[/MODEL_SETTINGS] [INST]Hi[/INST] [THINK]plan[/THINK]ok[TOOL_CALLS]read[ARGS]{}</s> [TOOL_RESULTS]42[/TOOL_RESULTS] [THINK]`)
	if !slices.Equal(want, prompt.Slice()) {
		t.Fatalf("got %v want %v", prompt.Slice(), want)
	}
}
