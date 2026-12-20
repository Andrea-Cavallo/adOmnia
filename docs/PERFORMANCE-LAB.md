# Performance Lab: load-test an API

The Performance Lab measures how one HTTP API behaves under load. It runs on adOmnia's Go engine (`internal/loadtest`), the same engine used by Flow stress, gRPC load tests, `adomnia stress`, and the MCP tools. Numbers stay on your machine.

This page is the how-to. Measurements of **adOmnia itself** (startup, memory, gopls) live in [PERFORMANCE.md](PERFORMANCE.md). The engine design record is [mds/LOAD-TESTING.md](../mds/LOAD-TESTING.md).

## Open the lab

1. Open the request in **API Workspace**.
2. Choose **Load test**, or right-click the request and choose **Load test**.
3. The Performance Lab opens in its own tab, next to that request.

The tab works on a **copy** of the request. Saving a scenario never writes the copy back into the collection. Use the Header Manager on that copy when the test needs headers the saved request should not keep.

You can also right-click a folder or collection and choose **Prepare load tests**. adOmnia writes one `.loadtest.json` file per HTTP request under the workspace `.adomnia/loadtests/` folder.

## Quick start

1. Confirm the resolved URL. A leftover `{{variable}}` is reported before the run.
2. Click **Smoke**. Read the plan summary: 1 user, 10 requests, p95 ≤ 1000 ms, no errors.
3. Click **Start**. Watch live VUs, throughput, p95, and errors.
4. Read the verdict. If Smoke fails, fix the API before you raise the load.
5. Run **Average load** (shown as the Load preset) and compare p95 with Smoke.

Stop ends the run. A stopped run keeps the partial result and marks it aborted. Requests cancelled in flight are excluded from the recorded results and are not counted as API failures.

## Presets

Built-in presets live in `internal/loadtest/presets.json`. The app, MCP (`loadtest_presets`), and the CLI all read that file.

| Preset | What it does | Default SLO |
| --- | --- | --- |
| **Smoke** | 1 user, 10 requests: does the API answer correctly before you load it? | p95 ≤ 1000 ms, errors ≤ 0% |
| **Average load** (`load`) | Ramp to 20 users in 30 s (not measured), hold 2 min, think time 500 ms | p95 ≤ 800 ms, errors ≤ 1% |
| **Stress** | Steps of 50, 100, and 200 users, 90 s each (30 s ramp), then a 30 s recovery that is not measured | p95 ≤ 2000 ms, errors ≤ 5% |
| **Spike** | 10 users, jump to 200 for 1 min, back to 10 | errors ≤ 5% |
| **Soak** | Ramp to 20 users in 60 s (not measured), hold 30 min, think time 1000 ms | p95 ≤ 1000 ms, errors ≤ 1% |
| **Breakpoint** | Arrival rate climbs to 1,000 req/s over 10 min and stops when p95 or errors break | p95 ≤ 3000 ms, errors ≤ 10%, abort on fail |

Editing any field after a preset switches the plan back to **Custom**. **Save preset** keeps a plan on this machine. **Save to workspace** writes a `.loadtest.json` file you can commit and run in CI.

## Custom load

When no preset is selected, pick a mode:

| Mode | Use it to | Main fields |
| --- | --- | --- |
| **Virtual users** | Model N users who repeat the request | Users (up to 2,000), request count **or** duration, ramp-up, think time, warm-up |
| **Arrival rate** | Send a fixed number of requests per second, whatever the server does | Requests/s, duration, ramp-up, max VUs |
| **Parallel burst** | Fire N copies of the request at the same instant | Count (up to 2,000) |
| **Paced requests** | Send a few copies, each starting a fixed gap after the previous | Request count, gap in ms |

**Virtual users** is a closed model: each user waits for the response (and optional think time) before sending again. **Arrival rate** is an open model: if the server slows down, requests keep arriving. Iterations the VU pool cannot start are counted as **dropped**, not hidden. Latency in the open model is measured from the planned start, so a slow server cannot hide delay by making the generator wait (coordinated omission).

Timeout applies to every request. Keep-alive is the default, matching the Composer client: auth, variables, mTLS, proxy, and cookies behave as they do on **Send**.

## Warm-up vs measured requests

Warm-up traffic is sent so connections, caches, and JIT/runtime start-up do not distort the percentiles. Those requests are **excluded** from measured counts, percentiles, throughput, and SLO gates.

- A preset marks warm-up and cool-down stages `unmeasured`.
- In Custom **Virtual users** with a request count, **Warmup** is the number of initial requests excluded from metrics.
- With a duration and a ramp-up, the ramp is unmeasured. Without a ramp, warm-up requests still apply.
- In **Arrival rate**, ramp-up seconds are unmeasured.

The live throughput chart still shows warm-up seconds, because that traffic is real. The summary line under the results states how many warm-up requests were excluded.

## Virtual users, think time, and saturation

A virtual user is one concurrent loop. Think time is the pause after a response before that user sends again. Average load uses 500 ms; Soak uses 1,000 ms; Spike uses none, so the jump is abrupt.

