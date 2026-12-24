package model

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hybridgroup/yzma/pkg/llama"
)

func TestRenderMediaOrder(t *testing.T) {
	a, b := []byte("first"), []byte("second")
	d := D{
		"bos_token": "", "eos_token": "",
		"messages": []D{{"content": a}, {"content": []any{"", b}}},
	}
	original := d.Clone()
	const first = `{{ messages[0].content }}`
	const second = `{{ messages[1].content }}`
	const literal = `<__media_literal__>`
	render := func(script string, want [][]byte) promptPlan {
		t.Helper()
		m := Model{log: noopLog, projFile: "vision", template: Template{Script: literal + script}}
		prompt, media, err := m.applyRequestJinjaTemplate(t.Context(), d)
		if !reflect.DeepEqual(d, original) {
			t.Fatal("render changed source messages")
		}
		if want == nil {
			if err == nil || media != nil {
				t.Fatalf("script %q: got %v, %v, want rejected render", script, media, err)
			}
			return promptPlan{}
		}
		if err != nil {
			t.Fatal(err)
		}
		if !slices.EqualFunc(media, want, bytes.Equal) {
			t.Fatalf("bitmap payload order: got %q, want %q", media, want)
		}
		if got := strings.ReplaceAll(prompt.text, prompt.mediaMarker, "#"); got != literal+"#\n#\n" {
			t.Fatalf("normalized prompt: got %q, want literal and two markers", got)
		}
		plan, err := buildPromptPlanTokens(prompt.text, prompt.mediaMarker, media, 0, false, func(string) []llama.Token { return nil })
		if err != nil {
			t.Fatal(err)
		}
		for i, payload := range want {
			if plan.units[i].media != sha256.Sum256(payload) || !bytes.Equal(plan.mediaBytes[i], payload) {
				t.Errorf("plan media %d does not match bitmap order", i)
			}
		}
		return plan
	}
	forward := render(first+second, [][]byte{a, b})
	reverse := render(second+first, [][]byte{b, a})
	if forward.hasPrefix(reverse) || !forward.equal(render(first+second, [][]byte{a, b})) {
		t.Error("cache identity must distinguish payload order but not private tags")
	}
	render(first+first, nil)
	render(second, nil)
}

func TestTemplateToolPolicy(t *testing.T) {
	vocab := grammarTestVocab(t)
	tools := []D{{"type": "function", "function": D{"name": "lookup"}}}
	for _, imc := range []bool{false, true} {
		m := Model{
			log:      noopLog,
			vocab:    vocab,
			cfg:      Config{PtrIncrementalCache: &imc, PtrContextWindow: new(256)},
			template: Template{Script: `{{ tool_choice }}{% if tools %}:tools{% endif %}{% if chat_template_kwargs.tools %}:nested{% endif %}`},
		}
		for _, choice := range []string{"", "none", "required"} {
			d := D{
				"messages":             []D{{"role": "user", "content": "hello"}},
				"chat_template_kwargs": D{"tool_choice": "required", "tools": tools},
			}
			if choice != "" {
				d["tool_choice"] = choice
			}
			if choice == "none" {
				d["tools"] = tools
			}
			var prepared preparedChat
			err := m.prepareChat(t.Context(), d, false, time.Now(), &prepared)
			if choice == "required" {
				if !errors.Is(err, ErrInvalidRequest) {
					t.Errorf("nested tools satisfied required: got %v, want invalid request", err)
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			s := slot{job: &chatJob{d: prepared.d}}
			s.configureTools()
			if s.requiredTools != nil || s.suppressTools != (choice == "none") || prepared.d["tools"] != nil {
				t.Fatalf("IMC %t choice %q: template arguments changed slot policy", imc, choice)
			}
			want := "required:tools:nested"
			if choice == "none" {
				want = "none"
			}
			if prepared.prompt.text != want || !reflect.DeepEqual(prepared.d["chat_template_kwargs"], d["chat_template_kwargs"]) {
				t.Errorf("IMC %t: got %q, want %q and intact nested arguments", imc, prepared.prompt.text, want)
			}
		}
	}
}

func TestIMCTextFallbackUsesActualTokens(t *testing.T) {
	m := Model{
		log:      noopLog,
		vocab:    grammarTestVocab(t),
		cfg:      Config{PtrIncrementalCache: new(true)},
		template: Template{Script: `{% if add_generation_prompt %}actual request{% else %}different prefix{% endif %}`},
	}
	want := llama.Tokenize(m.vocab, "actual request", m.addBOSToken, true)
	m.cfg.PtrContextWindow = new(len(want) + 1)
	for _, readOnly := range []bool{false, true} {
		d := D{"messages": []D{{"role": "user", "content": "hello"}}}
		params := Params{MaxTokens: 3, IMCReadOnly: readOnly}
		prompt, _, cache, err := m.prepareCacheAndPrompt(t.Context(), d, ObjectChatText, time.Now(), params)
		if err != nil || cache.imcTokenPlan || cache.hasIMCReservation() || cache.imcReadTarget != 0 {
			t.Fatalf("read-only %t: expected fallback without reservation, got %v", readOnly, err)
		}
		prepared := preparedChat{object: ObjectChatText, cache: cache, prompt: prompt, params: params}
		if err := m.prepareTextBudget(t.Context(), &prepared); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(prepared.textTokens, want) || !slices.Equal(cache.imcSamplerPromptTokens, want) || &prepared.textTokens[0] != &cache.imcSamplerPromptTokens[0] || prepared.params.MaxTokens != 1 {
			t.Errorf("read-only %t: got %v, budget %d, want shared %v and budget 1", readOnly, prepared.textTokens, prepared.params.MaxTokens, want)
		}
	}
}
