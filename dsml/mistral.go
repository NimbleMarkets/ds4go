package dsml

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

const mistralCall = "[TOOL_CALLS]"

// MistralToolSchemas returns the JSON array between the two AVAILABLE_TOOLS
// markers. Tokenize it as ordinary text so schema strings cannot add controls.
func MistralToolSchemas(tools []Tool) (string, error) {
	for _, tool := range tools {
		if !validMistralName(tool.Name) {
			return "", fmt.Errorf("dsml: invalid Mistral tool name %q", tool.Name)
		}
	}
	schemas, err := QwenToolSchemas(tools)
	if err != nil {
		return "", err
	}
	return "[" + strings.Join(schemas, ", ") + "]", nil
}

func validMistralName(name string) bool {
	return name != "" && !strings.ContainsAny(name, "[ \t\r\n\v\f")
}

// MistralCallArguments validates a replayed call and formats its argument
// object for Tekken. Tokenize the result and the name as ordinary text.
func MistralCallArguments(call ToolCall) (string, error) {
	args := strings.TrimSpace(call.Arguments)
	if args == "" {
		args = "{}"
	}
	if !validMistralName(call.Name) || args[0] != '{' || !json.Valid([]byte(args)) {
		return "", fmt.Errorf("dsml: invalid Mistral call %q or arguments", call.Name)
	}
	if formatted, ok := canonicalJSON(args); ok {
		return formatted, nil
	}
	return args, nil
}

func renderMistralCalls(calls []ToolCall) (string, error) {
	var b strings.Builder
	for _, call := range calls {
		args, err := MistralCallArguments(call)
		if err != nil {
			return "", err
		}
		b.WriteString(mistralCall + call.Name + "[ARGS]" + args)
	}
	return b.String(), nil
}

// Read one JSON object at a time so marker text inside a string stays literal.
func mistralCalls(text string) ([]ToolCall, bool) {
	var calls []ToolCall
	for text != "" {
		rest, ok := strings.CutPrefix(text, mistralCall)
		if !ok {
			return nil, false
		}
		head, args, ok := strings.Cut(rest, "[ARGS]")
		name := strings.TrimSpace(head)
		args = strings.TrimLeft(args, " \r\n\t")
		if !ok || !validMistralName(name) || !strings.HasPrefix(args, "{") {
			return nil, false
		}
		dec := json.NewDecoder(strings.NewReader(args))
		var raw json.RawMessage
		if dec.Decode(&raw) != nil {
			return nil, false
		}
		calls = append(calls, ToolCall{Name: name, Arguments: string(raw)})
		text = strings.TrimLeft(args[dec.InputOffset():], " \r\n\t")
	}
	return calls, true
}

func parseMistral(text string, thinking, modelStopped bool) ParsedMessage {
	msg := ParsedMessage{Role: "assistant"}
	// An EOS before the first call ends the reply. Inside a call the JSON
	// decoder owns the argument bytes, including any literal EOS text.
	if end := strings.Index(text, "</s>"); end >= 0 && !strings.Contains(text[:end], mistralCall) {
		text = text[:end]
	} else {
		text = strings.TrimSuffix(text, "</s>")
	}
	body, opened := strings.CutPrefix(text, "[THINK]")
	if opened || thinking {
		reason, content, closed := strings.Cut(body, "[/THINK]")
		msg.ReasoningContent = reason
		if !closed {
			return msg
		}
		body = content
	}
	msg.Content = body
	if i := strings.Index(body, mistralCall); i >= 0 {
		if !modelStopped {
			msg.MalformedReason = "missing end of turn after Mistral tool call"
		} else if calls, ok := mistralCalls(body[i:]); ok {
			msg.Content = body[:i]
			msg.ToolCalls = calls
		} else {
			msg.MalformedReason = "expected a tool name and [ARGS] JSON object"
		}
	}
	return msg
}

// Adjacent calls have no closing marker. Keep the entire suffix until EOS
// so a truncated final object cannot cause earlier calls to be executed.
func (d *StreamDecoder) processMistral() (events []StreamEvent) {
	if d.state == stateDone {
		return nil
	}
	if len(d.buf) == len(d.fullText) {
		open := []byte("[THINK]")
		if !d.finalPass && bytes.HasPrefix(open, d.buf) {
			return nil
		}
		if bytes.HasPrefix(d.buf, open) {
			d.state = stateThinking
			d.buf = d.buf[len(open):]
		}
	}
	if d.state != stateInToolCalls {
		if end := bytes.Index(d.buf, []byte("</s>")); end >= 0 && !bytes.Contains(d.buf[:end], []byte(mistralCall)) {
			d.buf = d.buf[:end]
			d.finalPass = true
			defer func() { d.state = stateDone }()
		}
	}
	if d.state == stateThinking {
		if i := bytes.Index(d.buf, []byte("[/THINK]")); i >= 0 {
			d.emitReasoning(&events, string(d.buf[:i]))
			d.buf = d.buf[i+len("[/THINK]"):]
			d.state = stateContent
		} else {
			d.emitReasoning(&events, d.mistralText("[/THINK]"))
			return events
		}
	}
	if d.state == stateContent {
		if i := bytes.Index(d.buf, []byte(mistralCall)); i >= 0 {
			d.emitContent(&events, string(d.buf[:i]))
			d.buf = d.buf[i:]
			d.state = stateInToolCalls
		} else {
			d.emitContent(&events, d.mistralText(mistralCall))
			return events
		}
	}
	// Only the generator can distinguish a stop token from literal EOS text.
	return events
}

func (d *StreamDecoder) closeMistral(events []StreamEvent, modelStopped bool) ([]StreamEvent, ParsedMessage, error) {
	msg := parseMistral(string(d.fullText), d.thinking, modelStopped)
	if d.state == stateInToolCalls && len(msg.ToolCalls) == 0 {
		d.emitContent(&events, strings.TrimSuffix(string(d.buf), "</s>"))
	}
	for i, c := range msg.ToolCalls {
		events = append(events,
			StreamEvent{Type: EventToolCallStart, Index: i, Name: c.Name},
			StreamEvent{Type: EventToolCallArgumentsDelta, Index: i, Delta: c.Arguments},
			StreamEvent{Type: EventToolCallEnd, Index: i, Arguments: c.Arguments},
		)
	}
	d.buf = nil
	d.state = stateDone
	return events, msg, nil
}

// Hold only a partial marker across writes.
func (d *StreamDecoder) mistralText(marker string) string {
	n := len(d.buf)
	if !d.finalPass {
		for _, m := range []string{marker, "</s>"} {
			for k := min(len(m)-1, len(d.buf)); k > 0; k-- {
				if bytes.HasSuffix(d.buf, []byte(m[:k])) {
					n = min(n, len(d.buf)-k)
					break
				}
			}
		}
	}
	text := string(d.buf[:n])
	d.buf = d.buf[n:]
	return text
}
