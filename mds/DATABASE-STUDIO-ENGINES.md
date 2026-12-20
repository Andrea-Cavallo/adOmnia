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

## Connessioni e sicurezza (2026-12-20)

Checklist P0 "Connessioni e sicurezza": stato dopo la verifica sul codice. *Già presente* = c'era prima di questa sessione.

- [x] Connessioni dirette dal dispositivo, senza proxy cloud. *Già presente*: il sidecar Go apre la connessione sulla macchina dell'utente.
- [x] Tunnel SSH con password, chiave privata e `~/.ssh/config` (`ssh_tunnel.go`).
- [x] SSL/TLS, verifica del certificato, certificati client (`tls_files.go`).
- [x] Segreti nell'archivio sicuro del sistema operativo. *Già presente* per password e DSN (chiave master in go-keyring, DPAPI come ripiego su Windows); ora anche password e passphrase SSH.
- [x] Nessuna credenziale nei log. *Già presente* `safeDatabaseError`; il registro operazioni non salva literal né payload.
- [x] Ambienti Local / Development / Test / Staging / Production, salvati nella connessione.
- [x] Permessi read-only / read-write per connessione, applicati dal backend su tutti gli engine.
- [x] Safe Mode configurabile, attiva di default sulle connessioni Production.
- [x] Riconoscimento delle operazioni pericolose. *Già presente* per SQL, CQL, Mongo, Redis, Elasticsearch; aggiunto `EXPLAIN ANALYZE` su scritture.
- [x] Conferma esplicita prima delle operazioni pericolose. *Già presente*, con stima delle righe coinvolte.
- [x] Controlli anche su script, modifiche inline (documenti Mongo), AI e MCP. Sync e restore non esistono ancora; il backup SQLite è registrato.
- [x] Controllo non affidato solo all'interfaccia: `enforcePolicy` in `databaseQueryHandler`; transazioni read-only lato server.
- [x] Transazioni, rollback, anteprima; segnalazione delle operazioni non reversibili.
- [x] Storico locale delle operazioni e del loro esito, senza segreti (`audit.go`).

### Permessi (`policy.go`)

`enforcePolicy` gira nel backend prima di ogni query della console, qualunque sia il chiamante (console, script, suggerimenti AI, modifiche ai documenti Mongo):

- `isWriteQuery` classifica la query. SQL/CQL: la prima parola di ogni statement (dopo aver mascherato stringhe e commenti, con `;`, `GO` e `/` come separatori) deve essere tra `SELECT`, `WITH` (senza scritture nella CTE), `EXPLAIN` (non `ANALYZE` su una scrittura), `SHOW`, `DESCRIBE`, `VALUES`, `TABLE`, `USE`, `CONSISTENCY`. Mongo: `find`, `count*`, `list*`, `aggregate` senza `$out`/`$merge`, `runCommand` di sola lettura. Redis: comandi di lettura, `scan`, `inspect`. Elasticsearch: GET/HEAD e le ricerche POST. Il resto è scrittura.
- **Read-only** (`readOnly`): scrittura → 403. PostgreSQL, MySQL e Oracle eseguono anche dentro una transazione read-only del server (`beginReadOnly`); SQLite apre con `mode=ro` + `query_only`.
- **Safe Mode** (`safeMode`, assente = attiva se l'ambiente è Production): scrittura senza `confirm` → 409 con un messaggio che termina in `requires confirmation`, che la console, lo script runner e `runMongo` trasformano in una richiesta di conferma prima di reinviare.
- **Ambiente** (`environment`): salvato nella connessione; se vuoto si ricava da nome, host e database come nella sidebar (`environment()`).
- Gli agent (MCP) restano limitati a una SELECT in transazione read-only (`AgentQuery`).

### Tunnel SSH (`ssh_tunnel.go`)

- Campo `ssh` della connessione: `host` (anche alias di `~/.ssh/config`: HostName, User, Port, IdentityFile), `port`, `user`, `password`, `keyFile`, `passphrase`, `hostKey`.
- Autenticazione: chiave privata (quella indicata, quella della config o `~/.ssh/id_ed25519|id_ecdsa|id_rsa`) e/o password.
- Chiave del server: deve stare in `~/.ssh/known_hosts` oppure coincidere con `hostKey` (impronta `SHA256:…`). Un server sconosciuto è rifiutato e l'errore riporta l'impronta da fissare.
- Inoltro locale su `127.0.0.1:<porta casuale>`; la connessione usa quell'indirizzo e il nome reale del server per la verifica TLS. Aperto in `connectionHandle.open`, chiuso con la connessione; lo usano anche le richieste senza connessione salvata e gli agent.
- Rifiutato con un messaggio per SQLite, DSN grezzo, `mongodb+srv` e più contact point Cassandra.
- `password` e `passphrase` passano da `/database/seal` come la password del database; il frontend rifiuta di salvarle in chiaro.

### Certificati TLS (`tls_files.go`)

Campi `tlsCaFile`, `tlsCertFile`, `tlsKeyFile` (PEM; chiave non cifrata, oppure certificato e chiave nello stesso file). `require` cifra senza verificare il server; `verify-ca`/`verify-full` e la CA lo verificano.

| Engine | CA | Certificato client |
|---|---|---|
| PostgreSQL | `sslrootcert` | `sslcert` + `sslkey` |
| MySQL | `tls` registrato per connessione | sì |
| MongoDB, Redis, Elasticsearch, Cassandra | `tls.Config` | sì |
| SQL Server | `certificate` | no (il driver non li supporta) |
| Oracle | wallet in Options (`WALLET=…`) | wallet |

### Registro operazioni (`audit.go`)

- File `database-audit.jsonl` nella cartella dati, ruotato in `.1` oltre 4 MiB; `GET /database/audit?connectionId=` restituisce le ultime 500 voci, la più recente per prima; pulsante **Log** nella barra della console (`OperationLog.tsx`).
- Ogni voce: ora, origine (`console`, `agent`, `backup`), connessione, driver, ambiente, statement, scrittura, irreversibile, confermata, esito (`ok`, `refused`, `needs-confirmation`, `cancelled`, `error`), righe, durata.
- Niente segreti: SQL/CQL con stringhe e commenti sbiancati, troncato a 500 caratteri; Mongo solo operazione, database e collection; Redis solo il comando; Elasticsearch solo metodo e path.

### Operazioni non reversibili

DROP, TRUNCATE, drop di collection e database Mongo, `FLUSHDB`/`FLUSHALL`, DELETE Elasticsearch: la conferma lo dice ("This cannot be undone") e il registro le marca `irreversible`. L'anteprima resta la stima delle righe coinvolte (`estimateImpact`); gli script Oracle girano in una transazione con rollback al primo errore.

Test: `policy_test.go` (classificazione, Read-only, Safe Mode, rifiuto nel handler e voce nel registro, registro senza segreti, config SSH, chiave del server sconosciuta o fissata, destinazioni del tunnel non supportate, file TLS), `dbNavigation.test.ts` (ambiente e Safe Mode nel frontend).

Non verificato: tunnel SSH e mutual TLS contro server reali (solo test unitari); con PostgreSQL in `verify-full` attraverso il tunnel il certificato viene confrontato con 127.0.0.1. Non supportati: ssh-agent, jump host multipli (`ProxyJump`), chiavi client cifrate per TLS.
