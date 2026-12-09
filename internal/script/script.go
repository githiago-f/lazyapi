// Package script runs JavaScript/TypeScript test scripts against HTTP
// requests and responses.
//
// Scripts are bundled with esbuild (so they may use ES modules, TypeScript,
// relative imports and https:// imports) and executed in a sandboxed goja
// runtime with no filesystem or process access. The globals available to
// scripts are documented in lazyapi.d.ts (see Types).
package script

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/githiago-f/lazyapi/v2/internal/env"
	"github.com/githiago-f/lazyapi/v2/internal/fake"
	"github.com/githiago-f/lazyapi/v2/internal/model"
)

//go:embed prelude.js
var prelude string

//go:embed polyfills.js
var polyfills string

//go:embed lazyapi.d.ts
var Types string

// DefaultTimeout bounds script execution when Options.Timeout is zero.
const DefaultTimeout = 30 * time.Second

// Response is an HTTP response exposed to scripts.
type Response struct {
	Status     int
	StatusText string
	Header     http.Header
	Body       string
	Duration   time.Duration
	// Ref identifies the operation that produced the response, when known.
	// It is what expect(response).toMatchSchema() validates against.
	Ref *model.OpenAPIRef
}

// SendOptions are the per-call overrides accepted by lazyapi.send().
type SendOptions struct {
	Params  map[string]string `json:"params"`
	Query   map[string]string `json:"query"`
	Headers map[string]string `json:"headers"`
	Body    any               `json:"body"` // string, or any JSON value (encoded)
}

// SendFunc performs a request for lazyapi.send(). target is an operationId or
// "METHOD /path".
type SendFunc func(target string, opts SendOptions) (*Response, error)

// ContractFunc validates a response against the API contract of ref.
type ContractFunc func(ref model.OpenAPIRef, resp *Response) error

// ExecData is the context a script runs in.
type ExecData struct {
	Request  model.Request
	Response *Response // nil when no request has been sent yet

	// Env and Vars are exposed as env.* and vars.*; scripts may mutate them.
	Env  map[string]string
	Vars map[string]string

	Send     SendFunc     // optional: enables lazyapi.send()
	Contract ContractFunc // optional: enables expect(response).toMatchSchema()

	// Iteration (0-based) and Iterations of a data-driven run (lazyapi
	// .iteration, lazyapi.iterations). Iterations 0 means a single run.
	Iteration, Iterations int
}

// Options control how a script is bundled and executed.
type Options struct {
	// Filename is used in error messages; a .ts/.tsx suffix enables TypeScript.
	Filename string
	// ResolveDir is the directory relative imports are resolved against.
	ResolveDir string
	// Root confines local imports; defaults to ResolveDir.
	Root string
	// Modules fetches https:// imports. Nil disables URL imports.
	Modules *ModuleLoader
	// Timeout bounds execution (DefaultTimeout when zero).
	Timeout time.Duration
	// Global is the spec's global script, run before this one (nil: none).
	Global *Global
}

// TestResult is one test() outcome.
type TestResult struct {
	Name    string `json:"name"`
	Passed  bool   `json:"passed"`
	Message string `json:"message,omitempty"`
}

// LogEntry is a captured console.* call.
type LogEntry struct {
	Level   string `json:"level"`
	Message string `json:"message"`
}

// Result is the outcome of running a script.
type Result struct {
	Results     []TestResult `json:"results"`
	Logs        []LogEntry   `json:"logs,omitempty"`
	ScriptError string       `json:"error,omitempty"`
	// AfterError is set when the exported after(res) hook threw.
	AfterError string `json:"afterError,omitempty"`
	// AfterRan reports whether the script exported after() and it was called.
	AfterRan  bool `json:"afterRan,omitempty"`
	PassCount int  `json:"passed"`
	FailCount int  `json:"failed"`
}

// Failed reports whether any test failed or the script errored.
func (r Result) Failed() bool {
	return r.FailCount > 0 || r.ScriptError != "" || r.AfterError != ""
}

// Global is a script shared by every operation of a spec (the spec's root
// x-lazyapi-tests, or .lazyapi/global.js). It runs in the same runtime
// before the operation's script: its exports become globals (helpers usable
// without importing them) and serve {{$name}}, its before(req) runs before
// the operation's, its after(res) after the operation's, and its top-level
// test() calls count for every operation that has a response.
type Global struct {
	Source string
	// Filename is the script's path; relative imports resolve from its
	// directory (within Options.Root).
	Filename string
}

