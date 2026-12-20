# FAQ

Short answers. Longer steps are in the [documentation hub](README.md).

## What is adOmnia?

A local-first desktop Multi-IDE for testing, verifying, and understanding code: APIs, load tests, Kafka and brokers, databases, diagrams, Live Preview, and Code Studio in one window. Product site: [https://www.adomnia-dev.com/](https://www.adomnia-dev.com/).

## Is adOmnia cloud-based?

No. adOmnia is local-first. It does not require an account, telemetry, or cloud sync.

## Where is my data stored?

Locally, using a mix of bbolt, localStorage, local files, and exported `.adomnia` workspace files.

## Does adOmnia collect telemetry?

No.

## Can I download the app without building from source?

Yes. Download stable builds from [GitHub Releases](https://github.com/Andrea-Cavallo/adOmnia/releases/latest), or CI builds from Actions artifacts. Details: [INSTALL.md](INSTALL.md).

## Which files should I download?

- Windows installer: `adomnia-<version>-windows-amd64-setup.exe`
- Windows portable: `adomnia-<version>-windows-amd64.exe`
- Linux: `adomnia-<version>-linux-amd64-gtk3-webkitgtk-4.1.tar.gz`
- macOS: `adomnia-<version>-macos-universal.dmg`

## Is the app code-signed?

Not yet by default. Windows and macOS may show warnings on first launch. The in-app updater still verifies its own signature and checksum. See [INSTALL.md](INSTALL.md).

## Does it replace Postman?

It covers HTTP API workflows and goes further: Code Studio, Debug Request, Performance Lab, Database Studio, Broker Studio, mock, proxy, browser debugging, SOAP/WSDL, and a built-in MCP server, all local-first.

## Can it import Postman, Insomnia or Bruno collections?

Yes. adOmnia imports Postman (v2.1), Insomnia (v4 export) and Bruno (JSON and `.bru` files), and it can export back to the same formats. OpenAPI 3 and Swagger 2 documents are also imported as collections. Drop a file anywhere in the app or use the collection toolbar import button.

## How do I load-test an API?

Open the request and choose **Load test**. The [Performance Lab](PERFORMANCE-LAB.md) has Smoke, Average load, Stress, Spike, Soak, and Breakpoint presets, plus custom virtual users or arrival rate.

## Which databases can I connect?

PostgreSQL, MySQL/MariaDB, SQL Server, Oracle, SQLite, MongoDB, Redis, Cassandra, and Elasticsearch. Credentials, SSH tunnels, and Safe Mode: [DATABASE-CONNECTIONS.md](DATABASE-CONNECTIONS.md).

## Are secrets encrypted?

Vault data is encrypted. Database passwords and DSNs are sealed automatically with a key in the OS keychain. Ordinary collections and environment fields outside the Vault may be stored unencrypted. Use the Vault for sensitive values. See [VAULT.md](VAULT.md).

## Does Docker have to be installed?

No for ordinary use. Docker is only needed for Docker Lab workflows or some local lab setups.

## How do I connect an AI agent?

Open **Settings → Agents (MCP)** or follow [MCP.md](MCP.md). The server is `adomnia mcp` inside the same executable.

## How do I report a vulnerability?

Do not open a public issue. Follow [.github/SECURITY.md](../.github/SECURITY.md).
