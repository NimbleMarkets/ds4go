package dsml

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// reNearMissMarker matches tag-shaped DSML markers with sampling defects:
// a misspelled marker body (<｜DSMI｜invoke, <｜DSLI｜parameter) or ASCII
// vertical bars (<|DSML|tool_calls). Anchoring on "<", the bars, and a
// known element name keeps it from ever touching ordinary prose.
var reNearMissMarker = regexp.MustCompile(`<(/?)[｜|]?DS[A-Za-z]{0,3}[｜|](tool_calls|invoke|parameter)`)

// normalizeMarkers rewrites near-miss DSML markers to the canonical
// <｜DSML｜...> form. Models occasionally sample a corrupted marker token
// (e.g. ｜DSMI｜ for ｜DSML｜) inside an otherwise perfect tool call;
// without normalization the whole block silently degrades to plain
// content and the call never executes.
func normalizeMarkers(text string) string {
	return reNearMissMarker.ReplaceAllString(text, "<${1}｜DSML｜${2}")
}

type dsmlSyntax struct {
	toolStart   string
	toolEnd     string
	invokeStart string
	invokeEnd   string
	paramStart  string
	paramEnd    string
}

var dsmlSyntaxes = []dsmlSyntax{
	{
		toolStart:   "<" + dsmlMarker + toolCallsBlockName + ">",
		toolEnd:     toolCallsEndToken,
		invokeStart: invokeStartToken,
		invokeEnd:   invokeEndToken,
		paramStart:  parameterStartToken,
		paramEnd:    parameterEndToken,
	},
	{
		toolStart:   "<" + dsmlMarkerShort + toolCallsBlockName + ">",
		toolEnd:     "</" + dsmlMarkerShort + toolCallsBlockName + ">",
		invokeStart: "<" + dsmlMarkerShort + "invoke",
		invokeEnd:   "</" + dsmlMarkerShort + "invoke>",
		paramStart:  "<" + dsmlMarkerShort + "parameter",
		paramEnd:    "</" + dsmlMarkerShort + "parameter>",
	},
	{
		toolStart:   "<tool_calls>",
		toolEnd:     "</tool_calls>",
		invokeStart: "<invoke",
		invokeEnd:   "</invoke>",
		paramStart:  "<parameter",
		paramEnd:    "</parameter>",
	},
}

// dsml41Syntaxes are DeepSeek V4.1's spaced tags (upstream DS41_* markers)
// and the missing-bar near miss the agent also accepts.
var dsml41Syntaxes = []dsmlSyntax{
	{
		toolStart:   "<" + dsmlMarker + " calls>",
		toolEnd:     "</" + dsmlMarker + " calls>",
		invokeStart: "<" + dsmlMarker + " invoke",
		invokeEnd:   "</" + dsmlMarker + " invoke>",
		paramStart:  "<" + dsmlMarker + " parameter",
		paramEnd:    "</" + dsmlMarker + " parameter>",
	},
	{
		toolStart:   "<" + dsmlMarkerShort + " calls>",
		toolEnd:     "</" + dsmlMarkerShort + " calls>",
		invokeStart: "<" + dsmlMarkerShort + " invoke",
		invokeEnd:   "</" + dsmlMarkerShort + " invoke>",
		paramStart:  "<" + dsmlMarkerShort + " parameter",
		paramEnd:    "</" + dsmlMarkerShort + " parameter>",
	},
}

// syntaxTable returns the tag forms a syntax parses and renders. Each
// DSML dialect is strict about its own forms, as upstream's per-syntax
// forms tables are.
func syntaxTable(syntax Syntax) []dsmlSyntax {
	if syntax == SyntaxDSML41 {
		return dsml41Syntaxes
	}
	return dsmlSyntaxes
}

// ParseCompletion parses one assistant completion (raw model output) into a
// ParsedMessage.
//
// When thinking is true, DSML is executable only after the final </think>.
// If the model has not closed thinking yet, the text is returned as reasoning
// and no tool calls are parsed. The completion may end either with the explicit
// <｜end▁of▁sentence｜> marker or simply at end-of-input.
func ParseCompletion(text string, thinking bool) (ParsedMessage, error) {
	return ParseCompletionSyntax(SyntaxDSML, text, thinking)
}