// Program is a script bundled once and run in both phases (before the
// request, after the response).
type Program struct {
	code   string // the operation's script; "" when there is none
	global string // the global script; "" when there is none
	opts   Options
}

// Compile bundles source and the global script of opts.
func Compile(source string, opts Options) (*Program, error) {
	p := &Program{opts: opts}
	var err error
	if p.code, err = bundle(source, opts, moduleVar); err != nil {
		return nil, err
	}
	if g := opts.Global; g != nil && strings.TrimSpace(g.Source) != "" {
		gopts := opts
		gopts.Filename = g.Filename
		if g.Filename != "" {
			gopts.ResolveDir = filepath.Dir(g.Filename)
		}
		if p.global, err = bundle(g.Source, gopts, globalVar); err != nil {
			return nil, fmt.Errorf("global script %s: %w", filepath.Base(g.Filename), err)
		}
	}
	return p, nil
}

// Run bundles and executes source, returning the collected test results.
// It never panics; bundling and runtime errors end up in Result.ScriptError.
func Run(source string, data ExecData, opts Options) Result {
	p, err := Compile(source, opts)
	if err != nil {
		return Result{ScriptError: err.Error(), Results: []TestResult{}}
	}
	return p.Run(data)
}

// Run executes the script after the response: the global script, the
// top level (tests), pending timers and async tests, then after(res).
func (p *Program) Run(data ExecData) (result Result) {
	result.Results = []TestResult{}
	b := &bridge{data: data, result: &result}
	vm, stop, err := newRuntime(b, p.opts)
	if err != nil {
		result.ScriptError = err.Error()
		return finish(result)
	}
	defer stop()

	// Without a response (flows, a test run with nothing sent) the global
	// script only provides helpers: its tests and hooks need a response.
	withResponse := data.Response != nil
	var errs []string
	if p.global != "" {
		b.evaluating = !withResponse
		err = p.runGlobal(vm)
		b.evaluating = false
		if isTimeout(err) {
			result.ScriptError = jsError(err)
			return finish(result)
		}
		if err != nil && withResponse {
			errs = append(errs, "global script: "+jsError(err))
		}
	}
	_, err = vm.RunScript(scriptName(p.opts), p.code)
	if err == nil {
		// Timers and the promises of async tests.
		err = b.loop.run(nil)
	}
	if err != nil {
		errs = append(errs, jsError(err))
	}
	result.ScriptError = strings.Join(errs, "; ")
	// after(res) runs even when tests failed or the top level threw: it is
	// for cleanup. Not after a timeout (the VM is interrupted).
	if !isTimeout(err) {
		hooks := []hook{{exports(vm, moduleVar), "after()"}}
		if withResponse {
			hooks = append(hooks, hook{exports(vm, globalVar), "global after()"})
		}
		b.runAfter(hooks)
	}
	return finish(result)
}

const (
	moduleVar = "__lazyapi_module"
	globalVar = "__lazyapi_global"
)

// exposeGlobals makes the global script's exports globals (without
// replacing the built-in ones) and lazyapi.global.
const exposeGlobals = `(function (g, e) {
  if (!e || typeof e !== "object") return;
  Object.keys(e).forEach(function (k) {
    if (k === "before" || k === "after" || k === "default" || k === "__esModule" || k in g) return;
    Object.defineProperty(g, k, { get: function () { return e[k]; }, configurable: true });
  });
  g.lazyapi.global = e;
})(globalThis, __lazyapi_global.exports);`

// runGlobal evaluates the global script and exposes its exports, also when
// its top level threw (exports are assigned before the body runs).
func (p *Program) runGlobal(vm *goja.Runtime) error {
	name := "global.js"
	if p.opts.Global != nil && p.opts.Global.Filename != "" {
		name = p.opts.Global.Filename
	}
	_, err := vm.RunScript(name, p.global)
	if isTimeout(err) {
		return err
	}
	if _, xerr := vm.RunString(exposeGlobals); xerr != nil && err == nil {
		err = xerr
	}
	return err
}

type hook struct {
	exports *goja.Object
	label   string
}

