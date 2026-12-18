// Command dispatch replays delivery events for one job and schedules retries.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"
)

var stateNames = [...]string{"queued", "running", "waiting", "delivered", "abandoned"}

type job struct {
	state   State
	attempt int64
	now     int64
	next    int64
}

type update struct {
	Event    string `json:"event"`
	State    string `json:"state"`
	Attempt  int64  `json:"attempt"`
	At       int64  `json:"at"`
	RetryAt  *int64 `json:"retry_at,omitempty"`
	Terminal bool   `json:"terminal"`
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr, time.Now().Unix()); err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "dispatch:", err)
		os.Exit(1)
	}
}

func run(args []string, output, stderr io.Writer, defaultNow int64) error {
	flags := flag.NewFlagSet("dispatch", flag.ContinueOnError)
	flags.SetOutput(stderr)
	now := flags.Int64("now", defaultNow, "Unix timestamp for the first event")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() == 0 {
		return errors.New("expected delivery events: start, retry, deliver, or abandon")
	}
	if RetryAt(*now, 1) < 0 {
		return errors.New("starting timestamp is outside the supported retry range")
	}
	return replay(job{state: Queued, now: *now}, flags.Args(), output)
}

func replay(current job, events []string, output io.Writer) error {
	encoder := json.NewEncoder(output)
	for i, name := range events {
		event, ok := eventNamed(name)
		if !ok {
			return fmt.Errorf("event %d: unknown event %q", i+1, name)
		}
		change, err := current.apply(event)
		if err != nil {
			return fmt.Errorf("event %d %q in state %s: %w", i+1, name, stateNames[current.state], err)
		}
		change.Event = name
		if err := encoder.Encode(change); err != nil {
			return fmt.Errorf("write event %d: %w", i+1, err)
		}
	}
	return nil
}

func eventNamed(name string) (Event, bool) {
	switch name {
	case "start":
		return Start, true
	case "retry":
		return Retry, true
	case "deliver":
		return Deliver, true
	case "abandon":
		return Abandon, true
	default:
		return 0, false
	}
}

func (job *job) apply(event Event) (update, error) {
	state, err := Step(job.state, event)
	if err != nil {
		return update{}, err
	}
	var scheduled *int64
	if event == Retry {
		when := RetryAt(job.now, job.attempt)
		if when < 0 {
			return update{}, errors.New("retry timestamp is outside the supported range")
		}
		job.next = when
		scheduled = &when
	}
	if event == Start {
		if job.state == Waiting {
			job.now = job.next
		}
		job.attempt++
	}
	job.state = state
	return update{State: stateNames[state], Attempt: job.attempt, At: job.now, RetryAt: scheduled, Terminal: Terminal(state)}, nil
}
