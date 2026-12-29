# CLAUDE.md

Guidance for Claude Code when working in this repository.

---

## PRODUCT-FIRST PHILOSOPHY (PRIMARY DIRECTIVE)

**adOmnia is a production-grade desktop developer toolbox. This is NOT a theoretical exercise, a code challenge, or a boilerplate.**

The *primary goal* is a **professional, coherent, modern, and truly usable FINAL desktop PRODUCT**. Every decision must prioritize end-user experience and overall application quality.

### What We Are NOT Aiming For
- ❌ Perfect unit tests or excessively high code coverage
- ❌ Premature micro-optimizations
- ❌ "Academic" clean architecture at the expense of agility
- ❌ Isolated demos or proof-of-concepts

### Priority Hierarchy

| 🔴 HIGH PRIORITY (Product) | 🟢 LOW PRIORITY (Internal) |
|:----------------------------|:---------------------------|
| User Experience (UX) | Excessive, unnecessary unit tests |
| Real-world Integration | Premature abstractions |
| Fluidity & Responsiveness | Artificial layering (e.g. 900 layers) |
| Graphical Cohesion | Over-engineering solutions |
| Complete Workflows | |
| Perceived Stability | |
| User Journey | |
| Evolutionary Architecture | |
| Real Backend/Frontend Connection | |

**Rule:** when in doubt, bias toward what the user sees and touches. Internal code quality matters only insofar as it enables a better product.

### Build to extend, reuse what exists (MANTRA)

Every change should leave the codebase **easier to extend tomorrow** and should **reuse what already exists** instead of copying it:

- **Look before you write.** Search for an existing manager, helper, store, component or binding that already does (most of) the job, and extend or extract it. Five copies of the same "find this tool on PATH" logic is a bug, not a style.
- **Generic in the core, specific in the adapter.** Logic that would work for another language, protocol or provider goes in the shared layer; only what is truly specific goes in the specific module (see `internal/ide/CLAUDE.md`).
- **Extract behind a small interface when a second consumer is real or imminent**, not "just in case". Extensible is not the same as speculative: no interface with one imaginary implementation, no config for a value that never changes.
- **Keep public contracts stable while you refactor.** Wails binding names, persisted JSON and workspace files stay compatible; migrate in loaders, alias during moves.

---

## Current Project Status (HONEST ASSESSMENT)

Agents must understand the *real, current state* of the project:

- **Current runtime is Wails 3 + Go backend + React 19/TypeScript frontend.**
- Some older notes may still mention Wails 2, Tauri/Rust, or legacy paths; verify against the current files before acting.
- **Backend is significantly more advanced** than the frontend
- **Frontend is still incomplete and nascent**
- **Many backend features are not yet connected** to the frontend
- **The UI is not yet professional** — lacks visual cohesion
- **Many modules still resemble mocks or prototypes**
- **Some features are technically functional but do NOT yet deliver a final product experience**

**Implication:** the highest-impact work is closing the frontend/backend gap, achieving visual cohesion, and elevating the UI to production quality — NOT adding more backend features in isolation.

---

## Canonical Project Context

Use these files as the fastest way to understand adOmnia before changing behavior:

