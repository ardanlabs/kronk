// Package inference decodes JSON requests shared by inference endpoints.
package inference

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"

	"github.com/ardanlabs/kronk/sdk/kronk/model"
)

const (
	// TextLimit bounds text-only requests, including batches.
	TextLimit = 8 << 20
	// MediaLimit allows histories containing inline base64 attachments.
	MediaLimit = 64 << 20
)

// Document reads a model-selected request without rounding JSON numbers.
func Document(r *http.Request, limit int64) (model.D, string, error) {
	var req model.D
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, limit))
	if err := Decode(dec, &req); err != nil {
		return nil, "", err
	}
	v, exists := req["model"]
	if !exists {
		return nil, "", errors.New("missing model field")
	}
	id, ok := v.(string)
	if !ok {
		return nil, "", errors.New("model name must be a string")
	}
	return req, id, nil
}

// Decode reads one request and checks for trailing data without constructing
// another object. Callers can configure unknown-field handling before decoding.
func Decode(dec *json.Decoder, dst any) error {
	dec.UseNumber()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			return err
		}
		if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
			return err
		}
		return errors.New("request body must contain a single JSON object")
	}
	return nil
}
