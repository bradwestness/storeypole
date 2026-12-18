package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

func TestCheckpointPersistsAndChecksBinaryInput(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := run([]string{"check"}, strings.NewReader(""), io.Discard); !errors.Is(err, errMismatch) {
		t.Fatalf("check without a saved snapshot: %v", err)
	}
	if err := run([]string{"show"}, nil, io.Discard); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("show without a saved snapshot: %v", err)
	}
	data := []byte{0xff, 0, '\n'}
	if err := run([]string{"save"}, bytes.NewReader(data), io.Discard); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if err := run([]string{"show"}, nil, &output); err != nil || !bytes.Equal(output.Bytes(), data) {
		t.Fatalf("show returned %x, error %v, want %x", output.Bytes(), err, data)
	}
	if err := run([]string{"check"}, bytes.NewReader(data), io.Discard); err != nil {
		t.Fatalf("check identical bytes: %v", err)
	}
	if err := run([]string{"check"}, bytes.NewReader(data[:2]), io.Discard); !errors.Is(err, errMismatch) {
		t.Fatalf("check truncated bytes: %v", err)
	}
	if err := run([]string{"save"}, strings.NewReader(""), io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"check"}, strings.NewReader(""), io.Discard); err != nil {
		t.Fatalf("check saved empty snapshot: %v", err)
	}
}

func TestCheckpointRejectsOversizedInputBeforeWriting(t *testing.T) {
	t.Chdir(t.TempDir())
	data := strings.Repeat("x", maxInput)
	if err := run([]string{"save"}, strings.NewReader(data), io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"save"}, strings.NewReader(data+"x"), io.Discard); err == nil {
		t.Fatal("accepted more than the input limit")
	}
	if err := run([]string{"check"}, strings.NewReader(data), io.Discard); err != nil {
		t.Fatalf("saved snapshot changed after attempted oversized write: %v", err)
	}
}
