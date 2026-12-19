package storeypole_test

import (
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
)

func TestVirtualNetDialWriteReadAndFailClosed(t *testing.T) {
	requireZ3(t)
	spec := "# sockets\n## Permissions\n- Only: `net, alloc`\n## Behavior\n" +
		"### `Exchange(addr: string, payload: string) -> bytes`\n" +
		"#### Scenario: scripted tcp exchange and timeout\n" +
		"- Given `net tcp '127.0.0.1:9000' -> 'PONG'`\n" +
		"- Given `net tcp '127.0.0.1:9001' -> timeout`\n" +
		"- When `Exchange('127.0.0.1:9000', 'PING')`\n" +
		"- Then `returns == b\"PONG\"`\n" +
		"- Then `net tcp '127.0.0.1:9000' was called with 'PING'`\n" +
		"- Then `net tcp '127.0.0.1:9001' was not called`\n" +
		"- When `Exchange('127.0.0.1:9001', 'PING')`\n" +
		"- Then `returns == b\"\"`\n" +
		"- Then `net tcp '127.0.0.1:9001' was called`\n" +
		"- When `Exchange('127.0.0.1:9999', 'AMBIENT')`\n" +
		"- Then `returns == b\"\"`\n" +
		"#### Simulate (3 seeds, seed_start: 10)\n" +
		"- Given `net tcp '127.0.0.1:9000' -> 'OK'`\n" +
		"- `len(Exchange('127.0.0.1:9000', 'HI')) == 2`\n"
	source := `import ("io"; "net")
func Exchange(addr, payload string) []byte {
	conn, err := net.Dial("tcp", addr)
	if err != nil { return nil }
	_, err = conn.Write([]byte(payload))
	if err != nil {
		_ = conn.Close()
		return nil
	}
	data, _ := io.ReadAll(conn)
	_ = conn.Close()
	return data
}
`
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, source)}, storeypole.VerifyOptions{})
	if !report.Passed || report.Summary.Examples != 1 || report.Summary.Simulations != 3 {
		t.Fatalf("virtual net scenario/simulation failed: %+v", report)
	}

	// Without net permission, net.Dial must fail closed at capabilities.
	noNet := strings.Replace(spec, "net, alloc", "alloc", 1)
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, noNet, source)}, storeypole.VerifyOptions{}), "capabilities")
	if !strings.Contains(d.Message, "net") {
		t.Fatalf("expected net capability error: %+v", d)
	}

	// io.WriteString on net.Conn works without []byte allocation.
	writeStrSpec := "# sockets/writestr\n## Permissions\n- Only: `net`\n## Behavior\n" +
		"### `Send(addr: string, msg: string) -> bool`\n" +
		"#### Scenario: write string over tcp\n" +
		"- Given `net tcp '127.0.0.1:9002' -> ''`\n" +
		"- When `Send('127.0.0.1:9002', 'hello')`\n" +
		"- Then `returns == true`\n" +
		"- Then `net tcp '127.0.0.1:9002' was called with 'hello'`\n"
	writeStrCode := `import ("io"; "net")
func Send(addr, msg string) bool {
	conn, err := net.Dial("tcp", addr)
	if err != nil { return false }
	_, err = io.WriteString(conn, msg)
	_ = conn.Close()
	return err == nil
}
`
	if got := storeypole.Verify(t.Context(), []string{samplePackage(t, writeStrSpec, writeStrCode)}, storeypole.VerifyOptions{}); !got.Passed {
		t.Fatalf("io.WriteString over net.Conn failed: %+v", got)
	}
}

