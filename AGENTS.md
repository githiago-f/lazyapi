# LazyAPI

OpenAPI-driven API exploration, testing, and automation from the terminal.

## Architecture

```
cmd/
  lazyapi/main.go          # Entry — TUI (default) or CLI (subcommands)
internal/
  app/                     # bubbletea model + views
    tui.go                 #   Main Tui struct, Init/Update/View, state machine
    pane/
      palette/             #   Command palette (ctrl+k): fuzzy list of palette.Command{Group, Title, Hint, Msg}; ChosenMsg/ClosedMsg
      runview/             #   Runner view: runner.Run in a goroutine, results streamed through a channel (run id ignores stale msgs), list + responses.Model details
      historyview/         #   History list, replay (ReplayMsg), diff with previous response / spec example
      editor/              #   Request editor (method, URL, headers, body, params, tests, auth)
        editor.go          #     RequestPane — top-level Update/View, cursor field cycle
        documentation.go   #     Summary + Description fields
        body.go            #     Body tab: type select (alt+t; none, spec types, presets) over a CodeEditor, form rows (multipart rows can be files: ctrl+f, drops) or a file path (binary types)
        grid.go            #     kvGrid — name/value rows shared by headers, params and form fields, each with an on/off checkbox (ctrl+t / click); toMap = enabled rows, disabledMap = the others; view renders focus on copies
        header.go          #     Header key/value pairs (ctrl+g to add)
        params.go          #     Query + Path params (n+q / n+p to add)
        auth.go            #     Auth schemes: rows() per type/grant (Scheme select reuses spec schemes, OIDC issuer, Login button → LoginMsg), ctrl+r add, ⌫ on Scheme removes, ctrl+l login
        tests.go           #     Tests tab — JS/TS script editor, F5 runs it via internal/script; default template is not persisted
        field.go           #     paramField helper (name+value pair)
      requests/            #   Request browser (compact list + preview + tags)
        list.go            #     RequestList — custom compact list with filter, tag grouping, scroll
        group.go           #     GroupByTags — groups items by first OpenAPI tag
        item.go            #     RequestItem = model.RequestItem; RenderCompact, methodStyle
        preview.go         #     PreviewModel — request header only (the TUI renders the response below it)
        tags.go            #     TagsOverlay — cursor-positioned tag editor (add/delete/change)
      responses/           #   Response view shared by editor and list preview
        model.go           #     Model — status line, tabs (Body/Headers/Cookies/Timeline/Checks/Console), raw toggle, search (matches found on ansi.Strip text, mapped back with rawOffsets), jq filter (f), flow steps, spinner
        format.go          #     Pretty (json.Indent, no HTML escaping), Highlight (chroma catppuccin-mocha), HumanSize
        exchange.go        #     SendMsg / ResultMsg, Exchange(ctx, SendMsg) → runner.Exchange with the spec as context
  cli/                     # CLI commands — thin wrappers over runner/inspect/report/mcp
    cli.go                 #   Commands list, run() dispatcher, printUsage
    options.go             #   ExitError + ExitCode (0/1/2/3), runFlags shared by run/send, writeReport
    flags.go               #   stdlib flag helpers: parseInterleaved, kvFlag (--param k=v), splitList
    run.go                 #   RunTests (`run`; `smoke tests` is an alias): selection, --parallel, --retries, --bail
    send.go                #   SendRequest: <path> <method> | --op, --body @file, --output json, --save-example
    inspect.go             #   ListOps, Describe, ValidateSpec
    mcp.go                 #   ServeMCP (`lazyapi mcp --root --allow --allow-writes --permissions`), Version (set by goreleaser ldflags)
    allow.go               #   Allow (`lazyapi allow <origin> [--writes] | --list | --revoke`) — for people, agents must ask
    login.go               #   Login / Logout (`lazyapi login <spec> [scheme] --device --no-browser --status`)
    mock.go                #   ServeMock (`lazyapi mock <spec> --port 4010`)
    add.go / create.go / remove.go / server.go  # spec editing commands
  runner/                  # Executes operations → structured results (no printing)
    result.go              #   Outcome, Check (status|contract|test|script), OpResult, Report, Summarize, exit codes
    runner.go              #   Filter, ParseMethods, Run (reads→POST→PUT/PATCH→DELETE, parallel, bail, retries), RunOne, Exchange
    flow.go                #   RunFlow (.lazyapi/flows/*.js; every lazyapi.send step gets request/status/contract checks), FindFlows
  report/                  # Renders runner results: pretty (FormatOp/WriteSummary), json, junit, tap; body policy
  inspect/                 # ListOperations, Describe (with referenced schemas), Validate (OpenAPI + scripts compile)
  oauth/                   # OAuth2/OIDC: Discover (.well-known/openid-configuration, RFC 8414), AccessToken (stored → refresh → client_credentials/password; interactive grants → *LoginRequiredError), Login (authorizationCode+PKCE with a loopback server, deviceCode), Store (.lazyapi/.local/tokens.json, 0600; StoreFor(spec)), OpenBrowser (WSL aware)
  mcp/                     # MCP server (JSON-RPC 2.0 over stdio, hand-rolled; tool calls on a worker so server→client requests — elicitation — get answered) + Tools confined to a root dir; skills_test.go validates skills/
  permit/                  # Which servers the MCP server may call: Policy (grants per origin, loopback once, reads/writes apart, call/session/always), Checker.Client wraps http.Client (redirects too), Store (user config dir permissions.json, 0600)
  workspace/               # .lazyapi/ layout next to the spec: Config, EnvFile (committed), SecretsFile (git-ignored), Local, EnvFiles, Ensure (.gitignore), WriteSecrets
  project/                 # .lazyapi/config.yml: named environments (server, env file, vars, auth secrets), Find/Select/Resolve
  history/                 # TUI request history per spec (.lazyapi/.local/history.jsonl, 0600; LAZYAPI_HISTORY_DIR overrides): no env/auth secrets, sensitive headers/query redacted, body templates kept; Replay
  diff/                    # Line diff (LCS with prefix/suffix trimming), hunks with folded context
  fake/                    # {{$name}} built-ins (Postman names) over gofakeit: Value, Vars, JSName (faker.* in scripts), Seed
  jq/                      # gojq wrapper: Apply(filter, body) with timeout, Check(filter)
  importer/                # curl / Postman (+ environments: WriteEnvironment → .env.<name> + project.AddEnvironment) / HAR → spec operations (Apply: path templating, inferred schemas, security, tests); pmtranslate.go: Postman scripts → native API (Chai chains → expect), TODO(postman) for the rest
  mock/                    # Mock server: routes spec paths, answers with examples or SchemaSample, validates requests (422), Prefer: code=/example=
  script/                  # JS/TS test engine: esbuild bundling + goja sandbox
    script.go              #   Compile → Program{Before, Run} (bundled once), Global (spec-wide script: exports → globals, hooks wrap the operation's), native bridge, Format
    loop.go                #   Event loop: timers fired from Go, await (async before/after/tests), timeout while waiting
    polyfills.js/.go       #   Web globals: timers, atob/btoa, TextEncoder/Decoder, URL(SearchParams) via net/url, structuredClone, crypto, performance
    prelude.js             #   JS side of the API: test, expect matchers, console, LazyResponse
    bundle.go              #   Bundle() — CommonJS wrapped in (function(module, exports){...}) so exports exist before the body; esbuild plugin: https imports, local imports confined to Root, bare imports rejected
    modules.go             #   ModuleLoader — https fetch, disk cache, .lazyapi/lazyapi.lock integrity, Offline/Reload/Frozen/AllowedHosts
    helpers.go             #   HelperNames — exported functions of a script (completions for {{$name}})
    spec.go                #   SpecContext (lazyapi.send + contract; "METHOD https://…" targets mapped with store.MatchPath and sent to that host), ResolveTarget, OperationOptions
    lazyapi.d.ts           #   Public script API (embedded; printed by `lazyapi types`)
  components/              # Reusable UI components
    clipboard.go           #   Clipboard (atotto, then powershell.exe under WSL), CopyCmd (async, OSC 52 fallback), PasteCmd (→ tea.PasteMsg)
    drop.go                #   DroppedFiles/CleanDrop (a typed drop is caught by internal/app/burst.go) — a file drop is a paste of paths (quoted, escaped, file://, Windows paths under WSL)
    button.go              #   Button with click debounce
    field.go               #   Field wraps textinput.Model
    modal.go               #   Empty file (package decl only)
    zone.go                #   Mouse zones: Z.Mark(id, s) wraps output in zero-width CSI markers, Tui.View calls Z.Scan (strips them, records rects), Update asks Z.Get(id).InBounds(msg)
    passfield.go           #   PassField — Field with ctrl+p toggle
    prompt.go              #   PromptModel — overlay input for answers
    selector.go            #   Selector — select box (▾): closed up/down cycle; open list with arrows/home/end/wheel/type-ahead, click picks, click outside/esc cancels; ID names its zones
    text.go                #   Text wraps textarea.Model
    title_bar.go           #   TitleBar — top bar with config.Name()
    view.go                #   View — generic bordered content (unused)
    field.go               #   Field — one-line input: textinput state, own rendering (syntax.Template/URL), completion menu (Completing())
    code.go                #   CodeEditor — own line buffer (no textarea): highlight, gutter, pairs, indent, undo, JSON validate/format, completions
    menu.go                #   Completion — menu state (Move/Apply) and rendering
    syntax/                #   Line = runes + Kind per rune: Code (chroma), MarkTemplates, URL, Render(window, cursor)
    complete/              #   Pure completion: Templates ({{ and $name), Script (response., expect()., lazyapi.)
    scrollable/            #   Scrollable model wrapper with pgup/pgdown/mouse
      scrollable.go
    tabs/                  #   Tabbed container
      tab.go               #     Tab struct (label + Content tea.Model)
      view.go              #     Model — renders tab bar + content, SetActiveTabMsg
  config/                  # Catppuccin Mocha color palette + keybindings + page constants
    config.go              #   Config struct, DefaultConfig, color constants
    keymap.go              #   DefaultKeyMap, KeyMap, ShortHelp/FullHelp
    pages.go               #   PageIndex enum (RequestList, RequestEditor)
    messages.yml/.go       #   TUI texts (go:embed): T("editor.auth.empty", "add", key) fills {name}; Plural(key, n) → key.one/.other; LAZYAPI_MESSAGES overrides (unknown keys → MessagesErr, shown on start)
  env/                     # Environment variable loading/resolution
    loader.go              #   Load() — reads .env, merges with system env; Store with hash-based caching
    resolver.go            #   Resolve() — replaces {{env.X}} / {{var.X}} in strings
  inmath/                  # Math utilities
    counters.go            #   Circle() — wraps int within [min, max] (typo: Circle → Circle)
  model/                   # Core types
    request.go             #   Request, OpenAPIRef, Send()/SendContext(), HTTPRequest (the exact *http.Request sent; empty credentials are skipped), ResolvedURL, MissingPathParams
    oauth.go               #   AuthSecrets (issuer, grantType, redirectUri, params…), ApplySecrets (by scheme name), OAuthConfig (templates resolved → oauth.Config), OAuthSchemes (login candidates)
    client.go              #   HTTPOptions (insecure, CA, mTLS, proxy, redirects) → *http.Client; Timing
    body.go                #   Body encoding: JSON object → form-urlencoded / multipart; file parts only from Body.Files, a binary body from Body.File (never from Raw)
    curl.go                #   Request.Curl — exact request as a curl command
    method.go              #   Method iota (POST=0..HEAD), MarshalYAML/UnmarshalYAML/Label
    body.go                #   Body {MimeType, Raw}, MimeType constants
    auth.go                #   AuthType iota, AuthScheme {all secrets + schema metadata}
    about.go               #   About {Summary, Description}
  store/                   # File system + OpenAPI spec operations
    openapi.go             #   ParseSpec, SaveSpec, ListOperations, OperationToRequest,
                           #   AddOperationToSpec, RemoveOperationFromSpec,
                           #   ApplyRequestToOperation, SaveResponseExample,
                           #   auth helpers (applyAuthSchemes, extractSecurityFromSpec,
                           #   ExtractGlobalSecurity, ExtractOperationSecurity)
    file_system.go         #   tea.Cmd wrappers: FindRequestFiles, LoadRequestsList,
                           #   OpenRequestFile, OpenDraftFile, SaveTempFile, SaveFile,
                           #   DeleteRequestFile, LoadForDuplicate, SaveResponseExampleCmd
    filepath.go            #   Glob() with ** support (Globs type + Expand method)
    tests.go               #   x-lazyapi-tests: LoadOperationTests, SaveOperationTests, OperationTestsPath, TestScriptName (rejects .lua)
    contract.go            #   ValidateRequest / ValidateResponse (openapi3filter, readable errors), ResponseSchemaDeclared
    sample.go              #   SchemaSample — plausible value from a schema (example/default/enum/format/min)
    examples.go            #   ParamExample, BodyExample, DeclaredStatuses, StatusDeclared, FindOperation
    openapi_test.go        #   Auth roundtrip tests using testdata fixtures
    testdata/              #   Static .yml fixtures (minimal.yml, global_security.yml, params.yml)
```

