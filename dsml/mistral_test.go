package dsml

import (
	"strings"
	"testing"
)

func TestMistralCalls(t *testing.T) {
	const calls = `[TOOL_CALLS]read[ARGS]{"path":"[TOOL_CALLS]","nested":{"x":"</s>"}}[TOOL_CALLS]list[ARGS]{}`
	const replay = `[TOOL_CALLS]read[ARGS]{"path": "[TOOL_CALLS]", "nested": {"x": "</s>"}}[TOOL_CALLS]list[ARGS]{}`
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
			if msg.ToolCalls[0].Arguments != `{"path":"[TOOL_CALLS]","nested":{"x":"</s>"}}` {
				t.Fatal("sampled arguments changed")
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
			if got, err := RenderToolCallsSyntax(SyntaxMistral5, msg.ToolCalls); err != nil || got != replay {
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
		tail, msg, err := d.CloseWithStop(true)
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

func TestMistralCallGroupRequiresModelStop(t *testing.T) {
	const calls = `[TOOL_CALLS]delete[ARGS]{"path":"a"}`
	standalone := NewStreamDecoderSyntax(SyntaxMistral5, false)
	standalone.Write(calls)
	if events, msg, err := standalone.Close(); err != nil || msg.MalformedReason == "" || len(msg.ToolCalls) != 0 || len(events) != 1 || events[0].Type != EventContentDelta {
		t.Fatalf("missing end marker: %+v %+v %v", msg, events, err)
	}
	for _, stopped := range []bool{false, true} {
		d := NewStreamDecoderSyntax(SyntaxMistral5, false)
		events := d.Write("reply" + calls)
		if len(events) != 1 || events[0].Type != EventContentDelta || events[0].Delta != "reply" {
			t.Fatalf("premature events: %+v", events)
		}
		tail, msg, err := d.CloseWithStop(stopped)
		if err != nil {
			t.Fatal(err)
		}
		if stopped {
			if len(msg.ToolCalls) != 1 || len(tail) != 3 || tail[2].Type != EventToolCallEnd {
				t.Fatalf("complete: %+v %+v", msg, tail)
			}
		} else if len(msg.ToolCalls) != 0 || msg.MalformedReason == "" || msg.Content != "reply"+calls || len(tail) != 1 || tail[0].Type != EventContentDelta || tail[0].Delta != calls {
			t.Fatalf("truncated: %+v %+v", msg, tail)
		}
	}
}