| File | Purpose |
|------|---------|
| `docs/README.md` | Documentation hub: user guides, architecture, troubleshooting, and the published `mds/` notes. |
| `docs/SOUL.md` | Product soul, UX philosophy, visual/product expectations, and long-term direction. Read this for any UX, theme, workflow, or product-quality decision. |
| `docs/adomnia-feature-catalog.en.md` | Complete feature inventory. Read this when you need to quickly understand all project capabilities or avoid duplicating an existing tool. |
| `docs/ISSUES.md` | Current open issues, bugs, active work queue, and completion status across product areas. |
| `docs/CODE-STUDIO.md` | Code Studio (the integrated IDE): trust model, optional tools, persistence schema, shortcuts, limits. Its work queue and manual checks are in `mds/todo-ide.md`. |
| `docs/REMOTE-SSH.md` | Remote SSH user guide: prerequisites, first connect, host verification, trust, credentials, helper install and removal, troubleshooting. |
| `docs/REMOTE-SSH-REFERENCE.md` | Remote SSH technical note: helper frame protocol, allowlisted dispatcher, trust boundaries, storage, dependencies, compatibility, fixture tests. |
| `docs/PERFORMANCE-LAB.md` | Performance Lab / load testing how-to: presets, virtual users, SLOs, baselines, pprof. |
| `docs/QUALITY.md` | Quality toolchain for adOmnia's own code: golangci-lint, govulncheck, SonarQube/SonarCloud, coverage. |
| `docs/JSON-V2.md` | JSON marshaling: `encoding/json/v2` migration, where v1 remains and why, behavior changes. |
| `docs/architecture/ide-package-rules.md` | **Code Studio package rules**: which package a piece of code goes in, how to move code out of `internal/codestudio` without breaking bindings, the shared test setup, the checklist for a new language. Read it before adding a Go file under `internal/codestudio`, `internal/ide` or `internal/languages`. |
| `README.md` | Public product positioning and quick-start overview. |
| `AGENTS.md` | Practical operating guide for AI agents in this repo. |

**Rule:** when a task mentions an area you do not know well, search the code and check `docs/adomnia-feature-catalog.en.md`. When a task affects user experience, product feel, or visual cohesion, check `docs/SOUL.md`.

---

## Project Identity

**adOmnia** is a desktop API development toolbox built around four defensible pillars:

1. **Local-First** — no cloud, no accounts, no telemetry. Data never leaves your machine.
2. **User-Extensible** — plugin system, importable skins, shareable templates, versionable workspaces.
3. **Browser Debugging Integrated** — debug web pages inside the API tool (no competitor does this).
4. **Enterprise & Legacy First-Class** — SOAP, WSDL, WS-Security, mTLS, JKS, eIDAS, Berlin Group.

**Tech stack:** React 19 + TypeScript + Vite frontend, Wails 3 desktop shell, Go backend.  
**Distribution:** Single portable executable. No installation, no external dependencies at runtime.  
**Philosophy:** Local-first, privacy-first, user-extensible.

---

## Build and Run

Requires Go 1.27.5+, Node.js 22.13.0+, and the Wails 3 CLI:

```bash
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
```

### Development

```bash
# Install dependencies
cd frontend
npm install
cd ..

# Start dev server with hot reload
wails3 task dev
```

### Production Build

```bash
# Current platform (Windows / macOS / Linux)
wails3 task build

# Distributable bundle (.app on macOS, tarballs on Linux)
wails3 task package
```

Release metadata is injected through the **environment**, never as task arguments —
`wails3 task build VERSION=1.2.3` is silently ignored:

```bash
VERSION=1.2.3 BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)" GIT_COMMIT="$(git rev-parse HEAD)" wails3 task build
```

Full instructions: `docs/BUILD.md`

---

## Directory Structure

The current repo is Wails/Go at the root with the React app under `frontend/`. If you see old `src-tauri/` references, treat them as historical and verify against the real files.

**The Go root is a thin binding layer only.** All feature logic lives in `internal/<domain>/`. Root files are limited to the Wails entrypoint, the `App` struct, per-domain `*_bindings.go` files that delegate to `internal/`, and platform build-tag files. Do not add feature logic to the root — add it to (or create) the matching `internal/` package and expose it through a small binding.

---

## Architecture

### Frontend (React 19 + TypeScript)

**Storage:** localStorage-based persistence with versioned schema (`adomnia.v2`, `adomnia.settings`, `adomnia.mock`).  
**State management:** React hooks (useState, useEffect, useReducer where needed).  
**Variable substitution:** `{{varName}}` resolved from active environment before send.

