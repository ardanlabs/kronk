// Package errs provides types and support related to web error functionality.
package errs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"runtime"

	"github.com/ardanlabs/bucky/pkg/audio"
	"github.com/ardanlabs/kronk/sdk/kronk"
	"github.com/ardanlabs/kronk/sdk/kronk/gguf"
	"github.com/ardanlabs/kronk/sdk/kronk/hf"
	"github.com/ardanlabs/kronk/sdk/kronk/model"
	kronkpool "github.com/ardanlabs/kronk/sdk/kronk/pool"
	"github.com/ardanlabs/kronk/sdk/malina"
	malinamodel "github.com/ardanlabs/kronk/sdk/malina/model"
	"github.com/ardanlabs/kronk/sdk/pool/engine/resman"
	buckylibs "github.com/ardanlabs/kronk/sdk/tools/bucky/libs"
	buckymodels "github.com/ardanlabs/kronk/sdk/tools/bucky/models"
	"github.com/ardanlabs/kronk/sdk/tools/ffmpeg"
	"github.com/ardanlabs/kronk/sdk/tools/github"
	"github.com/ardanlabs/kronk/sdk/tools/libs"
	malinamodels "github.com/ardanlabs/kronk/sdk/tools/malina/models"
	llamamodels "github.com/ardanlabs/kronk/sdk/tools/models"
)

// ErrCode represents an error code in the system.
type ErrCode struct {
	value int
}

// Value returns the integer value of the error code.
func (ec ErrCode) Value() int {
	return ec.value
}

// String returns the string representation of the error code.
func (ec ErrCode) String() string {
	return codeNames[ec]
}

// UnmarshalText implement the unmarshal interface for JSON conversions.
func (ec *ErrCode) UnmarshalText(data []byte) error {
	errName := string(data)

	v, exists := codeNumbers[errName]
	if !exists {
		return fmt.Errorf("err code %q does not exist", errName)
	}

	*ec = v

	return nil
}

// MarshalText implement the marshal interface for JSON conversions.
func (ec ErrCode) MarshalText() ([]byte, error) {
	return []byte(ec.String()), nil
}

// Equal provides support for the go-cmp package and testing.
func (ec ErrCode) Equal(ec2 ErrCode) bool {
	return ec.value == ec2.value
}

// =============================================================================

// Error represents an error in the system.
type Error struct {
	Code     ErrCode `json:"code"`
	Message  string  `json:"message"`
	FuncName string  `json:"-"`
	FileName string  `json:"-"`
}

type errorResponse struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Message string  `json:"message"`
	Type    string  `json:"type"`
	Code    ErrCode `json:"code"`
}

// New constructs an error based on an app error.
func New(code ErrCode, err error) *Error {
	return newError(code, err, 2)
}

func newError(code ErrCode, err error, callerSkip int) *Error {
	pc, filename, line, _ := runtime.Caller(callerSkip)

	return &Error{
		Code:     code,
		Message:  err.Error(),
		FuncName: runtime.FuncForPC(pc).Name(),
		FileName: fmt.Sprintf("%s:%d", filename, line),
	}
}

// FromSDK translates an SDK error into its HTTP application error.
func FromSDK(err error) *Error {
	if count, ok := errors.AsType[gguf.LayerCountError](err); ok {
		return newError(InvalidArgument, count, 2)
	}

	code := Internal

	switch {
	case errors.Is(err, kronk.ErrModelUnavailable):
		code = Unavailable
	case errors.Is(err, kronk.ErrAdmissionTimeout):
		code = ResourceExhausted
	case errors.Is(err, malina.ErrAdmissionTimeout):
		code = ResourceExhausted
	case errors.Is(err, context.Canceled):
		code = Canceled
	case errors.Is(err, context.DeadlineExceeded):
		code = DeadlineExceeded
	case errors.Is(err, model.ErrFileInputsUnsupported):
		code = InvalidArgument
	case errors.Is(err, model.ErrMessagesMissing):
		code = InvalidArgument
	case errors.Is(err, model.ErrMessagesInvalid):
		code = InvalidArgument
	case errors.Is(err, model.ErrInvalidRequest):
		code = InvalidArgument
	case errors.Is(err, model.ErrDecisionRequest):
		code = InvalidArgument
	case errors.Is(err, model.ErrDecisionBudget):
		code = InvalidArgument
	case errors.Is(err, model.ErrSpeechUnsupported):
		code = FailedPrecondition
	case errors.Is(err, model.ErrSpeechLimit):
		code = ResourceExhausted
	case errors.Is(err, malinamodel.ErrInvalidRequest):
		code = InvalidArgument
	case errors.Is(err, llamamodels.ErrInvalidModelID):
		code = InvalidArgument
	case errors.Is(err, llamamodels.ErrModelNotFound):
		code = NotFound
	case errors.Is(err, buckymodels.ErrModelNotFound):
		code = NotFound
	case errors.Is(err, malinamodels.ErrModelNotFound):
		code = NotFound
	case errors.Is(err, kronkpool.ErrServerBusy):
		code = Unavailable
	case errors.Is(err, kronkpool.ErrModelInUse):
		code = FailedPrecondition
	case errors.Is(err, kronkpool.ErrNoCapacity):
		code = ResourceExhausted
	case errors.Is(err, resman.ErrNoCapacity):
		code = ResourceExhausted
	case errors.Is(err, hf.ErrNotFound):
		code = NotFound
	case errors.Is(err, hf.ErrThrottled):
		code = TooManyRequests
	case errors.Is(err, github.ErrRateLimited):
		code = TooManyRequests
	case errors.Is(err, model.ErrArtifactSizeMismatch):
		code = FailedPrecondition
	case errors.Is(err, ffmpeg.ErrNotInstalled):
		code = FailedPrecondition
	case errors.Is(err, audio.ErrUnsupportedFormat):
		code = InvalidArgument
	case errors.Is(err, libs.ErrReadOnly):
		code = FailedPrecondition
	case errors.Is(err, buckylibs.ErrReadOnly):
		code = FailedPrecondition
	}

	return newError(code, err, 2)
}

