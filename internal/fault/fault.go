// Package fault is the errors and warnings jikido reports.
package fault

import (
	"errors"
	"fmt"
)

// Details are an error's facts, for programs.
type Details map[string]any

// Error is a failure with a fixed kind for programs and a message for people.
type Error struct {
	Kind    string  `json:"kind"`
	Message string  `json:"message"`
	Details Details `json:"details"`
}

func (e *Error) Error() string { return e.Message }

func New(kind string, details Details, format string, args ...any) *Error {
	if details == nil {
		details = Details{}
	}
	return &Error{Kind: kind, Message: fmt.Sprintf(format, args...), Details: details}
}

// IO is a file or directory that couldn't be used.
func IO(path string, err error) *Error {
	return New("io", Details{"path": path}, "can't use %s: %v", path, err)
}

// Kind is err's kind, or "" when it isn't an Error.
func Kind(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return ""
}

// Warning is something that didn't stop the command.
type Warning struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}
