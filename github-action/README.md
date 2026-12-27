# adOmnia API tests action

Composite GitHub Action that builds the headless `cmd/adomnia` CLI from a chosen adOmnia ref, runs an exported collection with the JSON reporter, writes a job summary and emits failure/skipped annotations.

```yaml
- uses: Andrea-Cavallo/adOmnia/github-action@main
  with:
    collection-folder: api/collection
    environment: CI
```

The action currently targets Linux runners with Node.js and Bash available. `source-repository` and `source-ref` select the CLI source; the defaults track `Andrea-Cavallo/adOmnia@main`. No release binary, npm package, marketplace listing or PR comment is published by this change. Failed-request annotations include the source `.request.json` path when the CLI JSON result contains its additive `file` field. Paths are slash-separated and relative to the caller workspace when the collection is inside it, with a collection-relative fallback otherwise. Reports from older CLI versions without `file` keep their original annotations.

Run the report tests with:

```bash
node --test github-action/report.test.mjs
```
