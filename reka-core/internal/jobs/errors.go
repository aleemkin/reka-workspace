package jobs

import "errors"

// NonRetryableError marks an error as unrecoverable, indicating that the job
// should not be retried and should be moved directly to 'dead' status.
type NonRetryableError struct {
	Err error
}

// Error returns the underlying error message or a default failure message.
func (e NonRetryableError) Error() string {
	if e.Err == nil {
		return "non-retryable job failure"
	}
	return e.Err.Error()
}

// Unwrap returns the underlying wrapped error.
func (e NonRetryableError) Unwrap() error {
	return e.Err
}

// MarkNonRetryable wraps an error to indicate it should immediately terminate retries.
func MarkNonRetryable(err error) error {
	if err == nil {
		return nil
	}
	return NonRetryableError{Err: err}
}

// IsNonRetryable reports whether err is or wraps a NonRetryableError.
func IsNonRetryable(err error) bool {
	var nr NonRetryableError
	return errors.As(err, &nr)
}
