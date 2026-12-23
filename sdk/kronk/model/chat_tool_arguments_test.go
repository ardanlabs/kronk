package model

import (
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func BenchmarkDeserializeToolCallArguments(b *testing.B) {
	for _, n := range []int{1, 32, 128} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			calls := make([]D, n)
			for i := range calls {
				calls[i] = D{"function": D{"arguments": `{"id":123}`}}
			}
			messages := []D{{"role": "assistant", "tool_calls": calls}}
			b.ReportAllocs()
			for b.Loop() {
				deserializeToolCallArguments(D{"messages": messages})
			}
		})
	}
}

func TestDeserializeMixedToolArguments(t *testing.T) {
	args := []string{`{`, `{"city":"Austin"}`, `"{\"city\":\"Seattle\"}"`, `[]`}
	calls := make([]D, len(args))
	for i, arg := range args {
		calls[i] = D{"function": D{"arguments": arg}}
	}
	d := D{"messages": []D{{"role": "assistant", "tool_calls": calls}}}
	original := d.Clone()
	got := deserializeToolCallArguments(d)["messages"].([]D)[0]["tool_calls"].([]D)
	if !reflect.DeepEqual(d, original) {
		t.Error("changed the original history")
	}
	for i, want := range []any{args[0], map[string]any{"city": "Austin"}, map[string]any{"city": "Seattle"}, args[3]} {
		if value := got[i]["function"].(D)["arguments"]; !reflect.DeepEqual(value, want) {
			t.Errorf("call %d: got %#v, want %#v", i, value, want)
		}
	}
}

func TestDeserializeToolCallArguments(t *testing.T) {
	want := map[string]any{"location": "New York City, NY"}

	doubleEncoded, err := json.Marshal(ToolCallArguments(want))
	if err != nil {
		t.Fatalf("marshal tool call arguments: %v", err)
	}

	tests := []struct {
		name      string
		arguments string
		want      map[string]any
	}{
		{
			name:      "json object text",
			arguments: `{"location":"New York City, NY"}`,
			want:      want,
		},
		{
			name:      "json string containing object text",
			arguments: string(doubleEncoded),
			want:      want,
		},
		{
			name:      "null",
			arguments: "null",
			want:      nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := D{
				"messages": []D{
					{
						"role": "assistant",
						"tool_calls": []D{
							{
								"type": "function",
								"function": D{
									"name":      "get_weather",
									"arguments": tt.arguments,
								},
							},
						},
					},
				},
			}

			got := deserializeToolCallArguments(d)
			messages := got["messages"].([]D)
			toolCalls := messages[0]["tool_calls"].([]D)
			function := toolCalls[0]["function"].(D)
			arguments, ok := function["arguments"].(map[string]any)
			if !ok {
				t.Fatalf("arguments type = %T, want map[string]any", function["arguments"])
			}

			if !reflect.DeepEqual(arguments, tt.want) {
				t.Errorf("arguments = %#v, want %#v", arguments, tt.want)
			}
		})
	}
}

func TestDeserializeToolCallArgumentsPreservesJSONNumbers(t *testing.T) {
	const arguments = `{"small":120000,"million":1000000,"large":9007199254740993}`

	doubleEncoded, err := json.Marshal(ToolCallArguments{
		"small":   json.Number("120000"),
		"million": json.Number("1000000"),
		"large":   json.Number("9007199254740993"),
	})
	if err != nil {
		t.Fatalf("marshal tool call arguments: %v", err)
	}

	tests := []struct {
		name      string
		arguments string
	}{
		{name: "json object text", arguments: arguments},
		{name: "json string containing object text", arguments: string(doubleEncoded)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := D{
				"messages": []D{
					{
						"role": "assistant",
						"tool_calls": []D{
							{
								"function": D{
									"name":      "run_job",
									"arguments": tt.arguments,
								},
							},
						},
					},
				},
			}

			got := deserializeToolCallArguments(d)
			messages := got["messages"].([]D)
			toolCalls := messages[0]["tool_calls"].([]D)
			function := toolCalls[0]["function"].(D)
			gotArguments := function["arguments"].(map[string]any)

			for name, want := range map[string]string{
				"small":   "120000",
				"million": "1000000",
				"large":   "9007199254740993",
			} {
				number, ok := gotArguments[name].(json.Number)
				if !ok {
					t.Fatalf("arguments[%q] type: got %T, want json.Number", name, gotArguments[name])
				}
				if got := number.String(); got != want {
					t.Errorf("arguments[%q]: got %q, want %q", name, got, want)
				}
			}
		})
	}
}

