// Package openaiserver implements the shared ds4go serve and example HTTP APIs.
package openaiserver

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/NimbleMarkets/ds4go"
	"github.com/NimbleMarkets/ds4go/ds4api"
	"github.com/NimbleMarkets/ds4go/dsml"
	"github.com/NimbleMarkets/ds4go/internal/cliopts"
	"github.com/NimbleMarkets/ds4go/internal/models"
)

const (
	// maxChatRequestBytes matches upstream ds4-server's 64 MiB HTTP body cap,
	// sized for inline image data URIs.
	maxChatRequestBytes = 64 << 20

	httpReadHeaderTimeout = 10 * time.Second
	httpReadTimeout       = 30 * time.Second
	httpWriteTimeout      = 30 * time.Minute
	httpIdleTimeout       = 120 * time.Second
)

type chatRequest struct {
	PresencePenalty *float32        `json:"presence_penalty,omitempty"`
	RawPrompt       *string         `json:"-"`
	Temperature     *float32        `json:"temperature,omitempty"`
	TopK            *int            `json:"top_k,omitempty"`
	TopP            *float32        `json:"top_p,omitempty"`
	MinP            *float32        `json:"min_p,omitempty"`
	Seed            *uint64         `json:"seed,omitempty"`
	Stop            json.RawMessage `json:"stop,omitempty"`
	IgnoreEOS       bool            `json:"ignore_eos,omitempty"`
	Stream          bool            `json:"stream,omitempty"`
	StreamOptions   struct {
		IncludeUsage bool `json:"include_usage"`
	} `json:"stream_options,omitempty"`
	ToolChoice json.RawMessage `json:"tool_choice,omitempty"`

	Model               string             `json:"model,omitempty"`
	Messages            []chatInputMessage `json:"messages"`
	Tools               []chatTool         `json:"tools,omitempty"`
	MaxTokens           int                `json:"max_tokens"`
	MaxCompletionTokens int                `json:"max_completion_tokens"`
	// ReasoningEffort follows ds4-server: "max", "xhigh"/"high" (ThinkHigh),
	// "medium" (ThinkMedium), "low"/"minimal" (ThinkLow), "none", or null.
	ReasoningEffort json.RawMessage `json:"reasoning_effort,omitempty"`
	// ChatTemplateKwargs carries enable_thinking and reasoning_effort as the
	// Qwen3.8 model card documents them; other keys are ignored. An effort
	// here overrides ReasoningEffort, and enable_thinking false wins.
	ChatTemplateKwargs json.RawMessage `json:"chat_template_kwargs,omitempty"`
}

// thinkModeForRequest resolves the think mode from reasoning_effort and
// chat_template_kwargs the way upstream ds4-server does: the effort names
// map through parseReasoningEffort, enable_thinking false forces ThinkNone,
// and absent or null keeps the server default.
func thinkModeForRequest(req chatRequest) (ds4.ThinkMode, error) {
	return modelThinkMode(req, false)
}

func modelThinkMode(req chatRequest, qwen35 bool) (ds4.ThinkMode, error) {
	effort := serverThinkMode
	if raw := strings.TrimSpace(string(req.ReasoningEffort)); raw != "" && raw != "null" {
		mode, err := parseReasoningEffort(req.ReasoningEffort, qwen35)
		if err != nil {
			return 0, err
		}
		effort = mode
	}
	enabled := !modelAliasDisablesThinking(req.Model)
	if raw := strings.TrimSpace(string(req.ChatTemplateKwargs)); raw != "" && raw != "null" {
		var kwargs map[string]json.RawMessage
		if err := json.Unmarshal(req.ChatTemplateKwargs, &kwargs); err != nil {
			return 0, fmt.Errorf("chat_template_kwargs must be an object: %w", err)
		}
		if v, ok := kwargs["enable_thinking"]; ok {
			if err := json.Unmarshal(v, &enabled); err != nil {
				return 0, fmt.Errorf("chat_template_kwargs.enable_thinking must be a boolean: %w", err)
			}
		}
		if v, ok := kwargs["reasoning_effort"]; ok && strings.TrimSpace(string(v)) != "null" {
			mode, err := parseReasoningEffort(v, qwen35)
			if err != nil {
				return 0, err
			}
			effort = mode
		}
	}
	if !enabled {
		return ds4.ThinkNone, nil
	}
	return effort, nil
}

