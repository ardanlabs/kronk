// DO NOT CHANGE THIS CODE WITHOUT TALKING TO BILL FIRST!
// THIS CODE IS WORKING WELL WITH TOOL CALLING CONSISTENCY.

package model

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"os"
	"strings"

	"github.com/ardanlabs/jinja"
	"github.com/hybridgroup/yzma/pkg/llama"
)

// renderedPrompt carries the private placeholder needed to recover media parts
// from this render. The placeholder never participates in token/cache identity.
type renderedPrompt struct {
	text        string
	mediaMarker string
}

func (m *Model) applyRequestJinjaTemplate(ctx context.Context, d D) (renderedPrompt, [][]byte, error) {
	switch m.projFile {
	case "":
		// Text-only: pass D directly to the jinja engine.
		prompt, err := m.applyJinjaTemplate(ctx, d)
		if err != nil {
			return renderedPrompt{}, nil, err
		}
		return renderedPrompt{text: prompt}, nil, nil

	default:
		// Media models: extract []byte content and replace with markers.
		//
		// This function is PURE with respect to the caller-supplied D and its
		// inner message maps. Earlier versions mutated each doc["content"] in
		// place, which caused subtle bugs when the same message map was
		// rendered more than once: the second pass would find no []byte
		// (already replaced with marker text) but the rendered prompt would
		// still contain the markers, producing a marker/bitmap mismatch.
		msgs, ok := d["messages"].([]D)
		if !ok {
			prompt, err := m.applyJinjaTemplate(ctx, d)
			if err != nil {
				return renderedPrompt{}, nil, err
			}
			return renderedPrompt{text: prompt}, nil, nil
		}

		// A fresh placeholder keeps literal marker text in messages, tool
		// arguments and template output separate from actual attachments.
		prefix := "<__media_" + rand.Text() + "_"

		// Bind each payload to a private tag, not its position in the input.
		// Jinja may visit messages in a different order or omit a turn.
		tags := make(map[string][]byte)
		mark := func(payload []byte) string {
			tag := rand.Text()
			tags[tag] = payload
			return prefix + tag + "__>\n"
		}
		renderMsgs := make([]D, len(msgs))

		for i, doc := range msgs {
			content, hasContent := doc["content"]
			if !hasContent {
				renderMsgs[i] = doc
				continue
			}

			switch value := content.(type) {
			case []byte:
				renderMsgs[i] = cloneDocWithContent(doc, mark(value))

			case []any:
				rendered, err := renderNormalizedParts(value, mark, i)
				if err != nil {
					return renderedPrompt{}, nil, err
				}
				renderMsgs[i] = cloneDocWithContent(doc, rendered)

			default:
				renderMsgs[i] = doc
			}
		}

		renderD := maps.Clone(d)
		renderD["messages"] = renderMsgs

		prompt, err := m.renderJinjaTemplate(ctx, renderD)
		if err != nil {
			return renderedPrompt{}, nil, err
		}

		return bindRenderedMedia(prompt, prefix, tags)
	}
}

// bindRenderedMedia consumes each tag exactly once. Only the common delimiter
// survives into native preparation and the cache plan, never the random tag.
func bindRenderedMedia(prompt, prefix string, tags map[string][]byte) (renderedPrompt, [][]byte, error) {
	if len(tags) == 0 {
		return renderedPrompt{text: prompt}, nil, nil
	}

	marker := prefix + "_>"
	var text strings.Builder
	text.Grow(len(prompt))
	media := make([][]byte, 0, len(tags))
	for {
		before, after, found := strings.Cut(prompt, prefix)
		text.WriteString(before)
		if !found {
			break
		}
		tag, rest, complete := strings.Cut(after, "__>")
		payload, ok := tags[tag]
		if !complete || !ok {
			return renderedPrompt{}, nil, errors.New("apply-request-jinja-template: duplicate or invalid media tag")
		}
		delete(tags, tag)
		media = append(media, payload)
		text.WriteString(marker)
		prompt = rest
	}
	if len(tags) != 0 {
		return renderedPrompt{}, nil, errors.New("apply-request-jinja-template: missing media tag")
	}

	return renderedPrompt{text: text.String(), mediaMarker: marker}, media, nil
}

func (m *Model) applyJinjaTemplate(ctx context.Context, d map[string]any) (string, error) {
	return m.renderJinjaTemplate(ctx, maps.Clone(d))
}

