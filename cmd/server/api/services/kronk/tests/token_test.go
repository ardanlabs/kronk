package chatapi_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ardanlabs/kronk/cmd/server/app/sdk/apitest"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/errs"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/kronk/observ/metrics"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

func tokenize200(tokens map[string]string) []apitest.Table {
	table := []apitest.Table{
		{
			Name:       "raw-input",
			URL:        "/v1/tokenize",
			Token:      tokens["tokenize"],
			Method:     http.MethodPost,
			StatusCode: http.StatusOK,
			Input: model.D{
				"model": qwen3ModelID,
				"input": "The quick brown fox jumps over the lazy dog",
			},
			GotResp: &model.TokenizeResponse{},
			ExpResp: &model.TokenizeResponse{
				Model:  qwen3ModelID,
				Object: "tokenize",
			},
			CmpFunc: func(got any, exp any) string {
				diff := cmp.Diff(got, exp,
					cmpopts.IgnoreFields(model.TokenizeResponse{}, "Created", "Tokens"),
				)

				if diff != "" {
					return diff
				}

				gotResp, ok := got.(*model.TokenizeResponse)
				if !ok {
					return fmt.Sprintf("response wrong type: %T", got)
				}

				if gotResp.Tokens == 0 {
					return "expected non-zero token count"
				}

				return ""
			},
		},
		{
			Name:       "with-template",
			URL:        "/v1/tokenize",
			Token:      tokens["tokenize"],
			Method:     http.MethodPost,
			StatusCode: http.StatusOK,
			Input: model.D{
				"model":          qwen3ModelID,
				"input":          "The quick brown fox jumps over the lazy dog",
				"apply_template": true,
			},
			GotResp: &model.TokenizeResponse{},
			ExpResp: &model.TokenizeResponse{
				Model:  qwen3ModelID,
				Object: "tokenize",
			},
			CmpFunc: func(got any, exp any) string {
				diff := cmp.Diff(got, exp,
					cmpopts.IgnoreFields(model.TokenizeResponse{}, "Created", "Tokens"),
				)

				if diff != "" {
					return diff
				}

				gotResp, ok := got.(*model.TokenizeResponse)
				if !ok {
					return fmt.Sprintf("response wrong type: %T", got)
				}

				if gotResp.Tokens == 0 {
					return "expected non-zero token count"
				}

				return ""
			},
		},
	}

	return table
}

type partialTokenWriter struct {
	*httptest.ResponseRecorder
	headers, writes int
}

func (w *partialTokenWriter) WriteHeader(status int) {
	w.headers++
	w.ResponseRecorder.WriteHeader(status)
}

func (w *partialTokenWriter) Write(p []byte) (int, error) {
	w.writes++
	n, err := w.ResponseRecorder.Write(p[:min(4, len(p))])
	if err != nil {
		return n, err
	}
	return n, io.ErrClosedPipe
}

func tokenizeErrors(t *testing.T, test *apitest.Test, token string) {
	send := func(w http.ResponseWriter, fields string) {
		body := fmt.Sprintf(`{"model":%q,"input":"hello",%s}`, qwen3ModelID, fields)
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/tokenize", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		test.ServeHTTP(w, r)
	}

	for _, fields := range []string{
		`"apply_template":"true"`, `"apply_template":1`,
		`"apply_template":true,"add_generation_prompt":"false"`,
		`"apply_template":true,"add_generation_prompt":0`,
	} {
		w := httptest.NewRecorder()
		send(w, fields)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "must be a boolean") {
			t.Errorf("%s: got %d %s, want 400 boolean validation error", fields, w.Code, w.Body)
		}
	}

	errorCount := func() float64 {
		families, err := metrics.Gatherer().Gather()
		if err != nil {
			t.Fatal(err)
		}
		for _, family := range families {
			if family.GetName() == "errors" {
				return family.GetMetric()[0].GetCounter().GetValue()
			}
		}
		t.Fatal("missing errors metric")
		return 0
	}

	before := errorCount()
	w := partialTokenWriter{ResponseRecorder: httptest.NewRecorder()}
	send(&w, `"apply_template":false,"add_generation_prompt":"ignored"`)
	if w.Code != http.StatusOK || w.headers != 1 || w.writes != 1 || w.Body.Len() != 4 {
		t.Errorf("got status %d, %d headers, %d writes, %d bytes; want 200, 1, 1, 4", w.Code, w.headers, w.writes, w.Body.Len())
	}
	if got := errorCount() - before; got != 1 {
		t.Errorf("middleware observed %v errors, want 1", got)
	}
}

func tokenize403(tokens map[string]string) []apitest.Table {
	table := []apitest.Table{
		{
			Name:       "bad-token",
			URL:        "/v1/tokenize",
			Token:      tokens["chat-completions"],
			Method:     http.MethodPost,
			StatusCode: http.StatusForbidden,
			Input: model.D{
				"model": qwen3ModelID,
				"input": "hello",
			},
			GotResp: &errs.Error{},
			ExpResp: &errs.Error{
				Code:    errs.PermissionDenied,
				Message: "rpc error: code = PermissionDenied desc = permission denied",
			},
			CmpFunc: func(got any, exp any) string {
				diff := cmp.Diff(got, exp,
					cmpopts.IgnoreFields(errs.Error{}, "FuncName", "FileName"),
				)

				if diff != "" {
					return diff
				}

				return ""
			},
		},
	}

	return table
}