The generator watches itself. If this machine saturates (CPU, scheduler lag, or a full VU pool), the lab says so:

- dropped requests mean the pool was busy;
- scheduler lag above 10 ms p99 means latencies include the generator's own delay;
- a saturated manifest means treat the run as unreliable.

Lower the rate or the VU count, or run the generator on a quieter machine, before you trust a regression.

## SLO thresholds

Turn on **Evaluate SLO thresholds** to set:

| Gate | Meaning |
| --- | --- |
| **p95 ≤ ms** | 95% of measured requests must finish within this latency. `0` turns the gate off. |
| **Errors ≤ %** | Share of measured requests that failed. `0` means no error is tolerated. |
| **Min req/s** | Throughput floor. `0` turns the gate off. |

**Stop as soon as p95 or errors break (last 10 s)** evaluates a moving window during the run (at least 20 measured requests) and aborts with a reason. Breakpoint turns this on by default.

A finished run shows **SLO thresholds passed** or **SLO thresholds failed**, with the broken gates listed. `adomnia stress` exits with code 1 when a gate fails, so CI can fail the job.

## Read the results

Start with the measured window, not the wall-clock of the whole plan.

| Number | How to read it |
| --- | --- |
| **Measured** | Successful + failed requests after warm-up exclusion |
| **p95 latency** | 95% of measured requests finished at or below this time. Use it as the everyday SLO. |
| **Avg / min / max** | Average hides the tail. Max is one request, not the user experience. |
| **p50 / p99** (percentile row) | p50 is typical latency; p99 is the long tail. A healthy p95 with a wild p99 usually means a few slow calls, not a uniformly slow API. |
| **Throughput** | Measured requests per second over the measured window. Warm-up does not dilute it. |
| **Error %** | Failed measured requests. Open the error groups: status codes and normalized fingerprints. |
| **Dropped** | Arrival-rate only: requests never sent because every VU was busy. |

Then use the inspector: filter by step, status, or error; show errors only; sort slowest first; open one sample. The histogram shows the latency shape. Export JSON, HTML, Markdown, JUnit, or CSV from the same canonical result the history stores.

A run also records a **manifest**: adOmnia version, scenario hash, seed, environment with secrets replaced by `***`, and whether the generator saturated. Two runs with the same scenario hash are comparable.

## Baselines and comparisons

1. Finish a run you trust.
2. Click **Use as baseline**.
3. Change the service or the plan, run again, then **Compare current**.

The comparison reports deltas for p50, p95, p99, average, error rate, and throughput. A **regression** is declared when p95 or the error rate worsens by more than the default 10% tolerance. Increased throughput counts as an improvement. The lab warns when the scenario hash differs, the generator saturated, or a run was stopped.

History keeps recent runs (default retention 200) so you can compare any two, not only the baseline you just marked.

## Scripts

Open **Scripts** on the lab tab. The editor is read-only: change the request in API Core, then reopen or refresh the lab copy.

| Phase | During a load test |
| --- | --- |
| **Pre-request** | Optional **setUp**: when enabled, the script runs **once** before traffic. Variables it sets apply to every request (for example a token fetched once). A failed setup sends nothing. |
| **Post-response** | Preview only. The load test collects metrics and does not run response scripts. Use **Send** to run them on one response. |
| **Tests** | Preview only, same as post-response. Assertions belong on a single Send, or on Flow stress when the flow itself checks each step. |

If a `{{variable}}` is still unresolved, the lab says whether the pre-request script must set it or the active environment must provide it.

## Go pprof during a load test

When the request URL is `http://localhost` or `http://127.0.0.1` and exactly one running Code Studio Go live session matches that port, the lab offers:

**Profile CPU · \<service\> (Go pprof, 5 s)**

Turn it on before Start. adOmnia samples `/debug/pprof/profile` on that local service for 5 seconds from launch, then shows the hottest function, the hottest source lines, and **Open CPU profile in Code Studio**.

Limits, stated in the result:

- The capture includes warm-up and any other traffic on that process.
- CPU shares cannot explain HTTP wait time. Trace database, lock, and network waits separately.
- A run shorter than 5 seconds still captures 5 seconds, so the profile extends past the test.
- Host overrides or a changed destination skip the profile.
- The service must already expose `/debug/pprof`. adOmnia does not turn pprof on for you.

For heap, goroutine, and longer CPU profiles, use Code Studio **Performance Studio** on the same project.

## Flows, gRPC, CLI, and agents

- **Flow Builder → Stress** runs the whole flow on the same engine, with per-step percentiles and the shared history.
- **gRPC** load tests use the same history, comparison, and reports.
- **`adomnia stress <file.loadtest.json>`** runs a saved scenario in CI. `--reporter html|md|csv|junit` writes the report; a failed gate exits 1.
- With the desktop app open, MCP **`stress_run`** opens the Performance Lab and follows the run live. **Stop** in the app stops it for the agent too.

## Related

- [Getting started](GETTING-STARTED.md)
- [MCP server](MCP.md)
- [Troubleshooting](TROUBLESHOOTING.md)
- [Documentation hub](README.md)
