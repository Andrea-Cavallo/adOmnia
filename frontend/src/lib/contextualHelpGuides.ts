import type { RailItem } from '@/lib/navigation'
import type { ToolTabId } from '@/lib/types'

export const HELP_SECTION_IDS = [
  'hub',
  'code-studio',
  'performance-lab',
  'diagram-studio',
  'api-workspace',
  'database-studio',
  'broker-studio',
  'docker-lab',
] as const

export type HelpSectionId = (typeof HELP_SECTION_IDS)[number]

export interface HelpStep {
  title: string
  detail: string
}

export interface HelpShortcut {
  keys: string
  label: string
}

export interface SectionHelpGuide {
  id: HelpSectionId
  title: string
  tagline: string
  purpose: string
  steps: HelpStep[]
  shortcuts: HelpShortcut[]
  tips: string[]
}

export function resolveHelpSectionId(activeRail: RailItem, activeTabTool?: ToolTabId): HelpSectionId {
  if (activeRail === 'collections' && activeTabTool === 'performance') {
    return 'performance-lab'
  }
  switch (activeRail) {
    case 'welcome':
      return 'hub'
    case 'codestudio':
      return 'code-studio'
    case 'diagrams':
    case 'mdreader':
    case 'pdfeditor':
    case 'latex':
      return 'diagram-studio'
    case 'collections':
    case 'history':
    case 'scenarios':
    case 'websocket':
    case 'grpc':
    case 'sse':
    case 'mock':
    case 'proxy':
    case 'flows':
    case 'soap':
    case 'apidocs':
      return 'api-workspace'
    case 'database':
    case 'storage':
    case 'vault':
      return 'database-studio'
    case 'broker':
      return 'broker-studio'
    case 'dockerlab':
    case 'kube':
      return 'docker-lab'
    default:
      return 'hub'
  }
}