// runAfter calls the exported after(res) of each module, awaiting it.
func (b *bridge) runAfter(hooks []hook) {
	for _, h := range hooks {
		if h.exports == nil {
			continue
		}
		fn, ok := goja.AssertFunction(h.exports.Get("after"))
		if !ok {
			continue
		}
		b.result.AfterRan = true
		ret, err := fn(goja.Undefined(), b.vm.Get("response"))
		if err == nil {
			_, err = b.await(ret)
		}
		if err != nil && b.result.AfterError == "" {
			b.result.AfterError = h.label + ": " + jsError(err)
		}
		if isTimeout(err) {
			return
		}
	}
}

// exports returns module.exports of the module object name, or nil.
func exports(vm *goja.Runtime, name string) *goja.Object {
	mod := vm.Get(name)
	if mod == nil || goja.IsUndefined(mod) {
		return nil
	}
	e := mod.ToObject(vm).Get("exports")
	if e == nil || goja.IsUndefined(e) || goja.IsNull(e) {
		return nil
	}
	return e.ToObject(vm)
}

// newRuntime creates a VM with the bridge, the polyfills, the prelude and
// the module objects, and arms the timeout. stop must be called when done.
func newRuntime(b *bridge, opts Options) (*goja.Runtime, func(), error) {
	vm := goja.New()
	b.vm = vm
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	done := make(chan struct{})
	msg := fmt.Sprintf("script timed out after %s", timeout)
	b.loop = &loop{done: done, timeout: msg}
	if err := vm.Set("__lazyapi_polyfills", b.polyfills()); err != nil {
		return nil, nil, err
	}
	if err := vm.Set("__lazyapi", b.object()); err != nil {
		return nil, nil, err
	}
	timer := time.AfterFunc(timeout, func() {
		vm.Interrupt(msg)
		close(done)
	})
	stop := func() { timer.Stop() }
	for _, s := range []struct{ name, code string }{
		{"lazyapi:polyfills", polyfills},
		{"lazyapi:prelude", prelude},
	} {
		if _, err := vm.RunScript(s.name, s.code); err != nil {
			stop()
			return nil, nil, fmt.Errorf("internal %s error: %s", s.name, jsError(err))
		}
	}
	if _, err := vm.RunString("var " + moduleVar + " = { exports: {} }; var " + globalVar + " = { exports: {} };"); err != nil {
		stop()
		return nil, nil, err
	}
	return vm, stop, nil
}

func scriptName(opts Options) string {
	if opts.Filename == "" {
		return "script.js"
	}
	return opts.Filename
}

// BeforeResult is the outcome of running a script's before(req) hook.
type BeforeResult struct {
	// Defined is false when the script does not export before().
	Defined bool
	// Request is the request after before() changed it.
	Request model.Request
	Logs    []LogEntry
	// Error is set when the script does not compile, before() threw or a
	// {{$name}} could not be resolved (Dynamic is then true).
	Error   string
	Dynamic bool
}

// Dynamic resolves a built-in {{$name}} (the faker); it is the DynamicFunc
// used when there is no script.
func Dynamic(name string) (string, error) {
	if v, ok := fake.Value(name); ok {
		return v, nil
	}
	return "", unknownDynamic(name)
}

func unknownDynamic(name string) error {
	return fmt.Errorf("unknown dynamic variable {{$%s}}: export function %s() from the test script, or use a built-in one (lazyapi fake)", name, name)
}

// helpers resolves {{$name}} with the function a module exports under that
// name (the script's first, then the global script's; called with no
// arguments, its result converted to text), or with the faker.
func helpers(vm *goja.Runtime, modules ...*goja.Object) env.DynamicFunc {
	return func(name string) (string, error) {
		if name != "before" && name != "after" {
			for _, exp := range modules {
				if exp == nil {
					continue
				}
				if fn, ok := goja.AssertFunction(exp.Get(name)); ok {
					v, err := fn(goja.Undefined())
					if err != nil {
						return "", fmt.Errorf("{{$%s}}: %s(): %s", name, name, jsError(err))
					}
					return jsText(vm, v), nil
				}
			}
		}
		return Dynamic(name)
	}
}

// jsText converts a helper's result: strings as they are, objects as JSON,
// null/undefined as "".
func jsText(vm *goja.Runtime, v goja.Value) string {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return ""
	}
	if obj, ok := v.(*goja.Object); ok && obj.ClassName() != "String" {
		if data, err := json.Marshal(obj.Export()); err == nil {
			return string(data)
		}
	}
	return v.String()
}

