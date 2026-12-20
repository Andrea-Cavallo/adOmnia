# Database Studio: import, export, sync, backup and restore

All of this runs locally in the adOmnia backend. Writes honour the connection's
**read-only** flag and **Safe Mode** in Go, not only in the UI, and every job is
recorded in the local operation log (no secrets).

## Import and export (SQL engines)

- **Export** (table toolbar *Export*, or the results menu *All rows to file…*): CSV,
  JSON, SQL `INSERT`s or Excel `.xlsx`, every row (the console limit does not apply),
  with column selection, delimiter, encoding (UTF-8, UTF-8 BOM for Excel, UTF-16 LE,
  Windows-1252, ISO-8859-1), date format and NULL text. The file is written as
  `.partial` and renamed only when complete, so a cancelled export leaves nothing.
- **Import** (table toolbar *Import*, Schema Explorer, or *Import data…* in Open Anything):
  CSV/JSON with a preview (records, size, destination, sample), field → column mapping,
  type conversion, duplicates by primary key (fail, skip or update), batch size and
  stop-on-error. A failed batch is retried row by row: the summary lists processed,
  inserted, updated, skipped and failed rows with line and reason.
- **SQL scripts and dumps** (`.sql`): split with the dialect rules of the console
  (`;`, Oracle `/` blocks, T-SQL `GO`), warnings for dumps written for another tool
  (`COPY … FROM stdin`, psql meta-commands, MySQL syntax), optionally in one transaction.

MongoDB, Redis, Elasticsearch and Cassandra keep the JSON/CSV export of the console result.

## Database sync

*Sync to another database…* (Schema Explorer or Open Anything) copies structure and/or
data one way, between two connections **of the same engine** (a local database works as
target). *Compare* builds a plan: `CREATE TABLE` / `ADD COLUMN` (PostgreSQL, MySQL,
SQLite; for SQL Server and Oracle structure differences are reported for manual DDL),
new rows, rows that will be **overwritten** (with old → new samples) and rows that will be
**deleted** (only with *Delete target rows missing in the source*). Type changes and
columns that exist only in the target are reported, never applied. The run needs an
explicit confirmation of the reviewed plan and applies each table in one transaction
(all or nothing) or in batches with failed rows reported. The diff is recomputed on
every run, so running the sync again completes an interrupted one.
Moving data across engines: export + import with an explicit mapping.

## Backup and restore

*Backup & restore…* (Schema Explorer archive icon or Open Anything):

| Kind | Engines | Format | Restore |
|------|---------|--------|---------|
| Full (native) | SQLite, PostgreSQL, MySQL, MongoDB | VACUUM INTO, `pg_dump -Fc`, `mysqldump`, `mongodump --archive` | file swap, `pg_restore --clean`, `mysql`, `mongorestore --drop` |
| Logical | PostgreSQL, MySQL, SQLite, SQL Server, Oracle | SQL script (CREATE TABLE + INSERT) | script runner |

Native tools must be on `PATH`; passwords are passed through the environment, never on
the command line, and SSH tunnels are honoured. SQL Server and Oracle full backups run on
the server (`BACKUP DATABASE`, RMAN/Data Pump). Each backup gets a `.manifest.json`
(engine, kind, server version, size, SHA-256); before it is reported done the file is
re-read and verified (checksum, gzip stream, SQLite `integrity_check`,
`pg_restore --list`, dump trailer). Free space is checked first, files are owner-only,
optional gzip, and *keep the newest N* removes older backups of the same connection.

A restore checks the manifest against the target (same engine, warning when the backup
comes from a newer server), shows what will be overwritten, and requires typing the
connection name. A SQLite restore keeps the replaced file as `.before-restore-<time>`.

### Schedules

Hourly, daily, weekly or monthly schedules are stored in the adOmnia data folder and
**run only while adOmnia is open**: there is no background service. When the app was
closed at the scheduled time, the backup runs once at the next start (after ~30 s) and the
history records it as *catch-up* with the number of missed runs. For unattended backups
use the server's own scheduler (cron, SQL Server Agent, managed snapshots). The
*History* tab lists every backup and restore with outcome, size, verification and error.
