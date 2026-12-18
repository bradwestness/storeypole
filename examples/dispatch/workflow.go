package main

import "errors"

//go:generate go tool storeypole generate workflow.go.v.md

// State identifies a job's dispatch status.
type State int32

const (
	Queued State = iota
	Running
	Waiting
	Delivered
	Abandoned
)

// Event identifies an action performed on a job.
type Event int32

const (
	Start Event = iota
	Retry
	Deliver
	Abandon
)

// Step applies one event to a job.
func Step(state State, event Event) (State, error) {
	switch event {
	case Start:
		if state == Queued || state == Waiting {
			return Running, nil
		}
	case Retry:
		if state == Running {
			return Waiting, nil
		}
	case Deliver:
		if state == Running {
			return Delivered, nil
		}
	case Abandon:
		if state == Queued || state == Running || state == Waiting {
			return Abandoned, nil
		}
	}
	return state, errors.New("invalid dispatch transition")
}

// Terminal reports whether the job's workflow has ended.
func Terminal(state State) bool {
	return state == Delivered || state == Abandoned
}
