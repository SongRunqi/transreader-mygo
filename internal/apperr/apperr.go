// Package apperr holds the error with a code that the command line reports
// and a script can branch on, so the code that fails need not know about the
// command line.
package apperr

import "fmt"

// Error is a failure with a code a script can branch on, rather than a
// message it has to parse.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

func (e *Error) Error() string { return e.Message }

// New is an Error with a formatted message.
func New(code, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// WithHint is an Error with a hint on what to do about it.
func WithHint(code, message, hint string) *Error {
	return &Error{Code: code, Message: message, Hint: hint}
}
