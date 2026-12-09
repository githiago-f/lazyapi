package script

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBefore_AsyncIsAwaited(t *testing.T) {
	src := `
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
export async function before(req) {
  await sleep(20);
  req.headers["X-Signed"] = await Promise.resolve("yes");
  return req;
}`
	res := Before(src, baseData(), Options{})
	if res.Error != "" || !res.Defined {
		t.Fatalf("Before = %+v", res)
	}
	if got := res.Request.Headers["X-Signed"]; got != "yes" {
		t.Errorf("X-Signed = %q", got)
	}
}

func TestBefore_AsyncRejectionIsAnError(t *testing.T) {
	src := `export async function before() { await null; throw new Error("no key"); }`
	res := Before(src, baseData(), Options{})
	if !strings.Contains(res.Error, "before(): Error: no key") {
		t.Errorf("error = %q", res.Error)
	}
}

func TestBefore_PromiseThatNeverSettles(t *testing.T) {
	src := `export function before() { return new Promise(() => {}); }`
	res := Before(src, baseData(), Options{})
	if !strings.Contains(res.Error, "never settles") {
		t.Errorf("error = %q", res.Error)
	}
}

func TestBefore_TimesOutWhileWaiting(t *testing.T) {
	src := `export function before() { return new Promise((r) => setTimeout(r, 60000)); }`
	start := time.Now()
	res := Before(src, baseData(), Options{Timeout: 50 * time.Millisecond})
	if !strings.Contains(res.Error, "timed out") || time.Since(start) > 5*time.Second {
		t.Errorf("error = %q after %s", res.Error, time.Since(start))
	}
}

func TestRun_AsyncTestsAndAfterAreAwaited(t *testing.T) {
	src := `
test("waits for a timer", async () => {
  const v = await new Promise((r) => setTimeout(() => r(response.status), 10));
  expect(v).toBe(200);
});
test("async failure", async () => {
  await new Promise((r) => setTimeout(r, 5));
  expect(1).toBe(2);
});
export async function after(res) {
  await new Promise((r) => setTimeout(r, 5));
  console.log("cleaned", res.status);
}`
	res := Run(src, baseData(), Options{})
	if res.PassCount != 1 || res.FailCount != 1 || res.ScriptError != "" {
		t.Fatalf("result = %+v", res)
	}
	if !res.AfterRan || res.AfterError != "" || len(res.Logs) != 1 || res.Logs[0].Message != "cleaned 200" {
		t.Errorf("after: %+v", res)
	}
}

func TestRun_AsyncAfterRejection(t *testing.T) {
	src := `export async function after() { throw new Error("cleanup failed"); }`
	res := Run(src, baseData(), Options{})
	if res.AfterError != "after(): Error: cleanup failed" {
		t.Errorf("AfterError = %q", res.AfterError)
	}
}

func TestRun_IntervalsAndClear(t *testing.T) {
	src := `
let n = 0;
const id = setInterval(() => { n++; if (n === 3) clearInterval(id); }, 1);
const never = setTimeout(() => { throw new Error("cleared timer ran"); }, 1);
clearTimeout(never);
setImmediate((x) => test("setImmediate args", () => expect(x).toBe(1)), 1);
queueMicrotask(() => test("microtask", () => expect(n).toBe(0)));
setTimeout(() => test("interval stopped at 3", () => expect(n).toBe(3)), 30);`
	mustPass(t, Run(src, baseData(), Options{}))
}

