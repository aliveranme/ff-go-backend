package meridian

import "errors"

// businessError is a rejection the client shows verbatim; handlers map it to
// errcode 1.
type businessError struct{ message string }

func (e *businessError) Error() string { return e.message }

// fail builds a business rejection.
func fail(message string) error { return &businessError{message: message} }

// businessMessage returns the client-facing message of a business error.
func businessMessage(err error) (string, bool) {
	var rejection *businessError
	if errors.As(err, &rejection) {
		return rejection.message, true
	}
	return "", false
}
