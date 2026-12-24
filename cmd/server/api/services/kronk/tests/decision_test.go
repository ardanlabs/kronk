package chatapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/ardanlabs/kronk/cmd/server/api/services/kronk/build"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/apitest"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/errs"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/mux"
	"github.com/ardanlabs/kronk/cmd/server/app/sdk/security/auth"
	"github.com/ardanlabs/kronk/cmd/server/foundation/logger"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/kronk/tests/testlib"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
)

const decisionModelID = "chaoliangUNSW/Jev-Style-0.8B-Decision-v3-Q8_0"

func decisionRequest() model.D {
	return model.D{
		"model": decisionModelID,
		"state": model.D{
			"customer_message": "I was charged twice and need this fixed today.",
			"account_tier":     "business",
		},
		"questions": model.D{
			"route": model.D{
				"type":         "choice",
				"instructions": "Which team should handle this request?",
				"criteria": model.D{
					"billing":           "Payments, invoices, refunds, and duplicate charges",
					"technical_support": "Product bugs and technical problems",
					"sales":             "Plans, pricing, and new purchases",
				},
			},
			"urgency": model.D{
				"type":         "score",
				"instructions": "How urgent is this request?",
				"criteria":     []string{"not urgent", "normal", "urgent", "critical"},
			},
			"requires_human": model.D{
				"type":         "noul",
				"instructions": "Should a human review this request?",
			},
		},
	}
}

type partialDecisionWriter struct {
	*httptest.ResponseRecorder
	headers, writes int
}

func (w *partialDecisionWriter) WriteHeader(status int) {
	w.headers++
	w.ResponseRecorder.WriteHeader(status)
}

func (w *partialDecisionWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes > 1 {
		return w.ResponseRecorder.Write(p)
	}
	n, err := w.ResponseRecorder.Write(p[:min(4, len(p))])
	if err != nil {
		return n, err
	}
	return n, io.ErrClosedPipe
}

func TestDecisionCommittedWriteError(t *testing.T) {
	test := apitest.NewWithModelConfig(t, t.Name(), "testdata/model_config.yaml")
	var logs bytes.Buffer
	handler := mux.WebAPI(mux.Config{
		Log:               logger.New(&logs, logger.LevelInfo, "TEST", nil),
		Pool:              test.Pool,
		AuthorizationMode: auth.Open,
		InferenceTimeout:  time.Minute,
	}, build.Routes())

	body, err := json.Marshal(decisionRequest())
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/decide", bytes.NewReader(body))
	w := partialDecisionWriter{ResponseRecorder: httptest.NewRecorder()}
	handler.ServeHTTP(&w, r)
	if w.Code != http.StatusOK || w.headers != 1 || w.writes != 1 || w.Body.Len() != 4 {
		t.Errorf("got status %d, %d headers, %d writes, %d bytes; want 200, 1, 1, 4", w.Code, w.headers, w.writes, w.Body.Len())
	}
	if got := strings.Count(logs.String(), "handled error during request"); got != 1 {
		t.Errorf("logged errors: got %d, want 1: %s", got, &logs)
	}
}

func decision200(tokens map[string]string) []apitest.Table {
	var table []apitest.Table

	for _, path := range []string{"/v1/systemone", "/v1/decide"} {
		table = append(table, apitest.Table{
			Name:       path,
			URL:        path,
			Token:      tokens["decision"],
			Method:     http.MethodPost,
			StatusCode: http.StatusOK,
			Input:      decisionRequest(),
			GotResp:    &model.DecisionResponse{},
			ExpResp: &model.DecisionResponse{
				Model: decisionModelID,
			},
			CmpFunc: func(got any, exp any) string {
				diff := cmp.Diff(got, exp,
					cmpopts.IgnoreFields(model.DecisionResponse{}, "Answers", "Usage"),
				)
				if diff != "" {
					return diff
				}

				gotResp, ok := got.(*model.DecisionResponse)
				if !ok {
					return fmt.Sprintf("response wrong type: %T", got)
				}

				if len(gotResp.Answers) != 3 {
					return fmt.Sprintf("answer count: got %d, want 3", len(gotResp.Answers))
				}
				for id, questionType := range map[string]model.DecisionQuestionType{
					"route":          model.DecisionQuestionTypeChoice,
					"urgency":        model.DecisionQuestionTypeScore,
					"requires_human": model.DecisionQuestionTypeNoul,
				} {
					answer, exists := gotResp.Answers[id]
					if !exists {
						return fmt.Sprintf("answer %q is missing", id)
					}
					if answer.Type != questionType {
						return fmt.Sprintf("answer %q type: got %q, want %q", id, answer.Type, questionType)
					}
				}

				route := gotResp.Answers["route"]
				if err := testlib.CheckDecisionProbabilities(route, []string{"billing", "technical_support", "sales"}); err != nil {
					return fmt.Sprintf("route: %v", err)
				}
				if route.Choice != "billing" {
					return fmt.Sprintf("route: got %q, want billing", route.Choice)
				}
				urgency := gotResp.Answers["urgency"]
				if err := testlib.CheckDecisionProbabilities(urgency, []string{"0", "1", "2", "3"}); err != nil {
					return fmt.Sprintf("urgency: %v", err)
				}
				if value := urgency.Score; math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 3 {
					return fmt.Sprintf("urgency: got %g, want finite [0,3]", value)
				}
				if value := gotResp.Answers["requires_human"].Noul; math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 1 {
					return fmt.Sprintf("requires_human: got %g, want finite [0,1]", value)
				}
				if gotResp.Usage.InputTokens <= 0 || gotResp.Usage.OutputTokens != 0 {
					return fmt.Sprintf("invalid decision usage: %+v", gotResp.Usage)
				}

				return ""
			},
		})
	}

	return table
}