**AI credentials:** `settings.ai.credentialMode` is backward-compatible and defaults to `vault`. When set to `environment`, the renderer must not resolve or send a stored key (including a `vault:` reference). `internal/ai` resolves only the inherited process environment in memory: `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `GEMINI_API_KEY` / `GOOGLE_API_KEY`, `HUGGINGFACE_API_KEY` / `HF_TOKEN`, `OPENAI_COMPATIBLE_API_KEY`, or `ADOMNIA_AI_API_KEY` (an OpenAI-compatible endpoint never receives `OPENAI_API_KEY`: it can be a third-party free tier). Never expose the value back to the frontend or persist it in Settings.

### Backend (Wails 3 + Go)

Backend types are registered as Wails **services** in `main.go` (`application.NewService(...)`). Wails 3 generates TypeScript bindings into `frontend/bindings/github.com/Andrea-Cavallo/adOmnia/*` via `wails3 generate bindings` (wired into the `build:frontend` task, so a normal build regenerates them).

`frontend/src/wailsjs/**` still exists but is now only a **compatibility shim**: the `go/main/*` files re-export from `frontend/bindings/`, and `runtime/runtime.js` maps the old v2 runtime names onto `@wailsio/runtime`. This keeps ~56 existing call sites untouched. New code should import `@wailsio/runtime` and `frontend/bindings/*` directly — do not add new surface to the shim. Prefer existing frontend wrappers in `frontend/src/lib/*-api.ts` when they exist.

The `@wailsio/runtime` npm version is **version-locked** to `github.com/wailsapp/wails/v3` in `go.mod`. Bump them together or the IPC layer breaks.

**IPC:** Frontend calls backend through Wails generated bindings.  
**CORS:** Desktop backend has system/network access; do not add unsafe browser-side workarounds.  
**Persistence:** Use the existing storage owner for the module: Zustand/localStorage, bbolt, settings bindings, or `.adomnia` workspace files.

---

## Key Patterns

### Four Pillar Implementation

#### 1. Local-First
- All data stored locally: bbolt, settings files, localStorage where still used, or exported `.adomnia` files
- No network calls except user-initiated API requests
- Workspace import/export is file-based
- No telemetry, no analytics, no cloud sync

#### 2. User-Extensible
- Plugin system architecture lives in `plugins*.go`, `frontend/src/components/plugins/`, and workspace plugin examples
- Workspace templates as JSON (sharable via git/email)
- Pre/post scripts with `pm.*` API compatibility
- Settings fully exposed and exportable

#### 3. Browser Debugging Integration
- Wails desktop app integrates browser debugging through Chrome DevTools Protocol helpers
- Network panel captures both API and browser traffic
- DOM inspector planned via DevTools integration
- Console access via JavaScript execution in page context

#### 4. Enterprise & Legacy
- SOAP envelope templates with WS-Security
- WSDL import and auto-generation (in progress)
- mTLS with PEM/JKS support (in progress)
- Custom auth flows (AWS4, Digest, OAuth2 PKCE)
- No header restrictions (unlike browsers)

---

## Storage Keys

| Key | Contents |
|-----|----------|
| `adomnia.v2` | Main app state: collections, environments, tabs, history |
| `adomnia.settings` | Settings (versioned schema) |
| `adomnia.mock` | Mock server config |
| `adomnia.respHistory` | Response history (size-limited) |
| bbolt `flows/all` | Saved flow definitions; runtime results stay session-only |

---

## Workspace Format

`.adomnia` export schema:

```json
{
  "format": "adomnia-workspace",
  "version": "1.0",
  "collections": [],
  "environments": [],
  "activeEnvId": "",
  "mockConfig": {},
  "proxyConfig": {},
  "flows": []
}
```

**Team workspace (`version: "1.1"`; no UI since the Hub section was removed on 2026-12-29):** the same format plus `databaseConnections` and `brokerConnections` (Kafka, RabbitMQ, MQTT, Redis, NATS), built in `frontend/src/lib/teamWorkspace.ts`. Credentials never travel: passwords, sealed DSNs, tokens, SSH secrets, secret environment variables and `vault:` references are blanked; private environments stay out. Import only adds (same name + driver/protocol is kept as it is locally).

**Backward compatibility:** Always migrate old schemas in loader functions.  
**Git-friendly:** Pretty-printed JSON, stable key order.

---

## Coding Conventions

### React/TypeScript

- Functional components with hooks
- Explicit prop types (no `any`)
- Immutable state updates
- Extract reusable logic into custom hooks
- Keep components focused: split when >300 lines
- Use existing icon components (`Icon.*`) where possible

### Go/Wails

- Keep Wails-bound methods small and delegate complex logic to the matching `internal/<domain>` package — the root stays a binding layer
- Validate inputs before system calls, process launches, filesystem access, or network calls
- Use `context.WithTimeout` for network operations and long-running processes
- Return clean errors the frontend can show without raw terminal output
- On Windows, hide backend-launched CLI processes when they are not intentionally interactive

### CSS/UI

- Use CSS custom properties from `frontend/src/styles/globals.css` (`--color-*`, `--font-*`, radius, spacing, shadow)
- Keep styles modular, close to components
- Maintain dense, professional developer tool aesthetic
- No new external CSS frameworks. Tailwind is already part of this frontend; use the existing setup and design tokens.
- **Every panel must look like part of the same application** — not a collage of prototypes
- **Dimensional consistency:** same spacing, same font sizes, same interaction patterns
- **Immediate visual feedback:** every action needs perceptible feedback (hover, active, loading, success, error)
- **No "cheap" UI:** no misaligned borders, no off-palette colors, no inconsistent spacing
- **Wails/WebKitGTK cross-platform cohesion:** treat every user-visible WebKitGTK rendering difference on Linux as a product-quality issue, not as a secondary technical detail. Prefer global token-based normalization for recurring issues in `frontend/src/styles/globals.css`; use local workarounds only when the affected component is truly isolated. In particular, Linux can render native form controls with a light system appearance inside dark themes: for `select`, `input`, `textarea`, checkbox/radio, and number inputs, keep `color-scheme`, rely on the global normalizations, use `surface/text/border/accent/status` tokens, and avoid hardcoded Tailwind palette colors in primary UI (`bg-white/*`, `text-purple-*`, `bg-green-*`, etc.) unless they are intentional semantic states.

### Code quality rules (Sonar / lint gates — new code must not reintroduce them)

Details and the open queue: `docs/QUALITY.md`. **Go code style** (KISS/YAGNI, DRY, fail fast, naming, errors, concurrency, tests): `docs/architecture/go-coding-rules.md` — follow it for every Go change. Run the linters on what you touched before closing a task. **SonarCloud lags behind the code**: an issue stays OPEN until the next analysis, so verify the list against the working tree before working it (2026-10-23: 40 of 63 "open" S2871 were already fixed in code) — fix in code, push to trigger a scan, then re-read the queue.

- **`.sort()` always takes a comparator** (S2871): `.sort((a, b) => a.localeCompare(b))` for display strings, `([a], [b]) => a.localeCompare(b)` for `Object.entries`. Where the byte order is part of the contract (AWS4 signed headers, canonical keys) use a code-point comparator, not `localeCompare`.
- **`.map(fn)` gets a wrapper, never the bare function** (S7727): `.map((x) => fn(x))`. A bare function also receives `(value, index, array)` and silently misbehaves as soon as it takes a second parameter.
- **No object literal with a `then` key** (S7739): `await` treats such an object as a thenable. Label maps keyed by external names (`then`/`else` branch kinds) use a `Map`, not a plain object.
- **Truncate with `Math.trunc`** (S7767), not `| 0`.
- **`defer cancel()` right after `context.WithTimeout`/`WithCancel`** (S8188): the cancel belongs to the function's lifetime. If work must outlive the wait, restructure — never move the `defer cancel()` into the goroutine, and never cancel a context while a call on it is still in flight.
- **Shell scripts use `[[ ... ]]`** in bash (S7688 — `[ ]`/`test` are the legacy forms), and every `*.sh` stays **LF**: CRLF breaks it on Linux (shellcheck SC1017) and `.gitattributes` only normalizes at commit, not in the working tree.
- **Every `message` listener checks `event.source` AND `event.origin`** (S2819) before reading `event.data`; `postMessage` targets a known origin, not `'*'`, unless the target origin genuinely cannot be known.
- **Go: no unchecked errors** (`errcheck`). Handle or return them; `_ =` only for truly best-effort calls (e.g. `Close` on a read-only handle) with a one-line reason. Never silence a linter through config.
- **Keep functions simple.** The `gocyclo` gate is 40, Sonar's cognitive threshold is 15: split by extracting well-named helpers or table-driven dispatch instead of growing a 80-branch function. Do not add to the worst offenders.
- **React Compiler rules are errors** once cleared in `frontend/.oxlintrc.json` (purity, immutability, refs, set-state-in-effect, exhaustive deps): derive state instead of syncing it in effects, no impure calls in render, no `any` (use `unknown` + narrowing).
- **Dockerfiles and workflows pass hadolint / actionlint / shellcheck**: pinned versions, `--no-install-recommends`, cleaned apt lists, no unquoted shell variables. A `# hadolint ignore` or `// nosemgrep` / `#nosec` needs the exact rule id and a reason.
- **Security annotations are precise:** `// nosemgrep: <rule-id>` on the intentional line only; never blanket-disable a rule.

---

## Common Change Recipes

### Add a backend command

1. Implement the logic in the matching `internal/<domain>` package (create it if the domain is new)
2. Expose it via a thin method in the matching root `*_bindings.go`, and register the service in `main.go` with `application.NewService(...)` if it is new
3. Regenerate bindings with `wails3 generate bindings -clean=true -ts ./...` (a normal `wails3 task build` already does this) and check the result in `frontend/bindings/github.com/Andrea-Cavallo/adOmnia/*`
4. Add a frontend wrapper in `frontend/src/lib/<feature>-api.ts` when one does not exist

### Add a frontend component

1. Create `frontend/src/components/<area>/<Component>.tsx`
2. Export and import in `App.tsx`
3. Add to routing/rail/modal system
4. Persist state using the existing store, settings binding, bbolt-backed API, or workspace file for that module

### Add a developer utility

1. Add tab to `frontend/src/components/utils/UtilsPanel.tsx` or the more coherent dedicated panel
2. Keep logic local unless reusable elsewhere
3. Follow existing switch/state patterns

### Code Studio / IDE (multi-language platform)

Before touching Code Studio, a language adapter or their frontend (`internal/ide`, `internal/codestudio`, `internal/languages`, `frontend/src/components/{ide,code-studio}`, `frontend/src/lib/code-studio`, `frontend/src/stores/codeStudio*`), read `internal/ide/CLAUDE.md`: layering, placement, tool installs, language parity, legacy names and the recipes for a new language or feature.

### Add a protocol (SOAP, gRPC, etc.)

1. Add backend Go support in the closest protocol file or create `<protocol>.go`
2. Add panel in `frontend/src/components/<protocol>/<Protocol>Panel.tsx`
3. Add rail icon and routing in `App.tsx`
4. Update import/export to include protocol-specific data

---

## Testing Strategy

**Product-first testing: verify the user experience, not code coverage.**

For changes:

- For each feature, run focused Vitest and Go tests for the changed modules
- Run `npx tsc --noEmit` for TypeScript changes; use `npm run build` at UI integration checkpoints
- Do not repeat the complete frontend suite (currently 1,300+ tests) after every feature
- Run the complete frontend and Go suites only for release/final integration, broad cross-cutting changes, or when focused tests reveal wider regressions
- Test integration in dev mode with `wails3 task dev`
- **Manually test the full user experience** — open the panel, use it as a real user would
- Verify that the workflow is fluid from start to finish
- Verify visual cohesion with adjacent panels

High-value test targets (what users actually do):
- Variable substitution (`{{var}}`) across all fields
- Auth flows end-to-end (OAuth2, AWS4)
- Mock path matching (`:param`, `*`, `**`) with real requests
- Mock-this-tab handoff: only the focused endpoint is sent to an already-running mock runtime
- AI environment credential resolution: provider-specific variable selection, no key value reaches the renderer
- Proxy breakpoints and map local/remote with real traffic
- Workspace import/export with real data
- Postman v2.1 parser with real files

What we DON'T chase:
- 100% code coverage
- Unit tests for every function
- Tests that don't simulate real usage

---

## Security and Privacy Constraints

- **Local-first by design** — no telemetry, no external calls
- **Plaintext storage** — general localStorage is not encrypted. Database passwords and all DSNs must be sealed before bbolt/localStorage writes; database queries resolve opaque references only in Go. The automatic local key uses the OS keychain (DPAPI-protected file fallback on Windows); extra passphrase protection remains optional. See `docs/DATABASE-CONNECTIONS.md`.
- **AI environment mode** — environment credentials are intentionally machine-local and not persisted, but are available to processes launched with the same user environment; never log or render their values
- **Vault inactivity** — timeout, unlock/lock and timer state share one mutex; stale timer callbacks cannot lock a reopened Vault. Changing the timeout while unlocked restarts the inactivity timer (1–120 minutes).
- **Script execution** — user scripts run in renderer, warn about risks
- **Certificate handling** — validate cert paths, never auto-trust
- **Proxy CA export** — in progress, document trust implications

---

## Known Pain Points

- localStorage size limits (≈5-10MB) — large workspaces may hit this
- Wails build requires Go, Node.js, and platform-native dependencies
- HTTPS interception CA export incomplete (TODO)
- Flow Builder definitions persist in bbolt; keep runtime results separate from saved definitions
- Plugin system architecture in progress
- Browser debugging integration early stage

---

## Documentation Expectations

Update docs when behavior changes:

- `README.md` for user-visible features
- `docs/BUILD.md` for build/distribution changes
- `docs/RELEASE.md` for release-worthy changes
- `.github/SECURITY.md` for security posture changes
- `docs/ISSUES.md` when feature status changes
- `docs/SOUL.md` when product vision or UX philosophy evolves
- `AGENTS.md` for detailed architecture/pattern guidance

---

## Agent Operating Style

When working in this repo, think like a **product engineer**, not a code monkey:

1. **Product-first, always** — every decision starts from "how does the user see this?"
2. **Respect the four pillars** — every change should reinforce local-first, extensibility, browser integration, or enterprise/legacy support
3. **The frontend is NOT almost done** — it's the least mature part. Treat it as such. Don't assume "it already works."
4. **Connect backend and frontend** — if a Go method/binding exists without UI, that's the priority
5. **Every panel must feel like part of the same product** — visual cohesion, same UX patterns, same design language
6. **Prefer small, surgical edits** — don't refactor unrelated code
7. **Reuse and extend, don't duplicate** — follow component structure, storage keys, auth flows; extract shared code instead of copying it, and design for the next consumer (another language, protocol, provider) without speculative abstractions
8. **Keep it local-first** — no external network calls without explicit user action
9. **Document breaking changes** — especially in workspace format or storage keys
10. Before finalizing, summarize changed files and verification commands

---

## Four Pillar Decision Framework

When proposing a feature, ask:

1. **Local-First:** Does this keep data local? Can it work offline? Is it shareable as a file?
2. **Extensible:** Can users customize it? Is it pluggable? Template-able?
3. **Browser Integration:** Does this tie API testing to web debugging? Does it reduce tool switching?
4. **Enterprise/Legacy:** Does this support protocols/standards that Postman ignores? Banking, gov, legacy systems?

If a feature scores 0/4, reconsider. If it scores 2+, it's likely a good fit.

---

## Related Files

Four files live at the root — everything else is under `docs/`:

- `README.md` — User-facing overview, quick start, feature list
- `AGENTS.md` — Detailed architecture, conventions, file-by-file breakdown
- `LICENSE` — MIT (third-party notices in `NOTICE.md`). The shipped binary stays MIT: new third-party code must be permissive (MIT, BSD, Apache-2.0, ISC, MPL-2.0/EPL-2.0 used unmodified); no GPL/AGPL/LGPL code linked into the app, no Commons Clause or other "no selling" terms.
- `CLAUDE.md` — This file

### Website sync on every release tag (mandatory)

Whenever the release tag on `main` is bumped, update the website repo in the same session: `C:\Users\Andrea\Desktop\Projects\adOmnia-web\adOmniaWeb` (GitHub `Andrea-Cavallo/adOmniaWeb`, deployed on Vercel from `master`). The download cards and version badge read the latest GitHub release at load time, so they need no edit, but check them anyway. Then update `index.html` for anything that changed: feature/module copy, screenshots in `assets/shots/`, platform requirements, asset names (the card regexes in the page script). Commit and push to `master`; Vercel redeploys on push.
