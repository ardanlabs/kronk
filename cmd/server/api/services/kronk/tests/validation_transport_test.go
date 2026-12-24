package chatapi_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/cmd/server/app/domain/msgsapp"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/apitest"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/errs"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/mux"
)

func Test_API_MessagesValidation(t *testing.T) {
	// No pool: invalid requests must be rejected before model acquisition.
	api := newTransportAPI(t, mux.Config{})
	for _, stream := range []string{"false", "true"} {
		var table []apitest.Table
		for i, body := range []string{
			`{"model":"test","max_tokens":1,"stream":` + stream + `}`,
			`{"model":"test","max_tokens":1,"messages":[{"role":"user","content":"hello"}],"stop_sequences":["END"],"stream":` + stream + `}`,
			`{"model":"test","max_tokens":1,"messages":[{"role":"user","content":"hello"}],"stream":` + stream + `}{"second":true}`,
			`{"model":"test","max_tokens":1,"messages":[{"role":"user","content":"hello"}],"stream":` + stream + `}42`,
			`{"model":"test","max_tokens":1,"messages":[{"role":"user","content":"hello"}],"stream":` + stream + `} trailing-garbage`,
			`{"model":"test","max_tokens":-1,"messages":[{"role":"user","content":"hello"}],"stream":` + stream + `}`,
			`{"model":"test","max_tokens":1,"messages":[{"role":"system","content":"hello"}],"stream":` + stream + `}`,
			`{"model":"test","max_tokens":1,"messages":[{"role":"user","content":{}}],"stream":` + stream + `}`,
			`{"model":"test","max_tokens":1,"messages":[{"role":"user","content":"hello"}],"system":42,"stream":` + stream + `}`,
			`{"max_tokens":1,"stream":` + stream + `} ` + "\n\t",
		} {
			table = append(table, apitest.Table{
				Name: fmt.Sprintf("invalid-body-%d", i), URL: "/v1/messages", Method: http.MethodPost,
				RawBody: []byte(body), StatusCode: http.StatusBadRequest,
				GotResp: &msgsapp.ErrorResponse{},
				ExpResp: &msgsapp.ErrorResponse{Type: "error", Error: msgsapp.ErrorDetail{Type: "invalid_request_error"}},
				CmpFunc: func(got, exp any) string {
					g, e := got.(*msgsapp.ErrorResponse), exp.(*msgsapp.ErrorResponse)
					if g.Type != e.Type || g.Error.Type != e.Error.Type || g.Error.Message == "" {
						return fmt.Sprintf("invalid error response: %+v", g)
					}
					if strings.Contains(body, "stop_sequences") && g.Error.Message != "stop_sequences is not supported" {
						return fmt.Sprintf("stop sequences: got %q, want unsupported error", g.Error.Message)
					}
					return ""
				},
				ResponseCmpFunc: func(header http.Header, body []byte) string {
					if diff := jsonContentType(header, body); diff != "" {
						return diff
					}
					if id := header.Get("request-id"); id == "" || id != header.Get("anthropic-request-id") {
						return fmt.Sprintf("request ID headers: got %v", header)
					}
					return ""
				},
			})
		}
		api.Run(t, table, "messages-validation-stream-"+stream)
	}
}

func Test_API_InferenceValidation(t *testing.T) {
	api := newTransportAPI(t, mux.Config{})
	for _, path := range []string{"/v1/chat/completions", "/v1/responses", "/v1/embeddings", "/v1/rerank", "/v1/tokenize", "/v1/images/generations"} {
		t.Run(path, func(t *testing.T) {
			testInferenceValidation(t, api, path)
		})
	}
}

