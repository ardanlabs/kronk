package model

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

func TestParseStopFromJSON(t *testing.T) {
	tests := []struct {
		name        string
		body        string
		want        []string
		wantInvalid bool
	}{
		{name: "empty array", body: `{"stop":[]}`},
		{name: "null", body: `{"stop":null}`},
		{name: "string array", body: `{"stop":["END"]}`, want: []string{"END"}},
		{name: "object array", body: `{"stop":[{}]}`, wantInvalid: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var request map[string]any
			if err := json.Unmarshal([]byte(tt.body), &request); err != nil {
				t.Fatal(err)
			}

			got, err := parseStop(MapToModelD(request)["stop"])
			if tt.wantInvalid {
				if !errors.Is(err, ErrInvalidRequest) {
					t.Fatalf("parseStop error = %v, want ErrInvalidRequest", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("parseStop = %q, want %q", got, tt.want)
			}
		})
	}
}