// renderJinjaTemplate owns the top-level map. Nested request data is read-only.
func (m *Model) renderJinjaTemplate(ctx context.Context, d map[string]any) (string, error) {
	messages, _ := d["messages"].([]D)

	addGenerationPrompt, ok := d["add_generation_prompt"].(bool)
	if !ok {
		addGenerationPrompt = true
	}

	m.log(ctx, "applyJinjaTemplate", "template", m.template.FileName, "messages", len(messages), "add_generation_prompt", addGenerationPrompt)

	if m.template.Script == "" {
		return "", errors.New("apply-jinja-template: no template found")
	}

	// Compile template once and reuse across all requests.
	m.templateOnce.Do(func() {
		tmpl, err := jinja.Compile(m.template.Script)
		m.compiledTmpl = &compiledTemplate{tmpl: tmpl, err: err}
	})

	if m.compiledTmpl.err != nil {
		return "", fmt.Errorf("apply-jinja-template: failed to parse template: %w", m.compiledTmpl.err)
	}

	// vLLM/SGLang carry model-specific template variables in this object.
	// Unpack them into the render context without overriding explicit top-level
	// Kronk fields. Explicit suppression must not restore nested tools after
	// applyToolChoice has removed the top-level declarations.
	if kwargs, ok := d["chat_template_kwargs"].(D); ok {
		if d["tool_choice"] == "none" {
			kwargs = maps.Clone(kwargs)
			delete(kwargs, "tools")
			d["chat_template_kwargs"] = kwargs
		}
		for key, value := range kwargs {
			if _, exists := d[key]; !exists {
				d[key] = value
			}
		}
	}

	// Ensure add_generation_prompt is set (default true if not specified).
	// This tells the Jinja template to append the assistant role prefix at the
	// end of the prompt, signaling the model to generate a response. When caching
	// messages (IMC), we set this to false so the cached tokens form a valid
	// prefix that can be extended with additional messages in subsequent requests.
	if _, ok := d["add_generation_prompt"]; !ok {
		d["add_generation_prompt"] = true
	}

	// Provide bos_token and eos_token from the model vocabulary. Templates
	// like gemma-4 require these to produce a valid prompt. When the tokenizer
	// already prepends BOS (addBOSToken=true), we set bos_token to empty to
	// avoid a double-BOS that corrupts inference.
	if _, ok := d["bos_token"]; !ok {
		if m.addBOSToken {
			d["bos_token"] = ""
		} else {
			d["bos_token"] = tokenText(m.vocab, llama.VocabBOS(m.vocab))
		}
	}
	if _, ok := d["eos_token"]; !ok {
		d["eos_token"] = tokenText(m.vocab, llama.VocabEOS(m.vocab))
	}

	s, err := m.compiledTmpl.tmpl.Render(d)
	if err != nil {
		return "", fmt.Errorf("apply-jinja-template: failed to execute template: %w", err)
	}

	return s, nil
}

// cloneDocWithContent returns a shallow clone of doc with content replaced.
// Used to avoid mutating the caller's message map when injecting media markers.
func cloneDocWithContent(doc D, content any) D {
	out := make(D, len(doc))
	maps.Copy(out, doc)
	out["content"] = content
	return out
}

// renderNormalizedParts flattens text and tagged attachments for Jinja.
func renderNormalizedParts(parts []any, mark func([]byte) string, msgIdx int) (string, error) {
	var b strings.Builder

	for j, part := range parts {
		switch v := part.(type) {
		case string:
			b.WriteString(v)

		case []byte:
			b.WriteString(mark(v))

		default:
			return "", fmt.Errorf("apply-request-jinja-template: message[%d].content[%d] has unsupported part type %T", msgIdx, j, part)
		}
	}

	return b.String(), nil
}

// tokenText converts a token ID to its string representation.
func tokenText(vocab llama.Vocab, token llama.Token) string {
	buf := make([]byte, 128)
	n := llama.TokenToPiece(vocab, token, buf, 0, true)
	if n < 0 {
		return ""
	}
	return string(buf[:n])
}

func readJinjaTemplate(fileName string) (string, error) {
	data, err := os.ReadFile(fileName)
	if err != nil {
		return "", fmt.Errorf("read-jinja-template: failed to read file: %w", err)
	}

	return string(data), nil
}
