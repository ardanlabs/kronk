package parsers

import (
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
	"strings"
)

// ParameterValue preserves strings verbatim. Nonstring schemas use JSON, and
// unions try a matching JSON value before falling back to a declared string.
func ParameterValue(family, raw string, tools []D, name, key string) (any, error) {
	var schema D
	for _, tool := range tools {
		function, _ := tool["function"].(D)
		if function["name"] == name {
			parameters, _ := function["parameters"].(D)
			properties, _ := parameters["properties"].(D)
			schema, _ = properties[key].(D)
			break
		}
	}
	types := parameterTypes(schema)
	if len(types) == 0 || len(types) == 1 && types[0] == "string" {
		return raw, nil
	}
	var value any
	if json.Valid([]byte(raw)) {
		decoder := json.NewDecoder(strings.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&value); err != nil {
			return nil, fmt.Errorf("%s: decode parameter %q: %w", family, key, err)
		}
		for _, ty := range types {
			switch v := value.(type) {
			case map[string]any:
				if ty == "object" {
					return value, nil
				}
			case []any:
				if ty == "array" {
					return value, nil
				}
			case json.Number:
				if ty == "number" {
					return value, nil
				}
				if n, ok := new(big.Rat).SetString(v.String()); ty == "integer" && ok && n.IsInt() {
					return value, nil
				}
			case bool:
				if ty == "boolean" {
					return value, nil
				}
			case nil:
				if ty == "null" {
					return nil, nil
				}
			}
		}
	}
	if slices.Contains(types, "string") {
		return raw, nil
	}
	return nil, fmt.Errorf("%s: parameter %q does not match its declared type", family, key)
}

func parameterTypes(schema D) []string {
	var types []string
	switch value := schema["type"].(type) {
	case string:
		types = append(types, value)
	case []string:
		types = append(types, value...)
	case []any:
		for _, item := range value {
			if ty, ok := item.(string); ok {
				types = append(types, ty)
			}
		}
	}
	for _, key := range []string{"oneOf", "anyOf"} {
		switch variants := schema[key].(type) {
		case []D:
			for _, property := range variants {
				types = append(types, parameterTypes(property)...)
			}
		case []any:
			for _, variant := range variants {
				if property, ok := variant.(D); ok {
					types = append(types, parameterTypes(property)...)
				}
			}
		}
	}
	return types
}
