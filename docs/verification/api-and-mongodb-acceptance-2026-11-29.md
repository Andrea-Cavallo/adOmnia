# API load testing and MongoDB acceptance — 2026-11-29

## Real HTTP runs

`go test ./internal/loadtest -run '^TestHTTPAcceptance$' -count=1 -v -timeout 60s` exercises the public Go engine against real HTTP servers listening on loopback. Each server independently records request count and peak concurrent handlers; every request must preserve its POST body and Authorization header.

| Scenario | Observed result |
| --- | --- |
| Parallel burst | 25 received, peak 25 simultaneous, all successful |
| Paced requests | 6 received, 100 ms scheduled gap, peak 1 |
| Sustained iteration count | 500 received, peak 20, 50 warm-up excluded, 450 measured successful |
| Fixed arrival rate | 240 received in 3 seconds, approximately 79.5 measured req/s, no drops; 3 live progress events |
| Exhausted VU pool | 200 scheduled req/s, pool 2, 150 ms server delay: 20 received, 281 arrivals dropped, peak 2 |
| Deliberate HTTP errors | Exactly 20 HTTP 503 responses out of 100; 20% error rate; SLO failure reported |
| Deliberate timeout | 10 requests to a 250 ms endpoint with a 50 ms timeout: all 10 fail and are grouped |
| Stop | A planned 30 s run stops after approximately 1.3 s, retaining successful completed requests and a live progress event |
| Ramp-up and steady load | 1 s warm-up ramp to 8 users followed by 2 s towards 12: peak 12, excluded warm-up and measured requests both present |

Evidence: `artifacts/http-acceptance-2026-11-29/http-acceptance.json`. The report contains real local measurements, not capacity claims for external services. Stop deliberately excludes requests cancelled in flight; the server may have received up to the active VU count more requests than the recorded result. The UI now explains this distinction and calls the total “Recorded”.

UI workload validation now rejects invalid active inputs rather than silently clamping them, exposes the 50-request paced-mode limit, permits fractional arrival rates, and previews the planned workload including measured versus warm-up counts.

## Real MongoDB connection and UI

MongoDB Community 8.0.16 ran with an isolated temporary data directory, bound to `127.0.0.1:27999`. A local acceptance bridge on `127.0.0.1:27998` registered the actual `internal/database.RegisterHandlers` routes. Chrome rendered the actual ConnectionsSidebar and MongoWorkspace components, using those routes and the real Go MongoDB driver. Only the desktop event transport and connection-name persistence were replaced by the browser harness; the queries and collection rename executed on MongoDB.

Seed data: three explicitly created acceptance documents in `adomnia_acceptance.people`, with names, numeric ages, booleans and nested city fields. No existing user databases were used.

- `/database/test` returned HTTP 200, `ok: true`, driver `mongodb`.
- The default table rendered all three documents, including canonical BSON values.
- Guided equality `address.city = Roma` returned 2 documents.
- Adding AND `age >= 30` returned 1 document; switching to OR returned 3.
- Case-insensitive literal text search `name contains rossi` returned 1 document.
- Reset cleared the guided input and restored all 3 documents.
- Connection right-click → Rename → Enter updated the displayed connection name. F2 opened inline editing; Escape preserved the original name.
- Collection right-click → Rename → Enter renamed `people` to `people_renamed` on the real server and updated navigation.
- Attempting to rename it onto an existing `occupied` collection returned HTTP 400. All 3 documents in the source remained intact (`dropTarget: false`).
- Chrome page errors: none in the initial explorer run. Screenshots: `artifacts/mongo-acceptance-2026-11-29/explorer.png`, `renamed.png`, `narrow.png`.

The table starts in Table mode, uses sticky headers/row numbers, displays sampled BSON column types, and keeps existing resizing, windowing and value inspection. Guided search does not overwrite an externally edited advanced filter: it offers Advanced JSON or an explicit new search. Query history receives the exact generated query in the same action that executes it.

## Limits

Native Wails window interaction was not completed: the computer-use helper failed with an invalid-directory error, and automatic execution review rejected launching the app with a debug port without providing a more specific reason. Real backend/network tests and browser UI tests are reported separately above. Atlas SRV, remote credentials and TLS were not live-tested in this session.

Sources: https://www.mongodb.com/docs/manual/reference/operator/query/regex/ and https://www.mongodb.com/docs/manual/tutorial/install-mongodb-on-windows/ . The text-search builder uses an escaped literal `$regex` with the `i` option; this is substring filtering rather than Atlas full-text Search.