// ParseCompletionSyntax is [ParseCompletion] for an explicit tool-call markup
// syntax. Input is assumed complete. For Mistral generation that can hit a
// token limit, use [StreamDecoder.CloseWithStop] to validate the turn boundary.
func ParseCompletionSyntax(syntax Syntax, text string, thinking bool) (ParsedMessage, error) {
	if syntax == SyntaxMistral5 {
		return parseMistral(text, thinking, true), nil
	}
	if syntax == SyntaxGLM {
		return parseGLMCompletion(text, thinking)
	}
	if syntax == SyntaxQwen {
		return parseQwenCompletion(text, thinking)
	}
	// Normalizing up front means all offsets (including the Exact replay
	// block) refer to the canonical text. Replaying canonical markers in
	// place of a sampled typo costs at most a prompt-cache miss on that
	// turn; leaving the typo costs the entire tool call.
	text = normalizeMarkers(text)

	msg := ParsedMessage{Role: "assistant"}
	searchFrom := 0
	contentBase := 0

	if thinking {
		if end := lastStructuralIndex(text, thinkingEndToken); end >= 0 {
			msg.ReasoningContent = strings.TrimSpace(strings.TrimPrefix(text[:end], "<think>"))
			searchFrom = end + len(thinkingEndToken)
			contentBase = searchFrom
		} else {
			msg.ReasoningContent = strings.TrimSpace(strings.TrimPrefix(text, "<think>"))
			return msg, nil
		}
	}

	start, rawStart, syn, implicit, ok := findToolBlockStartSyntax(syntax, text, searchFrom)
	if !ok {
		_, content, _ := readUntilStop(contentBase, text, []string{eosToken})
		content = strings.TrimSpace(content)
		if contentHasStrayMarker(content) {
			return rawCompletionMessage(text, "DSML markup outside a valid tool_calls block", thinking), nil
		}
		msg.Content = content
		return msg, nil
	}
	if eos := indexFrom(text, contentBase, eosToken); eos >= 0 && eos < start {
		content := strings.TrimSpace(text[contentBase:eos])
		if contentHasStrayMarker(content) {
			return rawCompletionMessage(text, "DSML markup outside a valid tool_calls block", thinking), nil
		}
		msg.Content = content
		return msg, nil
	}

	msg.Content = strings.TrimSpace(text[contentBase:rawStart])
	calls, end, rawBlock, err := parseToolCalls(start, rawStart, text, syn, implicit)
	if err != nil {
		return rawCompletionMessage(text, err.Error(), thinking), nil
	}
	if !implicit {
		// Exact replay is only valid for a full tool_calls block. An implicit
		// (wrapper-less) block must leave Exact empty so the replay store never
		// rejects it; the call re-renders canonically instead.
		for i := range calls {
			calls[i].Exact = rawBlock
		}
	}
	msg.ToolCalls = calls

	_, trailing, _ := readUntilStop(end, text, []string{eosToken})
	if strings.TrimSpace(trailing) != "" {
		return rawCompletionMessage(text, "unexpected text after the tool_calls block", thinking), nil
	}
	return msg, nil
}

// contentHasStrayMarker reports whether content (already normalized) carries a
// DSML control marker that escaped a valid tool_calls block. Such a marker in
// the user-facing reply means the model emitted malformed markup; surfacing it
// lets the tool loop ask for a corrected call. eosToken / assistant markers do
// not contain "<｜DSML｜", so they never match.
func contentHasStrayMarker(content string) bool {
	return strings.Contains(content, "<"+dsmlMarker) ||
		strings.Contains(content, "</"+dsmlMarker) ||
		strings.Contains(content, "<"+dsmlMarkerShort) ||
		strings.Contains(content, "</"+dsmlMarkerShort)
}

