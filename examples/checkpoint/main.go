// Command checkpoint saves, shows, and checks a local workspace snapshot.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
)

const maxInput = 64 * 1024

var errMismatch = errors.New("input does not match an available checkpoint")

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "checkpoint:", err)
		os.Exit(1)
	}
}

func run(args []string, input io.Reader, output io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: checkpoint save, show, or check")
	}
	switch args[0] {
	case "save", "check":
		return processInput(args[0], input)
	case "show":
		data, err := Load()
		if err != nil {
			return fmt.Errorf("load checkpoint: %w", err)
		}
		_, err = io.Copy(output, bytes.NewReader(data))
		return err
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func processInput(command string, input io.Reader) error {
	data, err := io.ReadAll(io.LimitReader(input, maxInput+1))
	if err != nil {
		return fmt.Errorf("read input: %w", err)
	}
	if len(data) > maxInput {
		return fmt.Errorf("input exceeds %d bytes", maxInput)
	}
	if command == "save" {
		return Save(data)
	}
	if !Matches(data) {
		return errMismatch
	}
	return nil
}
