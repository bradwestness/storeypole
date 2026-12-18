// Package specfile classifies Go specification files by basename.
package specfile

import "strings"

//go:generate go tool storeypole generate names.go.v.md

// IsLeaf reports whether name identifies a Go specification discovered as a leaf.
func IsLeaf(name string) bool {
	return !strings.HasPrefix(name, ".") && !IsManifest(name) && strings.HasSuffix(name, ".go.v.md")
}

// IsManifest reports whether name identifies a Go directory manifest.
func IsManifest(name string) bool {
	return strings.HasPrefix(name, "_") && strings.HasSuffix(name, ".go.v.md")
}