// Before runs the `export function before(req)` hook of a test script, so it
// can change the request (headers, query, params, body) before it is sent.
//
// The module's top level is evaluated first to reach the export. During that
// evaluation there is no response yet, so test() calls, console output,
// variable writes and lazyapi.send() are ignored, and errors are swallowed
// (top-level code normally reads the response). before() itself runs with
// the full API: it may call lazyapi.send() (e.g. to log in) and set vars.
// An async before() (or one returning a promise) is awaited, timers included.
// The global script's before() runs first.
func Before(source string, data ExecData, opts Options) BeforeResult {
	p, err := Compile(source, opts)
	if err != nil {
		return BeforeResult{Request: data.Request, Error: err.Error()}
	}
	return p.Before(data)
}

// Before runs the global script's and the script's before(req) hooks.
func (p *Program) Before(data ExecData) BeforeResult {
	out := BeforeResult{Request: data.Request}
	var discard Result
	data.Response = nil
	b := &bridge{data: data, result: &discard, evaluating: true}
	vm, stop, err := newRuntime(b, p.opts)
	if err != nil {
		out.Error = err.Error()
		return out
	}
	defer stop()

	if p.global != "" {
		if err := p.runGlobal(vm); isTimeout(err) {
			out.Error = jsError(err)
			return out
		}
	}
	if _, err := vm.RunScript(scriptName(p.opts), p.code); isTimeout(err) {
		out.Error = jsError(err)
		return out
	}
	// Timers the top level started belong to the evaluation, not to before().
	b.loop.timers = nil
	b.evaluating = false

	exp, gexp := exports(vm, moduleVar), exports(vm, globalVar)

	// {{$name}}: helpers exported by the script first, then the global
	// script's, then the faker.
	if len(data.Request.DynamicRefs()) > 0 {
		req, err := data.Request.WithDynamic(helpers(vm, exp, gexp))
		out.Logs = discard.Logs
		if err != nil {
			out.Error, out.Dynamic = err.Error(), true
			return out
		}
		data.Request, out.Request = req, req
	}

	reqObj := vm.ToValue(beforeRequest(data.Request))
	for _, h := range []hook{{gexp, "global before()"}, {exp, "before()"}} {
		if h.exports == nil {
			continue
		}
		fn, ok := goja.AssertFunction(h.exports.Get("before"))
		if !ok {
			continue
		}
		out.Defined = true
		ret, err := fn(goja.Undefined(), reqObj)
		if err == nil {
			ret, err = b.await(ret)
		}
		out.Logs = discard.Logs
		if err != nil {
			out.Error = h.label + ": " + jsError(err)
			return out
		}
		if obj, ok := ret.(*goja.Object); ok && !goja.IsUndefined(ret) && !goja.IsNull(ret) {
			reqObj = obj
		}
	}
	if !out.Defined {
		return out
	}
	updated, err := applyBeforeRequest(data.Request, reqObj.Export())
	if err != nil {
		out.Error = "before(): " + err.Error()
		return out
	}
	out.Request = updated
	return out
}

// beforeRequest is the mutable request object passed to before().
func beforeRequest(r model.Request) map[string]any {
	return map[string]any{
		"method":  r.Method.Label(),
		"url":     r.ResolvedURL(),
		"path":    r.URI,
		"headers": toAnyMap(r.Headers),
		"query":   toAnyMap(r.Query),
		"params":  toAnyMap(r.Params),
		"body":    r.Body.Raw,
	}
}

func toAnyMap(m map[string]string) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// applyBeforeRequest copies headers, query, params and body back from the
// object before() changed. A non-string body is JSON-encoded.
func applyBeforeRequest(r model.Request, v any) (model.Request, error) {
	obj, ok := v.(map[string]any)
	if !ok {
		return r, fmt.Errorf("must change the request in place or return an object, got %T", v)
	}
	var err error
	if r.Headers, err = stringMap(obj["headers"], r.Headers); err != nil {
		return r, fmt.Errorf("headers: %w", err)
	}
	if r.Query, err = stringMap(obj["query"], r.Query); err != nil {
		return r, fmt.Errorf("query: %w", err)
	}
	if r.Params, err = stringMap(obj["params"], r.Params); err != nil {
		return r, fmt.Errorf("params: %w", err)
	}
	switch body := obj["body"].(type) {
	case nil:
		r.Body.Raw = ""
	case string:
		r.Body.Raw = body
	default:
		data, err := json.Marshal(body)
		if err != nil {
			return r, fmt.Errorf("body: %w", err)
		}
		r.Body.Raw = string(data)
		if r.Body.Type == "" {
			r.Body.Type = model.ApplicationJSON
		}
	}
	return r, nil
}

