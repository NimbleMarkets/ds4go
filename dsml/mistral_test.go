package dsml

import (
	"strings"
	"testing"
)

func TestMistralCalls(t *testing.T) {
	const calls = `[TOOL_CALLS]read[ARGS]{"path":"[TOOL_CALLS]","nested":{"x":"</s>"}}[TOOL_CALLS]list[ARGS]{}`
	for _, prefix := range []string{"", "[THINK]"} {
		text := prefix + "plan[/THINK]ok" + calls + "</s>"
		for split := 0; split <= len(text); split++ {
			d := NewStreamDecoderSyntax(SyntaxMistral5, true)
			events := d.Write(text[:split])
			events = append(events, d.Write(text[split:])...)
			tail, msg, err := d.Close()
			if err != nil || msg.Content != "ok" || msg.ReasoningContent != "plan" || len(msg.ToolCalls) != 2 {
				t.Fatalf("split %d: %+v %v", split, msg, err)
			}
			var reasoning, content string
			count := 0
			for _, e := range append(events, tail...) {
				switch e.Type {
				case EventReasoningDelta:
					reasoning += e.Delta
				case EventContentDelta:
					content += e.Delta
				case EventToolCallEnd:
					if e.Index != count || e.Arguments != msg.ToolCalls[count].Arguments {
						t.Fatalf("event: %+v", e)
					}
					count++
				}
			}
			if count != 2 || reasoning != "plan" || content != "ok" {
				t.Fatalf("split %d: %q %q %d", split, reasoning, content, count)
			}
			if got, err := RenderToolCallsSyntax(SyntaxMistral5, msg.ToolCalls); err != nil || got != calls {
				t.Fatalf("replay %q: %v", got, err)
			}
		}
	}
}
func TestMistralMalformedSuffix(t *testing.T) {
	for _, bad := range []string{"[TOOL_CALLS]a[ARGS]{}[TOOL_CALLS]b[ARGS]{", "[TOOL_CALLS]a[ARGS][]", "[TOOL_CALLS]bad name[ARGS]{}", "[TOOL_CALLS]a[ARGS]{} trailing"} {
		d := NewStreamDecoderSyntax(SyntaxMistral5, false)
		var events []StreamEvent
		for _, c := range bad {
			events = append(events, d.Write(string(c))...)
		}
		tail, msg, err := d.Close()
		if err != nil || len(msg.ToolCalls) != 0 || msg.Content != bad || msg.MalformedReason == "" {
			t.Fatalf("parsed %+v %v", msg, err)
		}
		var raw strings.Builder
		for _, e := range append(events, tail...) {
			if e.Type != EventContentDelta {
				t.Fatalf("leaked event %+v", e)
			}
			raw.WriteString(e.Delta)
		}
		if raw.String() != bad {
			t.Fatal(raw.String())
		}
	}
}

func TestMistralOnlyCallsAfterReasoningAndBeforeEOS(t *testing.T) {
	for _, text := range []string{"[THINK][TOOL_CALLS]read[ARGS]{}", "done</s>[TOOL_CALLS]read[ARGS]{}"} {
		d := NewStreamDecoderSyntax(SyntaxMistral5, false)
		events := d.Write(text)
		tail, msg, err := d.Close()
		if err != nil || len(msg.ToolCalls) > 0 {
			t.Fatalf("%q: %+v %v", text, msg, err)
		}
		for _, event := range append(events, tail...) {
			if event.Type != EventContentDelta && event.Type != EventReasoningDelta {
				t.Fatalf("unexpected event %+v", event)
			}
		}
	}
}
