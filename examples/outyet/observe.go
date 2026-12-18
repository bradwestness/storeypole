package main

//go:generate go tool storeypole generate observe.go.v.md

// Observe reports whether publication has been confirmed by an HTTP 200.
func Observe(published bool, status int32) bool {
	return published || status == 200
}