## Agent packaging

- `skills/lazyapi-{setup,explore,test,integrate}/` — published Agent Skills (`npx skills add githiago-f/lazyapi`); short SKILL.md, details in `references/`. `.agents/skills/` are contributor skills, `metadata.internal: true` (hidden from `npx skills`). `internal/mcp/skills_test.go` checks frontmatter, links and that tools written as `` `name {`` exist.
- `.claude-plugin/{marketplace,plugin}.json` (+ `icon.png`) — Claude Code plugin = repo root (skills + MCP server with `--root ${CLAUDE_PROJECT_DIR}`); validate with `claude plugin validate .`. `gemini-extension.json` — Gemini CLI extension (`--root ${workspacePath}`).
- **Bump `version` in `.claude-plugin/plugin.json` and `gemini-extension.json` with each release tag** (Claude pins users to it).

## Network permissions (MCP)

- Every request of an MCP tool call goes through `permit.Checker.Client` (set in `Tools.options` and `Tools.moduleLoader`): operations, `lazyapi.send`, flows, OAuth, redirects, `https://` script imports. Never build an `http.Client` in `internal/mcp` without it.
- Not allowed → `elicitation/create` when the client declared the capability (`Server.Asker`), else a `*permit.DeniedError` telling the agent to ask the user. Grants are never stored in the project.
- The question (`Server.askPermission`) has no default answer (a preset made Accept mean Deny in Claude Code); 2025-11-25 clients get titled enums (`oneOf` const/title) + `mode: "form"`, older ones `enum`/`enumNames`. Its wait runs on `Policy.AskTimeout`, not the request's: `permit.guard` moves the request deadline by the time it waited. Remaining 2025-11-25 work: #36.

