package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestDispatchReplaysRetryWorkflow(t *testing.T) {
	var output bytes.Buffer
	args := []string{"-now", "100", "start", "retry", "start", "retry", "start", "deliver"}
	if err := run(args, &output, io.Discard, 1_000); err != nil {
		t.Fatal(err)
	}
	first, second := int64(105), int64(120)
	want := []update{
		{Event: "start", State: "running", Attempt: 1, At: 100},
		{Event: "retry", State: "waiting", Attempt: 1, At: 100, RetryAt: &first},
		{Event: "start", State: "running", Attempt: 2, At: 105},
		{Event: "retry", State: "waiting", Attempt: 2, At: 105, RetryAt: &second},
		{Event: "start", State: "running", Attempt: 3, At: 120},
		{Event: "deliver", State: "delivered", Attempt: 3, At: 120, Terminal: true},
	}
	decoder := json.NewDecoder(&output)
	for i, expected := range want {
		var got update
		if err := decoder.Decode(&got); err != nil || !reflect.DeepEqual(got, expected) {
			t.Fatalf("event %d: got %+v, error %v, want %+v", i+1, got, err, expected)
		}
	}
	var extra update
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		t.Fatalf("unexpected trailing update %+v, error %v", extra, err)
	}
}

func TestDispatchStopsAtFirstInvalidEvent(t *testing.T) {
	var output bytes.Buffer
	err := run([]string{"start", "deliver", "retry", "start"}, &output, io.Discard, 100)
	if err == nil || !strings.Contains(err.Error(), `event 3 "retry" in state delivered`) {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Count(output.String(), "\n") != 2 {
		t.Fatalf("unexpected output after terminal state: %s", &output)
	}
}
