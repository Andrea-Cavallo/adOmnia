# Apache Camel in Code Studio — stato e piano

> Spec originale sotto, invariata. Questa sezione è lo stato reale nel codice (aggiornala a ogni incremento).

## Mappa del repository (dove si aggancia Camel)

| Area della spec | Cosa esiste già e si riusa | Note |
|---|---|---|
| Framework detection | `internal/languages/java` legge `pom.xml`/Gradle (`ParsePomDependencies`, `ParseGradleDependencies`, `detect.go`) | Camel aggiunto in `camel_index.go` |
| Indice statico | Modello Spring/MyBatis: `BuildSpringIndex`, `BuildMyBatisIndex` (solo filesystem, limiti di scansione) | `BuildCamelIndex` segue lo stesso schema |
| Integrazione API core | `internal/devcontext` (entità `route`/`topic` lette da API Workspace, Mock, cURL, OpenAPI, Live Session, Broker) | `devcontext/camelroutes.go` |
| UI | Dialog Spring (`CodeStudioSpringEndpoints`, `CodeStudioSpringGraph`), comandi `components/ide/languages/java/commands.ts` | `CodeStudioCamelRoutes.tsx` |
| Language server Java | JDT LS gestito (`lsp.ServerProvider`) | Camel LS: da valutare (P0 aperto) |
| Debug | Java Debug Server via DAP (`internal/ide/dap`) | Route debugger: Camel Debug Adapter sullo stesso DAP (`camel_debug.go`, `service_java_camel.go`) |
| Run | Run Spring Boot/Quarkus già presente (`java.springBootRun`) | Camel Main in `suggest.go`, JBang in `camel_jbang.go` |
| Diagram Studio | `internal/diagrams`, `lib/diagrams` | visual editor: P2 |

## Incremento 1 (fatto, 2026-12-16) — P0 read-only

- [x] Rilevamento Camel per modulo Maven/Gradle: runtime (spring-boot, quarkus, main, core), versione Camel (anche ereditata dal modulo padre / BOM), componenti.
- [x] Indice route Java DSL (lexer vero: commenti e stringhe non producono route; costanti `static final String` risolte), YAML DSL (yaml.Node), XML DSL (encoding/xml), con posizione di ogni passo.
- [x] Modello intermedio: route → passi con `kind`, `label`, `uri`, `dynamic`, `depth`, riga/colonna. Identità per modulo (`module#id`).
- [x] Link statici `direct:`/`seda:`/`vm:`/`direct-vm:`/`disruptor` producer → consumer; Kafka/JMS mai collegati per nome.
- [x] Dinamici marcati, mai inventati (toD, recipientList, routingSlip, concatenazioni, `${}`, `{{}}`).
- [x] Diagnostica: route ID duplicato nel modulo, `direct:` con più consumer, `direct:`/`seda:` senza consumer.
- [x] REST DSL Java/YAML/XML + consumer HTTP → entità `route` Developer Context; endpoint broker → entità `topic`.
- [x] UI *Java → Camel Routes…*: elenco, flusso della route con rami, chiamanti/chiamati, diagnostica, REST DSL, *Open API*; ogni nodo apre la riga.
- [x] Progetto non Camel: nessun pannello o processo automatico (AC-03).

## Incremento 2 (fatto, 2026-12-17) — chiusura P0

- [x] Camel Catalog versionato: download visibile e confermato del jar ufficiale `camel-catalog-<versione>` da Maven Central nella cartella strumenti (`runVisibleInstall`, console Run, task in status bar), letto in memoria una volta per jar (`camel_catalog.go`). Versione validata prima di finire nel comando.
- [x] Validazione URI offline dal catalogo: componente sconosciuto o deprecato, opzione inesistente, valore fuori enum; componenti `lenient` (http…) e opzioni a prefisso (`additionalProperties.x`) non segnalati; endpoint dinamici mai validati.
- [x] Hover (route consumer + scheda componente con opzioni), completamento delle opzioni dopo `?`/`&`, marker delle diagnostiche: Java, YAML, XML (`codeStudioCamel.ts`). Solo i file che citano Camel chiedono l'indice.
- [x] Go to Definition: `direct:x` (anche via `{{placeholder}}`) → route consumer nello stesso modulo (vm/direct-vm ovunque); `bean("x")` → bean dell'indice Spring.
- [x] Code lens sopra ogni route: ID e numero di chiamanti (route + REST DSL), apre il flusso della route nel dialog.
- [x] Topologia di progetto nel dialog (*Topology*, `lib/layeredGraph`): REST e endpoint esterni → route → endpoint; link tra route continui (certi), verso endpoint esterni tratteggiati (indizio, mai collegamento certo per nome).
- [x] `{{property}}` / `{{property:default}}` risolti dalla configurazione base del modulo (più quella della radice); profili (`application-prod`, Quarkus `%dev.`) non applicati perché scelti a runtime; placeholder ignoto → dinamico. Corretta l'incoerenza Java (prima `to("direct:{{x}}")` non era marcato dinamico).
- [x] Pom aggregatore con solo il BOM non conta più come modulo Camel (dà solo la versione ai figli).
- [x] Fixture di riferimento `internal/languages/java/testdata/camel-multimodule`: aggregatore con BOM, modulo Camel Spring Boot (Java DSL, REST DSL, placeholder, profilo prod) e modulo Camel Quarkus (YAML + XML DSL, `%dev.`, route ID omonimo → AC-13).
- [x] **Decisione: niente Camel Language Server per ora.** Hover, completamento opzioni e validazione arrivano dal catalogo della versione esatta del progetto, senza una seconda JVM accanto a JDT LS né un secondo server sullo stesso documento Java (la piattaforma oggi ha un server per lingua). Si riconsidera se serve completamento di EIP/espressioni Simple che il catalogo da solo non dà.

