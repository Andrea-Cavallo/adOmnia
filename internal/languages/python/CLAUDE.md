# CLAUDE.md — Python adapter

Read [`internal/ide/CLAUDE.md`](../../ide/CLAUDE.md) first.

## Python adapter (delivered 2026-10-21; desktop acceptance still open)

`internal/languages/python` is a full adapter registered in `internal/codestudio/languages.go`, with its UI contribution in `frontend/src/components/ide/languages/python/`:

- **Projects and environments:** marker/loose-script detection, `pyproject.toml` metadata, per-unit interpreter and venv selection (uv/Poetry detected, never synced or installed implicitly).
- **Run:** schema-driven script/module Run on the shared Run UI, plus framework suggestions (FastAPI/Uvicorn, Django, Flask).
- **Editor:** basedpyright as a managed language server (one per unit, explicit visible install via `codeStudioToolInstall`), Ruff formatter (install-on-demand).
- **Test and Debug:** pytest in the shared Test tree with coverage (pytest-cov, no package installed for the user), debugpy launch and attach.
- **Cross-product:** HTTP routes and WebSockets become Developer Context entities (`internal/devcontext/pythonroutes.go`), so API Workspace, Mock, cURL, OpenAPI and Live Session see them like Go/Java routes.

Pinned tools: `basedpyright==1.40.2`, `debugpy==1.8.22`, Ruff 0.13.2. Verified only on Python 3.11 / Windows; macOS/Linux matrix and licenses are open (PY-0.2). Out of scope: Jupyter, remote debugger, Conda manager, automatic Python install, PyPI publishing, Python plugin runtime. Rust is no longer planned: its adapter is delivered in `internal/languages/rust` (§9.6) and waits for the manual checks. Open work: `mds/MULTILANGUAGE-IDE.md` P1-A; delivered evidence: `mds/MULTILANGUAGE-IDE-DONE.md`; desktop acceptance PY-M1…M13 in `mds/MANUAL-CHECK.md` (none ticked yet, so §9.5 is not closed).