func TestVirtualAsyncContextCancellationAndDeadlines(t *testing.T) {
	requireZ3(t)
	cancelSpec := "# async/cancel\n## Permissions\n- Only: `async`\n## Behavior\n" +
		"### `Survives(abort: bool) -> bool`\n" +
		"- Returns `result == (not abort)`\n\n" +
		"| abort | returns |\n| --- | --- |\n| false | true |\n| true | false |\n"
	cancelCode := `import "context"
func Survives(abort bool) bool {
	ctx, cancel := context.WithCancel(context.Background())
	if abort {
		cancel()
	}
	ok := ctx.Err() == nil
	cancel()
	return ok
}
`
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, cancelSpec, cancelCode)}, storeypole.VerifyOptions{})
	if !report.Passed || report.Summary.Proofs < 1 || report.Summary.Examples != 2 {
		t.Fatalf("context.WithCancel proof/execution failed: %+v", report)
	}

	// Missing async permission must fail closed at capabilities.
	noAsync := strings.Replace(cancelSpec, "Only: `async`", "Only: `pure`", 1)
	rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, noAsync, cancelCode)}, storeypole.VerifyOptions{}), "capabilities")

	// Deterministic deadline checks against virtual clock and Simulate replay.
	deadlineSpec := "# async/deadline\n## Permissions\n- Only: `async, clock`\n## Behavior\n" +
		"### `Expired(deadlineUnix: i64) -> bool`\n" +
		"#### Scenario: deadline advances with virtual clock\n" +
		"- Given `clock = '2026-01-01T00:00:00Z'`\n" +
		"- When `Expired(1767225610)`\n- Then `returns == false`\n" +
		"- When `advance_clock(15s)`\n" +
		"- When `Expired(1767225610)`\n- Then `returns == true`\n" +
		"#### Simulate (4 seeds, seed_start: 1)\n" +
		"- Given `clock = '2026-01-01T00:00:00Z'`\n" +
		"- `Expired(1767225610) == false`\n"
	deadlineCode := `import ("context"; "time")
func Expired(deadlineUnix int64) bool {
	ctx, cancel := context.WithDeadline(context.Background(), time.Unix(deadlineUnix, 0))
	done := ctx.Err() != nil
	cancel()
	return done
}
`
	report = storeypole.Verify(t.Context(), []string{samplePackage(t, deadlineSpec, deadlineCode)}, storeypole.VerifyOptions{})
	if !report.Passed || report.Summary.Examples != 1 || report.Summary.Simulations != 4 {
		t.Fatalf("context.WithDeadline scenario/simulation failed: %+v", report)
	}

	// context.WithTimeout with zero timeout expires immediately; positive timeout remains active.
	timeoutSpec := "# async/timeout\n## Permissions\n- Only: `async, clock`\n## Behavior\n" +
		"### `TimedOut(seconds: i64) -> bool`\n- Given `0 <= seconds <= 60`\n\n" +
		"| seconds | returns |\n| --- | --- |\n| 0 | true |\n| 5 | false |\n"
	timeoutCode := `import ("context"; "time")
func TimedOut(seconds int64) bool {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(seconds)*time.Second)
	done := ctx.Err() != nil
	cancel()
	return done
}
`
	if got := storeypole.Verify(t.Context(), []string{samplePackage(t, timeoutSpec, timeoutCode)}, storeypole.VerifyOptions{}); !got.Passed || got.Summary.Examples != 2 {
		t.Fatalf("context.WithTimeout failed: %+v", got)
	}
}

func TestVirtualAsyncWaitGroupProofAndDeterministicTaskExecution(t *testing.T) {
	requireZ3(t)
	spec := "# async/wg\n## Permissions\n- Only: `async, io`\n## Behavior\n" +
		"### `RunWork(x: i64) -> i64`\n" +
		"- Given `0 <= x <= 100`\n- Returns `result == x + 1`\n" +
		"#### Scenario: deterministic WaitGroup.Go replay\n" +
		"- When `RunWork(41)`\n- Then `returns == 42`\n- Then `stdout == 'step'`\n" +
		"#### Simulate (3 seeds, seed_start: 5)\n" +
		"- `RunWork(10) == 11`\n"
	code := `import ("os"; "sync")
func emitStep() {
	_, _ = os.Stdout.WriteString("step")
}
func RunWork(x int64) int64 {
	var wg sync.WaitGroup
	wg.Add(1)
	wg.Done()
	wg.Go(emitStep)
	wg.Wait()
	return x + 1
}
`
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, code)}, storeypole.VerifyOptions{})
	if !report.Passed || report.Summary.Proofs < 1 || report.Summary.Examples != 1 || report.Summary.Simulations != 3 {
		t.Fatalf("WaitGroup proof/scenario/simulation failed: %+v", report)
	}

	// Unbalanced WaitGroup (missing Done before Wait) must fail closed at proof stage!
	deadlockCode := strings.Replace(code, "\twg.Done()\n", "", 1)
	d := rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, spec, deadlockCode)}, storeypole.VerifyOptions{}), "proof")
	if !strings.Contains(d.Message, "WaitGroup") {
		t.Fatalf("expected WaitGroup deadlock proof failure: %+v", d)
	}

	// Missing async permission must fail closed at capabilities.
	noAsync := strings.Replace(spec, "async, io", "io", 1)
	rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, noAsync, code)}, storeypole.VerifyOptions{}), "capabilities")
}
