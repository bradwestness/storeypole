package main

import (
	"math"

	"github.com/bradwestness/storeypole/examples/dispatch/retry"
)

//go:generate go tool storeypole generate plan.go.v.md

// RetryAt returns the scheduled retry time, or -1 if now is out of range.
func RetryAt(now, attempt int64) int64 {
	if now < 0 || now > math.MaxInt64-60 {
		return -1
	}
	return now + retry.Delay(attempt)
}
