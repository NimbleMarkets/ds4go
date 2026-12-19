package ds4

import (
	"fmt"
	"strings"

	"github.com/NimbleMarkets/ds4go/dsml"
)

// Tekken v15 places the tools and model settings outside the system turn.
// libds4 handles the role delimiters, including EOS after each assistant turn.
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
		content := texts[0]
		if msg.Role == "assistant" {
			if msg.ReasoningContent != "" {
				content = "[THINK]" + msg.ReasoningContent + "[/THINK]" + content
			}
			calls, err := renderToolCallsSyntax(dsml.SyntaxMistral5, msg.ToolCalls)
			if err != nil {
				return nil, err
			}
			content += calls
		}
		if err := engine.ChatAppendMessage(tokens, msg.Role, content); err != nil {
			return nil, err
		}
	}
	if err := engine.ChatAppendAssistantPrefix(tokens, think); err != nil {
		return nil, err
	}
	return prompt, nil
}
