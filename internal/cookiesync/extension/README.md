# adOmnia Cookie Sync extension

Pushes browser cookies into adOmnia's per-workspace cookie store, so a request
sent from adOmnia can carry the same session as the browser.

Nothing is read until three conditions line up:

1. **adOmnia is listening.** Open **Cookies**, then **Sync Cookies**, and turn
   the bridge on. It listens on `127.0.0.1`; this extension scans ports
   3199 through 3203.
2. **You approve this browser.** Press **Connect**. adOmnia and this popup show
   the same six-digit code. Approve only when the codes match. adOmnia then
   issues a token and the extension reconnects on its own.
3. **The domain is allowlisted twice.** adOmnia accepts only configured domains,
   and the browser grants the extension read access per domain. A domain missing
   from either list is not read or sent.

Cookies flow one way: browser to adOmnia.

## Install

The parent desktop integration writes the embedded extension below its local
data directory in `browser-extension/<browser>` and stamps the application
version into `manifest.json`.

- **Chrome, Edge, Brave:** open `chrome://extensions`, enable **Developer mode**,
  choose **Load unpacked**, and select the Chromium directory.
- **Firefox:** open `about:debugging#/runtime/this-firefox`, choose **Load
  Temporary Add-on**, and select the generated `manifest.json`. The installer
  uses the Firefox event-page manifest for this copy.

`RefreshInstalled` rewrites only copies that already exist, so startup does not
install an extension the user never selected. For development, load this folder
unpacked in Chromium. For Firefox, copy `manifest.firefox.json` over
`manifest.json` in a scratch directory first.

## Loopback protocol

| Step | Call |
| --- | --- |
| Find the bridge | `GET /discover` on each candidate port |
| Ask to connect | `POST /pair` with `{browser, extensionId}` |
| Wait for approval | `GET /pair?requestId=...` returning `pending`, `approved` with a token, `denied`, or `expired` |
| Stream | `ws://127.0.0.1:<port>/ws?token=...` |

The discovery identifier is `adomnia`, and manual codes have the form
`adomnia-<port>-<token>`. JSON field names remain `requestId`, `extensionId`,
`expiresAt`, `expirationDate`, and the other existing protocol fields.

Over the socket, adOmnia sends `hello` and `domains`. The extension sends:

```json
{ "type": "change", "removed": false, "cause": "explicit", "cookie": { "name": "session", "domain": ".example.com" } }
```

and authoritative snapshots:

```json
{ "type": "snapshot", "domains": ["example.com"], "cookies": [] }
```

A snapshot covers only domains the browser could read. Missing cookies are
removed only in that claimed scope; unreadable domains are left alone. Snapshot
messages are capped at 5,000 cookies and 3 MiB, while the socket accepts messages
up to 4 MiB. An application-level `ping` every 20 seconds keeps the MV3 worker
alive, and `chrome.alarms` reconnects it after eviction.

Close code `1008` means adOmnia revoked this browser, so the extension drops its
token and asks to pair again. Code `1001` means adOmnia is stopping, so the token
is retained for reconnect.

Extension runtime messages are `adomnia:state`, `adomnia:connect`,
`adomnia:sync-now`, `adomnia:pair-manually`, and `adomnia:forget`.

## Privacy

- The bridge is loopback-only and requires a browser-extension origin.
- Pairing tokens are compared in constant time and never written to sync logs.
- Cookie values are required on the wire but are redacted from logs and errors.
- Host access is requested per domain, never silently for all sites.
