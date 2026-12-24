package model

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestNormalizeChatTemplateKwargs(t *testing.T) {
	tests := []struct {
		name         string
		doc          D
		wantThinking bool
		wantCustom   any
		wantErr      bool
	}{
		{
			name: "nested values promoted",
			doc: D{
				"chat_template_kwargs": D{"enable_thinking": false, "custom_mode": "fast"},
			},
			wantThinking: false,
			wantCustom:   "fast",
		},
		{
			name: "top-level value wins",
			doc: D{
				"enable_thinking":      true,
				"chat_template_kwargs": D{"enable_thinking": false},
			},
			wantThinking: true,
		},
		{
			name:    "non-object rejected",
			doc:     D{"chat_template_kwargs": false},
			wantErr: true,
		},
		{
			name:    "self-reference rejected",
			doc:     D{"chat_template_kwargs": D{"chat_template_kwargs": D{}}},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := tt.doc.Clone()
			err := normalizeChatTemplateKwargs(d, nil)
			if tt.wantErr {
				if err == nil {
					t.Fatal("normalizeChatTemplateKwargs: got nil error, want error")
				}
				if !errors.Is(err, ErrInvalidRequest) {
					t.Errorf("normalizeChatTemplateKwargs error: got %v, want ErrInvalidRequest", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("normalizeChatTemplateKwargs: %v", err)
			}
			if got := d["enable_thinking"]; got != tt.wantThinking {
				t.Errorf("enable_thinking: got %v, want %t", got, tt.wantThinking)
			}
			kwargs := d["chat_template_kwargs"].(D)
			if tt.wantCustom != nil && kwargs["custom_mode"] != tt.wantCustom {
				t.Errorf("nested custom_mode: got %v, want %v", kwargs["custom_mode"], tt.wantCustom)
			}
		})
	}
}

func TestNormalizeChatTemplateKwargsMergesModelDefaults(t *testing.T) {
	defaults := D{
		"preserve_thinking": true,
		"custom_mode":       "default",
	}
	d := D{
		"messages": []D{{"role": "user", "content": "hello"}},
		"chat_template_kwargs": D{
			"custom_mode": "request",
		},
	}

	if err := normalizeChatTemplateKwargs(d, defaults); err != nil {
		t.Fatalf("normalizeChatTemplateKwargs: %v", err)
	}

	kwargs := d["chat_template_kwargs"].(D)
	if got := kwargs["preserve_thinking"]; got != true {
		t.Errorf("preserve_thinking: got %v, want true", got)
	}
	if got := kwargs["custom_mode"]; got != "request" {
		t.Errorf("custom_mode: got %v, want request", got)
	}
	if got := defaults["custom_mode"]; got != "default" {
		t.Errorf("default custom_mode mutated: got %v, want default", got)
	}
}

func TestNormalizeChatTemplateKwargsRequestOverridesModelDefault(t *testing.T) {
	d := D{
		"messages": []D{{"role": "user", "content": "hello"}},
		"chat_template_kwargs": D{
			"preserve_thinking": false,
		},
	}

	if err := normalizeChatTemplateKwargs(d, D{"preserve_thinking": true}); err != nil {
		t.Fatalf("normalizeChatTemplateKwargs: %v", err)
	}

	m := Model{log: noopLog,
		template: Template{FileName: "kwargs-default-test", Script: `{{ preserve_thinking }}`}}
	prompt, err := m.applyJinjaTemplate(context.Background(), d)
	if err != nil {
		t.Fatalf("applyJinjaTemplate: %v", err)
	}
	if prompt != "False" {
		t.Errorf("prompt: got %q, want %q", prompt, "False")
	}
}

func TestChatTemplateKwargsAreTemplateOnly(t *testing.T) {
	m := Model{log: noopLog,
		template: Template{FileName: "kwargs-test", Script: `{{ custom_mode }}:{{ temperature }}`}}
	d := D{
		"messages":              []D{{"role": "user", "content": "hello"}},
		"add_generation_prompt": false,
		"bos_token":             "",
		"eos_token":             "",
		"chat_template_kwargs": D{
			"custom_mode": "fast",
			"temperature": 0.1,
		},
	}

	if err := normalizeChatTemplateKwargs(d, nil); err != nil {
		t.Fatalf("normalizeChatTemplateKwargs: %v", err)
	}
	params, err := m.parseParams(context.Background(), d)
	if err != nil {
		t.Fatalf("parseParams: %v", err)
	}
	if params.Temperature == 0.1 {
		t.Error("nested template temperature changed sampling temperature")
	}

	prompt, err := m.applyJinjaTemplate(context.Background(), d)
	if err != nil {
		t.Fatalf("applyJinjaTemplate: %v", err)
	}
	if prompt != "fast:0.1" {
		t.Errorf("prompt: got %q, want %q", prompt, "fast:0.1")
	}
}

func TestChatChoiceCountValidation(t *testing.T) {
	tests := []struct {
		name    string
		value   any
		wantErr bool
	}{
		{name: "omitted"},
		{name: "null", value: nil},
		{name: "one decoded", value: json.Number("1")},
		{name: "one decoded decimal", value: json.Number("1.0")},
		{name: "one decoded exponent", value: json.Number("1e0")},
		{name: "just above one", value: json.Number("1.00000000000000001"), wantErr: true},
		{name: "just below one", value: json.Number("0.99999999999999999"), wantErr: true},
		{name: "one native", value: 1},
		{name: "multiple", value: json.Number("4"), wantErr: true},
		{name: "zero", value: json.Number("0"), wantErr: true},
		{name: "negative", value: -1, wantErr: true},
		{name: "fractional", value: json.Number("1.5"), wantErr: true},
		{name: "string", value: "1", wantErr: true},
		{name: "boolean", value: true, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := D{"messages": []D{{"role": "user", "content": "hello"}}}
			if tt.name != "omitted" {
				d["n"] = tt.value
			}

			err := ValidateChatRequest(d)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidRequest) {
					t.Errorf("ValidateChatRequest: got %v, want ErrInvalidRequest", err)
				}
				return
			}
			if err != nil {
				t.Errorf("ValidateChatRequest: %v", err)
			}
		})
	}
}

