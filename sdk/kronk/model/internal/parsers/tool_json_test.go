package parsers_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/deepseek"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/gemma"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/gpt"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/kimi"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/llama"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/mistral"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/qwen"
	"github.com/ardanlabs/kronk/sdk/kronk/model/internal/parsers/toolcall"
)

func TestToolJSONArguments(t *testing.T) {
	for _, family := range []struct {
		parser         parsers.Parser
		prefix, suffix string
	}{
		{deepseek.Parser{}, `<｜DSML｜tool_calls><｜DSML｜invoke name="test"><｜DSML｜parameter name="data" string="false">`, `</｜DSML｜parameter></｜DSML｜invoke></｜DSML｜tool_calls>`},
		{kimi.Parser{}, `<|open|>tools<|sep|><|open|>call tool="test" index="1"<|sep|><|open|>argument key="data" type="object"<|sep|>`, `<|close|>argument<|sep|><|close|>call<|sep|><|close|>tools<|sep|>`},
		{gemma.Parser{}, `call:test{"data":`, `}`},
		{gpt.Parser{}, `.test <|message|>{"data":`, `}`},
		{llama.Parser{}, `{"name":"test","parameters":{"data":`, `}}`},
		{mistral.Parser{}, `[TOOL_CALLS]test[ARGS]{"data":`, `}`},
		{qwen.Parser{}, `{"name":"test","arguments":{"data":`, `}}`},
		{toolcall.Parser{}, `{"name":"test","arguments":{"data":`, `}}`},
	} {
		t.Run(family.parser.Name(), func(t *testing.T) {
			parse := func(input string) []parsers.ResponseToolCall {
				return family.parser.ToolCall(t.Context(), nil, family.prefix+input+family.suffix)
			}
			calls := parse(`{"items":[[],9007199254740993]}`)
			want := map[string]any{"items": []any{[]any{}, json.Number("9007199254740993")}}
			if len(calls) != 1 || calls[0].Status != 0 || !reflect.DeepEqual(calls[0].Function.Arguments["data"], want) {
				t.Errorf("got %+v, want one call with data %#v", calls, want)
			}

			for _, input := range []string{`{"items":[{"x":1,"\u0078":2}]}`, `{"items":[1}}`, `{} {}`} {
				calls := parse(input)
				if len(calls) != 1 || calls[0].Status == 0 {
					t.Errorf("%s: got %+v, want one failed call", input, calls)
				}
			}
		})
	}
}