func TestToolCallArgumentsUnmarshalJSONPreservesNumbers(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{
			name:  "string encoded",
			input: `"{\"million\":1000000,\"large\":9007199254740993}"`,
		},
		{
			name:  "object",
			input: `{"million":1000000,"large":9007199254740993}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var arguments ToolCallArguments
			if err := json.Unmarshal([]byte(tt.input), &arguments); err != nil {
				t.Fatalf("unmarshal tool call arguments: %v", err)
			}

			for name, want := range map[string]string{
				"million": "1000000",
				"large":   "9007199254740993",
			} {
				number, ok := arguments[name].(json.Number)
				if !ok {
					t.Fatalf("arguments[%q] type: got %T, want json.Number", name, arguments[name])
				}
				if got := number.String(); got != want {
					t.Errorf("arguments[%q]: got %q, want %q", name, got, want)
				}
			}
		})
	}
}

func TestToolCallArgumentsMarshalNilAsEmptyObject(t *testing.T) {
	var arguments ToolCallArguments

	data, err := json.Marshal(arguments)
	if err != nil {
		t.Fatalf("marshal tool call arguments: %v", err)
	}
	if got, want := string(data), `"{}"`; got != want {
		t.Errorf("arguments: got %q, want %q", got, want)
	}
}

func TestToolNumbersRenderWithoutPrecisionLoss(t *testing.T) {
	m := Model{log: noopLog,
		template: Template{
			FileName: "number-preservation-test",
			Script:   `{{ tools[0] | tojson }}|{{ messages[0].tool_calls[0].function.arguments.million | string }}|{{ messages[0].tool_calls[0].function.arguments.large | string }}`,
		}}

	d := D{
		"messages": []D{
			{
				"role": "assistant",
				"tool_calls": []D{
					{
						"function": D{
							"name":      "run_job",
							"arguments": `{"million":1000000,"large":9007199254740993}`,
						},
					},
				},
			},
		},
		"tools": []D{
			{
				"type": "function",
				"function": D{
					"name": "run_job",
					"parameters": D{
						"type": "object",
						"properties": D{
							"timeout": D{"type": "integer", "default": json.Number("1000000")},
							"ticket":  D{"type": "integer", "default": json.Number("9007199254740993")},
						},
					},
				},
			},
		},
		"add_generation_prompt": false,
		"bos_token":             "",
		"eos_token":             "",
	}

	d = deserializeToolCallArguments(d)
	prompt, err := m.applyJinjaTemplate(context.Background(), d)
	if err != nil {
		t.Fatalf("applyJinjaTemplate: %v", err)
	}

	for _, want := range []string{"1000000", "9007199254740993"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt: got %q, want value %q", prompt, want)
		}
	}
	for _, unwanted := range []string{"1e+06", "9.007199254740992e+15", "9007199254740992"} {
		if strings.Contains(prompt, unwanted) {
			t.Errorf("prompt: got %q, unwanted value %q", prompt, unwanted)
		}
	}
}

func TestDeserializeToolCallArgumentsPreservesToolHistory(t *testing.T) {
	const request = `{
		"messages": [
			{
				"role": "assistant",
				"content": "Checking both locations.",
				"tool_calls": [
					{
						"id": "call_1",
						"type": "function",
						"function": {
							"name": "get_weather",
							"arguments": "{\"location\":\"Austin\",\"days\":2}"
						}
					},
					{
						"id": "call_2",
						"type": "function",
						"function": {
							"name": "get_weather",
							"arguments": "{\"location\":\"Seattle\",\"days\":3}"
						}
					}
				]
			},
			{
				"role": "tool",
				"tool_call_id": "call_1",
				"name": "get_weather",
				"content": "sunny"
			}
		]
	}`

	var wire map[string]any
	if err := json.Unmarshal([]byte(request), &wire); err != nil {
		t.Fatalf("unmarshal request: %v", err)
	}

	d := MapToModelD(wire)
	got := deserializeToolCallArguments(d)

	messages, ok := got["messages"].([]D)
	if !ok {
		t.Fatalf("messages type: got %T, want []D", got["messages"])
	}

	toolCalls, ok := messages[0]["tool_calls"].([]D)
	if !ok {
		t.Fatalf("tool_calls type: got %T, want []D", messages[0]["tool_calls"])
	}

	for i, want := range []struct {
		id       string
		name     string
		location string
		days     json.Number
	}{
		{id: "call_1", name: "get_weather", location: "Austin", days: json.Number("2")},
		{id: "call_2", name: "get_weather", location: "Seattle", days: json.Number("3")},
	} {
		if toolCalls[i]["id"] != want.id {
			t.Errorf("tool_calls[%d].id: got %q, want %q", i, toolCalls[i]["id"], want.id)
		}
		if toolCalls[i]["type"] != "function" {
			t.Errorf("tool_calls[%d].type: got %q, want %q", i, toolCalls[i]["type"], "function")
		}

		function := toolCalls[i]["function"].(D)
		if function["name"] != want.name {
			t.Errorf("tool_calls[%d].function.name: got %q, want %q", i, function["name"], want.name)
		}

		arguments, ok := function["arguments"].(map[string]any)
		if !ok {
			t.Fatalf("tool_calls[%d].function.arguments type: got %T, want map[string]any", i, function["arguments"])
		}
		if arguments["location"] != want.location {
			t.Errorf("tool_calls[%d].function.arguments.location: got %q, want %q", i, arguments["location"], want.location)
		}
		if arguments["days"] != want.days {
			t.Errorf("tool_calls[%d].function.arguments.days: got %v, want %v", i, arguments["days"], want.days)
		}
	}

	toolResult := messages[1]
	if toolResult["role"] != "tool" ||
		toolResult["tool_call_id"] != "call_1" ||
		toolResult["name"] != "get_weather" ||
		toolResult["content"] != "sunny" {
		t.Errorf("tool result changed: got %#v", toolResult)
	}
}
