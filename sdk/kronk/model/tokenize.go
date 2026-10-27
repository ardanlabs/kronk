package model

import (
	"context"
	"fmt"
	"time"

	"github.com/hybridgroup/yzma/pkg/llama"
)

// TokenizeIDs returns the model vocabulary's token IDs for non-empty input.
// It does not apply a chat template or add BOS or other special tokens. Model
// control tokens already present in input (such as formatted Gemma text) are
// parsed as special tokens, not ordinary text. Whitespace is preserved.
// Cancellation is checked before and after the synchronous native tokenizer;
// an in-progress native call cannot be interrupted.
func (m *Model) TokenizeIDs(ctx context.Context, input string) ([]int32, error) {
	if input == "" {
		return nil, fmt.Errorf("%w: tokenize-ids: expected non-empty input", ErrInvalidRequest)
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("tokenize-ids: %w", err)
	}

	tokens := llama.Tokenize(m.vocab, input, false, true)
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("tokenize-ids: %w", err)
	}

	ids := make([]int32, len(tokens))
	for i, token := range tokens {
		ids[i] = int32(token)
	}

	return ids, nil
}

// Tokenize returns the token count for a text input.
//
// Supported options in d:
//   - input (string): the text to tokenize (required)
//   - apply_template (bool): if true, wrap input as a user message and apply
//     the model's chat template before tokenizing (default: false)
//   - add_generation_prompt (bool): when apply_template is true, controls whether
//     the assistant role prefix is appended (model default, otherwise true)
//
// Templated counts use Chat's configured template arguments, thinking and
// reasoning effort for a single user message. Raw counts ignore the prefix flag.
func (m *Model) Tokenize(ctx context.Context, d D) (TokenizeResponse, error) {
	input, ok := d["input"].(string)
	if !ok || input == "" {
		return TokenizeResponse{}, fmt.Errorf("%w: tokenize: missing or invalid input parameter (expected non-empty string)", ErrInvalidRequest)
	}

	if err := m.beginActiveOperation(); err != nil {
		return TokenizeResponse{}, fmt.Errorf("tokenize: %w", err)
	}
	defer m.endActiveOperation()

	text := input

	flag, exists := d["apply_template"]
	applyTemplate, ok := flag.(bool)
	if exists && !ok {
		return TokenizeResponse{}, fmt.Errorf("%w: tokenize: apply_template must be a boolean", ErrInvalidRequest)
	}

	if applyTemplate {
		templateCtx := D{
			"messages": []D{
				{
					"role":    RoleUser,
					"content": input,
				},
			},
		}

		if v, exists := d["add_generation_prompt"]; exists {
			if _, ok := v.(bool); !ok {
				return TokenizeResponse{}, fmt.Errorf("%w: tokenize: add_generation_prompt must be a boolean", ErrInvalidRequest)
			}
			templateCtx["add_generation_prompt"] = v
		}

		if _, err := m.prepareChatDocument(ctx, templateCtx); err != nil {
			return TokenizeResponse{}, fmt.Errorf("tokenize: %w", err)
		}

		prompt, err := m.applyJinjaTemplate(ctx, templateCtx)
		if err != nil {
			return TokenizeResponse{}, fmt.Errorf("tokenize: apply-template: %w", err)
		}

		text = prompt
	}

	if err := ctx.Err(); err != nil {
		return TokenizeResponse{}, err
	}

	tokens := llama.Tokenize(m.vocab, text, m.addBOSToken, true)

	tr := TokenizeResponse{
		Object:  "tokenize",
		Created: time.Now().Unix(),
		Model:   m.responseModelID(),
		Tokens:  len(tokens),
	}

	return tr, nil
}
