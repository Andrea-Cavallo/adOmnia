# Database Studio: connections and credentials

Database Studio talks to the server from this machine. Passwords, raw DSNs, SSH secrets, and TLS key passphrases are sealed before they are stored. Queries resolve those secrets only in Go; the UI works with a connection id.

The full key, auto-lock, and Vault model is in [VAULT.md](VAULT.md). Engine internals and the 1.0.37 delivery notes are in [mds/DATABASE-STUDIO-ENGINES.md](../mds/DATABASE-STUDIO-ENGINES.md). Redis-specific steps are in [DATABASE-REDIS.md](DATABASE-REDIS.md).

## Engines

| Engine | Default port | Notes |
| --- | ---: | --- |
| PostgreSQL | 5432 | EXPLAIN and ANALYZE |
| MySQL / MariaDB | 3306 | EXPLAIN and ANALYZE |
| SQL Server | 1433 | T-SQL batches on `GO`, Windows integrated auth when the user is empty |
| Oracle | 1521 | Service name, or `sid=…` in Options; pure Go driver, no Instant Client |
| SQLite | — | Local file; can open read-only |
| DuckDB | — | Local file or `:memory:`; can open read-only. Not available to MCP agents, because a DuckDB query can read any local file. Only in builds made with the `duckdb` tag: see [BUILD.md](BUILD.md#duckdb) |
| MongoDB | 27017 | Document explorer, filter builder, aggregations |
| Redis | 6379 | Key explorer and JSON commands. Also choose Redis for [Valkey and KiviDB](DATABASE-REDIS.md) (port 6380 for KiviDB). |
| Apache Cassandra | 9042 | Contact points, keyspace, consistency in Options |
| Elasticsearch | 9200 | REST console; 7.x–9.x |

Pick the driver from the searchable picker. Capability flags come from the backend (`/database/engines`): MongoDB, Redis, Cassandra, and Elasticsearch are not offered SQL-only actions such as EXPLAIN or schemas.

IBM Db2 is not included: it needs IBM CLI/ODBC libraries.

## Connect

1. Open **Database Studio** and create a connection.
2. Fill host, port, database, user, and password — or paste a raw DSN.
3. Optionally set an environment tag (Local, Development, Test, Staging, Production), pool size, connect timeout, and idle timeout.
4. **Test Connection** opens a separate client, checks it, and closes it.
5. **Connect** keeps a live client. **Disconnect** closes it. A later query can connect again.

**Auto-connect on selection** connects when you select the row. Otherwise the first query connects on demand. The backend health-checks about every 30 seconds, retries with backoff from 1 to 30 seconds, and closes idle clients after 15 minutes by default (**Idle (min)** accepts 1–120).

A connection can also come from Code Studio: **Tools → Project Services** reads `spring.datasource.*` (and other detected manifests) and opens Database Studio with host, port, database, user, and SSL mode filled in. A password declared in project config is **not** imported. Unresolved values such as `${DB_HOST}` are listed as missing, not invented.

## Credentials

From 1.0.2, passwords and raw DSNs are encrypted before they are written to the bbolt bucket `database/connections` and the `adomnia.database.connections` mirror. Serialization refuses plaintext instead of dropping it. An empty password field does **not** delete a stored secret: use **Remove password** or **Remove DSN**. Edits save after a short pause or when the field loses focus.

Encryption is AES-256-GCM with a random nonce and `vault:local:v1:` references. The per-user master key lives in the OS keychain (Credential Manager on Windows, Keychain on macOS, Secret Service on Linux). If the keychain is unavailable at first setup, the fallback is a local file with user-only permissions; on Windows that file holds a DPAPI-protected key. The form reports the fallback. A keychain that was initialized and later locked is an error: the key is not replaced silently.

Local references can be exported, but another install cannot decrypt them without the same key. Do not export or share the master key. The optional **Protect** passphrase uses the age Vault and requires unlock after restart or auto-lock. Automatic sealing does not need that passphrase and keeps working while the Vault is locked.

Saved passwords and DSNs resolve only in Go. Query and test calls send the connection id. Driver errors are replaced with messages that do not echo the URI or password.

## SSH tunnels and TLS

Every server engine can go through an **SSH tunnel**: password, private key with passphrase, ssh-agent, or a `~/.ssh/config` alias, also through `ProxyJump` or `ProxyCommand`. A server that does not answer fails within the connection timeout. The server key must already be in `known_hosts` or match a pinned SHA-256 fingerprint. SSH password and passphrase are sealed with the same local key as the database password.

**TLS certificate files** (CA, client certificate, client key) are supported for PostgreSQL, MySQL, MongoDB, Redis, Elasticsearch, and Cassandra; SQL Server accepts a CA file. When certificate files are set, `require` also verifies the server certificate.

## Read-only, Safe Mode, and the operation log

- **Read-only** is enforced by the backend for the console, scripts, AI suggestions, grid edits, and Mongo document edits. PostgreSQL, MySQL, and Oracle also run in server-side read-only transactions.
- **Safe Mode** asks before every write and is on by default for Production. Confirmations always name the connection, database, and environment, and say when an operation cannot be undone.
- The top bar shows **Read-only** and **Safe Mode** badges while they are on, also when the connection sidebar is closed.
- The local **operation log** (`database-audit.jsonl`, **Log** in the console toolbar) records source, the statement without string literals, write and irreversible flags, confirmation, outcome, rows, and duration. Secrets are never written.

## Schema cache

The object list and columns are kept in memory for 5 minutes per connection, schema, and environment variables, so switching back to a connection does not read the catalog again. A DDL statement run from the console, a change to the connection, a new connect, and closing the import, sync, or backup dialog discard it. **Refresh** always reads from the server. Changes made by other programs appear after a refresh or when the cached copy expires and the connection is opened again.

## Query editor

Saved queries and history live in **Query console → Saved & History**. Tab indents in the editor; press **Esc**, then **Tab**, to leave it with the keyboard.

A batch or stored procedure that returns several result sets (SQL Server, Oracle) shows each one in **Result 1 / 2 / …** tabs, up to 21. Formatting leaves T-SQL `[bracket]` identifiers and Postgres dollar-quoted bodies untouched. Completion suggests schemas after `FROM`, `JOIN`, and `USE`, tables after `schema.`, and each engine's built-in functions.

**Stop** cancels the running query. Pool size (1–32, default 4) and connect timeout (1–60 s, default 5) are per connection.

## Editing table data

PostgreSQL, MySQL, SQLite, SQL Server, and Oracle results are editable when they are rows of one table: a plain `SELECT` on one table (no join, grouping, `DISTINCT`, set operation, or subquery) whose columns include the whole primary key. The bar above the grid names the table and its key, or says why the rows are read-only. Tables without a primary key are not edited from the grid: use an `UPDATE` in the console.

- **Edit**: double-click a cell, Enter keeps the value, Esc cancels, **NULL** sets SQL NULL. Values are checked against the column type and `NOT NULL` before saving. **Row** adds a new row (an empty input takes the column default); the trash icon marks a row for deletion.
- **Change set**: edits stay pending, marked in the grid, until **Save**. **Preview SQL** shows the statements; **Discard** drops them, a cell's revert icon drops one. Save runs the whole set in one transaction with bound parameters.
- **Concurrent changes**: an update or delete must match exactly one row by its key and by the loaded values of the edited columns (floats, dates, binaries, and large text are not compared). If the row changed or vanished, or the key matches more rows, nothing is saved.
- **Safety**: read-only connections refuse the save; Safe Mode asks first and shows the statements; every save is written to the operation log.
- **Filter**: combine conditions with AND or OR (`=`, `≠`, `<`, `≤`, `>`, `≥`, contains, starts/ends with, between, in list, is NULL), add several sort columns, and page on the server. Filters run as one parameterized `SELECT`; column names are checked against the table.
- **Structure**: add, drop, rename a column, change its type, default, or nullability, create or drop an index, add or drop a constraint. The statement opens in a new console tab, where Safe Mode reviews it. SQLite only supports add, drop, rename column, and indexes in place.
- **Search data in tables** (Open Anything): looks for a text in the text columns of the chosen tables, at most 200 tables and 100 rows per table, within the connection's query timeout. **Stop** cancels it on the server. **Open filtered** opens the matching table with the filter applied.

MongoDB documents are edited in the Explorer, which keeps BSON types (`$oid`, `$numberLong`, `$date`, nested documents, and arrays) and validates the JSON before writing. Elasticsearch documents are changed through the console with `if_seq_no`/`if_primary_term`; Redis keys through commands.

## Compatibility

Connection ids and existing fields stay compatible; new preferences are optional. Leftover plaintext credentials are sealed on rewrite. Existing Vault references stay in place while the Vault is locked and can move to automatic sealing when they are opened, unless extra Protect was chosen. Passwords discarded by older versions cannot be recovered: enter them once.

## Related

- [Vault and local credentials](VAULT.md)
- [Redis](DATABASE-REDIS.md)
- [Troubleshooting](TROUBLESHOOTING.md)
- [Documentation hub](README.md)
