package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestStockroomProcessesOrderedOperations(t *testing.T) {
	input := strings.NewReader(`
{"action":"receive","quantity":8}
{"action":"reserve","quantity":5}
{"action":"reserve","quantity":4}
{"action":"ship","quantity":3}
{"action":"release","quantity":2}
{"action":"receive","quantity":5}
{"action":"ship","quantity":1}
`)
	var output bytes.Buffer
	if err := run([]string{"-capacity", "10"}, input, &output, io.Discard); err != nil {
		t.Fatal(err)
	}
	want := []activity{
		{Operation: operation{"receive", 8}, Accepted: true, Inventory: Inventory{10, 8, 0}},
		{Operation: operation{"reserve", 5}, Accepted: true, Inventory: Inventory{10, 8, 5}},
		{Operation: operation{"reserve", 4}, Accepted: false, Inventory: Inventory{10, 8, 5}},
		{Operation: operation{"ship", 3}, Accepted: true, Inventory: Inventory{10, 5, 2}},
		{Operation: operation{"release", 2}, Accepted: true, Inventory: Inventory{10, 5, 0}},
		{Operation: operation{"receive", 5}, Accepted: true, Inventory: Inventory{10, 10, 0}},
		{Operation: operation{"ship", 1}, Accepted: false, Inventory: Inventory{10, 10, 0}},
	}
	decoder := json.NewDecoder(&output)
	for i, expected := range want {
		var got activity
		if err := decoder.Decode(&got); err != nil || got != expected {
			t.Fatalf("operation %d: got %+v, error %v, want %+v", i+1, got, err, expected)
		}
	}
	var extra activity
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		t.Fatalf("unexpected trailing activity %+v, error %v", extra, err)
	}
}

func TestStockroomReportsMalformedOperations(t *testing.T) {
	for _, test := range []struct{ input, diagnostic string }{
		{`{"action":"receive","quantity":"five"}`, "read operation 2"},
		{`{"action":"discard","quantity":1}`, `operation 2: unknown action "discard"`},
	} {
		input := strings.NewReader(`{"action":"receive","quantity":2}` + "\n" + test.input)
		var output bytes.Buffer
		err := run(nil, input, &output, io.Discard)
		if err == nil || !strings.Contains(err.Error(), test.diagnostic) {
			t.Fatalf("got error %v, want %q", err, test.diagnostic)
		}
		if strings.Count(output.String(), "\n") != 1 {
			t.Fatalf("unexpected output after rejected input: %s", &output)
		}
	}
}