## Key Types

- **`model.Request`** — Central data type: URI, Method, Body, Headers, Params, Query, Disabled (switched-off headers/query/path params/form fields, kept with values in drafts, never sent; schemes use `AuthScheme.Disabled`, skipped by `HTTPRequest`), About, ServerURL, Servers, OpenAPIRef, DraftPath, FileName, Env, Vars, Auth, Tests, Timeout. `Send()`/`SendContext()` are synchronous; the TUI sends through `responses.Exchange` (runner checks) — never call Send from Update.
- **`model.Method`** — iota enum (POST=0, GET, PATCH, PUT, DELETE, OPTIONS, HEAD). `MarshalYAML`/`UnmarshalYAML` for lowercase strings. `Label()` returns uppercase.
- **`model.OpenAPIRef`** — `{FilePath, Path, Method}` referencing an OpenAPI operation.
- **`model.About`** — `{Summary, Description}` for operation documentation.
- **`model.Body`** — `{MimeType, Raw}`. Constants: `ApplicationJSON` (`"application/json"`), `PlainText` (`"text/plain"`).
- **`model.AuthScheme`** — Single struct for all types (Basic, Bearer, API Key, OAuth2) with both schema-definition fields and secret fields.
- **`model.RequestItem`** — List item data: Method, URI, About, Tags, FileName, DraftPath, OpenAPIRef, RequestTime, `FilterValue()`. `requests.RequestItem` is an alias; `requests.RenderCompact(item, width, selected)` renders one line.
- **`config.PageIndex`** — `RequestList` (0) or `RequestEditor` (1).