## Incremento 3 (fatto, 2026-12-17) — Exchange in debug, Quarkus dev

- [x] Scheda *Exchange* nel dock del debugger Java (`CodeStudioCamelExchange.tsx`, helper `lib/code-studio/camelExchange.ts`): route, pattern, id, body formattato con tipo, header, property, variable (Camel 4.4+), eccezione. Solo `evaluate` DAP nel frame: nessuna dipendenza nel progetto, body mai consumato, segreti oscurati (AC-15).
- [x] Barra *Quarkus dev* sopra la console Run (`CodeStudioQuarkusDevBar.tsx`): tasti `r`/`f`/`s`/`l` allo stdin, link a `/q/dev-ui`, `/q/health`, `/q/swagger-ui`, OpenAPI live (`/q/openapi?format=json`) verso API Docs.

## Incremento 4 (fatto, 2026-12-17) — Route debugger, run Camel Main e JBang

- [x] *Java → Debug Camel Routes…* (`CodeStudioCamelDebug.tsx`, `camel_debug.go`): Camel Debug Adapter ufficiale `camel-dap-server` 1.10.0 (camel-tooling, Apache-2.0), download visibile e confermato da Maven Central, eseguito con il JDK del progetto se ≥ 17 altrimenti il JDK 17+ più recente. Tre passi: adapter; dipendenza del debugger per runtime (`camel-debug-starter` Spring Boot, `camel-quarkus-debug` Quarkus, `camel-debug` Main) aggiunta senza versione se c'è un BOM, sempre come diff in anteprima; JVM locali da `jcmd -l` (attach per PID) oppure URL JMX.
- [x] Breakpoint sulle righe DSL (Java, YAML, XML), step nodo per nodo, Exchange/Message/Headers/Properties nelle variabili.
- [x] Core DAP: `AcceptsSource` (l'adapter abbina i nodi solo per riga: arrivano solo i breakpoint dei file con route) e `ResumeBeforeDetach` (Stop toglie i breakpoint, fa continue e poi disconnect: il detach di Camel lasciava exchange sospesi).
- [x] Ordine delle JVM: la JVM dell'app prima dei launcher Maven (`quarkus:dev` gira in `<app>-dev.jar`, `spring-boot:run` in una JVM figlia con la main class del progetto); le JVM di strumenti (JDT LS, Gradle daemon, l'adapter stesso) sono escluse.
- [x] Run: suggerimento *Camel Main* (`mvn compile camel:run`, `compile` prima perché `camel:run` non ricopia le risorse) quando il pom ha `camel-main` e `camel-maven-plugin`; *Run with JBang* nel dialog Camel Routes per cartelle di sole route (`camel run …` o `jbang camel@apache/camel run …`, sempre con `--dep=org.apache.camel:camel-debug`). Spring Boot e Quarkus usano i run già esistenti.
- [x] Versione Camel Quarkus letta dal BOM della piattaforma locale, così il catalogo è quello giusto.
- [x] Verificato su app reali (test opt-in `real_camel_debug_test.go`, `codestudio/real_camel_test.go`): Camel Main 4.14, Camel Quarkus 3.40.2 in dev mode, Camel JBang 4.24, **Camel Spring Boot 4.14 / Spring Boot 3.5.6** (`spring-boot:run`: rilevamento runtime, `camel-debug-starter` mancante aggiunto al pom, stop su `.process` con body e `Authorization`, step su `.to` con l'header del processor, dopo Stop la route continua).
- Nota: `camel-debug` apre il connettore JMX su `localhost:1099/jmxrmi/camel`; una seconda app con `camel-debug` sulla stessa macchina avvisa `AlreadyBoundException` e resta senza connettore JMX. L'attach per PID funziona comunque; l'URL JMX raggiunge solo la prima.

## Prossimi (P1)

- [ ] Ispezione runtime (route caricate, stato, metriche) separata dall'indice statico.
- [ ] Test runner Camel (CamelTestSupport, AdviceWith, MockEndpoint) sull'albero test condiviso.

## Check manuali nell'app (da spuntare)

- [ ] CAMEL-M1: progetto Camel Quarkus reale → *Java → Camel Routes…* mostra runtime, versione e route; click su un passo apre la riga giusta.
- [ ] CAMEL-M2: route con `choice`/`split`/`doTry` → rami indentati coerenti con il sorgente.
- [ ] CAMEL-M3: REST DSL → compare nell'API Workspace (*Open API*), Mock e cURL come le route Spring.
- [ ] CAMEL-M4: endpoint `kafka:` → topic visibile nel Broker Studio / Kafka panel.
- [ ] CAMEL-M5: progetto Spring Boot senza Camel → il dialog dice che Camel non c'è, nessun processo avviato.
- [ ] CAMEL-M6: *Catalog <versione>* → conferma con il comando esatto, output nella console Run, badge verde a fine download; hover su `kafka:x` mostra la scheda, `?` propone le opzioni, un'opzione inventata diventa marker.
- [ ] CAMEL-M7: Ctrl+clic su `to("direct:x")` e su `to("{{prop}}")` apre la route consumer; il code lens sopra `from(...)` apre il dialog su quella route.
- [ ] CAMEL-M9: Quarkus Camel in debug (`quarkus:dev`, attach 5005), breakpoint in un `Processor` → scheda *Exchange* con body JSON indentato, header (Authorization oscurato), property; *Refresh* dopo un Evaluate che cambia un header.
- [ ] CAMEL-M10: `quarkus:dev` nella Run → la barra *Quarkus dev* compare; *Run tests* avvia il continuous testing (verificare che Quarkus legga i tasti dallo stdin non-TTY; altrimenti serve `-Dquarkus.console.basic=true`); *OpenAPI → API Docs* importa `/q/openapi`.
- [ ] CAMEL-M11: *Debug Camel Routes…* su Camel Spring Boot (`spring-boot:run`): *Add camel-debug-starter* mostra il diff del pom; dopo il riavvio la JVM `demo.Application` è in cima alla lista; breakpoint su `.process` → stop, body e header nelle variabili; *Step over* → `.to`; *Stop* → la route continua a loggare.
- [ ] CAMEL-M12: *Debug Camel Routes…* su Quarkus dev → la JVM `-dev.jar` è evidenziata (non il launcher Maven); breakpoint su un passo YAML → stop.
- [ ] CAMEL-M13: cartella con solo `orders.camel.yaml` → *Run with JBang* salva e avvia la configurazione; senza JBang il messaggio spiega come installarlo.
- [ ] CAMEL-M8: *Topology* sulla fixture `testdata/camel-multimodule`: REST → funding → save, link tratteggiato verso `kafka:funding-requests`, click su una route torna al flusso.

---

# adOmnia Code IDE | Supporto nativo Apache Camel

> Specifica funzionale e tecnica per lo sviluppo del supporto alle integrazioni e alle orchestrazioni nel Code IDE Java di adOmnia.

**Stato:** proposta da implementare.  
**Ambito:** Code IDE / Java / Framework Support / Apache Camel.  
**Runtime prioritari:** Camel Quarkus e Camel Spring Boot.  
**Principio:** code-first, local-first, nessun formato proprietario obbligatorio.

## 1. Obiettivo e requisito principale

La sezione Code IDE di adOmnia deve riconoscere i framework utilizzati dai progetti Java aperti nel workspace e attivare funzionalità specializzate in base al framework rilevato.

Quando l'utente apre un progetto Java che utilizza Apache Camel, con Quarkus o Spring Boot, adOmnia non deve limitarsi a fornire il normale supporto Java. Deve diventare un ambiente di sviluppo completo per integrazioni, routing e orchestrazione, capace di analizzare, progettare, modificare, eseguire, debuggare, testare e monitorare le route Camel.

Il supporto Camel deve essere integrato nel Code IDE esistente, non una seconda applicazione separata e non un editor low-code obbligatorio. Le route e i file originali del progetto rimangono la fonte di verità. L'utente deve poter continuare a lavorare anche con Maven, Gradle, IntelliJ, Eclipse o altri strumenti senza dipendere da adOmnia.

### 1.1 Esperienza attesa

1. L'utente apre un progetto Java esistente.
2. adOmnia rileva Camel, il runtime e le versioni effettive.
3. Il Code IDE attiva automaticamente le funzionalità Camel disponibili.
4. Il Project Explorer mostra route, endpoint, processor, configurazioni e dipendenze.
5. L'utente apre una route in modalità sorgente, diagramma o split view.
6. Avvia il progetto, invia una richiesta tramite API Client e segue l'exchange nel debugger.
7. Ispeziona messaggi, chiamate Kafka, errori, log e metriche senza cambiare applicazione.
8. Genera ed esegue test, salva il codice e verifica le modifiche con Git.

## 2. Framework detection e gestione del progetto

- [ ] Rilevamento di Maven (`pom.xml`, parent, BOM, profili, moduli) e Gradle (`build.gradle`, `build.gradle.kts`, version catalog, subproject).
- [ ] Analisi delle dipendenze effettive, incluse quelle ereditate o transitive quando risolvibili.
- [ ] Rilevamento di Camel Core, Camel Spring Boot, Camel Quarkus e Camel Main.
- [ ] Rilevamento delle versioni Java, Camel, runtime, build tool e componenti.
- [ ] Rilevamento dei progetti multimodulo e workspace con più applicazioni Camel.
- [ ] Supporto a Java DSL, XML DSL, YAML DSL e REST DSL; riconoscimento di RouteBuilder, RouteConfigurationBuilder, route template, Kamelet e route loader compatibili.
- [ ] Indicizzazione delle route senza avviare automaticamente l'applicazione o eseguire codice del progetto.
- [ ] Aggiornamento incrementale dopo modifiche a sorgenti, profili e dipendenze.
- [ ] Stato esplicito quando non è possibile risolvere una versione, una dipendenza o una route dinamica.
- [ ] Wizard per nuovi progetti Camel Quarkus / Spring Boot, aggiunta di Camel a un progetto esistente e creazione di route.
- [ ] Gestione assistita di BOM, starter ed extension compatibili, con anteprima del diff prima di modificare il build.

### 2.1 Capability matrix

Non assumere che tutte le versioni espongano le stesse API di management, debugging o hot reload. Il supporto deve dipendere dal runtime, dalla versione effettiva di Camel, dalla modalità JVM/native e dalle dipendenze disponibili.

| Funzione | Spring Boot | Quarkus | Camel Main / JBang |
|---|---|---|---|
| Java IDE e analisi statica | Sì | Sì | Sì |
| Route explorer e diagrammi | Sì | Sì | Sì |
| Run / build | Maven o Gradle secondo progetto | Maven o Gradle secondo progetto | CLI o build tool |
| Dev mode | DevTools / reload supportato | Quarkus dev mode | Camel dev mode |
| JVM debugger | JDWP | JDWP in JVM mode | JDWP |
| Route debugger | Se configurato e compatibile | Se configurato e compatibile | Se configurato e compatibile |
| Management / metriche | Actuator / JMX / altri adapter | Dev UI / management / altri adapter | CLI / JMX / altri adapter |
| Native build e debug | Secondo toolchain disponibile | Secondo toolchain disponibile | Secondo runtime |

Le colonne descrivono il supporto previsto, non una garanzia per ogni combinazione di versioni. Il supporto prioritario riguarda Camel 4.x con runtime compatibili; Camel 3.x e progetti legacy devono essere valutati separatamente. La modalità native non deve essere presentata come equivalente alla modalità JVM per il debug.

## 3. Integrazione nell'interfaccia del Code IDE

```text
CODE IDE
├── Project Explorer
├── Java Editor / LSP
├── Camel Explorer                      (attivato se rilevato Camel)
│   ├── Applications / Camel Contexts
│   ├── Routes / REST Endpoints
│   ├── Route Templates / Kamelets
│   ├── Components / Endpoints
│   ├── Processors / Beans / Data Formats
│   ├── Error Handlers / Route Configurations
│   └── Properties / Profiles / Diagnostics
├── Editor Tabs
│   ├── Source
│   ├── Visual Route
│   ├── Source + Visual
│   └── Route Topology
├── Inspector / Component Catalog
└── Bottom Panel
    ├── Run / Build / Terminal
    ├── Java Debugger
    ├── Camel Debugger / Exchange Inspector
    ├── Trace / Logs / Metrics
    ├── Tests / Coverage
    └── Problems
```

La UI deve riutilizzare i componenti del Code IDE, del debugger, dell'API Client e del Diagram Studio esistenti, ove disponibili. Evitare duplicazione di pannelli, modelli e gestori di processi. Lo stato di selezione di un nodo deve sincronizzarsi con l'editor, l'inspector, il debugger e il grafo.

## 4. Editor Java e Camel-aware intelligence

- [ ] Completamento Java tramite il language server Java esistente o un adapter dedicato.
- [ ] Completamento Camel di EIP, endpoint URI, parametri, componenti, linguaggi ed espressioni.
- [ ] Hover con documentazione coerente con la versione del progetto.
- [ ] Validazione URI, opzioni obbligatorie, tipi, componenti mancanti e proprietà non risolte.
- [ ] Navigazione `Go to Definition`, `Find References`, callers/callees per route, bean e processor.
- [ ] Riconoscimento di `direct:`, `seda:`, `bean:`, `kafka:`, `jms:`, `http:`, `cxf:`, `mongodb:` e altri componenti da catalogo.
- [ ] Supporto a `{{property}}`, Simple, XPath, JSONPath, Groovy e altri linguaggi supportati dal runtime.
- [ ] Quick fix: aggiunta dipendenza, creazione route mancante, correzione URI, generazione processor.
- [ ] Refactoring dei route ID, endpoint statici e riferimenti risolvibili, con anteprima delle modifiche e undo.
- [ ] Code lens sopra le route: Open Diagram, Find Callers, Run Tests, Debug Route, Send Message (se disponibile).
- [ ] Highlighting e diagnostica per Java, YAML, XML e configurazioni applicative.

Esempio:

```java
from("direct:funding")
    .routeId("funding")
    .bean("fundingValidator", "validate")
    .to("direct:saveFunding")
    .to("kafka:funding-requests");
```

Cliccando `direct:saveFunding`, l'IDE deve navigare alla route consumer, se risolvibile. Cliccando `fundingValidator`, deve navigare al bean Java se presente nel progetto.

## 5. Camel Explorer e analisi delle dipendenze

- [ ] Elenco delle route indicizzate per modulo e contesto, con route ID, sorgente, endpoint iniziale e riferimenti.
- [ ] Ricerca per route ID, URI, classe, bean, EIP, componente e topic Kafka.
- [ ] Grafo delle chiamate tra route e delle relazioni producer/consumer.
- [ ] Visualizzazione di ingressi REST/SOAP/Kafka, uscite HTTP/Kafka/database e dipendenze da servizi esterni.
- [ ] Evidenza di endpoint orfani, route ID duplicati nel medesimo contesto, cicli e riferimenti non risolti.
- [ ] Distinzione tra collegamenti staticamente risolti, possibili, dinamici e osservati a runtime.
- [ ] Filtri per modulo, runtime, contesto, componente, route e ambiente.
- [ ] Navigazione tra topology view (intero progetto) e route view (singolo flusso).

Non interpretare un endpoint Kafka con lo stesso nome come prova di collegamento certo tra servizi: cluster, namespace, configurazioni e ambiente devono essere considerati. La topologia interservizio deve riportare l'origine dell'evidenza.

## 6. Visual Route Designer

Il diagramma deve rappresentare le route come un grafo semantico, non come una semplice immagine del codice. Il sorgente rimane la fonte di verità.

- [ ] Visualizzazione automatica delle route esistenti senza modificare i file.
- [ ] Split view sorgente/diagramma con selezione bidirezionale e navigazione al numero di riga.
- [ ] Drag and drop degli EIP e componenti, collegamento dei nodi, inserimento e rimozione dei passaggi.
- [ ] Inspector dei nodi generato dai metadati del Camel Catalog.
- [ ] Auto-layout, minimappa, zoom, ricerca, collapse delle subroute e gruppi di nodi.
- [ ] Visualizzazione di rami condizionali, loop, fan-out/fan-in, error handler, retry, timeout e compensazioni.
- [ ] Generazione e aggiornamento di Java DSL, YAML e XML nei casi supportati.
- [ ] Preview diff, undo/redo e validazione prima di applicare le modifiche.
- [ ] Esportazione di diagrammi SVG/PNG e documentazione Mermaid, senza perdere la route originale.

### 6.1 Enterprise Integration Patterns (EIP)

| Categoria | Pattern / costrutti |
|---|---|
| Routing | choice/when/otherwise, filter, recipientList, routingSlip, dynamicRouter, toD |
| Composizione | split, aggregate, multicast, pipeline, enrich, pollEnrich |
| Controllo | loop, delay, throttle, stop, threads |
| Affidabilità | onException, errorHandler, dead letter channel, doTry/doCatch/doFinally, redelivery, circuitBreaker |
| Messaggistica | wireTap, idempotentConsumer, resequence, loadBalance |
| Transazioni | transacted, saga, compensation, secondo runtime e servizi configurati |
| Trasformazione | setBody, setHeader, setProperty, marshal, unmarshal, transform, bean, process |

La disponibilità e le proprietà dei pattern devono essere ricavate dal catalogo della versione effettiva. Non codificare una lista rigida come unica fonte.

### 6.2 Limiti della sincronizzazione bidirezionale

La Java DSL può contenere costrutti arbitrari: cicli Java, condizioni runtime, metodi custom, reflection e route costruite programmaticamente. Un diagramma non può ricostruire o riscrivere ogni programma Java senza perdita di informazione.

- Modellare le parti risolvibili tramite AST e analisi semantica, non tramite sole regex.
- Conservare commenti, formattazione e codice non modificato attraverso modifiche circoscritte al sorgente.
- Rappresentare costrutti non analizzabili come nodi opachi, con collegamento al codice.
- Rendere read-only le regioni che non possono essere modificate in sicurezza.
- Non rigenerare un'intera classe Java partendo dal diagramma per una modifica locale.
- Se il parser fallisce, mantenere il sorgente intatto e mostrare la diagnostica.
- Usare un modello di route intermedio comune; associare a ogni nodo la posizione nel sorgente, il tipo, le proprietà e la confidenza dell'analisi.

## 7. Camel Component Catalog e Endpoint Builder

- [ ] Catalogo locale, indicizzato e versionato di componenti, EIP, data format, linguaggi e Kamelet.
- [ ] Ricerca per categoria: REST, SOAP, Kafka, JMS, AMQP, file, FTP/SFTP, database, scheduler, cloud.
- [ ] Schede con proprietà, default, tipi, campi obbligatori, producer/consumer e deprecazioni.
- [ ] Endpoint URI builder con form dinamico, encoding, placeholder e validazione.
- [ ] Suggerimento delle dipendenze appropriate al runtime: starter Spring Boot, extension Quarkus o artifact Camel standard.
- [ ] Cache offline per le versioni già risolte; gestione esplicita di cataloghi mancanti.
- [ ] Segnalazione di componenti non disponibili per runtime/versione e limitazioni native, quando i metadati lo consentono.

## 8. Configurazioni, REST DSL e data mapping

- [ ] Risoluzione di `application.properties`, YAML e profili runtime, con provenienza e precedenza quando determinabile.
- [ ] Navigazione tra placeholder Camel e relative configurazioni; non esportare o registrare segreti.
- [ ] Visualizzazione e modifica assistita di REST DSL, associazioni HTTP, route target, media type e binding.
- [ ] Import OpenAPI/WSDL con generazione assistita di route e configurazioni compatibili; non sovrascrivere codice esistente senza conferma.
- [ ] Collegamento al SOAP Client e REST Client di adOmnia.
- [ ] Inspector per body, header, exchange property e variable, dove supportate.
- [ ] Data mapping visuale JSON/XML, anteprima di trasformazione e validazione schema.
- [ ] Editor e playground per Simple, JSONPath, XPath e altri linguaggi, eseguendo solo espressioni autorizzate in ambiente controllato.
- [ ] Supporto a Jackson, JAXB, XSLT e altri data format tramite catalogo; riconoscimento dei DTO Java quando risolvibili.

## 9. Run, Build, Dev Mode e Runtime Management

- [ ] Run configuration per modulo e runtime, con JDK, working directory, profilo, argomenti ed environment.
- [ ] Supporto a Maven Wrapper e Gradle Wrapper, senza sostituire i build tool del progetto.
- [ ] Avvio, arresto, riavvio, build, test e gestione dei processi con log live.
- [ ] Spring Boot run/devtools, Quarkus dev mode, Camel Main/JBang dove compatibili.
- [ ] Attach a runtime locale e, opzionalmente, remoto tramite adapter autorizzati.
- [ ] Rilevamento CamelContext e route effettivamente caricate.
- [ ] Stato route, endpoint, health check, start/stop/suspend/resume se esposti dal runtime.
- [ ] Conferma per operazioni mutative, soprattutto su runtime remoti o di produzione.
- [ ] Separazione fra route indicizzate staticamente e route attive osservate a runtime.
- [ ] Nessuna dipendenza diagnostica aggiunta al progetto senza approvazione e diff.

Esempi di comandi Maven, da adattare al progetto:

```bash
./mvnw spring-boot:run
./mvnw quarkus:dev
./mvnw test
```

Su Windows usare il wrapper appropriato (`mvnw.cmd`) e la gestione processi multipiattaforma di adOmnia. Non costruire comandi shell concatenando input non validati.

## 10. Camel Route Debugger

Il debugger Java e quello Camel devono essere distinti ma coordinati. Il primo lavora sulle istruzioni JVM; il secondo segue l'elaborazione dell'exchange attraverso i nodi Camel.

- [ ] Breakpoint per route e nodo, dal sorgente o dal diagramma.
- [ ] Breakpoint condizionali se supportati dal runtime, con validazione delle espressioni.
- [ ] Pause, resume, step e navigazione tra subroute nei limiti del protocollo disponibile.
- [ ] Evidenziazione del nodo corrente e della riga sorgente corrispondente.
- [ ] Exchange Inspector: ID, message ID, correlation ID, body, header, property, exception, pattern InOnly/InOut e metadati disponibili.
- [ ] Visualizzazione body JSON/XML/testuale/binario con limiti di dimensione e redazione dei dati sensibili.
- [ ] Confronto prima/dopo un processor quando il runtime fornisce snapshot.
- [ ] Gestione di più exchange concorrenti, split/multicast e thread differenti.
- [ ] Possibilità di passare dal nodo Camel al metodo Java associato, se è attiva anche una sessione JVM e la relazione è nota.
- [ ] Modifica controllata di header/body solo quando supportata, in sessioni di sviluppo autorizzate.
- [ ] Timeout, cancellazione e cleanup dei breakpoint durante la disconnessione.

Preferire il Camel Debug Adapter (DAP), il debugger nativo Camel e le interfacce di management supportate alla reimplementazione del motore di debugging. Esporre capacità effettive per sessione e distinguere step Camel da step JVM. Il salto automatico tra i due debugger è un obiettivo avanzato, non una capacità garantita del protocollo.

### 10.1 Esempio di workflow integrato

1. Aprire `FundingRoute.java` e attivare il breakpoint sul nodo di validazione.
2. Avviare il progetto Quarkus in debug JVM e Camel, se supportati.
3. Inviare `POST /funding` dal REST Client.
4. Ispezionare exchange e body prima/dopo la validazione.
5. Entrare nel processor Java mediante il debugger JVM, se possibile.
6. Seguire il percorso della route e controllare il messaggio Kafka prodotto.
7. Correlare la risposta, i log, gli errori e il trace della richiesta.

## 11. Tracing, monitoring e osservabilità

- [ ] Grafo runtime con stato delle route e evidenza dei nodi attraversati.
- [ ] Timeline per exchange con durata delle operazioni, errori e redelivery, se disponibili.
- [ ] Throughput, exchange completati/falliti, in-flight, latenza media e percentile quando forniti dalla sorgente.
- [ ] Filtri per route ID, exchange ID, trace ID, correlation ID, topic, errore e intervallo temporale.
- [ ] Integrazione con OpenTelemetry, Micrometer, Prometheus, Actuator e management Camel attraverso adapter.
- [ ] Backlog tracing con retention configurabile, campionamento e limiti di memoria.
- [ ] Correlazione cross-service REST/Kafka solo se gli identificativi vengono propagati e raccolti.
- [ ] Esportazione di report diagnostici redatti, con consenso dell'utente.

Il monitoring non deve richiedere il debugger attivo. Il trace non deve implicare automaticamente la persistenza del payload completo. In produzione, acquisizione di body/header disabilitata per default; preferire metriche e metadati.

## 12. Testing, mocking e simulazione

- [ ] Generazione di test JUnit compatibili con runtime e versione rilevati.
- [ ] Supporto a Camel Test, Camel Spring Boot Test, Camel Quarkus Test e annotazioni disponibili per la versione.
- [ ] Editor assistito per `MockEndpoint`, `AdviceWith`, `ProducerTemplate` e asserzioni.
- [ ] Mock di endpoint HTTP/SOAP, Kafka, database e servizi esterni attraverso strumenti di test appropriati.
- [ ] Sostituzione degli endpoint esclusivamente nelle configurazioni di test, senza modificare la logica di produzione.
- [ ] Test di choice, eccezioni, retry, DLQ, timeout, split/aggregate e idempotenza.
- [ ] Integrazione con Testcontainers e Dev Services quando il progetto li supporta.
- [ ] Esecuzione di singoli test, classe, modulo o suite; report JUnit e copertura Java/route dove disponibile.
- [ ] Evidenza dei nodi attraversati durante il test, distinguendo coverage Java da coverage Camel.
- [ ] Salvataggio di fixture JSON/XML e replay redatto di richieste reali verso ambienti di test autorizzati.

La simulazione grafica senza runtime può verificare solo aspetti modellati; non deve essere presentata come esecuzione reale delle route, dei bean o dei sistemi esterni.

## 13. Orchestrazioni enterprise e processi asincroni

Il Code IDE deve essere utile anche quando Camel svolge il ruolo di orchestratore tra microservizi, non soltanto per integrazioni point-to-point.

```mermaid
flowchart TD
    A[REST funding request] --> B[Validate]
    B --> C[Call funding service to persist]
    C --> D[Request external operation]
    D --> E[Persist correlation ID via service]
    E --> F[Publish or dispatch request]
    F --> G[Return acknowledgement]
    H[Kafka callback] --> I[Resolve correlation ID]
    I --> J[Resume business process]
    J --> K[Call final service]
    K --> L[Complete or compensate]
```

- [ ] Raggruppamento di route e subroute appartenenti allo stesso processo di business.
- [ ] Visualizzazione dei confini sincroni/asincroni e dei punti di ingresso/uscita.
- [ ] Identificazione di callback, correlation ID, timeout, retry, DLQ, idempotenza e compensazioni quando presenti nel codice/configurazione.
- [ ] Vista logica del processo end-to-end, con collegamenti alle route fisiche e ai servizi esterni.
- [ ] Visualizzazione dello stato del processo solo se esiste una fonte runtime/persistente integrabile.
- [ ] Ricerca di esecuzioni correlate attraverso più route e applicazioni.
- [ ] Distinzione tra errore tecnico, errore di business e compensazione quando modellati esplicitamente.

**Vincolo architetturale:** Apache Camel è un framework di integrazione. Non presumere che fornisca automaticamente la persistenza durevole di workflow, la ripresa dopo crash o il coordinamento transazionale distribuito. Una callback che arriva dopo 20 minuti richiede un meccanismo applicativo di persistenza e correlazione adeguato. adOmnia deve visualizzare e debuggare tale meccanismo quando presente, non sostituirlo con uno stato conservato solo nell'IDE.

## 14. Architettura tecnica proposta

Riutilizzare lo stack desktop Go + React di adOmnia e aggiungere un adapter Java/Camel isolato per le operazioni che richiedono librerie JVM.

```mermaid
flowchart TD
    UI[React Code IDE] --> API[Go application services]
    API --> DET[Framework detection and project index]
    API --> GRAPH[Route graph and source mapping]
    API --> LSP[LSP manager]
    API --> DAP[DAP manager]
    API --> PROC[Build and process manager]
    API --> RUN[Runtime adapters]
    GRAPH --> BRIDGE[Java Camel tooling bridge]
    BRIDGE --> AST[Java AST / XML / YAML parsers]
    BRIDGE --> CAT[Versioned Camel Catalog]
    LSP --> LS[Java / Camel language servers]
    DAP --> DBG[Java / Camel debug adapters]
    RUN --> SPR[Spring Boot adapter]
    RUN --> QUA[Quarkus adapter]
    RUN --> MAIN[Camel Main adapter]
```

### 14.1 Responsabilità

| Modulo logico | Responsabilità |
|---|---|
| FrameworkDetector | Rilevare runtime, versioni, moduli e capability |
| RouteIndexer | Indicizzare sorgenti e riferimenti |
| RouteModel | Modello normalizzato di route, nodi, rami e source span |
| SourceEditService | Generare modifiche circoscritte, validarle e applicarle |
| CatalogProvider | Risolvere e memorizzare cataloghi compatibili |
| RuntimeAdapter | Esporre solo le operazioni disponibili sulla sessione |
| DebugSessionManager | Coordinare sessioni Java e Camel, senza confondere i protocolli |
| TraceProvider | Raccogliere trace/metriche da sorgenti configurate |
| TestAdapter | Eseguire test e interpretare report |

Usare interfacce piccole, dependency injection, cancellazione tramite context Go, process lifecycle esplicito e modelli serializzabili. Separare analisi statica, manipolazione sorgente e osservazione runtime. I nomi sono proposte di responsabilità, non percorsi o classi già esistenti nel repository.

### 14.2 Tooling da riutilizzare e verificare

- Java Language Server (es. Eclipse JDT LS) per semantica Java.
- Camel Language Server per diagnostica e completamento Camel, verificandone la copertura DSL/versioni.
- Camel Debug Adapter e Java Debug Adapter per sessioni DAP.
- Camel Catalog per metadati di componenti, linguaggi, data format ed EIP.
- Camel CLI / JBang per funzioni di sviluppo e management compatibili.
- Kaoto e Camel Karavan come riferimenti per il visual editing; valutare riuso effettivo, API, licenze e compatibilità prima di integrare codice.
- JMX, Actuator, OpenTelemetry e altre interfacce supportate per runtime inspection.

Non incorporare automaticamente intere estensioni VS Code: integrare i server/protocolli o le librerie realmente riutilizzabili. Verificare licenze, distribuzione, dipendenze, sicurezza e manutenzione.

## 15. Sicurezza e requisiti non funzionali

- [ ] Local-first: analisi del codice e cataloghi in locale, nessun invio implicito di sorgenti o payload a servizi cloud.
- [ ] Nessuna esecuzione automatica del build in workspace non attendibili. Build Maven/Gradle e plugin possono eseguire codice arbitrario.
- [ ] Redazione di password, token, cookie, chiavi, Authorization header e proprietà sensibili prima della persistenza o esportazione.
- [ ] Connessioni remote esplicite, autenticazione, TLS quando disponibile, accesso read-only per default e nessuna esposizione pubblica automatica di porte debug/JMX.
- [ ] Limiti di payload, buffer, processi e retention; gestione dei flussi ad alto volume senza bloccare la UI.
- [ ] Indicizzazione incrementale, cache per versione, caricamento on demand del tooling Java/Camel.
- [ ] Nessun processo Camel in background quando il workspace non usa Camel, salvo esplicita richiesta.
- [ ] Supporto Windows, Linux e macOS; gestione corretta dei path, processi figli, cancellazione e cleanup.
- [ ] Nessuna regressione funzionale sul Code IDE Java standard, Go e altri linguaggi.
- [ ] Benchmark separati per startup, tempo di indicizzazione, latenza del diagramma, CPU/RAM idle e overhead del tracing. Definire soglie dopo la baseline, non dichiarare performance non misurate.
- [ ] Test unitari, fixture golden per parser e source edits, integration test runtime, E2E e test di regressione.

## 16. Roadmap di implementazione

### P0 | Foundation e supporto read-only

- [ ] Analizzare Code IDE, Java tooling, Project Explorer, Diagram Studio, API Client e debugger esistenti; identificare punti di estensione reali.
- [ ] Framework detection e capability matrix.
- [ ] Camel Catalog versionato e integrazione language server.
- [ ] Route indexer Java/YAML/XML e modello intermedio.
- [ ] Camel Explorer, navigazione, route topology e split view read-only.
- [ ] Fixture di riferimento per Spring Boot e Quarkus, inclusi progetti multimodulo e route dinamiche.

### P1 | Esecuzione, debugging e test

- [ ] Run/build/dev mode per Spring Boot e Quarkus.
- [ ] Java debug + Camel route debugger e Exchange Inspector.
- [ ] Collegamento con REST/SOAP Client e Kafka tooling.
- [ ] Test runner, mock endpoint e report.
- [ ] Runtime route inspection e tracing locale.

### P2 | Visual editing e strumenti enterprise

- [ ] Modifiche lossless per subset supportati di Java DSL, YAML e XML.
- [ ] Component palette, endpoint builder e configurazioni.
- [ ] Data mapping, REST DSL e wizard di creazione.
- [ ] Dashboard di runtime, tracing avanzato e grafo interservizio.
- [ ] Visualizzazione orchestrazioni asincrone, correlazione e compensazioni.

### P3 | Estensioni avanzate

- [ ] Attach remoto controllato, osservabilità distribuita, integrazione CI e documentazione automatica.
- [ ] Supporto esteso Camel Main/JBang, legacy e native secondo compatibilità verificata.
- [ ] Integrazione con agenti AI di adOmnia: spiegazione route, ricerca problemi, proposta test e diff, sempre con approvazione prima delle modifiche.

## 17. Criteri di accettazione (Definition of Done)

| ID | Scenario | Risultato atteso |
|---|---|---|
| AC-01 | Aprire un progetto Spring Boot Camel esistente | Framework, versione e route rilevati senza avvio automatico |
| AC-02 | Aprire un progetto Quarkus Camel esistente | Explorer e capability coerenti con il runtime |
| AC-03 | Aprire progetto Java non Camel | Nessun pannello o processo Camel attivato automaticamente |
| AC-04 | Selezionare un nodo nel diagramma | Navigazione al sorgente corretto e selezione sincronizzata |
| AC-05 | Analizzare choice, split, aggregate, onException e subroute | Grafo coerente con sorgente e limiti segnalati |
| AC-06 | Analizzare un endpoint dinamico | Riferimento marcato come dinamico, nessuna destinazione inventata |
| AC-07 | Modificare un parametro visualmente | Diff minimo, compilazione/validazione e undo; commenti preservati |
| AC-08 | Modificare una regione Java non supportata | Operazione bloccata senza perdita di codice |
| AC-09 | Avviare Spring Boot e Quarkus | Run configuration, log e arresto funzionanti per fixture supportate |
| AC-10 | Inviare richiesta dal REST Client con breakpoint | Nodo sospeso e exchange ispezionabile in una sessione compatibile |
| AC-11 | Seguire una route con errore e retry | Errori e passaggi visibili se esposti dal runtime |
| AC-12 | Testare route con endpoint mock | Test eseguibile senza chiamate reali ai sistemi sostituiti |
| AC-13 | Aprire due moduli con route ID omonimi | Identità dei nodi separate per modulo/contesto |
| AC-14 | Disconnettere debugger o chiudere progetto | Cleanup delle sessioni e processi gestiti |
| AC-15 | Ispezionare un payload con segreti | Dati sensibili redatti nelle viste/esportazioni secondo policy |
| AC-16 | Seguire callback asincrona via Kafka | Correlazione solo se identificativi e sorgente di stato sono disponibili |

## 18. Riferimenti ufficiali

Consultati per definire le integrazioni disponibili; verificare la documentazione della versione effettivamente usata dal progetto.

- [Apache Camel Tooling](https://camel.apache.org/tooling/)
- [Camel Catalog](https://camel.apache.org/manual/camel-catalog.html)
- [Camel CLI Debugging](https://camel.apache.org/manual/camel-jbang-debugging.html)
- [Camel Backlog Debugger](https://camel.apache.org/manual/backlog-debugger.html)
- [Camel CLI Running](https://camel.apache.org/manual/camel-jbang-running.html)
- [Camel 4.15: supporto al debug Quarkus tramite CLI](https://camel.apache.org/blog/2025/10/camel415-whatsnew/)
- [Documentazione Apache Camel](https://camel.apache.org/docs/)
- [Getting Started](https://camel.apache.org/manual/getting-started.html)

## 19. Direttiva finale per l'implementazione

**Estendere il Code IDE Java di adOmnia con supporto nativo e framework-aware ad Apache Camel, per progetti Spring Boot e Quarkus.** Implementare la rilevazione automatica del framework e attivare le capability Camel nel workspace esistente. Riutilizzare i moduli e i servizi già disponibili in adOmnia prima di crearne di nuovi. Non realizzare un'applicazione separata e non imporre un nuovo formato di progetto. Il sorgente Java/YAML/XML deve rimanere la fonte di verità.

Prima di implementare, ispezionare il repository e produrre una mappa dei componenti esistenti, delle integrazioni mancanti e delle decisioni architetturali da validare. Consegnare incrementi testabili a partire da P0. Non dichiarare una funzionalità completata prima che siano soddisfatti i relativi criteri di accettazione.

**Nota:** questo documento definisce i requisiti e l'architettura proposta. Non deriva da un'ispezione del repository corrente di adOmnia e non certifica quali funzionalità siano già implementate. La roadmap, i nomi dei servizi e la priorità Camel 4.x sono decisioni progettuali proposte, da verificare sul codice reale.