func decisionNegative(tokens map[string]string) []apitest.Table {
	type testCase struct {
		name       string
		input      any
		rawBody    []byte
		statusCode int
		code       errs.ErrCode
		message    string
	}

	tests := []testCase{
		{
			name:       "malformed-json",
			rawBody:    []byte(`{"model":`),
			statusCode: http.StatusBadRequest,
			code:       errs.InvalidArgument,
			message:    "decode decision request",
		},
		{
			name: "unknown-question-type",
			input: model.D{
				"model": decisionModelID,
				"state": model.D{},
				"questions": model.D{
					"route": model.D{
						"type":         "unsupported",
						"instructions": "Route this request",
					},
				},
			},
			statusCode: http.StatusBadRequest,
			code:       errs.InvalidArgument,
			message:    `unknown type "unsupported"`,
		},
		{
			name: "invalid-model-id",
			input: model.D{
				"model":     "not-a-model-id",
				"state":     model.D{},
				"questions": decisionRequest()["questions"],
			},
			statusCode: http.StatusBadRequest,
			code:       errs.InvalidArgument,
			message:    "invalid model id",
		},
		{
			name: "model-not-found",
			input: model.D{
				"model":     "missing/not-installed-decision-model",
				"state":     model.D{},
				"questions": decisionRequest()["questions"],
			},
			statusCode: http.StatusNotFound,
			code:       errs.NotFound,
			message:    "model not found",
		},
		{
			name: "unsupported-model",
			input: model.D{
				"model":     qwen3ModelID,
				"state":     model.D{},
				"questions": decisionRequest()["questions"],
			},
			statusCode: http.StatusBadRequest,
			code:       errs.InvalidArgument,
			message:    "model doesn't support decisions",
		},
		{
			name: "token-budget-overflow",
			input: model.D{
				"model": decisionModelID,
				"state": model.D{
					"oversized": strings.Repeat("state ", 30_000),
				},
				"questions": decisionRequest()["questions"],
			},
			statusCode: http.StatusBadRequest,
			code:       errs.InvalidArgument,
			message:    "decision input exceeds token budget",
		},
	}

	var table []apitest.Table
	for _, path := range []string{"/v1/systemone", "/v1/decide"} {
		for _, tt := range tests {
			table = append(table, apitest.Table{
				Name:       path + "-" + tt.name,
				URL:        path,
				Token:      tokens["decision"],
				Method:     http.MethodPost,
				StatusCode: tt.statusCode,
				Input:      tt.input,
				RawBody:    tt.rawBody,
				GotResp:    &errs.Error{},
				CmpFunc: func(got any, _ any) string {
					gotErr := got.(*errs.Error)
					if gotErr.Code != tt.code {
						return fmt.Sprintf("error code: got %s, want %s", gotErr.Code, tt.code)
					}
					if !strings.Contains(gotErr.Message, tt.message) {
						return fmt.Sprintf("error message %q does not contain %q", gotErr.Message, tt.message)
					}

					return ""
				},
			})
		}
	}

	return table
}

func decision403(tokens map[string]string) []apitest.Table {
	var table []apitest.Table

	for _, path := range []string{"/v1/systemone", "/v1/decide"} {
		table = append(table, apitest.Table{
			Name:       path,
			URL:        path,
			Token:      tokens["chat-completions"],
			Method:     http.MethodPost,
			StatusCode: http.StatusForbidden,
			Input:      decisionRequest(),
			GotResp:    &errs.Error{},
			ExpResp: &errs.Error{
				Code:    errs.PermissionDenied,
				Message: "rpc error: code = PermissionDenied desc = permission denied",
			},
			CmpFunc: func(got any, exp any) string {
				return cmp.Diff(got, exp,
					cmpopts.IgnoreFields(errs.Error{}, "FuncName", "FileName"),
				)
			},
		})
	}

	return table
}