// Errorf constructs an error based on a error message.
func Errorf(code ErrCode, format string, v ...any) *Error {
	pc, filename, line, _ := runtime.Caller(1)

	return &Error{
		Code:     code,
		Message:  fmt.Sprintf(format, v...),
		FuncName: runtime.FuncForPC(pc).Name(),
		FileName: fmt.Sprintf("%s:%d", filename, line),
	}
}

// Error implements the error interface.
func (e *Error) Error() string {
	return e.Message
}

// MarshalJSON implements the json.Marshaler interface.
func (e *Error) MarshalJSON() ([]byte, error) {
	resp := errorResponse{
		Error: errorDetail{
			Message: e.Message,
			Type:    errorType(e.Code),
			Code:    e.Code,
		},
	}

	return json.Marshal(resp)
}

// UnmarshalJSON implements the json.Unmarshaler interface.
func (e *Error) UnmarshalJSON(data []byte) error {
	var resp errorResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return fmt.Errorf("unmarshal error response: %w", err)
	}

	e.Code = resp.Error.Code
	e.Message = resp.Error.Message

	return nil
}

// Encode implements the encoder interface.
func (e *Error) Encode() ([]byte, string, error) {
	data, err := json.Marshal(e)
	return data, "application/json", err
}

// HTTPStatus implements the web package httpStatus interface so the
// web framework can use the correct http status.
func (e *Error) HTTPStatus() int {
	return httpStatus[e.Code]
}

// Equal provides support for the go-cmp package and testing.
func (e *Error) Equal(e2 *Error) bool {
	return e.Code == e2.Code && e.Message == e2.Message
}

func errorType(code ErrCode) string {
	switch code {
	case InvalidArgument, FailedPrecondition, OutOfRange:
		return "invalid_request_error"
	case Unauthenticated:
		return "authentication_error"
	case PermissionDenied:
		return "permission_error"
	case NotFound:
		return "not_found_error"
	case AlreadyExists, Aborted:
		return "conflict_error"
	case ResourceExhausted, TooManyRequests:
		return "rate_limit_error"
	default:
		return "server_error"
	}
}

// =============================================================================

// FieldError is used to indicate an error with a specific request field.
type FieldError struct {
	Field string `json:"field"`
	Err   string `json:"error"`
}

// FieldErrors represents a collection of field errors.
type FieldErrors []FieldError

// NewFieldErrors creates a field errors.
func NewFieldErrors(field string, err error) *Error {
	fe := FieldErrors{
		{
			Field: field,
			Err:   err.Error(),
		},
	}

	return fe.ToError()
}

// Add adds a field error to the collection.
func (fe *FieldErrors) Add(field string, err error) {
	*fe = append(*fe, FieldError{
		Field: field,
		Err:   err.Error(),
	})
}

// ToError converts the field errors to an Error.
func (fe FieldErrors) ToError() *Error {
	return New(InvalidArgument, fe)
}

// Error implements the error interface.
func (fe FieldErrors) Error() string {
	d, err := json.Marshal(fe)
	if err != nil {
		return err.Error()
	}
	return string(d)
}

// =============================================================================

// MessagesError retains the shared status mapping and error identity while
// encoding the Messages protocol envelope after logging and redaction. Keeping
// this in Errors also covers authentication and recovered panics, not just
// errors returned by the Messages handler.
type MessagesError struct {
	Err *Error
}

func (e *MessagesError) Error() string {
	return e.Err.Error()
}

func (e *MessagesError) Unwrap() error {
	return e.Err
}

func (e *MessagesError) HTTPStatus() int {
	return e.Err.HTTPStatus()
}

func (e *MessagesError) Encode() ([]byte, string, error) {
	errorType := "api_error"

	switch e.HTTPStatus() {
	case http.StatusBadRequest:
		errorType = "invalid_request_error"
	case http.StatusUnauthorized:
		errorType = "authentication_error"
	case http.StatusForbidden:
		errorType = "permission_error"
	case http.StatusNotFound:
		errorType = "not_found_error"
	case http.StatusRequestEntityTooLarge:
		errorType = "request_too_large"
	case http.StatusTooManyRequests:
		errorType = "rate_limit_error"
	case http.StatusServiceUnavailable:
		errorType = "overloaded_error"
	}

	resp := struct {
		Type  string `json:"type"`
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}{Type: "error"}

	resp.Error.Type = errorType
	resp.Error.Message = e.Err.Message

	data, err := json.Marshal(resp)
	return data, "application/json", err
}
