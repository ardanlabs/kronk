package inference

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDocumentLimit(t *testing.T) {
	const body = `{"model":"test"}`
	for _, tc := range []struct {
		body      string
		wantLimit bool
	}{
		{body, false},
		{body + " ", true},
		{`{"model":"tests"}`, true},
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(tc.body))
		r.ContentLength = -1
		_, id, err := Document(r, int64(len(body)))
		if tc.wantLimit {
			if _, ok := errors.AsType[*http.MaxBytesError](err); !ok {
				t.Errorf("%q: got %v, want size error", tc.body, err)
			}
			continue
		}
		if err != nil || id != "test" {
			t.Errorf("at limit: got %q, %v, want test and nil", id, err)
		}
	}
}
