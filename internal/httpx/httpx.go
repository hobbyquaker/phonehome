// Package httpx holds what every handler needs: the error type with the contract's codes,
// and JSON reading and writing. The messages are shown to the user, so they are German.
package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
)

// The error codes of the contract.
const (
	CodeBadRequest   = "bad_request"
	CodeUnauthorized = "unauthorized"
	CodeForbidden    = "forbidden"
	CodeNotFound     = "not_found"
	CodeConflict     = "conflict"
	CodeValidation   = "validation"
	CodeTooLarge     = "too_large"
	CodeInternal     = "internal"
)

// Error is an error that knows its HTTP status and contract code. Handlers return it; anything
// else that reaches WriteError becomes a 500 with the details only in the log.
type Error struct {
	Status  int               `json:"-"`
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
	Detail  string            `json:"detail,omitempty"` // the original words of another program
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

// BadRequest is a 400 for requests that cannot be understood (broken JSON, bad parameter).
func BadRequest(format string, args ...any) *Error {
	return &Error{Status: http.StatusBadRequest, Code: CodeBadRequest, Message: fmt.Sprintf(format, args...)}
}

// Unauthorized is the 401 for a missing or expired session.
func Unauthorized() *Error {
	return &Error{Status: http.StatusUnauthorized, Code: CodeUnauthorized, Message: "Bitte neu anmelden."}
}

// Forbidden is a 403: the caller is known but may not do this.
func Forbidden(format string, args ...any) *Error {
	return &Error{Status: http.StatusForbidden, Code: CodeForbidden, Message: fmt.Sprintf(format, args...)}
}

// NotFound is a 404. Also the answer for things in projects the caller is not a member of.
func NotFound(format string, args ...any) *Error {
	return &Error{Status: http.StatusNotFound, Code: CodeNotFound, Message: fmt.Sprintf(format, args...)}
}

// Conflict is a 409: the request is valid but the current state forbids it.
func Conflict(format string, args ...any) *Error {
	return &Error{Status: http.StatusConflict, Code: CodeConflict, Message: fmt.Sprintf(format, args...)}
}

// TooLarge is a 413.
func TooLarge(format string, args ...any) *Error {
	return &Error{Status: http.StatusRequestEntityTooLarge, Code: CodeTooLarge, Message: fmt.Sprintf(format, args...)}
}

// Invalid is a 422 validation error for a single field.
func Invalid(field, message string) *Error {
	return &Error{Status: http.StatusUnprocessableEntity, Code: CodeValidation, Message: message,
		Fields: map[string]string{field: message}}
}

// WriteJSON writes v as JSON with the given status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		slog.Error("httpx: encode response", "err", err)
		http.Error(w, `{"error":{"code":"internal","message":"Interner Fehler. Einzelheiten stehen im Protokoll des Dienstes."}}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(append(body, '\n')) //nolint:errcheck // the client went away
}

// NoContent writes a 204.
func NoContent(w http.ResponseWriter) { w.WriteHeader(http.StatusNoContent) }

// AsError turns any error into the *Error that is sent. Unknown errors become a 500 whose
// message hides the cause; the second result says whether that happened (so the caller logs it).
func AsError(err error) (e *Error, internal bool) {
	var he *Error
	if errors.As(err, &he) {
		return he, he.Status >= 500
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return TooLarge("Die Anfrage ist größer als %d Bytes.", tooLarge.Limit), false
	}
	return &Error{Status: http.StatusInternalServerError, Code: CodeInternal, Message: "Interner Fehler. Einzelheiten stehen im Protokoll des Dienstes."}, true
}

// WriteError sends err in the contract's error envelope and logs internal errors.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	e, internal := AsError(err)
	if internal {
		slog.ErrorContext(r.Context(), "request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	}
	WriteJSON(w, e.Status, map[string]any{"error": e})
}

// MaxBodyBytes limits JSON request bodies. Uploads have their own limit.
const MaxBodyBytes = 1 << 20

// Decode reads the JSON body into dst. Unknown keys are ignored, a missing or broken body is a
// bad_request, a body over MaxBodyBytes is too_large.
func Decode(w http.ResponseWriter, r *http.Request, dst any) error {
	// Required, not only checked when present: a form or a script on another site can send a body
	// without a type (or as text/plain) but never as application/json without a preflight, so
	// this is a second line behind the Origin check.
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
		return &Error{Status: http.StatusUnsupportedMediaType, Code: CodeBadRequest, Message: "the body must be application/json"}
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return TooLarge("Die Anfrage ist größer als %d Bytes.", MaxBodyBytes)
		}
		return BadRequest("cannot read the request body")
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return BadRequest("the request body is empty")
	}
	if err := json.Unmarshal(body, dst); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) && typeErr.Field != "" {
			return BadRequest("%s has the wrong type", typeErr.Field)
		}
		return BadRequest("the request body is not valid JSON for this endpoint")
	}
	return nil
}