func TestChatStopValidationAndParsing(t *testing.T) {
	tests := []struct {
		name    string
		value   any
		want    []string
		wantErr bool
	}{
		{name: "null", value: nil},
		{name: "string", value: "END", want: []string{"END"}},
		{name: "decoded array", value: []any{"A", "B"}, want: []string{"A", "B"}},
		{name: "native array", value: []string{"A", "B"}, want: []string{"A", "B"}},
		{name: "empty", value: "", wantErr: true},
		{name: "too many", value: []any{"1", "2", "3", "4", "5"}, wantErr: true},
		{name: "wrong scalar", value: true, wantErr: true},
		{name: "wrong entry", value: []any{"A", 2}, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := D{"messages": []D{{"role": "user", "content": "hello"}}, "stop": tt.value}
			err := ValidateChatRequest(d)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidRequest) {
					t.Errorf("ValidateChatRequest: got %v, want ErrInvalidRequest", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ValidateChatRequest: %v", err)
			}

			m := Model{log: noopLog}
			params, err := m.parseParams(t.Context(), d)
			if err != nil {
				t.Fatalf("parseParams: %v", err)
			}
			if !reflect.DeepEqual(params.Stop, tt.want) {
				t.Errorf("Stop: got %v, want %v", params.Stop, tt.want)
			}
		})
	}
}

func TestValidateChatRequestStopFromJSON(t *testing.T) {
	tests := []struct {
		name    string
		stop    string
		wantErr bool
	}{
		{name: "empty array", stop: `[]`},
		{name: "null", stop: `null`},
		{name: "string array", stop: `["END"]`},
		{name: "object array", stop: `[{}]`, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := `{"model":"test-model","messages":[{"role":"user","content":"hello"}],"stop":` + tt.stop + `}`
			var request map[string]any
			if err := json.Unmarshal([]byte(body), &request); err != nil {
				t.Fatal(err)
			}

			err := ValidateChatRequest(MapToModelD(request))
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidRequest) {
					t.Fatalf("ValidateChatRequest: got %v, want ErrInvalidRequest", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ValidateChatRequest: got %v, want nil", err)
			}
		})
	}
}

