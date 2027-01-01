# Hello adOmnia — example plugin

A complete example of adOmnia's plugin contribution points, installable from
**Plugins → Install → From folder** (select this directory). See
[`docs/PLUGINS.md`](../../../docs/PLUGINS.md) for the full reference.

- **`contributes.skins`** — a data-only skin: `skins/neon.json` (theme, same
  shape as the themes module) plus `skins/neon.css`, whose rules key off
  `[data-skin='neon']` (the contribution id). It appears in the theme catalog
  as `plugin:hello-adomnia:neon`; `meta.personalOverride: "false"` keeps its
  colors over the personal accent/base derivation.
- **`contributes.views`** — two web views: `web/index.html` mounted as a
  **panel** (Plugins → Open Panel) and `web/about.html` as a **dialog**
  (Plugins → Open Dialog). Both run in a sandboxed iframe (opaque origin, no
  network) with the `window.adomnia` bridge:
  - `adomnia.asset(path)` → base64 of a package file (backend-validated path)
  - `adomnia.call(action, args)` → runs a declared action (JS/Wasm runtime)
  - `adomnia.notify(title, message, kind)` → desktop notification
    (needs the `notifications` permission)
  - `adomnia.storage.get/set/delete(key)` → the plugin's own persistent
    storage (needs the `storage` permission)
  - `adomnia.ui.pick/confirm/input` → host-rendered dialogs
  - `adomnia.project.list/readFile` → trusted Code Studio projects
    (needs `project.read`)
  - `adomnia.editor.document/replaceText` → the active editor document;
    writes always go through the user-reviewed pending-change flow
    (needs `editor.read` / `editor.write`)
- **`contributes.statusBar`** — a "Hello" item in the app status bar that runs
  the `greet` action on click.
- **`actions` + `runtime: js`** — `main.js` exports `greet(args, adomnia)`;
  exported functions become actions callable from the web views, the status
  bar, the command palette and the plugin panel.

Permissions are declared in `permissions` (flat names and granular
capabilities like `project.read`) and enforced by the backend on every host
call; the plugin card shows each with its risk color. Paths in the manifest
must stay inside the plugin directory; the backend refuses traversal,
absolute paths and symlinks.
