// Package budget compares verifier resource limits.
package budget

//go:generate go tool storeypole generate instructions.go.v.md

// Narrows reports whether the child instruction limit fits within the parent limit.
func Narrows(child, parent int64) bool {
	return parent == 0 || (child > 0 && child <= parent)
}