## Store Layer

`internal/store/` — data access. Core functions are synchronous; `tea.Cmd` wrappers in `file_system.go` for TUI.

- **OpenAPI as source of truth** — every `.yml`/`.yaml` file parsed as OpenAPI 3.x via `openapi3.Loader`. `IsOpenAPIFile()` checks for `openapi` or `swagger` root keys via YAML unmarshal.
- **Test scripts** — JavaScript/TypeScript files next to the spec (default `.lazyapi/tests/<operationId|method_path>.js`) and referenced per operation by the `x-lazyapi-tests` extension. Paths must stay inside the spec directory. `OperationToRequest` loads them into `Request.Tests`; `SaveFile` writes them via `SaveOperationTests`. The CLI never reads test scripts from temp files.
- **Errors** — `tea.Cmd` wrappers return `store.ErrorMsg{Message}` on failure; the TUI shows it as a notification. Never return `tea.Quit`/`tea.Println` as a `tea.Msg` and never `panic` in store code.
- **Temp/draft files** — stored in `.lazyapi/.local/drafts/` next to the spec (git-ignored; `workspace.Ensure` writes the .gitignore before anything goes there). Format: `tmp.<METHOD>.<sanitized-path>` for spec-ref'd operations, `draft.new.<N>` for new unsaved requests. On "save", merged into spec via `AddOperationToSpec` (new) or `ApplyRequestToOperation` (existing).
- **Disabled rows** — `syncParameters` keeps the definitions of `Request.Disabled` params; disabled auth schemes are still written to the spec. Only the editor and drafts know the on/off state.
- **Files** — `Body.Files` (multipart parts) and `Body.File` (binary body) are local paths chosen by the user (editor, CLI `--file`); drafts keep them, the spec and history never do.
- **Key functions**: `ParseSpec`, `SaveSpec`, `ListOperations` (→ `[]model.RequestItem` with Tags), `OperationToRequest` (pre-fills path params and required query/header params from spec examples), `AddOperationToSpec`, `RemoveOperationFromSpec`, `ApplyRequestToOperation` (persists Summary/Description/content type/param defs/auth schemes — does NOT persist Body.Raw, header/param/query values), `LoadServers`, `SaveResponseExample`, `IsOpenAPIFile`, `UpdateOperationTags`.
- **`Glob`** — custom double-star (`**`) glob in `filepath.go` using `strings.Split` + `filepath.Walk`.

