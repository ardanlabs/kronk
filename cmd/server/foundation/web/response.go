package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
)

// NoResponse tells the Respond function to not respond to the request. In these
// cases the app layer code has already done so. If err is non-nil, the response
// was committed before the request failed and middleware can still observe the
// application outcome without attempting a second response.
type NoResponse struct {
	err error
}

// NewNoResponse constructs a no response value.
func NewNoResponse() NoResponse {
	return NoResponse{}
}

// NewNoResponseError constructs a no response value that preserves an error
// that occurred after the response was committed.
func NewNoResponseError(err error) NoResponse {
	return NoResponse{err: err}
}

// Encode implements the Encoder interface.
func (NoResponse) Encode() ([]byte, string, error) {
	return nil, "", nil
}

// ResponseError returns an error that occurred after the response was
// committed. Middleware uses this for logging, metrics, and tracing.
func (nr NoResponse) ResponseError() error {
	return nr.err
}

// =============================================================================

type httpStatus interface {
	HTTPStatus() int
}

// ErrResponseSuppressed means the client canceled before Respond attempted
// delivery. An encoder or writer can itself return context.Canceled.
var ErrResponseSuppressed = errors.New("client disconnected, do not send response")

// Respond sends a response to the client.
func Respond(ctx context.Context, w http.ResponseWriter, resp Encoder) error {
	if _, ok := resp.(NoResponse); ok {
		return nil
	}

	statusCode := http.StatusOK

	switch v := resp.(type) {
	case httpStatus:
		statusCode = v.HTTPStatus()

	case error:
		statusCode = http.StatusInternalServerError

	default:
		if resp == nil {
			statusCode = http.StatusNoContent
		}
	}

	// A body read timeout cancels the HTTP/1 request context even when
	// writes are still possible. Returning silently would send an implicit 200.
	if errors.Is(ctx.Err(), context.Canceled) {
		s, ok := ctx.Value(responseKey).(*responseState)
		if !ok || !s.readTimeout || s.committed || statusCode != http.StatusGatewayTimeout {
			return ErrResponseSuppressed
		}
	}

	_, span := addSpan(ctx, "web.send.response", attribute.Int("status", statusCode))
	defer span.End()

	if statusCode == http.StatusNoContent {
		w.WriteHeader(statusCode)
		return nil
	}

	data, contentType, err := resp.Encode()
	if err != nil {
		span.SetAttributes(attribute.Int("status", http.StatusInternalServerError))
		span.SetStatus(codes.Error, "encode failed")
		w.WriteHeader(http.StatusInternalServerError)
		return fmt.Errorf("respond: encode: %w", err)
	}

	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(statusCode)

	n, err := w.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	if err != nil {
		span.SetStatus(codes.Error, "write failed")
		return fmt.Errorf("respond: write: %w", err)
	}

	return nil
}