// rawCompletionMessage is the fallback for completions whose tool stanza could
// not be parsed: the raw text becomes plain content and reason records why the
// stanza degraded.
//
// The thinking split is preserved. Folding the whole completion into Content
// would lose the reasoning block and show the user raw <think> markers as the
// assistant's reply, and markup left inside a closed think block is reasoning
// rather than an executable call -- the same rule upstream ds4 applies in
// "server: recover truncated DSML tool calls".
func rawCompletionMessage(text, reason string, thinking bool) ParsedMessage {
	msg := ParsedMessage{Role: "assistant", MalformedReason: reason}
	base := 0
	if thinking {
		if end := lastStructuralIndex(text, thinkingEndToken); end >= 0 {
			msg.ReasoningContent = strings.TrimSpace(strings.TrimPrefix(text[:end], thinkingStartToken))
			base = end + len(thinkingEndToken)
		} else {
			// Thinking never closed: the whole completion is reasoning.
			msg.ReasoningContent = strings.TrimSpace(strings.TrimPrefix(text, thinkingStartToken))
			return msg
		}
	}
	_, content, _ := readUntilStop(base, text, []string{eosToken})
	msg.Content = strings.TrimSpace(content)
	return msg
}

func findToolBlockStart(text string, from int) (start int, rawStart int, syn dsmlSyntax, implicit bool, ok bool) {
	return findToolBlockStartSyntax(SyntaxDSML, text, from)
}

// findToolBlockStartSyntax is findToolBlockStart over one syntax's tag forms.
func findToolBlockStartSyntax(syntax Syntax, text string, from int) (start int, rawStart int, syn dsmlSyntax, implicit bool, ok bool) {
	table := syntaxTable(syntax)
	best := -1
	var bestSyn dsmlSyntax
	bestImplicit := false
	consider := func(pos int, candidate dsmlSyntax, imp bool) {
		if pos >= 0 && (best < 0 || pos < best) {
			best = pos
			bestSyn = candidate
			bestImplicit = imp
		}
	}
	for _, candidate := range table {
		consider(indexFrom(text, from, candidate.toolStart), candidate, false)
	}
	// A bare invoke with no enclosing tool_calls wrapper is an implicit
	// single-call block. "Earliest match wins" means a well-formed block still
	// selects its toolStart, which precedes the invoke.
	for _, candidate := range table {
		pos := from
		for {
			pos = indexFrom(text, pos, candidate.invokeStart)
			if pos < 0 {
				break
			}
			if hasTagPrefix(text[pos:], candidate.invokeStart) {
				consider(pos, candidate, true)
				break
			}
			pos += len(candidate.invokeStart)
		}
	}
	if best < 0 {
		return 0, 0, dsmlSyntax{}, false, false
	}
	raw := best
	if raw >= 2 && text[raw-2:raw] == "\n\n" {
		raw -= 2
	}
	return best, raw, bestSyn, bestImplicit, true
}