// parseReasoningEffort maps one reasoning_effort value as ds4-server's
// parse_reasoning_effort_name does.
func parseReasoningEffort(raw json.RawMessage, qwen35 bool) (ds4.ThinkMode, error) {
	var name string
	if err := json.Unmarshal(raw, &name); err != nil {
		return 0, fmt.Errorf("reasoning_effort must be a string: %w", err)
	}
	switch name {
	case "max":
		return ds4.ThinkMax, nil
	case "xhigh":
		if qwen35 {
			return ds4.ThinkMax, nil
		}
		fallthrough
	case "high":
		return ds4.ThinkHigh, nil
	case "medium":
		return ds4.ThinkMedium, nil
	case "low", "minimal":
		// "minimal" is the smallest non-zero effort; "none" disables thinking.
		return ds4.ThinkLow, nil
	case "none":
		return ds4.ThinkNone, nil
	}
	// Numeric strings are think levels, as ds4-server falls back to
	// ds4_think_mode_parse_level for clients that cannot send a number.
	if mode, err := ds4.ParseThinkLevel(name); err == nil {
		return mode, nil
	}
	return 0, fmt.Errorf("unknown reasoning_effort %q", name)
}

type chatMessage struct {
	Role             string         `json:"role"`
	Content          string         `json:"content"`
	ToolCalls        []chatToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string         `json:"tool_call_id,omitempty"`
	ReasoningContent string         `json:"reasoning_content,omitempty"`
}

// chatInputMessage is the request-side message: content may be a string or
// an array of text and image_url parts (ds4.ParseOpenAIContent).
type chatInputMessage struct {
	Role             string          `json:"role"`
	Content          json.RawMessage `json:"content"`
	ToolCalls        []chatToolCall  `json:"tool_calls,omitempty"`
	ToolCallID       string          `json:"tool_call_id,omitempty"`
	ReasoningContent string          `json:"reasoning_content,omitempty"`
}

// clientError marks a request-shaped failure the handler reports as 400.
type clientError struct{ error }

func (e clientError) Unwrap() error { return e.error }

type chatTool struct {
	rawFunction json.RawMessage
	Type        string           `json:"type"`
	Function    chatToolFunction `json:"function"`
}

