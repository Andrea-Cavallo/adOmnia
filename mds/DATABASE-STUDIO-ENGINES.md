# Database Studio: engine e contratto comune

Sezione 1 della TODO Database Studio (architettura, P0). Stato al 2026-12-20.

## Cosa c'era (analisi)

| Engine | Driver Go | Runner | Note |
|---|---|---|---|
| PostgreSQL | `jackc/pgx/v5/stdlib` | SQL (`database/sql`) | EXPLAIN + ANALYZE |
| MySQL / MariaDB | `go-sql-driver/mysql` | SQL | EXPLAIN + ANALYZE, `parseTime=true` |
| SQLite | `modernc.org/sqlite` (pure Go) | SQL | solo path assoluti, file locali creati in `adomnia/databases` |
| MongoDB | `mongo-driver/v2` | comandi JSON (`mongo_ops.go`) | Extended JSON canonico opzionale |
| Redis | `go-redis/v9` | comandi JSON (`redis.go`) | allowlist comandi, scritture con conferma |
| IBM Db2 | — | — | richiede le librerie CLI/ODBC IBM: non incluso |

- Connessioni: `ConnectionManager` (`manager.go`) con lease per connessione, idle timeout, health check ogni 30 s, riconnessione con backoff esponenziale e jitter.
- Introspezione: query per driver nel frontend (`dbShared.tsx`: `introspectionQuery`, `columnsQuery`, `countQuery`), eseguite su `/database/query`.
- Agent/MCP: `AgentQuery` in transazione read-only, solo engine SQL.

Problemi trovati: dispatch per driver duplicato in tre punti (test, query, agent), errori di conferma riconosciuti confrontando stringhe, pool fisso a 4, timeout di connessione fissi a 5 s, nessun modo di annullare una query dalla UI, e perdita di dati nei risultati (BLOB convertiti in stringa, interi oltre 2^53 arrotondati in JS, timestamp senza nanosecondi, NaN che rompevano il JSON, colonne con lo stesso nome che si sovrascrivevano, identificatori con virgolette troncati).

## Contratto comune

`internal/database/engine.go`: un registro `engines`, una voce per engine con `ID`, alias, `Kind` (`sql` | `document` | `key-value`), `Available`, `Capabilities` e il runner `run(ctx, dbQueryRequest) (dbQueryResponse, error)`.

