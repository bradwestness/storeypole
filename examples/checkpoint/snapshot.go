package main

import "os"

//go:generate go tool storeypole generate snapshot.go.v.md

const snapshotName = "checkpoint.data"

// Save writes the supplied checkpoint to the workspace.
func Save(data []byte) error {
	root, err := os.OpenRoot(".")
	if err != nil {
		return err
	}
	err = root.WriteFile(snapshotName, data, 0o600)
	_ = root.Close()
	return err
}

// Load reads the workspace checkpoint.
func Load() ([]byte, error) {
	root, err := os.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	data, err := root.ReadFile(snapshotName)
	_ = root.Close()
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Matches reports whether the candidate equals an existing checkpoint.
func Matches(data []byte) bool {
	saved, err := Load()
	return err == nil && EqualBytes(saved, data)
}

// EqualBytes reports byte-for-byte equality.
func EqualBytes(saved, candidate []byte) bool {
	return string(saved) == string(candidate)
}