func (t *chatTool) UnmarshalJSON(data []byte) error {
	var wire struct {
		Type     string          `json:"type"`
		Function json.RawMessage `json:"function"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return err
	}
	*t = chatTool{Type: wire.Type, rawFunction: wire.Function}
	if len(wire.Function) == 0 {
		return nil
	}
	return json.Unmarshal(wire.Function, &t.Function)
}

type chatToolFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Arguments   string          `json:"arguments,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type chatToolCall struct {
	ID       string           `json:"id,omitempty"`
	Type     string           `json:"type,omitempty"`
	Function chatToolFunction `json:"function"`
}

// Run loads the configured engine and serves the HTTP APIs.
func Run(cfg *cliopts.ServerConfig) error {
	if cfg.Ctx < 2 || cfg.Tokens < 1 || cfg.BatchedSession < 0 {
		return errors.New("ctx must be at least 2, tokens positive, and batched-session nonnegative")
	}
	if err := cfg.ValidateCacheFlags(); err != nil {
		return err
	}

	if cfg.Chdir != "" {
		if err := os.Chdir(cfg.Chdir); err != nil {
			return fmt.Errorf("failed to chdir to %s: %w", cfg.Chdir, err)
		}
	}
	cfg.Model = models.NewManager().ResolvePath(cfg.Model)
	opts, err := cfg.EngineOptions()
	if err != nil {
		return err
	}
	var engine *ds4.Engine
	if cfg.Lib != "" {
		lib, err := ds4.Load(cfg.Lib)
		if err != nil {
			return err
		}
		ds4.SetDefaultLibrary(lib)
		engine, err = lib.NewEngine(opts)
		if err != nil {
			return ds4.EnrichEngineOpenError(err)
		}
	} else {
		var err error
		engine, err = ds4.NewEngine(opts)
		if err != nil {
			return err
		}
	}
	defer engine.Close()
	var images *ds4.ImageEncoder
	if engine.HasVision() {
		images = ds4.NewImageEncoder(engine)
	}

	mux := newHandler(engine, images, cfg)
	defer mux.Close()
	if cfg.KVDiskDir != "" {
		namespace, err := cacheNamespace(cfg, opts)
		if err != nil {
			return fmt.Errorf("disk cache identity: %w", err)
		}
		mux.cache, err = openDiskCache(cfg.KVDiskDir, namespace, int64(cfg.KVDiskSpaceMB)*(1<<20))
		if err != nil {
			return fmt.Errorf("open disk cache: %w", err)
		}
		mux.cache.minTokens = cfg.KVCacheMinTokens
	}

	addr := cfg.Addr()
	fmt.Println("listening on http://" + addr)
	return newHTTPServer(addr, mux).ListenAndServe()
}

// parseAssistantMessage splits a completion into content and tool calls
// under the think mode the prompt was rendered with (a non-thinking reply
// has no think markers, so parsing it as thinking would file the answer
// under reasoning) and the engine's tool syntax (V4.1 emits DSML41). An
// unparseable completion is returned as plain content.
func parseAssistantMessage(engine *ds4api.Engine, text string, think ds4.ThinkMode) (chatMessage, error) {
	msg := chatMessage{Role: "assistant", Content: text}
	parsed, err := dsml.ParseCompletionSyntax(ds4.ToolSyntax(engine), text, engine.ThinkModeEnabled(think))
	if err != nil {
		return msg, nil
	}
	msg.Content = parsed.Content
	msg.ReasoningContent = parsed.ReasoningContent
	if len(parsed.ToolCalls) > 0 {
		msg.ToolCalls = make([]chatToolCall, len(parsed.ToolCalls))
		for i, call := range parsed.ToolCalls {
			id, err := newToolCallID()
			if err != nil {
				return chatMessage{}, err
			}
			msg.ToolCalls[i] = chatToolCall{
				ID:   id,
				Type: "function",
				Function: chatToolFunction{
					Name:      call.Name,
					Arguments: call.Arguments,
				},
			}
		}
	}
	return msg, nil
}

// serverThinkMode is the think mode prompts are rendered with unless the
// request sets reasoning_effort. Generation must stop-detect under the same
// mode: with a mismatch the closing think marker ends the completion and the
// client only ever sees empty content.
const serverThinkMode = ds4.ThinkHigh

// generateOptions builds the per-request generation options.
func generateOptions(maxTokens int, think ds4.ThinkMode, ctx context.Context, onToken func(int)) ds4.GenerateOptions {
	return ds4.GenerateOptions{
		MaxTokens: maxTokens,
		StopOnEOS: true,
		ThinkMode: think,
		Context:   ctx,
		OnToken:   onToken,
	}
}

func buildPrompt(engine *ds4.Engine, images *ds4.ImageEncoder, req chatRequest, think ds4.ThinkMode) (*ds4.Prompt, error) {
	tools, err := convertTools(req.Tools)
	if err != nil {
		return nil, clientError{err}
	}
	system, history, err := convertModelMessages(req.Messages, engine.IsQwen435B() || engine.IsMistral5())
	if err != nil {
		return nil, clientError{err}
	}
	if images == nil && historyHasImages(history) {
		return nil, clientError{errors.New("request contains images but no vision encoder is loaded; start with --vision ENCODER.gguf")}
	}
	return ds4.BuildChatPromptMultimodal(engine, images, system, tools, history, think)
}

func historyHasImages(history []ds4.ChatMessage) bool {
	for _, msg := range history {
		for _, part := range msg.Parts {
			if part.Image != nil {
				return true
			}
		}
	}
	return false
}

func decodeChatRequest(w http.ResponseWriter, r *http.Request, maxBytes int64) (chatRequest, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	defer r.Body.Close()

	var req chatRequest
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		return chatRequest{}, err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		if err == nil {
			err = errors.New("request body contains multiple JSON values")
		}
		return chatRequest{}, err
	}
	return req, nil
}