## TUI vs CLI

- **TUI** (`lazyapi` with no subcommand) — interactive bubbletea UI. Default mode.
- **CLI** (`lazyapi run|send|list|describe|validate|types|mcp|create|add|remove ...`) — headless commands. Dispatch: `cmd/lazyapi/main.go` sends anything in `cli.Commands` to `cli.Run()`, else starts `tea.NewProgram(app.NewTui(...))`.
- **Flag parsing** — every command uses the stdlib `flag` package via `newFlagSet` + `parseInterleaved` (flags allowed before/after positionals; unknown flags are errors). `main.go` still parses `--env` ad-hoc.
- **CLI subcommands**: `run <file>`, `send request <file> (<path> <method> | --op id)`, `smoke tests` (alias of run), `list ops`, `describe`, `validate spec`, `types`, `mcp`, plus `create file`, `add request|server`, `remove request`. `main.go` dispatches anything in `cli.Commands`. See `docs/cli/`, `docs/scripting.md`, `docs/agents.md`.
- **Run safety** — runs only `GET,HEAD,OPTIONS` unless `--methods` is given; skips operations whose path params have no value (never invents one); a status not declared in the operation's `responses` is a failed `status` check (exit 1).
- **Execution** — all checks live in `internal/runner`: request (`store.ValidateRequest` on `Request.HTTPRequest`, does not block sending) → status declared → contract (`store.ValidateResponse`) → script. `--no-contract` skips request + contract. CLI and MCP only render `runner.Report`/`OpResult`. Never print from runner.
- **Exit codes** — 0 ok, 1 a check failed, 2 usage, 3 could not run (errors win over failures). Return `*cli.ExitError` (`usageErr`, `runtimeErr`) instead of plain errors from commands.
- **before(req)** — `script.Before` evaluates the module once with side effects suppressed (test/console/vars/send are no-ops, top-level errors swallowed), then calls the exported `before` with the full API. The runner applies it before the request check and the send; if it throws, the request is not sent (failed `script` check).
- **Dynamic values** — `{{$name}}` (env.DynamicRefs/ResolveDynamic, `Request.WithDynamic`) is materialized once per send, a new value per occurrence, before before(req): `script.Before` uses the script's exported functions first, then `fake`; without a script the runner uses `script.Dynamic`; `SpecContext.Send` too. Unknown names fail the operation (request check). Never resolve `{{$…}}` in `env.Resolve` (values would differ between report and wire).
- **Async + global** — before/after/tests may be async: `bridge.await` runs the timer loop until the promise settles (a pending one with no timers is an error). The global script (spec root `x-lazyapi-tests`, else `.lazyapi/global.js|ts`; `store.LoadGlobalTests`, `script.LoadGlobal` → `Options.Global`) runs in the same VM first: exports become globals unless built-in; its before runs first, its after last, its tests count only when there is a response (flows get helpers only). Every caller building script Options for a spec must set `Global`.
- **after(res)** — `script.Run` calls the exported `after` with `response` once the top level finished (also when tests failed or it threw; not after a timeout). `Result.AfterRan/AfterError` → `runner.afterChecks` adds a `script` check "after() ran without errors". `Before` never calls it.
- **Data-driven** — `Options.Data` (`runner.LoadData` for CSV/JSON): `Run` calls `runOnce` per row with the row merged into a copy of Env; results get `Iteration` (labels `[#n]`), scripts get `lazyapi.iteration` via `ExecData.Iteration` (threaded through `ExchangeInput`).
- **Flows** — `run --flow f.js` (only flows) or `--flows` (operations, then `.lazyapi/flows/*.js`); MCP `run_flow`/`write_flow`. Results have `kind: "flow"` and `steps`.
- **HTTP** — one client per run from `model.HTTPOptions` (flags merged over the environment's `http:`), set on every request incl. `lazyapi.send`, flows and OAuth2 token calls. `SendTimed` returns DNS/connect/TLS/TTFB timing; results carry `timing` and `cookies`.
- **Import** — never copy credentials into specs (Authorization/API-key headers become security schemes plus a note). Credentials that are only `{{env.X}}` references go to `Result.Auth` → the environment's `auth:` in .lazyapi/config.yml (edited with yaml.Node via `project.AddEnvironment`, never overwriting). Multipart files must never be read from request bodies (scripts/MCP could exfiltrate files).
- **Environments** — `project.Resolve(spec, --env-name, --server, --env)`: explicit flags win; secrets go to `runner.Options.Auth` → `model.ApplySecrets` (operations, `lazyapi.send`, flows, TUI). TUI `ctrl+v` cycles named envs when a config exists.
- **Scripts** — run per operation by `runner`: automatic contract check, then the operation's script via `script.Run`. URL imports are pinned in `.lazyapi/lazyapi.lock` next to the spec (`--offline`, `--reload`, `--frozen-lockfile`, `--allow-import`). `lazyapi types` prints the script API. Lua is gone; `.lua` references produce an explicit error.
- **OAuth** — `AuthOAuth2` and `AuthOpenIDConnect` (spec `openIdConnect`, `Issuer` = openIdConnectUrl; grants OpenAPI cannot express go in `x-lazyapi-grant`) get tokens via `oauth.AccessToken` with `oauth.StoreFor(Request.FileName)`. Never open a browser from runner/model: interactive grants return `*oauth.LoginRequiredError`; the TUI (`responses.Exchange` pre-checks → `ResultMsg.Login` → `Tui.startLogin` → resend once) and `lazyapi login` call `oauth.Login`. Interactive sessions are keyed per client (not per scope or grant), so one login serves every operation. Tests replace `app.openBrowser`; never hit a real IdP.
- **HTTP** — `Request.SendContext` applies `Request.Timeout` (default `model.DefaultTimeout`, 30s). All auth fields (incl. Basic) are template-resolved.

## TUI Pages and Overlays

- Pages (`config.PageIndex`): `RequestList`, `RequestEditor`, `Runner`, `History`. The runner view receives its non-key messages on every page (a run continues in the background).
- `ctrl+k` palette: `Tui.paletteCommands()` (internal/app/commands.go) builds the commands; their `Msg` goes back through `Tui.Update`. Add new actions there.
- Runs with writes (every method) and flows go through `Tui.confirmRun` (y/N), like destructive sends through `Tui.confirm`.
- History is recorded on every `responses.ResultMsg` (`ResultMsg.Request` is the unresolved request). Never store `Request.Env`, auth secrets or resolved bodies.
- `components.TemplateSource` (the TUI's `templateSource`: env file keys + environment vars to offer, the whole env to resolve) feeds completions and template colors in every Field and CodeEditor. While a menu is open (`Completing()`), tab/esc/arrows belong to it: containers (grid, auth, docs, editor URI, tabs) must check `Completing()` before using those keys (`menuKey`). `Tui.missingRefs()` lists references without a value for the editor help bar.
- Keyboard input: `Tui.Update` holds printable keys until `burstWindow` (12 ms) passes without another (internal/app/burst.go): a burst spelling existing files becomes a `tea.PasteMsg` (terminals that type drops), anything else is replayed key by key; held keys reuse the last frame (`Tui.frame`) because View is called after every message. Tests set `burstWindow = 0` (TestMain): `finalScreen` quits from outside and would drop held keys. Two quick `esc` arrive as one `alt+esc`; `Tui.Update` replays it as two `esc`. `ctrl+c` copies when `RequestPane.HasSelection()` (a focused field with a value — `Field.CanCopy` — or an editor selection), else quits. `ctrl+v` in a Field/CodeEditor runs `components.PasteCmd`; containers must route `tea.PasteMsg` to the focused field (a terminal paste and a file drop arrive the same way).
- Mouse: components mark what they draw with `components.Z.Mark` (unique ids: `Z.NewPrefix()` per instance, `Selector.ID`, `Button.ID`) and handle `tea.MouseClickMsg` with `Z.Get(id).InBounds`. `RequestPane.click` routes clicks to the area under the pointer (selects, URI, Send, tabs via `tabs.Model.click`, response); an open select gets the click first. Open lists make `Completing()` true so esc/tab reach them.
- Do not use `textarea` for code: it re-renders the whole content on every key (slow past a few hundred lines) and its legacy `MaxHeight` (99) truncates content. Use `components.CodeEditor`.
- `store.SampleBody`/`FillSampleBody` (schema → body) are for the editor only; `run` must never invent bodies.

## TUI Request Flow

- Editor (Send button, `alt+enter`, `F5` without a response) and list (`s`) emit `responses.SendMsg`. `Tui.startSend` owns a cancellable context (`esc` cancels), shows the spinner and runs `responses.Exchange` → `runner.Exchange` (status, contract, script checks). The result comes back as `responses.ResultMsg{Source}`.
- List sends use `store.LoadRequest(ref)` (temp edits, else spec with examples). Non-safe methods (POST/PUT/PATCH/DELETE) go through a y/N confirmation overlay.
- `Tui.capturesKeys()` (list filter, editor URI/tab content, response search) disables global shortcuts like `q`, `?`, `ctrl+v`.
- Environment: `ctrl+v` cycles `env.Discover(".")` via `env.Store.SetPath`; the title bar shows spec and env.
- Core packages (store, runner, script, mcp, …) must not import `internal/app` or `internal/components` (enforced by `internal/archtest`). `model.RequestItem` is the list item data; `app/pane/requests` aliases it and renders it (`RenderCompact`).

## Editor Field Cycle

The editor (`RequestPane`) has 6 top-level fields cycled by Tab/Shift+Tab: `method → server → uri → [send button] → reqTabs → response → method → ...`

When `reqTabs` is focused, Enter activates the tab content (`BlockTab = true`). Tab/Shift+Tab then cycles within the tab's sub-fields. Esc first blurs the tab content, then a second Esc exits the tab back to top-level fields.

## Building & Running

```bash
go build -o lazyapi ./cmd/lazyapi
./lazyapi                            # TUI
./lazyapi examples/openapi.yml       # TUI with spec preloaded
./lazyapi create file my-api.yml     # CLI
./lazyapi send request spec.yml /pets GET --server http://localhost:8080
./lazyapi mock examples/openapi.yml &   # fake API on :4010
./lazyapi run examples/openapi.yml --methods all
go test ./...                        # Tests
golangci-lint run                    # Lint (config: .golangci.yml)
```

## Docs site

- VitePress in `docs/` (theme in `docs/.vitepress/theme`: TUI look, Catppuccin, help bar). Published by `.github/workflows/docs.yml` (tags `v*` or manual) to https://lazyapi.ia.br: current docs at `/`, each major at `/v<major>/` (`DOCS_BASE`). Never hardcode `/lazyapi/` paths; old `/lazyapi/` and `/latest/` links are redirected client-side.
- TUI screenshots in `docs/public/screens/*.svg` come from the real TUI: `cd docs && npm run screens` (tmux + `lazyapi mock`, `scripts/ansi2svg.mjs`). Regenerate them when the TUI changes.

## Known Issues

- `config.DefaultConfig.Active` (current page) is package-level state: only one TUI program may run at a time (tests use `start`, which waits for the program to stop).

## Testing

- **CI** fails on unformatted files (`gofmt -l`) and when total coverage drops below 55% (per-package table in the job summary). `internal/archtest` fails if a core package imports `internal/app`/`internal/components`.

- **TUI end-to-end**: `internal/app/tui_test.go` runs the whole program with `teatest` against an `httptest` server. Use `start(t, spec)` (it waits for the program to stop: the active page is a package-level variable, so two programs must never overlap; it also points TMPDIR at the test dir, where drafts are written), `waitFor` for text that appears, and `finalScreen` for text that changes in place (the renderer redraws only changed cells, e.g. counters).

- **Examples are tests**: `internal/cli/examples_test.go` runs `examples/openapi.yml` + `examples/tests/*.js` against `mock.New` — keep them passing when changing the runner, script API or mock. CI also runs them against `lazyapi mock` and uploads a JUnit report.

- **Test files** next to code (`internal/store/openapi_test.go`). CLI tests use `httptest` servers (`internal/cli/runner_test.go`). URL-import tests use an `httptest.NewTLSServer` fake CDN (`internal/script/modules_test.go`) — never hit the real network in tests.
- **Fixtures** in `internal/store/testdata/` as `.yml` files. Use `fixturePath(name)`.
- **Avoid `/tmp`** — use `t.TempDir()` for file roundtrips.
- **Pattern** — roundtrip (marshal → write → read → unmarshal → verify), not UI interaction.
- Run: `go test ./...`

## Conventions

- Method strings uppercase in code, lowercase in YAML.
- OpenAPI refs: `{FilePath, Path, Method}`.
- YAML files: `openapi: 3.0.0` root key.
- No external CLI framework — ad-hoc `os.Args`.
- No database — everything file-based.
- Tab/Shift+Tab within tab content wraps cyclically (last → first, first → last). No exit via Tab; Esc blurs then exits.
- User-visible texts of tabs/panes go in `internal/config/messages.yml` and are read with `config.T` (key bindings passed as placeholders, never hardcoded). `TestMessagesUsedKeysExist` checks every key used exists.
- `lipgloss` for all styling; Catppuccin Mocha palette in `config/config.go`. Use the semantic colors in `config/theme.go`: `Accent` (Mauve) is the only focus/selection color (borders, active tab, menus, focused button), `Brand` (Peach) the logo and titles, `Border` idle borders, `MethodColor` for HTTP methods. Highlight only what has the focus (e.g. `Button.Focused`, set by the parent each frame).
