package storeypole_test

import (
	"strings"
	"testing"

	"github.com/bradwestness/storeypole"
)

func TestVirtualStdoutIncludesOnlyMostRecentCall(t *testing.T) {
	requireZ3(t)
	spec := "# console\n## Permissions\n- Only: `io`\n## Behavior\n" +
		"### `Write(s: string) -> unit`\n" +
		"| stdout | seed | s |\n| --- | --- | --- |\n| 'seeded' | 20 | 'seeded' |\n" +
		"#### Scenario: capture separately\n" +
		"- When `Write('one')`\n- Then `stdout == 'one'`\n" +
		"- When `Write('two')`\n- Then `stdout == 'two'`\n"
	code := "import \"os\"; func Write(s string) { _, _ = os.Stdout.WriteString(s) }"
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, code)}, storeypole.VerifyOptions{})
	if !report.Passed || report.Summary.Examples != 2 {
		t.Fatalf("virtual stdout scenario failed: %+v", report)
	}
}

func TestVirtualFilesystemPersistsWithinEachScenario(t *testing.T) {
	requireZ3(t)
	spec := "# filesystem\n## Permissions\n- Only: `fs, alloc`\n## Behavior\n" +
		"### `Save(data: bytes) -> bool`\n" +
		"#### Scenario: persist a virtual file\n- Given `fs['result.txt'] is absent`\n" +
		"- When `Save(b\"abc\")`\n- Then `returns == true`\n- Then `fs['result.txt'] == b\"abc\"`\n" +
		"- When `Read()`\n- Then `returns contains 'bc'`\n" +
		"### `Read() -> bytes`\n" +
		"#### Scenario: a fresh filesystem\n- When `Read()`\n- Then `returns == b\"\"`\n"
	source := `import "os"
func Save(data []byte) bool {
	root, err := os.OpenRoot(".")
	if err != nil { return false }
	err = root.WriteFile("result.txt", data, 0600)
	_ = root.Close()
	return err == nil
}
func Read() []byte {
	root, err := os.OpenRoot(".")
	if err != nil { return nil }
	value, _ := root.ReadFile("result.txt")
	_ = root.Close()
	return value
}
`
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, source)}, storeypole.VerifyOptions{})
	if !report.Passed || report.Summary.Examples != 2 {
		t.Fatalf("virtual filesystem scenario failed: %+v", report)
	}
}

func TestVirtualHTTPRegistersTimeoutAndRecordsOutboundRequests(t *testing.T) {
	requireZ3(t)
	spec := "# http\n## Permissions\n- Only: `http`\n## Behavior\n" +
		"### `Probe(url: string) -> i64`\n" +
		"#### Scenario: scripted status and timeout\n- Given `http HEAD 'https://service.test/ready' -> 204 ''`\n" +
		"- Given `http HEAD 'https://service.test/slow' -> timeout`\n" +
		"- When `Probe('https://service.test/ready')`\n- Then `returns == 204`\n" +
		"- Then `http HEAD 'https://service.test/ready' was called with ''`\n" +
		"- When `Probe('https://service.test/slow')`\n- Then `returns == -1`\n" +
		"- Then `http HEAD 'https://service.test/slow' was called`\n"
	source := `import "net/http"
func Probe(url string) int64 {
	response, err := http.Head(url)
	if err != nil { return -1 }
	return int64(response.StatusCode)
}
`
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, source)}, storeypole.VerifyOptions{})
	if !report.Passed || report.Summary.Examples != 1 {
		t.Fatalf("virtual HTTP scenario failed: %+v", report)
	}
}

func TestVirtualHTTPPostAndResponseBody(t *testing.T) {
	requireZ3(t)
	spec := "# http\n## Permissions\n- Only: `http, alloc`\n## Behavior\n" +
		"### `Submit(url: string, body: string) -> bytes`\n" +
		"#### Scenario: request and response bodies\n- Given `http POST 'https://service.test/charge' -> 200 'accepted'`\n" +
		"- When `Submit('https://service.test/charge', 'order:1')`\n" +
		"- Then `returns contains 'accepted'`\n" +
		"- Then `http POST 'https://service.test/charge' was called with 'order:1'`\n"
	source := `import ("io"; "net/http"; "strings")
func Submit(url, body string) []byte {
	res, err := http.Post(url, "text/plain", strings.NewReader(body))
	if err != nil { return nil }
	data, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	return data
}
`
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, source)}, storeypole.VerifyOptions{})
	if !report.Passed || report.Summary.Examples != 1 {
		t.Fatalf("virtual HTTP body exchange failed: %+v", report)
	}
}

func TestVirtualDatabaseUsesIsolatedKeyValueState(t *testing.T) {
	requireZ3(t)
	spec := "# database\n## Permissions\n- Only: `db, alloc`\n## Behavior\n" +
		"### `Put(key: string, data: bytes) -> bool`\n" +
		"#### Scenario: database persists values\n- Given `db['order:1'] is absent`\n" +
		"- When `Put('order:1', b\"paid\")`\n- Then `returns == true`\n- Then `db['order:1'] == 'paid'`\n" +
		"- Then `fs['6f726465723a31'] is absent`\n"
	source := `import ("encoding/hex"; "os")
func Put(key string, data []byte) bool {
	db, err := os.OpenRoot("db")
	if err != nil { return false }
	err = db.WriteFile(hex.EncodeToString([]byte(key)), data, 0600)
	_ = db.Close()
	return err == nil
}
`
	options := storeypole.VerifyOptions{}
	report := storeypole.Verify(t.Context(), []string{samplePackage(t, spec, source)}, options)
	if !report.Passed || report.Summary.Examples != 1 {
		t.Fatalf("virtual database scenario failed: %+v", report)
	}
	bad := strings.Replace(spec, "db, alloc", "fs, alloc", 1)
	rejected(t, storeypole.Verify(t.Context(), []string{samplePackage(t, bad, source)}, options), "capabilities")
}