func resolveMaxTokens(req chatRequest, serverLimit int) (int, error) {
	if serverLimit <= 0 {
		return 0, fmt.Errorf("server token limit must be positive")
	}
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = req.MaxCompletionTokens
	}
	if maxTokens <= 0 {
		return serverLimit, nil
	}
	if maxTokens > serverLimit {
		return 0, fmt.Errorf("requested max tokens %d exceeds server limit %d", maxTokens, serverLimit)
	}
	return maxTokens, nil
}

func newHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: httpReadHeaderTimeout,
		ReadTimeout:       httpReadTimeout,
		WriteTimeout:      httpWriteTimeout,
		IdleTimeout:       httpIdleTimeout,
	}
}

func convertTools(tools []chatTool) ([]dsml.Tool, error) {
	out := make([]dsml.Tool, 0, len(tools))
	for _, tool := range tools {
		if tool.Type != "" && tool.Type != "function" {
			return nil, fmt.Errorf("unsupported tool type %q", tool.Type)
		}
		out = append(out, dsml.Tool{
			Name:        tool.Function.Name,
			Description: tool.Function.Description,
			Parameters:  tool.Function.Parameters,
			RawFunction: tool.rawFunction,
		})
	}
	return out, nil
}

func convertMessages(messages []chatInputMessage) (string, []ds4.ChatMessage, error) {
	return convertModelMessages(messages, false)
}

func convertModelMessages(messages []chatInputMessage, preserveSystem bool) (string, []ds4.ChatMessage, error) {
	var systemParts []string
	history := make([]ds4.ChatMessage, 0, len(messages))
	seenCallIDs := map[string]bool{}
	imageCount := 0
	for i, msg := range messages {
		text, parts, err := ds4.ParseOpenAIContent(msg.Content)
		if err != nil {
			return "", nil, fmt.Errorf("message %d: %w", i, err)
		}
		if parts != nil && msg.Role != "user" && msg.Role != "tool" {
			return "", nil, fmt.Errorf("message %d: images are only accepted in user and tool messages", i)
		}
		for _, part := range parts {
			if part.Image != nil {
				imageCount++
			}
		}
		if imageCount > ds4.MaxHTTPImages {
			return "", nil, fmt.Errorf("request has more than %d images", ds4.MaxHTTPImages)
		}
		switch msg.Role {
		case "system", "developer":
			if preserveSystem {
				history = append(history, ds4.ChatMessage{Role: "system", Content: text})
				continue
			}
			if msg.Role == "developer" {
				continue
			}
			if text != "" {
				systemParts = append(systemParts, text)
			}
		case "user":
			history = append(history, ds4.ChatMessage{
				Role:    "user",
				Content: text,
				Parts:   parts,
			})
		case "assistant":
			calls := make([]ds4.ToolCall, len(msg.ToolCalls))
			for i, tc := range msg.ToolCalls {
				if tc.ID != "" {
					seenCallIDs[tc.ID] = true
				}
				calls[i] = ds4.ToolCall{
					ID:        tc.ID,
					Name:      tc.Function.Name,
					Arguments: tc.Function.Arguments,
				}
			}
			history = append(history, ds4.ChatMessage{
				Role:             "assistant",
				Content:          text,
				ReasoningContent: msg.ReasoningContent,
				ToolCalls:        calls,
			})
		case "tool":
			if msg.ToolCallID == "" || !seenCallIDs[msg.ToolCallID] {
				return "", nil, fmt.Errorf("tool message references unknown tool_call_id %q", msg.ToolCallID)
			}
			history = append(history, ds4.ChatMessage{
				Role:       "tool",
				Content:    text,
				Parts:      parts,
				ToolCallID: msg.ToolCallID,
			})
		default:
			// Keep this example permissive for OpenAI-compatible clients that
			// include fields or roles this narrow server does not consume.
		}
	}
	return strings.Join(systemParts, "\n\n"), history, nil
}

func newToolCallID() (string, error) {
	var raw [12]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "call_" + strings.ToLower(hex.EncodeToString(raw[:])), nil
}
