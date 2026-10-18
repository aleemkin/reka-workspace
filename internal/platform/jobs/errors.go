package jobs

import "errors"

type NonRetryableError struct {
	Err error
}

func (e NonRetryableError) Error() string {
	if e.Err == nil {
		return "non-retryable job failure"
	}
	return e.Err.Error()
}

func (e NonRetryableError) Unwrap() error {
	return e.Err
}

func MarkNonRetryable(err error) error {
	if err == nil {
		return nil
	}
	return NonRetryableError{Err: err}
}

func IsNonRetryable(err error) bool {
	var nr NonRetryableError
	return errors.As(err, &nr)
}
