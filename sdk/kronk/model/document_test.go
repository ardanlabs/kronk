package model

import (
	"reflect"
	"testing"
)

func TestChatHistoryContentParts(t *testing.T) {
	first := D{"type": "text", "text": "one"}
	second := map[string]any{"type": "text", "text": " two"}
	m := Model{log: noopLog, projFile: "vision", template: Template{Script: `{{ messages[0].content }}`}}
	for _, content := range []any{[]D{first, second}, []any{first, second}, []map[string]any{first, second}} {
		d := D{"messages": []D{{"role": "user", "content": content}}, "bos_token": "", "eos_token": ""}
		got, object, err := m.prepareContext(t.Context(), d.Clone())
		if err != nil || object != ObjectChatText {
			t.Fatalf("%T: got %q, %v, want text", content, object, err)
		}
		prompt, media, err := m.applyRequestJinjaTemplate(t.Context(), got)
		if err != nil || prompt.text != "one two" || len(media) != 0 {
			t.Errorf("%T: got %q, %v, %v, want one two without media", content, prompt.text, media, err)
		}
		if !reflect.DeepEqual(d["messages"].([]D)[0]["content"], content) {
			t.Errorf("%T: caller content changed", content)
		}
	}

	parts := []any{"before", []byte{1, 2}, "after"}
	d := D{"messages": []D{{"role": "user", "content": parts}}}
	if got := m.prepareTextContext(d.Clone()); !reflect.DeepEqual(got, d) {
		t.Errorf("normalized content: got %#v, want %#v", got, d)
	}
}

func TestFormatLogContentPreservesTextPartBoundaries(t *testing.T) {
	tests := []struct {
		name    string
		content any
		want    string
	}{
		{
			name: "typed parts without separator",
			content: []D{
				{"type": "text", "text": "(no output)"},
				{"type": "text", "text": "Command exited with code 0."},
			},
			want: "(2 parts, full text): (no output)Command exited with code 0.",
		},
		{
			name: "typed parts with explicit newline",
			content: []D{
				{"type": "text", "text": "(no output)\n"},
				{"type": "text", "text": "Command exited with code 0."},
			},
			want: "(2 parts, full text): (no output)\nCommand exited with code 0.",
		},
		{
			name:    "normalized parts",
			content: []any{"before", []byte{1, 2}, "after"},
			want:    "(3 parts, 2 media bytes in 1 media parts, full text): beforeafter",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatLogContent(tt.content); got != tt.want {
				t.Errorf("formatLogContent() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestDCloneOwnsNestedJSONContainers(t *testing.T) {
	type namedMap map[string]string
	type namedSlice []string

	nested := map[string]any{"mode": "original"}
	labels := map[string]string{"role": "original"}
	choices := []string{"original"}
	namedLabels := namedMap{"role": "original"}
	namedChoices := namedSlice{"original"}
	d := D{
		"chat_template_kwargs": D{
			"custom":        []any{nested},
			"labels":        labels,
			"choices":       choices,
			"named_labels":  namedLabels,
			"named_choices": namedChoices,
		},
	}

	clone := d.Clone()
	nested["mode"] = "changed"
	labels["role"] = "changed"
	choices[0] = "changed"
	namedLabels["role"] = "changed"
	namedChoices[0] = "changed"
	kwargs := clone["chat_template_kwargs"].(D)
	items := kwargs["custom"].([]any)
	got := items[0].(D)["mode"]
	if got != "original" {
		t.Errorf("nested mode: got %q, want %q", got, "original")
	}
	if got := kwargs["labels"].(map[string]string)["role"]; got != "original" {
		t.Errorf("labels role: got %q, want %q", got, "original")
	}
	if got := kwargs["choices"].([]string)[0]; got != "original" {
		t.Errorf("choices[0]: got %q, want %q", got, "original")
	}
	if got := kwargs["named_labels"].(namedMap)["role"]; got != "original" {
		t.Errorf("named_labels role: got %q, want %q", got, "original")
	}
	if got := kwargs["named_choices"].(namedSlice)[0]; got != "original" {
		t.Errorf("named_choices[0]: got %q, want %q", got, "original")
	}
}
