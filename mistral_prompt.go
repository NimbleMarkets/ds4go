package ds4

import (
	"fmt"
	"strings"

	"github.com/NimbleMarkets/ds4go/dsml"
)

// Tekken v15 places the tools and model settings outside the system turn.
// Assistant history needs separate control and payload tokenization.
func buildMistralPrompt(engine *Engine, images *ImageEncoder, system string, tools []dsml.Tool, history []ChatMessage, think ThinkMode) (_ *Prompt, err error) {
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
	if err := engine.ChatBegin(tokens); err != nil {
		return nil, err
	}
	var systems []string
	if system != "" {
		systems = append(systems, system)
	}
	for _, msg := range history {
		if msg.Role == "system" || msg.Role == "developer" {
			texts, _, err := messageParts(msg)
			if err != nil {
				return nil, err
			}
			systems = append(systems, texts[0])
		}
	}
	if len(systems) > 0 {
		if err := engine.ChatAppendMessage(tokens, "system", strings.Join(systems, "\n\n")); err != nil {
			return nil, err
		}
	}
	if len(tools) > 0 {
		section, err := dsml.MistralToolSchemas(tools)
		if err != nil {
			return nil, err
		}
		if err := engine.AppendTokenized(tokens, "[AVAILABLE_TOOLS]", true); err != nil {
			return nil, err
		}
		if err := engine.AppendTokenized(tokens, section, false); err != nil {
			return nil, err
		}
		if err := engine.AppendTokenized(tokens, "[/AVAILABLE_TOOLS]", true); err != nil {
			return nil, err
		}
	}
	if err := engine.ChatAppendThinkPrefix(tokens, think); err != nil {
		return nil, err
	}
	for _, msg := range history {
		switch msg.Role {
		case "system", "developer", "":
			continue
		case "user", "assistant", "tool":
		default:
			return nil, fmt.Errorf("ds4go: unknown chat role %q", msg.Role)
		}
		texts, imgs, err := messageParts(msg)
		if err != nil {
			return nil, err
		}
		if len(imgs) > 0 {
			if err := appendImageMessage(engine, images, prompt, renderedChatMessage{role: msg.Role, parts: texts, images: imgs}); err != nil {
				return nil, err
			}
			continue
		}
		if msg.Role == "assistant" {
			if err := appendMistralAssistant(engine, tokens, msg.ReasoningContent, texts[0], msg.ToolCalls); err != nil {
				return nil, err
			}
			continue
		}
		if err := engine.ChatAppendMessage(tokens, msg.Role, texts[0]); err != nil {
			return nil, err
		}
	}
	if err := engine.ChatAppendAssistantPrefix(tokens, think); err != nil {
		return nil, err
	}
	return prompt, nil
}

// ChatAppendMessage tokenizes an assistant message as rendered markup. Keep
// quoted control strings in reasoning, replies and JSON literal instead.
func appendMistralAssistant(engine *Engine, tokens *Tokens, reasoning, content string, calls []ToolCall) error {
	var err error
	appendPart := func(text string, control bool) {
		if err == nil && text != "" {
			err = engine.AppendTokenized(tokens, text, control)
		}
	}
	if reasoning != "" {
		appendPart("[THINK]", true)
		appendPart(reasoning, false)
		appendPart("[/THINK]", true)
	}
	appendPart(content, false)
	for _, call := range calls {
		args, callErr := dsml.MistralCallArguments(dsml.ToolCall{Name: call.Name, Arguments: call.Arguments})
		if callErr != nil {
			return callErr
		}
		appendPart("[TOOL_CALLS]", true)
		appendPart(call.Name, false)
		appendPart("[ARGS]", true)
		appendPart(args, false)
	}
	if err != nil {
		return err
	}
	tokens.Push(engine.TokenEOS())
	return nil
}
