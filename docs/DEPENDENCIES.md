# Managing dependencies

## Selecting dependencies

Prefer the Go standard library or an existing dependency when either meets the need. Before adding a new dependency, check that its functionality is necessary for the change, that it is maintained, that its license is compatible with adOmnia, and that it preserves the local-first behavior described in the [contribution guide](../CONTRIBUTING.md): no telemetry and no external calls without an explicit user action. Licenses of notable bundled third-party components are listed in [NOTICE.md](../NOTICE.md). [Supply-chain CI](../.github/workflows/supply-chain.yml) also reviews licenses of dependency changes in pull requests and currently denies `GPL-3.0` and `AGPL-3.0`, with an explicit allowance for `elkjs` because adOmnia uses it under EPL-2.0.

Include the changes to the dependency manifest and its lock or checksum file in the pull request, and explain why the dependency is needed.

## Obtaining dependencies

| Dependency | Declared in | How it is obtained |
| --- | --- | --- |
| Go modules | [`go.mod`](../go.mod), with checksums in [`go.sum`](../go.sum) | The Go toolchain downloads modules and verifies them against `go.sum`. The macOS job in [Build CI](../.github/workflows/build.yml) runs `go mod download`; other jobs obtain modules through the same toolchain when they build or test. |
| Frontend npm packages | [`frontend/package.json`](../frontend/package.json), locked in [`frontend/package-lock.json`](../frontend/package-lock.json) | npm obtains packages from the npm registry. Local development uses `npm install`; CI uses `npm ci --ignore-scripts` to install the locked versions without running package lifecycle scripts. |
| Root npm manifest | [`package.json`](../package.json), locked in [`package-lock.json`](../package-lock.json) | Declares the repository version and the `headroom-ai` package. CI does not currently install this package. |
| MCP bundle packaging tools | [`build/mcpb/package.json`](../build/mcpb/package.json), locked in [`build/mcpb/package-lock.json`](../build/mcpb/package-lock.json) | CI installs these with `npm ci --prefix build/mcpb --ignore-scripts`. |
| GitHub Actions | Workflow files such as [`quality.yml`](../.github/workflows/quality.yml) | GitHub Actions loads the actions referenced by each workflow. |
| Remote SSH fixture images | [`test/remote-ssh/Dockerfile`](../test/remote-ssh/Dockerfile), [`test/remote-ssh/Dockerfile.langs`](../test/remote-ssh/Dockerfile.langs) | Docker builds these fixture images from the pinned base image digests in those files. |

## Tracking and updating dependencies

- [Dependabot](../.github/dependabot.yml) checks Go modules, frontend npm packages, GitHub Actions, and the Docker configuration in `/test/remote-ssh` every week. It opens pull requests against `develop`, with up to five open pull requests per ecosystem. It does not currently cover the root npm manifest or the MCP bundle lockfile.
- [Quality CI](../.github/workflows/quality.yml) runs `govulncheck` for reachable Go vulnerabilities, `npm audit --audit-level=high` for frontend advisories, and Trivy, which currently reports findings without failing the build.
- [Supply-chain CI](../.github/workflows/supply-chain.yml) reviews dependency changes in pull requests.
- Git history records changes to manifests, checksums, and lock files.

See the [quality guide](QUALITY.md) for the full security scanning setup and the [security policy](../.github/SECURITY.md) for remediation timelines.