const GUIDES_EN: Record<HelpSectionId, SectionHelpGuide> = {
  hub: {
    id: 'hub',
    title: 'Hub',
    tagline: 'Mission control for projects, workspaces, and studios',
    purpose:
      'Start from your recent folders, jump straight into any studio, and keep an eye on running local services and resource telemetry.',
    steps: [
      {
        title: 'Pick a starting point',
        detail: 'Open a recent Code Studio workspace, jump into an API collection, or launch a Database/Broker/Docker studio.',
      },
      {
        title: 'Navigate from the left rail',
        detail: 'Click the adOmnia logo to expand the full navigation tree, or click any rail icon directly.',
      },
      {
        title: 'Search everything from one palette',
        detail: 'Press Ctrl/Cmd+K to jump to tools, requests, environments, routes, tables, topics, or code symbols.',
      },
      {
        title: 'Monitor background services',
        detail: 'Watch the status bar at the bottom for running mocks, proxies, active theme/accent presets, and resource usage.',
      },
    ],
    shortcuts: [
      { keys: 'Ctrl/Cmd + K', label: 'Open Command Palette' },
      { keys: 'Ctrl/Cmd + 1..7', label: 'Quick-jump to primary studios' },
      { keys: 'Alt + ←', label: 'Navigate back to previous panel' },
      { keys: 'Ctrl/Cmd + ,', label: 'Open Settings' },
      { keys: 'Shift + ?', label: 'Open contextual How-To guide' },
    ],
    tips: [
      'Click the adOmnia brand icon in the top-left rail to expand or collapse the full studio tree at any time.',
      'Use Dark, White, Anthracite, or Custom accent presets in the bottom-right status bar to tune contrast.',
      'You can detach most panels into their own OS window using the window icon in the panel header.',
    ],
  },
  'code-studio': {
    id: 'code-studio',
    title: 'Code Studio',
    tagline: 'Local-first IDE with live Run, Debug, Test, LSP, and Split View',
    purpose:
      'Edit, navigate, run, debug, and test Go, Java, Python, Rust, and TypeScript projects while staying linked to live API requests, logs, and diagrams.',
    steps: [
      {
        title: 'Open a project folder or workspace',
        detail: 'Select a repository root; adOmnia detects modules, language servers (LSP), run targets, and tests automatically.',
      },
      {
        title: 'Navigate with LSP & Docs',
        detail: 'Use go-to-definition, hover docs, symbol outline, and the Docs button above the editor to inspect types and annotations.',
      },
      {
        title: 'Run, Debug, or Test locally',
        detail: 'Start services from the Run/Debug toolbar to inspect live logs, breakpoints, and discovered HTTP routes.',
      },
      {
        title: 'Try a function with Fake Run',
        detail: 'Press Fake Run on the explanation card, give inputs in words or by hand, then Prepare and Run: nothing is executed. Verify for real runs your code, after you confirm, and compares.',
      },
      {
        title: 'Use Split View with API or Diagram Studio',
        detail: 'Open API Workspace or Diagram Studio beside your editor to send requests and step through code side by side.',
      },
      {
        title: 'Commit and review changes',
        detail: 'Open the Git tool window to inspect diffs, stage hunks, switch branches, and commit without leaving the IDE.',
      },
    ],
    shortcuts: [
      { keys: 'F1', label: 'Editor Command Palette (Monaco & AI actions)' },
      { keys: 'Ctrl/Cmd + Shift + E', label: 'Recent Locations' },
      { keys: 'Shift + F11', label: 'Bookmarks' },
      { keys: 'Ctrl/Cmd + Shift + K', label: 'Open Git Commit dialog' },
      { keys: 'Alt + Shift + Z', label: 'Toggle Zen Mode' },
    ],
    tips: [
      'When a local Go service is running with /debug/pprof enabled, Performance Lab can capture a 5 s CPU profile and jump straight back to the hottest source lines here.',
      'Use Split Debug View to keep your handler code on the left and API Workspace on the right without losing tab state.',
      'Shift+click line numbers in Agent Review to select a multi-line range, then press Ctrl+Enter to add a comment.',
    ],
  },
  'performance-lab': {
    id: 'performance-lab',
    title: 'Performance Lab',
    tagline: 'Local Go load-testing engine with presets, SLO gates, baselines, pprof & MCP',
    purpose:
      'Measure how an HTTP API behaves under realistic load using adOmnia’s local Go engine—with accurate warm-up exclusion, SLO pass/fail gates, baseline diffs, CPU profiling, and CI/MCP parity.',
    steps: [
      {
        title: 'Open from API Workspace',
        detail: 'Click Load test (or right-click a request → Load test) in API Workspace. The lab opens on a safe copy so saved collections are never mutated.',
      },
      {
        title: 'Choose a preset or Custom load mode',
        detail: 'Start with Smoke (1 VU, 10 req) to verify correctness, then step up to Average load, Stress, Spike, Soak, or Breakpoint—or pick Custom (Virtual users, Arrival rate, Parallel burst, or Paced requests).',
      },
      {
        title: 'Separate warm-up from measured traffic',
        detail: 'Preset ramp/cool-down stages and Custom Warmup requests/ramps are sent live to warm caches/JIT but excluded from measured counts, percentiles, throughput, and SLO gates.',
      },
      {
        title: 'Configure SLO thresholds & live abort',
        detail: 'Enable Evaluate SLO thresholds to set p95 ≤ ms, Errors ≤ %, and Min req/s. Optionally enable Stop as soon as p95 or errors break (last 10 s) to abort automatically.',
      },
      {
        title: 'Attach Pre-request setUp script & Go pprof',
        detail: 'Enable Pre-request setUp in the Scripts tab to run once before traffic (e.g. fetch an auth token). For a matching local Go live session exposing /debug/pprof, toggle Profile CPU (5 s) before Start.',
      },
      {
        title: 'Inspect percentiles, errors & generator health',
        detail: 'Review Measured count, p50/p95/p99, throughput, error groups, and histogram. Check for generator saturation or dropped iterations before trusting a regression.',
      },
      {
        title: 'Save baselines, compare runs & run via CLI / MCP',
        detail: 'Click Use as baseline on a trusted run, then Compare current after changes. Export JSON/HTML/MD/JUnit/CSV, save .loadtest.json for "adomnia stress" in CI, or follow agent runs live via MCP stress_run.',
      },
    ],
    shortcuts: [
      { keys: 'Ctrl/Cmd + K', label: 'Open Command Palette' },
      { keys: 'Ctrl/Cmd + W', label: 'Close active Performance Lab tab' },
      { keys: 'Ctrl/Cmd + Shift + [ / ]', label: 'Switch between request and Lab tabs' },
      { keys: 'Shift + ?', label: 'Open contextual How-To guide' },
    ],
    tips: [
      'Always run Smoke first: if 1 VU fails or returns 4xx/5xx, fix the request or environment variables before running Stress or Spike.',
      'Post-response and Tests scripts are preview-only during load tests; keep assertions on single Send or Flow Builder → Stress.',
      'Compare two runs only when their scenario hash matches and the generator manifest reports no saturation.',
    ],
  },
  'diagram-studio': {
    id: 'diagram-studio',
    title: 'Diagram Studio',
    tagline: 'Infinite canvas for architectures, flows, C4, and UML diagrams',
    purpose:
      'Design system architectures, sequence/flow diagrams, and code-linked graphs on an infinite canvas with auto-layout and clean exports.',
    steps: [
      {
        title: 'Create or open a diagram',
        detail: 'Start from a blank canvas, a template, or a diagram imported from your workspace or code graph.',
      },
      {
        title: 'Drop shapes and connect nodes',
        detail: 'Drag shapes from the library onto the canvas, double-click to edit labels, and drag handles to draw connectors.',
      },
      {
        title: 'Organize with grouping, layering & auto-layout',
        detail: 'Group related services, lock background containers, adjust z-order, or run automatic layout to tidy complex graphs.',
      },
      {
        title: 'Export or pair with Code Studio',
        detail: 'Export to PNG, SVG, Mermaid, or JSON, or open Diagram Studio in Split View next to Code Studio.',
      },
    ],
    shortcuts: [
      { keys: 'Ctrl/Cmd + D', label: 'Duplicate selected shapes' },
      { keys: 'Ctrl/Cmd + G / Shift + G', label: 'Group / Ungroup selection' },
      { keys: 'Ctrl/Cmd + L', label: 'Lock / Unlock selection' },
      { keys: 'Ctrl/Cmd + ] / [', label: 'Bring forward / Send backward' },
      { keys: 'Del', label: 'Delete selection' },
    ],
    tips: [
      'Lock container frames (Ctrl/Cmd+L) so you can marquee-select inner nodes without moving the boundary.',
      'Use Ctrl/Cmd+Shift+] and Ctrl/Cmd+Shift+[ to send elements straight to the front or back.',
      'Combine with Code Studio Split View to keep architecture diagrams aligned with real modules as you refactor.',
    ],
  },
  'api-workspace': {
    id: 'api-workspace',
    title: 'API Workspace',
    tagline: 'Collections, HTTP/GraphQL/WebSocket/gRPC requests, environments & assertions',
    purpose:
      'Compose, organize, send, and validate HTTP, GraphQL, WebSocket, and gRPC requests with shared environments, scripts, and instant handoff to Performance Lab.',
    steps: [
      {
        title: 'Organize collections and environments',
        detail: 'Create or import a collection in the left sidebar and select an active environment for {{variable}} substitution.',
      },
      {
        title: 'Compose your request',
        detail: 'Set method, URL, params, headers, auth, body, and optional pre-request or post-response test scripts.',
      },
      {
        title: 'Send and inspect the response',
        detail: 'Review formatted body, headers, status, timing, contract checks, and assertion results in the response pane.',
      },
      {
        title: 'Escalate to Load test or Split Debug',
        detail: 'Click Load test to open Performance Lab on a copy of the request, or open Split View to debug the handler in Code Studio.',
      },
    ],
    shortcuts: [
      { keys: 'Ctrl/Cmd + N', label: 'New request tab' },
      { keys: 'Ctrl/Cmd + S', label: 'Save active tab' },
      { keys: 'Ctrl/Cmd + L', label: 'Focus URL bar' },
      { keys: 'Ctrl/Cmd + B', label: 'Toggle collections sidebar' },
      { keys: 'Ctrl/Cmd + D', label: 'Duplicate active tab' },
      { keys: 'Ctrl/Cmd + Shift + Enter', label: 'Parallel fan-out send' },
    ],
    tips: [
      'Use Ctrl/Cmd+F while in API Workspace to search the collection tree immediately.',
      'Press Ctrl/Cmd+Shift+[ or ] (or mouse Back/Forward buttons) to cycle quickly through open request tabs.',
      'Right-click a folder or collection and choose Prepare load tests to generate .loadtest.json files for CI.',
    ],
  },
  'database-studio': {
    id: 'database-studio',
    title: 'Database Studio',
    tagline: 'Multi-engine SQL & MongoDB browser with Safe Mode and AI Query Assistant',
    purpose:
      'Connect to local or remote PostgreSQL, MySQL, SQLite, and MongoDB instances to inspect schemas, run queries, and edit documents safely.',
    steps: [
      {
        title: 'Create or import a connection profile',
        detail: 'Add host, port, credentials, and environment tag (Local, Staging, Production)—or hand off a running database directly from Docker Lab.',
      },
      {
        title: 'Browse schemas, tables & collections',
        detail: 'Use the left tree or Open Anything (Ctrl/Cmd+Shift+P) to jump directly to any connection, table, view, or collection.',
      },
      {
        title: 'Write and execute queries',
        detail: 'Open a new query tab (Ctrl/Cmd+Alt+T), write SQL or MongoDB queries, or ask the AI Query Assistant for help.',
      },
      {
        title: 'Protect production with Safe Mode',
        detail: 'Safe Mode is enabled automatically for Production connections and asks for confirmation before executing write statements.',
      },
    ],
    shortcuts: [
      { keys: 'Ctrl/Cmd + Shift + P', label: 'Open Anything (connections & objects)' },
      { keys: 'Ctrl/Cmd + Alt + T', label: 'New query tab' },
      { keys: 'Ctrl/Cmd + Shift + R', label: 'Refresh schema' },
      { keys: 'Alt + ] / Alt + [', label: 'Next / Previous query tab' },
      { keys: 'Ctrl + Enter', label: 'Save MongoDB document / run edit' },
    ],
    tips: [
      'Click the keyboard icon inside the Database Open Anything palette to customize Database Studio keybindings.',
      'Tag connections as Production so Safe Mode guards against accidental UPDATE/DELETE queries.',
      'Need a throwaway Postgres, MySQL, or MongoDB? Spin one up in Docker Lab and hand off the connection in one click.',
    ],
  },
  'broker-studio': {
    id: 'broker-studio',
    title: 'Broker Studio',
    tagline: 'Unified client for Kafka, RabbitMQ, MQTT, Redis Pub/Sub, and NATS',
    purpose:
      'Connect to local or remote message brokers, browse topics/queues, publish test payloads with headers, and inspect live message streams.',
    steps: [
      {
        title: 'Select a protocol and connection profile',
        detail: 'Choose Kafka, RabbitMQ, MQTT, Redis, or NATS, configure the broker address/credentials, and save the profile for reuse.',
      },
      {
        title: 'Inspect topics, queues, or channels',
        detail: 'Connect to browse available topics or enter a target routing key / subject directly.',
      },
      {
        title: 'Publish messages and save presets',
        detail: 'Compose payload JSON/text and key-value headers, save reusable presets, and send with Ctrl+Enter from the payload editor.',
      },
      {
        title: 'Consume and filter live traffic',
        detail: 'Start a consumer to watch incoming events in real time, inspect metadata/headers, and verify event-driven flows.',
      },
    ],
    shortcuts: [
      { keys: 'Ctrl + Enter', label: 'Publish message from payload editor' },
      { keys: 'Enter', label: 'Confirm saving a connection profile' },
      { keys: 'Ctrl/Cmd + K', label: 'Jump to topics/entities via Command Palette' },
      { keys: 'Alt + ←', label: 'Return to previous panel' },
    ],
    tips: [
      'Start a local Kafka (KRaft) or RabbitMQ instance from Docker Lab and hand off the connection straight into Broker Studio.',
      'Save message presets per protocol so you can replay common domain events without retyping payloads and headers.',
      'Keep Broker Studio open as the third pane in Split View while triggering an HTTP endpoint in API Workspace.',
    ],
  },
  'docker-lab': {
    id: 'docker-lab',
    title: 'Docker Lab',
    tagline: 'One-click local stacks for databases, brokers, mocks & observability',
    purpose:
      'Generate, launch, inspect, and tear down ready-to-use Docker Compose stacks (PostgreSQL, MySQL, MongoDB, Redis, Kafka, RabbitMQ, OTel, Jaeger, Prometheus, Grafana, Mock Server) locally.',
    steps: [
      {
        title: 'Pick one or more service presets',
        detail: 'Select database, messaging, mock API, or observability presets (e.g. PostgreSQL, Kafka + UI, Redis, Jaeger).',
      },
      {
        title: 'Review generated Compose & .env files',
        detail: 'Inspect the Compose, .env, and README tabs to verify ports, credentials, and persistent volumes before starting.',
      },
      {
        title: 'Start, restart, or stop the stack',
        detail: 'Use Up, Restart, and Down controls to manage the local containers directly from adOmnia.',
      },
      {
        title: 'Monitor status, tail logs & hand off',
        detail: 'Check running health in Status, inspect container stdout in Logs, and hand off DB or Broker connections directly to Database Studio or Broker Studio.',
      },
    ],
    shortcuts: [
      { keys: 'Ctrl/Cmd + K', label: 'Open Command Palette' },
      { keys: 'Alt + ←', label: 'Return to previous panel' },
      { keys: 'Shift + ?', label: 'Open contextual How-To guide' },
    ],
    tips: [
      'Combine presets (such as REST Mock + Postgres or Kafka + UI) to spin up a full integration environment in seconds.',
      'Check the .env tab for generated credentials and ports before wiring your local service in Code Studio.',
      'Use the built-in handoff buttons to open a running container straight inside Database Studio or Broker Studio.',
    ],
  },
}

