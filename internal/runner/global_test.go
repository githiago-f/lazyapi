package runner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/githiago-f/lazyapi/v2/internal/store"
)

// A global script signs every request (async before) and adds a test to
// every operation, also those without a script; an operation script and a
// flow use its helpers without importing them.
func TestRun_GlobalScript(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Signature") != "c2lnbmVk" {
			w.WriteHeader(401)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	dir := t.TempDir()
	write := func(rel, data string) {
		t.Helper()
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("spec.yml", `openapi: 3.0.0
info: {title: t, version: "1"}
x-lazyapi-tests: .lazyapi/tests/global.js
paths:
  /a:
    get:
      operationId: a
      responses: {"200": {description: OK}, "401": {description: no}}
  /b:
    get:
      operationId: b
      x-lazyapi-tests: .lazyapi/tests/b.js
      responses: {"200": {description: OK}, "401": {description: no}}
`)
	write(".lazyapi/tests/global.js", `
export const sign = (s) => btoa(s);
export async function before(req) {
  await new Promise((r) => setTimeout(r, 1));
  req.headers["X-Signature"] = sign("signed");
}
test("signed request accepted", () => expect(response.status).toBe(200));
`)
	write(".lazyapi/tests/b.js", `test("helper from the global script", () => expect(sign("x")).toBe("eA=="));`)
	write(".lazyapi/flows/f.js", `test("flow sees helpers", () => expect(sign("x")).toBe("eA=="));`)

	specPath := filepath.Join(dir, "spec.yml")
	spec, err := store.ParseSpec(specPath)
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(context.Background(), spec, specPath, Options{Server: srv.URL, Filter: Filter{Methods: SafeMethods}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"a": 1, "b": 2} // test checks per operation
	for _, op := range rep.Operations {
		tests := 0
		for _, c := range op.Checks {
			if !c.Passed {
				t.Errorf("%s: failed check %+v", op.OperationID, c)
			}
			if c.Kind == CheckTest {
				tests++
			}
		}
		if op.Outcome != Passed || tests != want[op.OperationID] {
			t.Errorf("%s: outcome %s, %d tests: %+v", op.OperationID, op.Outcome, tests, op.Checks)
		}
	}

	flow := RunFlow(context.Background(), spec, specPath, filepath.Join(dir, ".lazyapi/flows/f.js"), Options{Server: srv.URL}, map[string]string{}, map[string]string{})
	if flow.Outcome != Passed || len(flow.Checks) != 1 {
		t.Errorf("flow = %+v", flow)
	}
}
