package core

import (
	"errors"
	"fmt"
)

// Error codes. The backend maps them to HTTP status codes.
const (
	CodeInvalid   = "INVALID"
	CodeForbidden = "FORBIDDEN"
	CodeNotFound  = "NOT_FOUND"
	CodeConflict  = "CONFLICT"
	CodeState     = "STATE"
	CodeInternal  = "INTERNAL"
)

// Error is a typed chaincode error. Its string form "PSERR|CODE|msg" survives
// the trip through Fabric's gRPC error details so the client can parse it.
type Error struct {
	Code string
	Msg  string
}

func (e *Error) Error() string { return "PSERR|" + e.Code + "|" + e.Msg }

func errf(code, format string, a ...any) error {
	return &Error{Code: code, Msg: fmt.Sprintf(format, a...)}
}

// AsError extracts a *Error from err, if present.
func AsError(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}
