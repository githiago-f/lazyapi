package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

// A request that before() stops is reported, not a crash (it has no response).
func TestSendRequest_NotSentPrintsChecks(t *testing.T) {
	spec := writeSpec(t, `openapi: 3.0.0
info: {title: t, version: "1"}
servers: [{url: "http://127.0.0.1:1"}]
paths:
  /x:
    get:
      operationId: x
      x-lazyapi-tests: t.js
      responses: {"200": {description: OK}}
`)
	writeFile(t, filepath.Join(filepath.Dir(spec), "t.js"), `export async function before() { throw new Error("no key"); }`)
	out, err := captureStdout(t, func() error { return SendRequest([]string{spec, "--op", "x"}) })
	if ExitCode(err) != 1 {
		t.Fatalf("exit = %d (%v)", ExitCode(err), err)
	}
	for _, want := range []string{"Request not sent: before() failed", "before(): Error: no key"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}
