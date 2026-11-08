// Package money provides checked integer arithmetic for monetary amounts.
package money

import (
	"errors"
	"math"
)

func Add(a, b int64) (int64, error) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, errors.New("monetary overflow")
	}
	return a + b, nil
}
func Multiply(a, b int64) (int64, error) {
	if a < 0 || b < 0 {
		return 0, errors.New("negative monetary value")
	}
	if a != 0 && b > math.MaxInt64/a {
		return 0, errors.New("monetary overflow")
	}
	return a * b, nil
}