func testInferenceValidation(t *testing.T, api *apitest.Test, path string) {
	t.Helper()
	var table []apitest.Table
	for _, stream := range []string{"false", "true"} {
		for i, suffix := range []string{`{"second":true}`, `42`, ` trailing-garbage`} {
			body := `{"model":"unavailable","stream":` + stream + `}` + suffix
			if path == "/v1/images/generations" {
				body = `{"model":"unavailable","prompt":"hello","stream":` + stream + `}` + suffix
			}
			table = append(table, apitest.Table{
				Name: fmt.Sprintf("stream-%s-suffix-%d", stream, i),
				URL:  path, Method: http.MethodPost, RawBody: []byte(body),
				StatusCode: http.StatusBadRequest, GotResp: &errs.Error{},
				ResponseCmpFunc: jsonContentType,
				CmpFunc: func(got, _ any) string {
					g := got.(*errs.Error)
					if !g.Code.Equal(errs.InvalidArgument) || !strings.Contains(g.Message, "single JSON object") {
						return fmt.Sprintf("got %+v, want invalid request error", g)
					}
					return ""
				},
			})
		}
	}
	// Whitespace after a valid object reaches model-field validation.
	table = append(table, apitest.Table{
		Name: "trailing-whitespace", URL: path, Method: http.MethodPost,
		RawBody: []byte("{} \n\t"), StatusCode: http.StatusBadRequest,
		GotResp: &errs.Error{}, ResponseCmpFunc: jsonContentType,
		CmpFunc: func(got, _ any) string {
			g := got.(*errs.Error)
			if !g.Code.Equal(errs.InvalidArgument) || !strings.Contains(g.Message, "model") {
				return fmt.Sprintf("got %+v, want missing model field", g)
			}
			return ""
		},
	})
	api.Run(t, table, "inference-validation")
}

// A grammar naming a token outside the vocabulary fails after admission.
// The same request with a valid token finishes at the one-token limit.
func generationOutcomes(t *testing.T, api *apitest.Test, tokens map[string]string) {
	for _, tc := range []struct {
		path, token, input, failure, limited string
	}{
		{"/v1/chat/completions", "chat-completions", `"messages":[{"role":"user","content":"Hello"}]`, `"type":"server_error"`, `"finish_reason":"length"`},
		{"/v1/responses", "responses", `"input":"Hello"`, "event: response.failed", "event: response.incomplete"},
	} {
		for _, id := range []int{999999, 42} {
			body := fmt.Sprintf(`{"model":%q,%s,"stream":true,"max_tokens":1,"enable_thinking":false,"grammar":"root ::= <[%d]>"}`, qwen3ModelID, tc.input, id)
			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, tc.path, strings.NewReader(body))
			r.Header.Set("Authorization", "Bearer "+tokens[tc.token])
			w := httptest.NewRecorder()
			before := httpErrorCount(t)
			api.ServeHTTP(w, r)
			want, count := tc.limited, 0.0
			if id == 999999 {
				want, count = tc.failure, 1
			}
			raw := w.Body.String()
			if got := httpErrorCount(t) - before; w.Code != http.StatusOK || strings.Count(raw, want) != 1 || got != count {
				t.Errorf("%s: got HTTP %d, %v errors and %s, want 200, %v errors and one %q", tc.path, w.Code, got, raw, count, want)
			}
			if tc.path != "/v1/responses" {
				continue
			}
			events, err := apitest.ReadSSE(w.Body)
			if err != nil {
				t.Fatal(err)
			}
			if diff := validateRespStream(events); diff != "" {
				t.Errorf("%s: %s", tc.path, diff)
			}
			// SSE readers ignore unknown fields, including appended JSON.
			if len(events) == 0 || !strings.HasSuffix(raw, want+"\ndata: "+string(events[len(events)-1].Data)+"\n\n") {
				t.Errorf("%s: got %q, want body ending with %s", tc.path, raw, want)
			}
		}
	}
}

func Test_API_DecisionRoutes(t *testing.T) {
	api := newTransportAPI(t, mux.Config{})
	var table []apitest.Table
	for _, path := range []string{"/v1/systemone", "/v1/decide"} {
		table = append(table, apitest.Table{
			Name: path, URL: path, Method: http.MethodPost, Input: struct{}{},
			StatusCode: http.StatusBadRequest, GotResp: &errs.Error{},
			ResponseCmpFunc: jsonContentType,
			CmpFunc: func(got, _ any) string {
				if g := got.(*errs.Error); !g.Code.Equal(errs.InvalidArgument) || g.Message == "" {
					return fmt.Sprintf("got %+v, want invalid request error", g)
				}
				return ""
			},
		})
	}
	api.Run(t, table, "decision-routes")
}