func TestRun_Polyfills(t *testing.T) {
	src := `
test("TextEncoder/TextDecoder", () => {
  const bytes = new TextEncoder().encode("olá 🚀");
  expect(bytes instanceof Uint8Array).toBe(true);
  expect(bytes.length).toBe(9);
  expect(new TextDecoder().decode(bytes)).toBe("olá 🚀");
  expect(new TextDecoder().decode(bytes.buffer)).toBe("olá 🚀");
});
test("atob/btoa", () => {
  expect(btoa("hello")).toBe("aGVsbG8=");
  expect(atob("aGVsbG8=")).toBe("hello");
  expect(atob(btoa("ÿ\u0000a"))).toBe("ÿ\u0000a");
  let threw = false;
  try { btoa("🚀"); } catch (e) { threw = true; }
  expect(threw).toBe(true);
});
test("URL", () => {
  const u = new URL("/v1/users?id=1&q=a+b#top", "https://User:pw@API.example.com:443/base");
  expect(u.href).toBe("https://User:pw@api.example.com/v1/users?id=1&q=a+b#top");
  expect(u.origin).toBe("https://api.example.com");
  expect(u.pathname).toBe("/v1/users");
  expect(u.searchParams.get("q")).toBe("a b");
  u.searchParams.set("page", "2");
  expect(u.search).toBe("?id=1&q=a+b&page=2");
  u.hash = "";
  expect(String(u)).toBe("https://User:pw@api.example.com/v1/users?id=1&q=a+b&page=2");
  expect(URL.canParse("not a url")).toBe(false);
  expect(new URL("http://localhost:8080").host).toBe("localhost:8080");
});
test("URLSearchParams", () => {
  const p = new URLSearchParams({ a: "1", b: "x y" });
  p.append("a", "2");
  expect(p.getAll("a")).toEqual(["1", "2"]);
  expect(p.toString()).toBe("a=1&b=x+y&a=2");
  expect(Array.from(p.keys())).toEqual(["a", "b", "a"]);
  expect(new URLSearchParams("?k=%C3%A1").get("k")).toBe("á");
});
test("structuredClone", () => {
  const src = { d: new Date(0), m: new Map([["k", [1]]]), s: new Set([1]) };
  src.self = src;
  const c = structuredClone(src);
  expect(c === src).toBe(false);
  expect(c.self).toBe(c);
  expect(c.d.getTime()).toBe(0);
  expect(c.m.get("k")).toEqual([1]);
});
test("crypto", () => {
  expect(crypto.randomUUID()).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
  const buf = crypto.getRandomValues(new Uint8Array(32));
  expect(buf.length).toBe(32);
  expect(buf.some((b) => b !== 0)).toBe(true);
});
test("globals", () => {
  expect(globalThis.self).toBe(globalThis);
  expect(typeof performance.now()).toBe("number");
});`
	mustPass(t, Run(src, baseData(), Options{}))
}

func writeGlobal(t *testing.T, dir, source string) *Global {
	t.Helper()
	path := filepath.Join(dir, "global.js")
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	return &Global{Source: source, Filename: path}
}

func TestGlobal_HelpersHooksAndTests(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "b64.js"), []byte(`export const toB64 = (s) => btoa(s);`), 0o644); err != nil {
		t.Fatal(err)
	}
	global := writeGlobal(t, dir, `
import { toB64 } from "./b64.js";
export { toB64 };
export function token() { return "tk"; }
export const faker = "must not replace the built-in";
export async function before(req) {
  req.headers.Order = "global";
}
export function after() { console.log("global after"); }
test("responds fast", () => expect(response.time).toBeLessThan(1000));
`)
	opts := Options{Root: dir, ResolveDir: dir, Global: global}
	src := `
export function before(req) {
  req.headers.Order += ",op";
  req.headers.Auth = toB64("u:" + token());
}
export function after() { console.log("op after"); }
test("uses a global helper", () => expect(lazyapi.global.token()).toBe("tk"));
test("built-ins win", () => expect(typeof faker.uuid).toBe("function"));`

	data := baseData()
	data.Request.Headers["X-Id"] = "{{$token}}"
	br := Before(src, data, opts)
	if br.Error != "" {
		t.Fatalf("Before = %+v", br)
	}
	h := br.Request.Headers
	if h["Order"] != "global,op" || h["Auth"] != "dTp0aw==" || h["X-Id"] != "tk" {
		t.Errorf("headers = %v", h)
	}

	res := Run(src, data, opts)
	mustPass(t, res)
	if res.PassCount != 3 {
		t.Errorf("tests = %+v", res.Results)
	}
	if len(res.Logs) != 2 || res.Logs[0].Message != "op after" || res.Logs[1].Message != "global after" {
		t.Errorf("logs = %+v", res.Logs)
	}
}

func TestGlobal_WithoutResponseOnlyHelpers(t *testing.T) {
	dir := t.TempDir()
	global := writeGlobal(t, dir, `
export const double = (n) => n * 2;
test("needs a response", () => expect(response.status).toBe(200));
export function after() { throw new Error("must not run"); }`)
	data := baseData()
	data.Response = nil
	res := Run(`test("flow", () => expect(double(2)).toBe(4));`, data, Options{Root: dir, ResolveDir: dir, Global: global})
	mustPass(t, res)
	if res.PassCount != 1 || res.AfterRan {
		t.Errorf("result = %+v", res)
	}
}

func TestGlobal_CompileErrorNamesTheFile(t *testing.T) {
	dir := t.TempDir()
	global := writeGlobal(t, dir, `export const = ;`)
	_, err := Compile("", Options{Root: dir, Global: global})
	if err == nil || !strings.Contains(err.Error(), "global script global.js") {
		t.Errorf("err = %v", err)
	}
}