const GUIDES_IT: Record<HelpSectionId, SectionHelpGuide> = {
  hub: {
    id: 'hub',
    title: 'Hub',
    tagline: 'Centro di controllo per progetti, workspace e studi',
    purpose:
      'Riparti dai progetti recenti, apri subito qualsiasi studio e tieni sotto controllo servizi locali attivi e telemetria delle risorse.',
    steps: [
      {
        title: 'Scegli da dove iniziare',
        detail: 'Apri una cartella recente in Code Studio, entra in una collezione API oppure lancia Database, Broker o Docker Lab.',
      },
      {
        title: 'Naviga dalla rail laterale',
        detail: 'Clicca sul logo adOmnia per espandere l’albero completo di navigazione oppure seleziona direttamente un’icona nella rail.',
      },
      {
        title: 'Cerca tutto da un’unica palette',
        detail: 'Premi Ctrl/Cmd+K per saltare a strumenti, richieste, ambienti, route, tabelle, topic o simboli del codice.',
      },
      {
        title: 'Monitora i servizi in background',
        detail: 'Controlla nella status bar in basso mock/proxy attivi, preset tema/accento e utilizzo risorse.',
      },
    ],
    shortcuts: [
      { keys: 'Ctrl/Cmd + K', label: 'Apri Command Palette' },
      { keys: 'Ctrl/Cmd + 1..7', label: 'Salto rapido agli studi principali' },
      { keys: 'Alt + ←', label: 'Torna al pannello precedente' },
      { keys: 'Ctrl/Cmd + ,', label: 'Apri Impostazioni' },
      { keys: 'Shift + ?', label: 'Apri guida How-To contestuale' },
    ],
    tips: [
      'Clicca il logo adOmnia in alto a sinistra per espandere o richiudere la barra di navigazione in qualsiasi schermata.',
      'Usa i pulsanti Dark, White, Anthracite o Custom nella status bar in basso a destra per regolare tema e accento.',
      'Puoi staccare la maggior parte dei pannelli in una finestra separata con l’icona finestra nell’intestazione.',
    ],
  },
  'code-studio': {
    id: 'code-studio',
    title: 'Code Studio',
    tagline: 'IDE local-first con Run, Debug, Test, LSP e Split View',
    purpose:
      'Modifica, naviga, esegui, fai debug e testa progetti Go, Java, Python, Rust e TypeScript restando collegato a richieste API, log e diagrammi.',
    steps: [
      {
        title: 'Apri una cartella progetto o workspace',
        detail: 'Seleziona la root del repository: adOmnia rileva automaticamente moduli, language server (LSP), target di esecuzione e test.',
      },
      {
        title: 'Naviga con LSP e Docs',
        detail: 'Usa go-to-definition, hover, outline dei simboli e il pulsante Docs sopra l’editor per ispezionare tipi e documentazione.',
      },
      {
        title: 'Avvia Run, Debug o Test in locale',
        detail: 'Lancia i servizi dalla toolbar per vedere log colorati, breakpoint e route HTTP scoperte in tempo reale.',
      },
      {
        title: 'Prova una funzione con Fake Run',
        detail: 'Premi Fake Run nella scheda di spiegazione, descrivi o scrivi gli input, poi Prepare e Run: nulla viene eseguito. Verify for real esegue davvero il tuo codice, dopo la tua conferma, e confronta.',
      },
      {
        title: 'Affianca API Workspace o Diagram Studio',
        detail: 'Attiva la Split View per inviare richieste o consultare l’architettura accanto al codice senza perdere lo stato dei tab.',
      },
      {
        title: 'Gestisci Git e commit',
        detail: 'Apri la tool window Git per rivedere i diff, preparare i file, cambiare branch e fare commit.',
      },
    ],
    shortcuts: [
      { keys: 'F1', label: 'Palette comandi editor (Monaco e azioni AI)' },
      { keys: 'Ctrl/Cmd + Shift + E', label: 'Posizioni recenti' },
      { keys: 'Shift + F11', label: 'Segnalibri (Bookmarks)' },
      { keys: 'Ctrl/Cmd + Shift + K', label: 'Apri finestra Git Commit' },
      { keys: 'Alt + Shift + Z', label: 'Attiva / esci da Zen Mode' },
    ],
    tips: [
      'Con un servizio Go locale attivo che espone /debug/pprof, Performance Lab può catturare un profilo CPU di 5 s e aprire qui le righe più calde.',
      'Usa la Split Debug View per tenere l’handler a sinistra e API Workspace a destra durante il debug.',
      'In Agent Review usa Shift+click sui numeri di riga per selezionare un intervallo e Ctrl+Enter per aggiungere il commento.',
    ],
  },
  'performance-lab': {
    id: 'performance-lab',
    title: 'Performance Lab',
    tagline: 'Motore di load testing Go locale con preset, SLO, baseline, pprof e MCP',
    purpose:
      'Misura come risponde un’API HTTP sotto carico con il motore Go locale di adOmnia: esclusione warm-up, soglie SLO, confronti con baseline, CPU pprof e parità CLI/MCP.',
    steps: [
      {
        title: 'Apri il Lab da API Workspace',
        detail: 'Clicca Load test (o tasto destro sulla richiesta → Load test) in API Workspace. Il Lab lavora su una copia senza modificare la collezione salvata.',
      },
      {
        title: 'Scegli un preset o la modalità Custom',
        detail: 'Parti sempre da Smoke (1 VU, 10 req) per verificare la correttezza, poi passa ad Average load, Stress, Spike, Soak o Breakpoint — oppure Custom (Virtual users, Arrival rate, Parallel burst, Paced requests).',
      },
      {
        title: 'Distingui warm-up e richieste misurate',
        detail: 'Le fasi di ramp/cool-down dei preset e il Warmup Custom riscaldano cache e JIT ma sono esclusi da conteggi misurati, percentili, throughput e gate SLO.',
      },
      {
        title: 'Imposta le soglie SLO e l’abort live',
        detail: 'Attiva Evaluate SLO thresholds per p95 ≤ ms, Errors ≤ % e Min req/s. Puoi abilitare l’interruzione automatica sugli ultimi 10 s se p95 o errori sforano.',
      },
      {
        title: 'Usa Pre-request setUp script e Go pprof',
        detail: 'Nella tab Scripts puoi attivare il Pre-request setUp (eseguito una volta prima del traffico, es. per un token). Se un servizio Go locale espone /debug/pprof, attiva Profile CPU (5 s) prima di Start.',
      },
      {
        title: 'Leggi percentili, errori e salute del generatore',
        detail: 'Analizza Measured, p50/p95/p99, throughput, gruppi di errore e istogramma. Controlla eventuali avvisi di saturazione del generatore o richieste droppate.',
      },
      {
        title: 'Salva baseline, confronta e usa CLI / MCP',
        detail: 'Clicca Use as baseline su una run affidabile e poi Compare current. Esporta JSON/HTML/MD/JUnit/CSV, salva .loadtest.json per "adomnia stress" in CI, o segui live le run MCP stress_run.',
      },
    ],
    shortcuts: [
      { keys: 'Ctrl/Cmd + K', label: 'Apri Command Palette' },
      { keys: 'Ctrl/Cmd + W', label: 'Chiudi la tab Performance Lab attiva' },
      { keys: 'Ctrl/Cmd + Shift + [ / ]', label: 'Scorri tra tab richiesta e tab Lab' },
      { keys: 'Shift + ?', label: 'Apri guida How-To contestuale' },
    ],
    tips: [
      'Esegui sempre Smoke prima di alzare il carico: se 1 VU fallisce, sistema URL, auth o variabili prima di Stress o Spike.',
      'Gli script Post-response e Tests sono solo in anteprima nel Lab; usa Send singolo o Flow Builder → Stress per le asserzioni.',
      'Confronta due run solo quando hanno lo stesso scenario hash e il manifest non segnala saturazione del generatore.',
    ],
  },
  'diagram-studio': {
    id: 'diagram-studio',
    title: 'Diagram Studio',
    tagline: 'Canvas infinito per architetture, flussi, C4 e UML',
    purpose:
      'Disegna architetture software, diagrammi di flusso e grafi collegati al codice su una lavagna infinita con auto-layout ed export immediati.',
    steps: [
      {
        title: 'Crea o apri un diagramma',
        detail: 'Parti da un canvas vuoto, da un template oppure importa un grafo dal workspace.',
      },
      {
        title: 'Posiziona forme e connettori',
        detail: 'Trascina gli elementi dalla libreria, fai doppio click per modificare le etichette e collega i nodi dagli anchor point.',
      },
      {
        title: 'Ordina con gruppi, livelli e auto-layout',
        detail: 'Raggruppa servizi correlati, blocca i contenitori di sfondo, regola lo z-order o applica il layout automatico.',
      },
      {
        title: 'Esporta o affianca a Code Studio',
        detail: 'Esporta in PNG, SVG, Mermaid o JSON, oppure apri Diagram Studio in Split View accanto al codice.',
      },
    ],
    shortcuts: [
      { keys: 'Ctrl/Cmd + D', label: 'Duplica gli elementi selezionati' },
      { keys: 'Ctrl/Cmd + G / Shift + G', label: 'Raggruppa / Separa selezione' },
      { keys: 'Ctrl/Cmd + L', label: 'Blocca / Sblocca selezione' },
      { keys: 'Ctrl/Cmd + ] / [', label: 'Porta avanti / Manda indietro' },
      { keys: 'Del', label: 'Elimina selezione' },
    ],
    tips: [
      'Blocca i contenitori di sfondo (Ctrl/Cmd+L) per selezionare i nodi interni senza spostare il riquadro.',
      'Usa Ctrl/Cmd+Shift+] e Ctrl/Cmd+Shift+[ per portare subito un elemento in primo piano o sullo sfondo.',
      'Affianca Diagram Studio a Code Studio in Split View per mantenere l’architettura sincronizzata durante il refactoring.',
    ],
  },
  'api-workspace': {
    id: 'api-workspace',
    title: 'API Workspace',
    tagline: 'Collezioni, richieste HTTP/GraphQL/WebSocket/gRPC, ambienti e asserzioni',
    purpose:
      'Componi, organizza, invia e valida richieste HTTP, GraphQL, WebSocket e gRPC con ambienti condivisi, script e passaggio immediato a Performance Lab.',
    steps: [
      {
        title: 'Organizza collezioni e ambienti',
        detail: 'Crea o importa una collezione nella sidebar sinistra e seleziona l’ambiente attivo per le variabili {{variable}}.',
      },
      {
        title: 'Componi la richiesta',
        detail: 'Imposta metodo, URL, parametri, header, autenticazione, body ed eventuali script pre-request o test.',
      },
      {
        title: 'Invia e ispeziona la risposta',
        detail: 'Controlla body formattato, header, status, tempi, contratto e asserzioni nel pannello risposta.',
      },
      {
        title: 'Passa a Load test o Split Debug',
        detail: 'Usa Load test per aprire Performance Lab su una copia della richiesta, oppure attiva Split View per fare debug dell’handler in Code Studio.',
      },
    ],
    shortcuts: [
      { keys: 'Ctrl/Cmd + N', label: 'Nuova tab richiesta' },
      { keys: 'Ctrl/Cmd + S', label: 'Salva tab attiva' },
      { keys: 'Ctrl/Cmd + L', label: 'Focus sulla barra URL' },
      { keys: 'Ctrl/Cmd + B', label: 'Mostra / nascondi sidebar collezioni' },
      { keys: 'Ctrl/Cmd + D', label: 'Duplica tab attiva' },
      { keys: 'Ctrl/Cmd + Shift + Enter', label: 'Invio parallelo (fan-out)' },
    ],
    tips: [
      'Premi Ctrl/Cmd+F dentro API Workspace per cercare subito nell’albero delle collezioni.',
      'Usa Ctrl/Cmd+Shift+[ o ] (o i tasti laterali del mouse) per spostarti rapidamente tra le tab aperte.',
      'Fai tasto destro su una cartella o collezione → Prepare load tests per generare file .loadtest.json pronti per la CI.',
    ],
  },
  'database-studio': {
    id: 'database-studio',
    title: 'Database Studio',
    tagline: 'Client multi-engine SQL e MongoDB con Safe Mode e AI Query Assistant',
    purpose:
      'Connettiti a PostgreSQL, MySQL, SQLite e MongoDB locali o remoti per esplorare schemi, eseguire query e modificare documenti in sicurezza.',
    steps: [
      {
        title: 'Crea o importa una connessione',
        detail: 'Configura host, porta, credenziali e ambiente (Local, Staging, Production) — oppure ricevi la connessione con un click da Docker Lab.',
      },
      {
        title: 'Esplora schemi, tabelle e collezioni',
        detail: 'Usa l’albero a sinistra o Open Anything (Ctrl/Cmd+Shift+P) per aprire subito connessioni, tabelle, viste o collezioni.',
      },
      {
        title: 'Scrivi ed esegui query',
        detail: 'Apri una nuova tab query (Ctrl/Cmd+Alt+T), esegui SQL o query MongoDB, oppure chiedi supporto all’AI Query Assistant.',
      },
      {
        title: 'Proteggi la produzione con Safe Mode',
        detail: 'Safe Mode è attivo di default sulle connessioni Production e chiede conferma prima di ogni operazione di scrittura.',
      },
    ],
    shortcuts: [
      { keys: 'Ctrl/Cmd + Shift + P', label: 'Open Anything (connessioni e oggetti)' },
      { keys: 'Ctrl/Cmd + Alt + T', label: 'Nuova tab query' },
      { keys: 'Ctrl/Cmd + Shift + R', label: 'Aggiorna schema' },
      { keys: 'Alt + ] / Alt + [', label: 'Tab query successiva / precedente' },
      { keys: 'Ctrl + Enter', label: 'Salva documento MongoDB / conferma modifica' },
    ],
    tips: [
      'Clicca l’icona tastiera dentro la palette Open Anything di Database Studio per personalizzare le scorciatoie.',
      'Imposta sempre il tag Production sulle connessioni di produzione per mantenere attivo il Safe Mode.',
      'Ti serve un database locale al volo? Avvia Postgres, MySQL o MongoDB da Docker Lab e aprilo qui in un click.',
    ],
  },
  'broker-studio': {
    id: 'broker-studio',
    title: 'Broker Studio',
    tagline: 'Client unificato per Kafka, RabbitMQ, MQTT, Redis Pub/Sub e NATS',
    purpose:
      'Connettiti a broker di messaggistica locali o remoti, esplora topic e code, pubblica payload con header e monitora gli stream in tempo reale.',
    steps: [
      {
        title: 'Scegli protocollo e profilo di connessione',
        detail: 'Seleziona Kafka, RabbitMQ, MQTT, Redis o NATS, inserisci indirizzo/credenziali e salva il profilo.',
      },
      {
        title: 'Ispeziona topic, code o canali',
        detail: 'Connettiti per sfogliare i topic disponibili oppure indica direttamente routing key o subject.',
      },
      {
        title: 'Pubblica messaggi e salva preset',
        detail: 'Scrivi il payload JSON/testo e gli header chiave-valore, salva preset riutilizzabili e invia con Ctrl+Enter dall’editor.',
      },
      {
        title: 'Consuma e filtra il traffico live',
        detail: 'Avvia un consumer per osservare gli eventi in arrivo in tempo reale con metadata e header.',
      },
    ],
    shortcuts: [
      { keys: 'Ctrl + Enter', label: 'Invia messaggio dall’editor del payload' },
      { keys: 'Enter', label: 'Conferma salvataggio profilo connessione' },
      { keys: 'Ctrl/Cmd + K', label: 'Cerca topic o entità nella Command Palette' },
      { keys: 'Alt + ←', label: 'Torna al pannello precedente' },
    ],
    tips: [
      'Avvia un Kafka (KRaft) o RabbitMQ locale da Docker Lab e usa il pulsante di handoff per aprire la connessione direttamente qui.',
      'Salva i preset dei messaggi per protocollo così da rigiocare eventi ricorrenti senza riscrivere payload e header.',
      'Tieni Broker Studio come terzo pannello in Split View mentre testi un endpoint in API Workspace.',
    ],
  },
  'docker-lab': {
    id: 'docker-lab',
    title: 'Docker Lab',
    tagline: 'Stack locali pronti in un click per database, broker, mock e observability',
    purpose:
      'Genera, avvia, monitora e ferma stack Docker Compose locali (PostgreSQL, MySQL, MongoDB, Redis, Kafka, RabbitMQ, OTel, Jaeger, Prometheus, Grafana, Mock Server).',
    steps: [
      {
        title: 'Seleziona uno o più preset',
        detail: 'Scegli database, broker, mock API o strumenti di observability (es. PostgreSQL, Kafka + UI, Redis, Jaeger).',
      },
      {
        title: 'Controlla Compose e .env generati',
        detail: 'Verifica porte, credenziali e volumi persistenti nelle tab Compose, .env e README prima dell’avvio.',
      },
      {
        title: 'Avvia, riavvia o ferma lo stack',
        detail: 'Usa i controlli Up, Restart e Down per gestire i container direttamente da adOmnia.',
      },
      {
        title: 'Osserva stato, log e passa agli altri studi',
        detail: 'Controlla i container nella tab Status, leggi i log in Logs e apri subito la connessione in Database Studio o Broker Studio.',
      },
    ],
    shortcuts: [
      { keys: 'Ctrl/Cmd + K', label: 'Apri Command Palette' },
      { keys: 'Alt + ←', label: 'Torna al pannello precedente' },
      { keys: 'Shift + ?', label: 'Apri guida How-To contestuale' },
    ],
    tips: [
      'Combina più preset (es. REST Mock + Postgres o Kafka + UI) per alzare uno stack completo di integrazione in pochi secondi.',
      'Controlla la tab .env per copiare porte e credenziali nei file del progetto in Code Studio.',
      'Usa i pulsanti di handoff per aprire un container attivo direttamente in Database Studio o Broker Studio.',
    ],
  },
}

export function getHelpGuide(id: HelpSectionId, lang?: string): SectionHelpGuide {
  const catalog = lang === 'it' ? GUIDES_IT : GUIDES_EN
  return catalog[id] ?? catalog.hub
}

export function getAllHelpGuides(lang?: string): SectionHelpGuide[] {
  return HELP_SECTION_IDS.map((id) => getHelpGuide(id, lang))
}
