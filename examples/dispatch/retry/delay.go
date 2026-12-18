// Package retry provides the dispatch application's retry schedule.
package retry

//go:generate go tool storeypole generate delay.go.v.md

// Delay returns the retry delay in seconds for an attempt.
func Delay(attempt int64) int64 {
	switch {
	case attempt <= 1:
		return 5
	case attempt == 2:
		return 15
	case attempt == 3:
		return 30
	default:
		return 60
	}
}