// parseToolCalls parses a complete tool-calls block beginning at the opening
// "<...tool_calls>" tag. rawStart is the byte offset to preserve for exact
// replay, including any leading "\n\n" separator.
func parseToolCalls(start int, rawStart int, text string, syn dsmlSyntax, implicit bool) (calls []ToolCall, newIndex int, rawBlock string, err error) {
	index := start
	if !implicit {
		if !strings.HasPrefix(text[index:], syn.toolStart) {
			return nil, index, "", fmt.Errorf("dsml: malformed tool_calls start")
		}
		index += len(syn.toolStart)
	}

	for {
		index = skipASCIIWhitespace(text, index)
		if !implicit && strings.HasPrefix(text[index:], syn.toolEnd) {
			index += len(syn.toolEnd)
			return calls, index, text[rawStart:index], nil
		}
		if !hasTagPrefix(text[index:], syn.invokeStart) {
			if implicit && len(calls) > 0 {
				// Implicit block ends at the first non-invoke content.
				return calls, index, text[rawStart:index], nil
			}
			return nil, index, "", fmt.Errorf("dsml: malformed tool call separator or invoke start")
		}

		tagEnd := strings.IndexByte(text[index:], '>')
		if tagEnd < 0 {
			return nil, index, "", fmt.Errorf("dsml: unterminated invoke header")
		}
		tag := text[index : index+tagEnd+1]
		name, ok := dsmlAttr(tag, "name")
		if !ok || name == "" {
			return nil, index, "", fmt.Errorf("dsml: malformed invoke header: %q", tag)
		}
		index += tagEnd + 1

		args := newOrderedArgs()
		for {
			index = skipASCIIWhitespace(text, index)
			if strings.HasPrefix(text[index:], syn.invokeEnd) {
				index += len(syn.invokeEnd)
				break
			}
			if !hasTagPrefix(text[index:], syn.paramStart) {
				return nil, index, "", fmt.Errorf("dsml: malformed parameter start")
			}
			tagEnd = strings.IndexByte(text[index:], '>')
			if tagEnd < 0 {
				return nil, index, "", fmt.Errorf("dsml: unterminated parameter header")
			}
			tag = text[index : index+tagEnd+1]
			paramName, ok := dsmlAttr(tag, "name")
			if !ok || paramName == "" {
				return nil, index, "", fmt.Errorf("dsml: malformed parameter: %q", tag)
			}
			isStringText, ok := dsmlAttr(tag, "string")
			if !ok {
				isStringText = "true"
			}
			isString := isStringText != "false"

			valueStart := index + tagEnd + 1
			valueEnd := strings.Index(text[valueStart:], syn.paramEnd)
			if valueEnd < 0 {
				return nil, index, "", fmt.Errorf("dsml: unterminated parameter")
			}
			raw := text[valueStart : valueStart+valueEnd]
			if isString {
				args.set(paramName, unescapeToolText(raw, syn.paramEnd), true)
			} else {
				args.set(paramName, raw, false)
			}
			index = valueStart + valueEnd + len(syn.paramEnd)
		}

		argsJSON := args.buildJSON()
		if !json.Valid([]byte(argsJSON)) {
			return nil, index, "", fmt.Errorf("dsml: tool %q produced invalid arguments JSON: %s", name, argsJSON)
		}
		calls = append(calls, ToolCall{Name: name, Arguments: argsJSON})
	}
}

func skipASCIIWhitespace(text string, index int) int {
	for index < len(text) {
		switch text[index] {
		case ' ', '\t', '\n', '\r':
			index++
		default:
			return index
		}
	}
	return index
}

// hasTagPrefix reports whether s begins with an open tag whose element name is
// exactly prefix — that is, prefix is followed by a tag delimiter (end of tag
// or attribute whitespace) rather than more name characters. This keeps
// "<｜DSML｜invokeX" from matching the "<｜DSML｜invoke" opener. Note that prefix
// includes any leading "<" (callers pass text[index:] already positioned at the opener).
func hasTagPrefix(s, prefix string) bool {
	if !strings.HasPrefix(s, prefix) || len(s) == len(prefix) {
		return false
	}
	switch s[len(prefix)] {
	case '>', ' ', '\t', '\r', '\n':
		return true
	default:
		return false
	}
}

func dsmlAttr(tag string, name string) (string, bool) {
	pat := name + `="`
	pos := strings.Index(tag, pat)
	if pos < 0 {
		return "", false
	}
	start := pos + len(pat)
	end := strings.IndexByte(tag[start:], '"')
	if end < 0 {
		return "", false
	}
	return dsmlUnescapeText(tag[start : start+end]), true
}

// orderedArgs accumulates tool-call arguments in emission order and renders
// them as a JSON object string.
type orderedArgs struct {
	keys   []string
	values map[string]string // key -> JSON-encoded value fragment
}

func newOrderedArgs() *orderedArgs {
	return &orderedArgs{values: map[string]string{}}
}

// set records one argument. When isString is true the raw value is encoded as
// a JSON string; otherwise it is taken to be a JSON literal already.
func (a *orderedArgs) set(name, raw string, isString bool) {
	if _, seen := a.values[name]; !seen {
		a.keys = append(a.keys, name)
	}
	if isString {
		a.values[name] = toJSONString(raw)
	} else {
		a.values[name] = raw
	}
}

// buildJSON renders the accumulated arguments as a JSON object string, preserving
// emission order.
func (a *orderedArgs) buildJSON() string {
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range a.keys {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(toJSONString(k))
		b.WriteString(": ")
		b.WriteString(a.values[k])
	}
	b.WriteByte('}')
	return b.String()
}