func TestValidateDocumentRejectsFileInput(t *testing.T) {
	tests := []struct {
		name     string
		partType string
	}{
		{name: "chat completions file", partType: "file"},
		{name: "responses input file", partType: "input_file"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := D{
				"messages": []D{
					{
						"role": "user",
						"content": []D{
							{"type": tt.partType},
						},
					},
				},
			}

			var m Model
			_, err := m.validateDocument(context.Background(), d)
			if err == nil {
				t.Fatal("validateDocument: expected error")
			}
			if !errors.Is(err, ErrFileInputsUnsupported) {
				t.Errorf("error: got %v, want ErrFileInputsUnsupported", err)
			}
			if got, want := err.Error(), "validate-document: messages[0].content[0]: file inputs are not currently supported"; got != want {
				t.Errorf("error: got %q, want %q", got, want)
			}
		})
	}
}

func TestValidateMultipartMessages(t *testing.T) {
	for _, size := range []int{1, 256} {
		docs := make([]D, size)
		parts := make([]map[string]any, size)
		items := make([]any, size)
		for i := range size {
			docs[i] = D{"type": "text"}
			parts[i], items[i] = docs[i], docs[i]
		}

		for _, content := range []any{docs, parts, items} {
			d := D{"messages": []D{{"content": "hello"}, {"content": content}}}
			allocs := testing.AllocsPerRun(100, func() {
				if err := ValidateMessages(d); err != nil {
					t.Fatal(err)
				}
			})
			if allocs != 0 {
				t.Errorf("%T size %d: got %v allocations, want 0", content, size, allocs)
			}
		}

		docs[size-1]["type"] = "input_file"
		for _, content := range []any{docs, parts, items} {
			d := D{"messages": []D{{"content": "hello"}, {"content": content}}}
			err := ValidateMessages(d)
			if !errors.Is(err, ErrFileInputsUnsupported) || !strings.Contains(err.Error(), fmt.Sprintf("messages[1].content[%d]", size-1)) {
				t.Errorf("%T: got %v, want file error at message 1 part %d", content, err, size-1)
			}
		}
	}
}

func TestValidateMessages(t *testing.T) {
	tests := []struct {
		name string
		d    D
		want error
	}{
		{
			name: "missing messages",
			d:    D{},
			want: ErrMessagesMissing,
		},
		{
			name: "messages wrong type",
			d:    D{"messages": "invalid"},
			want: ErrMessagesInvalid,
		},
		{
			name: "messages empty",
			d:    D{"messages": []D{}},
			want: ErrMessagesMissing,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateMessages(tt.d)
			if !errors.Is(err, tt.want) {
				t.Fatalf("ValidateMessages: got %v, want %v", err, tt.want)
			}
		})
	}
}

func TestValidateChatRequestToolChoice(t *testing.T) {
	tests := []struct {
		name       string
		toolChoice any
		tools      []D
		include    bool
		wantErr    bool
	}{
		{name: "omitted"},
		{name: "auto", toolChoice: "auto", include: true},
		{name: "none", toolChoice: "none", include: true},
		{
			name:       "required",
			toolChoice: "required",
			tools: []D{
				{"type": "function", "function": D{"name": "get_weather"}},
			},
			include: true,
		},
		{
			name:       "chat function",
			toolChoice: D{"type": "function", "function": D{"name": "get_weather"}},
			tools: []D{
				{"type": "function", "function": D{"name": "get_weather"}},
			},
			include: true,
		},
		{
			name:       "different function",
			toolChoice: D{"type": "function", "function": D{"name": "get_weather"}},
			tools: []D{
				{"type": "function", "function": D{"name": "search"}},
			},
			include: true,
			wantErr: true,
		},
		{name: "required without tools", toolChoice: "required", include: true, wantErr: true},
		{name: "required with malformed tool", toolChoice: "required", tools: []D{{"type": "function"}}, include: true, wantErr: true},
		{name: "bare function name", toolChoice: "get_weather", include: true, wantErr: true},
		{name: "unknown string", toolChoice: "sometimes", include: true, wantErr: true},
		{name: "responses function", toolChoice: D{"type": "function", "name": "get_weather"}, include: true, wantErr: true},
		{name: "missing object name", toolChoice: D{"type": "function"}, include: true, wantErr: true},
		{name: "malformed nested function", toolChoice: D{"type": "function", "function": "get_weather"}, include: true, wantErr: true},
		{name: "unsupported object type", toolChoice: D{"type": "custom", "name": "get_weather"}, include: true, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := D{"messages": []D{{"role": "user", "content": "hello"}}}
			if tt.tools != nil {
				d["tools"] = tt.tools
			}
			if tt.include {
				d["tool_choice"] = tt.toolChoice
			}

			err := ValidateChatRequest(d)
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidRequest) {
					t.Fatalf("ValidateChatRequest: got %v, want ErrInvalidRequest", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ValidateChatRequest: got %v, want nil", err)
			}
		})
	}
}

