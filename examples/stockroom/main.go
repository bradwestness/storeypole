// Command stockroom processes inventory operations from a JSON stream.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

type operation struct {
	Action   string `json:"action"`
	Quantity int64  `json:"quantity"`
}

type activity struct {
	Operation operation `json:"operation"`
	Accepted  bool      `json:"accepted"`
	Inventory Inventory `json:"inventory"`
}

func main() {
	if err := run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "stockroom:", err)
		os.Exit(1)
	}
}

func run(args []string, input io.Reader, output, stderr io.Writer) error {
	flags := flag.NewFlagSet("stockroom", flag.ContinueOnError)
	flags.SetOutput(stderr)
	capacity := flags.Int64("capacity", 100, "maximum number of units in the bin")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *capacity < 0 || flags.NArg() != 0 {
		return errors.New("expected a nonnegative -capacity and a JSON stream on stdin")
	}
	return process(Inventory{Capacity: *capacity}, input, output)
}

func process(bin Inventory, input io.Reader, output io.Writer) error {
	decoder := json.NewDecoder(input)
	decoder.DisallowUnknownFields()
	encoder := json.NewEncoder(output)
	for index := 1; ; index++ {
		var op operation
		if err := decoder.Decode(&op); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("read operation %d: %w", index, err)
		}
		accepted, err := applyOperation(&bin, op)
		if err != nil {
			return fmt.Errorf("operation %d: %w", index, err)
		}
		if err := encoder.Encode(activity{Operation: op, Accepted: accepted, Inventory: bin}); err != nil {
			return fmt.Errorf("write operation %d: %w", index, err)
		}
	}
}

func applyOperation(bin *Inventory, op operation) (bool, error) {
	switch op.Action {
	case "receive":
		return bin.Receive(op.Quantity), nil
	case "reserve":
		return bin.Reserve(op.Quantity), nil
	case "release":
		return bin.Release(op.Quantity), nil
	case "ship":
		return bin.Ship(op.Quantity), nil
	default:
		return false, fmt.Errorf("unknown action %q", op.Action)
	}
}