func stringMap(v any, fallback map[string]string) (map[string]string, error) {
	if v == nil {
		return fallback, nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("expected an object, got %T", v)
	}
	out := make(map[string]string, len(m))
	for k, x := range m {
		switch t := x.(type) {
		case string:
			out[k] = t
		case nil:
		default:
			out[k] = fmt.Sprint(t)
		}
	}
	return out, nil
}

func finish(r Result) Result {
	r.PassCount, r.FailCount = 0, 0
	for _, tr := range r.Results {
		if tr.Passed {
			r.PassCount++
		} else {
			r.FailCount++
		}
	}
	return r
}

// jsError renders a goja error as "message (file:line:col)" without the
// full stack trace.
func jsError(err error) string {
	var ex *goja.Exception
	if errors.As(err, &ex) {
		msg := valueMessage(ex.Value())
		if frames := ex.Stack(); len(frames) > 0 {
			pos := frames[0].Position()
			if pos.Filename != "" && pos.Line > 0 {
				msg += fmt.Sprintf(" (%s:%d:%d)", pos.Filename, pos.Line, pos.Column)
			}
		}
		return msg
	}
	var intr *goja.InterruptedError
	if errors.As(err, &intr) {
		return fmt.Sprint(intr.Value())
	}
	return err.Error()
}

// ---------------------------------------------------------------------------
// Native bridge
// ---------------------------------------------------------------------------

type bridge struct {
	vm        *goja.Runtime
	data      ExecData
	result    *Result
	responses []*Response // index = response id seen by JS

	// evaluating is true while Before evaluates the module top level to find
	// the before() export: side effects are suppressed.
	evaluating bool

	loop *loop
}

func (b *bridge) object() map[string]any {
	if b.data.Env == nil {
		b.data.Env = map[string]string{}
	}
	if b.data.Vars == nil {
		b.data.Vars = map[string]string{}
	}
	obj := map[string]any{
		"request": b.requestData(),
		"record": func(name string, passed bool, message string) {
			if b.evaluating {
				return
			}
			b.result.Results = append(b.result.Results, TestResult{Name: name, Passed: passed, Message: message})
		},
		"log": func(level, message string) {
			if b.evaluating {
				return
			}
			b.result.Logs = append(b.result.Logs, LogEntry{Level: level, Message: message})
		},
		"envGet": mapGet(b.vm, b.data.Env),
		"envSet": func(k, v string) {
			if !b.evaluating {
				b.data.Env[k] = v
			}
		},
		"envHas": func(k string) bool { _, ok := b.data.Env[k]; return ok },
		"envAll": func() map[string]string { return copyMap(b.data.Env) },
		"varGet": mapGet(b.vm, b.data.Vars),
		"varSet": func(k, v string) {
			if !b.evaluating {
				b.data.Vars[k] = v
			}
		},
		"varHas":           func(k string) bool { _, ok := b.data.Vars[k]; return ok },
		"varAll":           func() map[string]string { return copyMap(b.data.Vars) },
		"send":             b.send,
		"iteration":        b.data.Iteration,
		"iterations":       max(1, b.data.Iterations),
		"validateContract": b.validateContract,
		"validateSchema":   validateSchema,
		"fake": func(name string) (string, error) {
			return Dynamic(name)
		},
		"fakeNames": fakeNames,
		"fakeInt":   fake.Int,
		"fakeFloat": fake.Float,
	}
	if b.data.Response != nil {
		obj["response"] = b.responseData(b.data.Response)
	} else {
		obj["response"] = nil
	}
	return obj
}

// fakeNames maps faker.* method names to the built-in variables.
func fakeNames() map[string]string {
	out := map[string]string{}
	for _, v := range fake.Vars() {
		out[fake.JSName(v.Name)] = v.Name
	}
	return out
}

func mapGet(vm *goja.Runtime, m map[string]string) func(string) goja.Value {
	return func(k string) goja.Value {
		if v, ok := m[k]; ok {
			return vm.ToValue(v)
		}
		return goja.Undefined()
	}
}

func copyMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// requestData is the script's request object: the request as sent, with
// templates resolved.
func (b *bridge) requestData() map[string]any {
	r := b.data.Request
	ctx := env.Context{Env: r.Env, Vars: r.Vars}
	resolved := func(m map[string]string) map[string]string {
		out := make(map[string]string, len(m))
		for k, v := range m {
			out[k] = env.Resolve(v, ctx)
		}
		return out
	}
	return map[string]any{
		"method":  r.Method.Label(),
		"url":     r.ResolvedURL(),
		"path":    r.URI,
		"headers": lowerKeys(resolved(r.Headers)),
		"query":   resolved(r.Query),
		"params":  resolved(r.Params),
		"body":    env.Resolve(r.Body.Raw, ctx),
	}
}

func lowerKeys(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[strings.ToLower(k)] = v
	}
	return out
}

func (b *bridge) responseData(resp *Response) map[string]any {
	id := len(b.responses)
	b.responses = append(b.responses, resp)
	headers := make(map[string]string, len(resp.Header))
	for k, vs := range resp.Header {
		headers[strings.ToLower(k)] = strings.Join(vs, ", ")
	}
	return map[string]any{
		"id":         id,
		"status":     resp.Status,
		"statusText": resp.StatusText,
		"headers":    headers,
		"body":       resp.Body,
		"time":       resp.Duration.Milliseconds(),
	}
}

func (b *bridge) send(target string, opts map[string]any) (map[string]any, error) {
	if b.evaluating {
		return nil, errors.New("lazyapi.send() at the top level is skipped while preparing before()")
	}
	if b.data.Send == nil {
		return nil, errors.New("lazyapi.send() is not available in this context")
	}
	var so SendOptions
	raw, err := json.Marshal(opts)
	if err != nil {
		return nil, fmt.Errorf("lazyapi.send(): invalid options: %w", err)
	}
	if err := json.Unmarshal(raw, &so); err != nil {
		return nil, fmt.Errorf("lazyapi.send(): invalid options: %w", err)
	}
	resp, err := b.data.Send(target, so)
	if err != nil {
		return nil, fmt.Errorf("lazyapi.send(%q): %w", target, err)
	}
	return b.responseData(resp), nil
}

// validateContract returns "" when the response matches, or the reason.
func (b *bridge) validateContract(id int) string {
	if id < 0 || id >= len(b.responses) {
		return "unknown response"
	}
	resp := b.responses[id]
	if b.data.Contract == nil {
		return "contract validation is not available (no OpenAPI spec in context)"
	}
	if resp.Ref == nil {
		return "response is not linked to an OpenAPI operation"
	}
	if err := b.data.Contract(*resp.Ref, resp); err != nil {
		return err.Error()
	}
	return ""
}

// validateSchema validates a JSON value against a JSON/OpenAPI schema.
// It returns "" on success or the validation error.
func validateSchema(valueJSON, schemaJSON string) string {
	var schema openapi3.Schema
	if err := json.Unmarshal([]byte(schemaJSON), &schema); err != nil {
		return "invalid schema: " + err.Error()
	}
	var value any
	if valueJSON != "" {
		if err := json.Unmarshal([]byte(valueJSON), &value); err != nil {
			return "invalid value: " + err.Error()
		}
	}
	if err := schema.VisitJSON(value, openapi3.MultiErrors()); err != nil {
		return err.Error()
	}
	return ""
}

// ---------------------------------------------------------------------------
// Formatting
// ---------------------------------------------------------------------------

// Format renders a result as plain text (one line per test, then logs).
func Format(r Result) string {
	var b strings.Builder
	if r.ScriptError != "" {
		fmt.Fprintf(&b, "Script error: %s\n\n", r.ScriptError)
	}
	if len(r.Results) == 0 && r.ScriptError == "" {
		b.WriteString("No tests defined. Use: test(\"name\", () => expect(response.status).toBe(200))\n")
	}
	for _, tr := range r.Results {
		mark := "PASS"
		if !tr.Passed {
			mark = "FAIL"
		}
		fmt.Fprintf(&b, "  [%s] %s\n", mark, tr.Name)
		if tr.Message != "" {
			fmt.Fprintf(&b, "         %s\n", tr.Message)
		}
	}
	if len(r.Results) > 0 {
		fmt.Fprintf(&b, "\n%d passed, %d failed\n", r.PassCount, r.FailCount)
	}
	if len(r.Logs) > 0 {
		b.WriteString("\nConsole:\n")
		for _, l := range r.Logs {
			fmt.Fprintf(&b, "  [%s] %s\n", l.Level, l.Message)
		}
	}
	return b.String()
}
