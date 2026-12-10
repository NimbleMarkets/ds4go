package ds4

import (
	"fmt"
	"strings"

	"github.com/NimbleMarkets/ds4go/dsml"
)

// Qwen4-35B tokenizes every protocol field separately. Payloads containing
// literal role or thinking markers must always use the ordinary tokenizer.
func buildQwen35Prompt(engine *Engine, images *ImageEncoder, system string, tools []dsml.Tool, history []ChatMessage, think ThinkMode) (_ *Prompt, err error) {
	tokens, err := engine.NewTokens(nil)
	if err != nil {
		return nil, err
	}
	prompt := &Prompt{Tokens: tokens}
	defer func() {
		if err != nil {
			prompt.Free()
		}
	}()
	var writeErr error
	segment := func(text string, control bool) {
		if writeErr == nil && text != "" {
			writeErr = engine.AppendTokenized(tokens, text, control)
		}
	}
	const end = "<|im_end|>\n"
	segment("<|im_start|>system\n", true)
	segment(engine.Qwen4ReasoningEffortText(think), false)
	if len(tools) != 0 {
		schemas, err := dsml.QwenToolSchemas(tools)
		if err != nil {
			return nil, err
		}
		segment("\n\n", true)
		segment("# Tools\n\nYou may call one or more functions to assist with the user query.\n\nYou are provided with function signatures within <tools></tools> XML tags:\n<tools>\n", true)
		for _, schema := range schemas {
			segment(schema, false)
			segment("\n", true)
		}
		segment("</tools>\n\nIf you choose to call a function, use exactly this format:\n", true)
		segment("<tool_call>\n", true)
		segment("<function={function-name}>\n<parameter={parameter-name}>\n{parameter-value}\n</parameter>\n</function>\n", false)
		segment("</tool_call>", true)
	}
	segment(end, true)
	if system != "" {
		segment("<|im_start|>system\n", true)
		segment(system, false)
		segment(end, true)
	}
	for _, msg := range history {
		if msg.Role == "" {
			continue
		}
		texts, imgs, err := messageParts(msg)
		if err != nil {
			return nil, err
		}
		if len(imgs) > 0 {
			if writeErr != nil {
				return nil, writeErr
			}
			if err := appendImageMessage(engine, images, prompt, renderedChatMessage{role: msg.Role, parts: texts, images: imgs}); err != nil {
				return nil, err
			}
			continue
		}
		switch msg.Role {
		case "system", "user", "tool":
			segment("<|im_start|>"+msg.Role+"\n", true)
			segment(texts[0], false)
			if msg.Role == "tool" {
				segment("\n", true)
			}
		case "assistant":
			segment("<|im_start|>assistant\n", true)
			segment("<think>", true)
			segment(strings.Trim(msg.ReasoningContent, " \t\n\v\f\r"), false)
			segment("</think>", true)
			segment(strings.Trim(texts[0], " \t\n\v\f\r"), false)
			for _, call := range msg.ToolCalls {
				body, err := dsml.Qwen35CallBody(dsml.ToolCall{Name: call.Name, Arguments: call.Arguments})
				if err != nil {
					return nil, err
				}
				segment("<tool_call>\n", true)
				segment(body, false)
				segment("</tool_call>", true)
			}
		default:
			return nil, fmt.Errorf("ds4go: unsupported chat role %q", msg.Role)
		}
		segment(end, true)
	}
	segment("<|im_start|>assistant\n", true)
	segment("<think>", true)
	if !engine.ThinkModeEnabled(think) {
		segment("</think>", true)
	}
	if writeErr != nil {
		return nil, writeErr
	}
	return prompt, nil
}
