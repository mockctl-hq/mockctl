package app

import "errors"

// Standard UNIX exit code classifications matching IMP-009 Section 13.
const (
	ExitSuccess         = 0
	ExitGeneralError    = 1
	ExitFlagError       = 2
	ExitSpecSyntaxError = 3
	ExitPortConflict    = 4
)

// ExitCodeError associates a UNIX exit code with a returned error.
type ExitCodeError struct {
	Code int
	Err  error
}

func (e *ExitCodeError) Error() string { return e.Err.Error() }
func (e *ExitCodeError) Unwrap() error { return e.Err }

// WrapExitCode attaches a standard UNIX exit code to non-nil errors.
func WrapExitCode(code int, err error) error {
	if err == nil {
		return nil
	}
	return &ExitCodeError{Code: code, Err: err}
}

// ResolveExitCode returns the classified UNIX exit code for err (defaulting to 1).
func ResolveExitCode(err error) int {
	if err == nil {
		return ExitSuccess
	}
	var coded *ExitCodeError
	if errors.As(err, &coded) && coded.Code > 0 {
		return coded.Code
	}
	return ExitGeneralError
}