func TestValidateChatRequestChatTemplateKwargs(t *testing.T) {
	tests := []struct {
		name   string
		kwargs any
	}{
		{name: "non-object", kwargs: false},
		{name: "self-reference", kwargs: D{"chat_template_kwargs": D{}}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := D{
				"messages":             []D{{"role": "user", "content": "hello"}},
				"chat_template_kwargs": tt.kwargs,
			}

			err := ValidateChatRequest(d)
			if !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("ValidateChatRequest: got %v, want ErrInvalidRequest", err)
			}
		})
	}
}

func TestApplyToolChoice(t *testing.T) {
	tools := []D{
		{"type": "function", "function": D{"name": "get_weather"}},
		{"type": "function", "function": D{"name": "search"}},
	}

	t.Run("none removes tools", func(t *testing.T) {
		d := D{"tool_choice": "none", "tools": tools}
		applyToolChoice(d)
		if _, exists := d["tools"]; exists {
			t.Fatal("tools still present")
		}
	})

	t.Run("required preserves tools", func(t *testing.T) {
		d := D{"tool_choice": "required", "tools": tools}
		applyToolChoice(d)
		if got := len(d["tools"].([]D)); got != 2 {
			t.Fatalf("tools: got %d, want 2", got)
		}
	})

	t.Run("function selects one tool", func(t *testing.T) {
		d := D{
			"tool_choice": D{"type": "function", "function": D{"name": "search"}},
			"tools":       tools,
		}
		applyToolChoice(d)

		gotTools := d["tools"].([]D)
		if got := len(gotTools); got != 1 {
			t.Fatalf("tools: got %d, want 1", got)
		}
		function := gotTools[0]["function"].(D)
		if got, want := function["name"], "search"; got != want {
			t.Errorf("function name: got %v, want %v", got, want)
		}

		choice := d["tool_choice"].(D)
		function = choice["function"].(D)
		if got, want := function["name"], "search"; got != want {
			t.Errorf("normalized tool_choice name: got %v, want %v", got, want)
		}
	})
}

func TestToolChoiceAvailableToJinjaTemplate(t *testing.T) {
	tools := []D{
		{"type": "function", "function": D{"name": "get_weather"}},
		{"type": "function", "function": D{"name": "search"}},
	}

	tests := []struct {
		name       string
		toolChoice any
		script     string
		want       string
	}{
		{
			name:       "required includes every tool",
			toolChoice: "required",
			script:     `{{ tool_choice }}:{% for tool in tools %}{{ tool.function.name }},{% endfor %}`,
			want:       "required:get_weather,search,",
		},
		{
			name:       "named choice includes selected tool",
			toolChoice: D{"type": "function", "function": D{"name": "search"}},
			script:     `{{ tool_choice.function.name }}:{% for tool in tools %}{{ tool.function.name }},{% endfor %}`,
			want:       "search:search,",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := D{
				"messages":    []D{{"role": "user", "content": "hello"}},
				"tools":       tools,
				"tool_choice": tt.toolChoice,
			}
			if err := ValidateChatRequest(d); err != nil {
				t.Fatalf("ValidateChatRequest: %v", err)
			}
			applyToolChoice(d)

			m := Model{log: noopLog,
				template: Template{FileName: "tool-choice-test", Script: tt.script}}
			prompt, err := m.applyJinjaTemplate(t.Context(), d)
			if err != nil {
				t.Fatalf("applyJinjaTemplate: %v", err)
			}
			if prompt != tt.want {
				t.Errorf("prompt: got %q, want %q", prompt, tt.want)
			}
		})
	}
}

func TestValidateChatRequestAcceptsStopWithoutLoggingIt(t *testing.T) {
	d := D{
		"messages": []D{{"role": "user", "content": "hello"}},
		"stop":     []string{"END"},
	}

	if err := ValidateChatRequest(d); err != nil {
		t.Fatalf("ValidateChatRequest: %v", err)
	}
	if got := d.String(); strings.Contains(got, "stop") {
		t.Errorf("D.String: got %q, want stop omitted", got)
	}
}