- **Connessione**: ciclo di vita unico in `connectionHandle.open/ping/close`. `/database/test` ora passa da lì per ogni engine (prima c'erano tre rami copiati).
- **Esecuzione**: `databaseQueryHandler` risolve l'engine e chiama `run`. Il runner SQL è `runSQLQuery`.
- **Cancellazione**: il runner gira sotto `r.Context()`: quando la console interrompe la richiesta (pulsante **Stop**) la statement viene annullata dal driver.
- **Errori**: `confirmationError` (HTTP 409, testo mostrato così com'è); timeout e annullamento hanno messaggi propri; ogni altro errore del driver resta generico, perché i driver possono riportare DSN e credenziali.

## Capability

`GET /database/engines` restituisce il registro. Le capability (`queryLanguage`, `explain`, `analyze`, `transactions`, `readOnlyTransactions`, `schemas`, `pooling`, `cancel`) sono dichiarate per engine: MongoDB e Redis non dichiarano EXPLAIN, transazioni né schemi. Le usano oggi:

- la console (`dbEngines.ts`): abilita **Explain analyze** in base a `analyze`;
- MCP (`AgentConnections`): elenca solo engine `available` con `readOnlyTransactions`;
- `/database/test`: restituisce le capability dell'engine testato.

## Pool, timeout, riconnessione

Per connessione (Connections sidebar): **Pool size** `maxOpenConns` (1-32, default 4) e **Connect (s)** `connectTimeoutMs` (1-60 s, default 5). Applicati a `database/sql` (`SetMaxOpenConns`, idle = metà), MongoDB (`MaxPoolSize`, `ConnectTimeout`, `ServerSelectionTimeout`) e Redis (`PoolSize`, `DialTimeout`), e ai contesti di connect/ping/riconnessione del manager. Il timeout di query resta quello della console (`timeoutMs`, default 30 s).

## Fedeltà dei valori

`values.go` (`scanRows`, condiviso da console e agent):

- `NULL` → `null`;
- interi oltre ±(2^53-1) → stringa decimale; `NaN`/`±Inf` → stringa;
- `DECIMAL`/`NUMERIC` restano il testo restituito dal driver (nessun passaggio da float);
- timestamp → RFC 3339 con nanosecondi;
- binari (tipi `BYTEA`, `BLOB`, `VARBINARY`… o byte non UTF-8) → `\x` + hex, con `binary: true`;
- colonne duplicate → suffisso `_2`, `_3`…;
- `columnTypes` nella risposta: tipo nativo, nullabilità, precisione e scala.

Frontend: `quoteIdent` raddoppia il carattere di quoting invece di eliminarlo.

## Aggiungere un engine (SQL Server, Oracle, Cassandra, Elasticsearch…)

1. Driver in `go.mod` (licenza permissiva, vedi `LICENSE`).
2. Apertura: un `case` in `openDatabase` (engine `database/sql`) oppure un client in `connectionHandle` con i suoi `open/ping/close`.
3. Una voce in `engines` con capability oneste e il runner (`runSQLQuery` per `database/sql`, altrimenti uno nuovo con la stessa firma).
4. Frontend: `DbDriver`, query di introspezione in `dbShared.tsx` se `schemas: true`, icona.
5. Test: almeno un caso in `engine_test.go` per alias e capability.

Non fatto di proposito: introspezione spostata nel backend (resta per driver nel frontend finché un engine non SQL ne avrà bisogno), transazioni multi-statement esplicite nella console (sezioni successive della TODO).

## SQL Server, SQLite, Elasticsearch (2026-12-20)

| Engine | File | Verificato |
|---|---|---|
| SQL Server | `sqlserver.go` | SQL Server 2022 in Docker, `encrypt=true`: CRUD, identity, batch `GO`, GUID/DECIMAL/DATETIME2/VARBINARY, `sys.objects` (`TestSQLServerRealInstance`) |
| Elasticsearch | `elasticsearch.go`, `elasticsearch_result.go` | 8.15.3 in Docker senza security: mapping, alias, bulk con fallimento parziale, full-text, paginazione, aggregazioni, conflitto di versione, cambio mapping rifiutato (`TestElasticsearchRealCluster`) |
| SQLite | `sqlite.go` | read-only, FK, viste/indici/trigger, 4 writer concorrenti in WAL, backup coerente di 200.000 righe con `integrity_check` |

Test reali opt-in: `ADOMNIA_TEST_MSSQL_DSN=sqlserver://sa:…@127.0.0.1:1433?encrypt=true&TrustServerCertificate=true` e `ADOMNIA_TEST_ES_URL=http://127.0.0.1:9200`.

Non verificato: autenticazione integrata Windows su un dominio reale, Elasticsearch con HTTPS e API key su un cluster reale (solo test con server finto), 7.x e 9.x. Procedure, funzioni e trigger SQL Server si leggono da `sys.*` nella console: l'albero mostra solo tabelle e viste.

## Oracle e Cassandra (2026-12-20)

| Engine | File | Driver | Verificato |
|---|---|---|---|
| Oracle | `oracle.go` | `sijms/go-ora/v2` (MIT, pure Go) | Oracle 23ai Free in Docker (`gvenzl/oracle-free:23-slim-faststart`): service name e SID, tabelle/viste/indici/sequence/sinonimi/procedure/package/trigger creati da script, PL/SQL con `/`, bind `:nome`, NUMBER(38,10) e interi oltre 2^53, DATE, TIMESTAMP(9), TIMESTAMP WITH TIME ZONE, CLOB da 40.000 caratteri via bind, BLOB, transazione con rollback al primo errore, COMMIT/ROLLBACK nello script, paginazione `OFFSET … FETCH` e cap di righe, EXPLAIN, transazione read-only degli agent (`TestOracleRealInstance`) |
| Cassandra | `cassandra.go` | `apache/cassandra-gocql-driver/v2` (Apache-2.0) | Cassandra 5.0, cluster di 2 nodi in un datacenter: keyspace RF 2, UDT, indice secondario, partition/clustering key, `decimal`/`varint`/`uuid`/`set`/`blob`, TTL, BATCH da 250 insert, paginazione a pagine, LWT, errore su chiave parziale, timeout, nodo fermato (QUORUM fallisce con messaggio chiaro, ONE risponde, riconnessione dopo il riavvio) (`TestCassandraRealCluster`); autenticazione con password su un nodo `PasswordAuthenticator` (`TestCassandraPasswordAuth`) |

Test opt-in:

- `ADOMNIA_TEST_ORACLE_DSN=oracle://app:app@127.0.0.1:1521/FREEPDB1`, `ADOMNIA_TEST_ORACLE_SID_DSN=oracle://system:…@127.0.0.1:1521/?SID=FREE`
- `ADOMNIA_TEST_CASSANDRA_HOSTS=127.0.0.1:9042,127.0.0.1:9043`, `ADOMNIA_TEST_CASSANDRA_STOP_NODE=cass2` (container da fermare e riavviare), `ADOMNIA_TEST_CASSANDRA_AUTH_HOST=127.0.0.1:9044`

### Oracle

- **Prerequisiti**: nessuno. go-ora parla TNS direttamente (Oracle 10g e successivi, dichiarati 12c+ perché `FETCH FIRST` serve al Browse). Wallet e TCPS si passano in Options (`WALLET=…`, `SSL VERIFY=false`).
- **Connessione**: Database = service name; `sid=ORCL` in Options usa il SID. DSN grezzo `oracle://…` accettato così com'è.
- **Script**: `;` chiude SQL, una riga `/` chiude PL/SQL (`BEGIN`, `DECLARE`, `CREATE PROCEDURE|FUNCTION|PACKAGE [BODY]|TRIGGER|TYPE`). Tutto lo script gira in una transazione su una sessione; il DDL committa da sé, come sempre in Oracle. Blocchi anonimi chiedono conferma.
- **Bind**: `:nome` prende la variabile della console con lo stesso nome; testo oltre 32.767 byte va come CLOB. `:NEW`/`:OLD` nei trigger non sono bind.
- **Tipi**: go-ora restituisce NUMBER come testo (nessun float), quindi le cifre restano tutte. BLOB/LONG RAW → `\x…`.
- **Explorer**: tabelle, viste e sinonimi dello schema dell'utente. Sequence, procedure, package, trigger e indici si leggono da `user_objects`/`user_source` nella console: l'albero non ha ancora nodi per oggetti non sfogliabili.

### Cassandra

- **Connessione**: Host = contact point separati da virgola (il driver scopre gli altri nodi), Database = keyspace di default, Options `datacenter=dc1&consistency=LOCAL_QUORUM`. Policy token-aware, retry solo su statement idempotenti, riconnessione esponenziale fino a 30 s.
- **Console**: `CONSISTENCY …` / `SERIAL CONSISTENCY …` come in cqlsh; marker `:nome` legati alle variabili della console (valori inviati come testo: per altri tipi scrivere il literal); i marker `?` sono rifiutati. Le statement sono preparate dal driver.
- **Modello**: niente transazioni multi-statement né EXPLAIN (capability false); BATCH e LWT sì. I messaggi del server spiegano i limiti (chiave di partizione mancante, `ALLOW FILTERING`, repliche non disponibili). `DELETE`/`UPDATE` senza WHERE e `TRUNCATE`/`DROP` chiedono conferma.
- **Explorer**: il selettore Keyspace (lo stesso degli schemi PostgreSQL) elenca i keyspace; le colonne mostrano `partition key`/`clustering`.

Non verificato: Oracle 19c/21c reali (solo 23ai Free), TCPS/wallet su un server reale, Cassandra con TLS (solo il codice di configurazione), cluster multi-datacenter, ScyllaDB.
