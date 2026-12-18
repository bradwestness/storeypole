package storeypole_test

import (
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
)

const machineSpec = "# machine\n## Permissions\n- Only: `alloc`\n## Behavior\n" +
	"### `Step(s: State, e: Event) -> (State, error)`\n" +
	"- Returns `(err == nil) implies result is Done`\n" +
	"#### State Machine\n- Terminal check: `Terminal`\n~~~mermaid\nstateDiagram-v2\n" +
	"[*] --> Ready\nReady --> Done : Finish\nDone --> [*]\n~~~\n" +
	"### `Terminal(s: State) -> bool`\n- Returns `result == (tag(s) == 1)`\n"

const machineSource = `import "errors"
type State int32
const (Ready State = iota; Done)
type Event int32
const Finish Event = 5
func Step(s State, e Event) (State, error) {
	if s == Ready && e == Finish { return Done, nil }
	return s, errors.New("invalid transition")
}
func Terminal(s State) bool { return s == Done }
`

func TestStateMachineChecksAcceptedAndOmittedPairs(t *testing.T) {
	requireZ3(t)
	options := storeypole.VerifyOptions{}
	dir := samplePackage(t, machineSpec, machineSource)
	if report := storeypole.Verify(t.Context(), []string{dir}, options); !report.Passed || report.Summary.StateMachines != 1 {
		t.Fatalf("state machine failed: %+v", report)
	}
	wrong := strings.Replace(machineSource, "s == Ready && e == Finish", "s == Done || (s == Ready && e == Finish)", 1)
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, machineSpec, wrong)}, options), "scenario")
	if d.Witness == nil || d.Witness.Inputs["state"] != "Done" || d.Witness.Inputs["event"] != "Finish" {
		t.Fatalf("closed-world violation needs an enum witness: %+v", d.Witness)
	}
}

func TestStateMachineRejectsUndocumentedEnumMember(t *testing.T) {
	requireZ3(t)
	options := storeypole.VerifyOptions{}
	missing := strings.Replace(machineSource, "Ready State = iota; Done", "Ready State = iota; Done; Backdoor", 1)
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, machineSpec, missing)}, options), "scenario")
	if !strings.Contains(d.Message, "Backdoor") {
		t.Fatalf("expected diagnostic for missing state: %+v", d)
	}
}
