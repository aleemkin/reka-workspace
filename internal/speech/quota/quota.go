package quota

import (
	"errors"
	"time"
)

var (
	ErrInvalidRequest = errors.New("invalid speech request")
)

type RetryError struct{ At time.Time }

func (e *RetryError) Error() string      { return "speech provider capacity unavailable" }
func (e *RetryError) RetryAt() time.Time { return e.At }
