# adOmnia: piano per farla usare

Stato aggiornato a ogni passo; le voci esterne (firme, directory, post) aspettano l'ok esplicito.

Data: 2027-01-01

## Obiettivo

Trasformare adOmnia da toolbox ricca a strumento che un dev apre ogni giorno.

**Frase guida:** "L'agente scrive il codice, adOmnia ti dimostra che funziona."

## Perché

- Le feature ci sono già, e sono tante. Manca un motivo unico per installarla.
- Chi legge il README trova IDE, database, broker, Docker, proxy, SOAP, sicurezza e 19 Power Tools. Non capisce quale problema risolvi.
- I binari non firmati fermano molti utenti al primo avvio.
- Due punti di forza reali: Debug Request (route, richiesta, breakpoint nell'handler) e il blocco enterprise (SOAP, WS-Security, mTLS, JKS).

## Cosa NON fare

- Nessun nuovo modulo per 3 mesi.
- Non rimuovere feature esistenti: vanno solo in secondo piano.
- Non inseguire VS Code o JetBrains come IDE generico.

## Approcci valutati

| Approccio | Pro | Contro |
|---|---|---|
| A. Verifica del codice degli agenti (scelto) | Mercato in crescita, Debug Request è unico, MCP già presente | Richiede di nascondere gran parte dell'app |
| B. Client API enterprise (SOAP, mTLS) | Nicchia scoperta, competenza diretta | Mercato piccolo, poco virale |
| C. Toolbox "tutto in uno" (stato attuale) | Nessun lavoro | Nessun messaggio chiaro, adozione ferma |

**Scelta:** A come cuneo principale, B come secondo ingresso con pagina dedicata.

## Piano

### Fase 1: un solo flusso d'ingresso (settimane 1-4)

Obiettivo: dal primo avvio al breakpoint in meno di 2 minuti.

- [x] Primo avvio: una sola azione, "Apri una cartella" (Hub al primo avvio, `components/layout/hubStart.ts`).
- [x] Dopo l'apertura: mostra subito la mappa delle route (tool window Routes, `CodeStudioRoutesPanel.tsx`).
- [x] Click su una route: parte Debug Request e ti fermi nell'handler (solo Go, breakpoint automatico sulla dichiarazione).
- [x] Sposta gli altri moduli dietro una voce "Strumenti" (provato e tolto il 2027-01-02: Code Studio, API Core, Database e Messaging restano in primo piano per tutti, il resto sta sotto Tools).
- [x] Progetto demo incluso, per provare senza avere codice proprio (template `demo-orders`, creato in `~/adOmnia-demo`).
- [ ] Riscrivi l'inizio del README: frase guida, una GIF da 15 secondi, un pulsante di download. (Frase guida e download fatti; la GIF va registrata dall'app.)

**Misura:** tempo dal primo avvio al primo breakpoint, cronometrato su 5 persone nuove.

### Fase 2: installazione senza attrito (settimane 3-6)

- [ ] ~~Firma e notarizzazione macOS.~~ Rinviata: certificati a pagamento, scelta di non comprarli. Il README spiega il primo avvio (Gatekeeper).
- [ ] ~~Firma del codice Windows.~~ Rinviata per lo stesso motivo; il README spiega SmartScreen.
- [x] Homebrew cask: `andrea-cavallo/tap/adomnia`, aggiornato da ogni release (verificato alla 1.0.44).
- [x] winget e scoop. winget: `AndreaCavallo.adOmnia` accettato (1.0.38), PR 1.0.44 aperta, le prossime le apre la release (serve il secret `WINGET_TOKEN`). scoop: bucket `Andrea-Cavallo/scoop-bucket`, si aggiorna da solo.
- [x] Un comando di installazione in cima al README (winget e Homebrew; scoop nella sezione Install).

**Misura:** download per release, prima e dopo.

### Fase 3: MCP come canale di distribuzione (settimane 5-9)

L'utente non arriva dal README, arriva dal suo agente.

- [x] Tool MCP mirati: `project_list_routes`, `collection_run`, `ide_debug_start`, e il nuovo `project_scan_dependencies`.
- [x] Guida "adOmnia + Claude Code" in 5 passi (`docs/MCP.md` → Verify what your agent wrote).
- [x] Guide analoghe per Copilot (VS Code e CLI) e OpenCode, nella stessa pagina.
- [x] Registra il server nelle directory MCP pubbliche: MCP Registry ufficiale (aggiornato da ogni release, 1.0.44) e mcpservers.org. Le directory che leggono il Registry (PulseMCP e simili) lo prendono da lì.
- [x] Prompt d'esempio: "verifica con adOmnia che l'endpoint funzioni" (README e `docs/MCP.md`).

**Misura:** numero di avvii di `adomnia mcp` (contatore locale, opt-in, nessuna telemetria nascosta).

### Fase 4: report di verifica condivisibile (settimane 8-11)

Ogni run produce un file che fa pubblicità da solo.

- [x] Report Markdown: richieste, stato, tempi, controlli falliti, dipendenze vulnerabili (`adomnia run --reporter markdown`, `internal/adomniacli/report_markdown.go`). La query string viene tolta dagli URL.
- [x] Pulsante "Copy for PR" nella barra della risposta (`lib/verificationReport.ts`): richiesta, stato, tempo, asserzioni e test degli script.
- [x] Riga finale "Verified with adOmnia" con link al repo (in inglese, come il prodotto).
- [x] Report anche via MCP: `collection_run` con `report: true`, e `project` per aggiungere la scansione delle dipendenze.

**Misura:** ricerche su GitHub della stringa "Verified with adOmnia".

### Fase 5: secondo cuneo enterprise (settimane 10-12)

- [x] Pagina dedicata: `docs/ENTERPRISE.md`, "SOAP, WS-Security and mTLS without the pain" (linkata da README e `docs/README.md`).
- [x] Tutorial: da WSDL a prima chiamata firmata in 3 minuti (stessa pagina).
- [x] Confronto onesto con Postman, Bruno e SoapUI, con i limiti di adOmnia scritti.
- [ ] Articolo su Medium e LinkedIn rivolto a chi lavora in banche e PA. Bozza pronta in `mds/ENTERPRISE-ARTICLE.md`; la pubblicazione spetta a te (fa parte del lancio).

**Misura:** visite alla pagina e issue aperte da utenti enterprise.

## Lancio

Non lanciare prima della fine della Fase 2. Un utente perso per SmartScreen non torna.

- [ ] Show HN con la GIF e la frase guida.
- [ ] Post su r/golang e r/ClaudeAI con un caso reale.
- [ ] Video da 60 secondi: agente scrive, adOmnia verifica.

## Obiettivi a 3 mesi

| Metrica | Oggi | Obiettivo |
|---|---|---|
| Stelle GitHub | circa 42 (dato di ottobre) | 500 |
| Tempo al primo breakpoint | da misurare | sotto 2 minuti |
| Utenti che tornano dopo 7 giorni | sconosciuto | da misurare, poi +50% |
| Issue da utenti esterni | poche | 20 |

## Domanda ancora aperta

Chi apre adOmnia ogni giorno oggi, e per fare cosa? Se la risposta cambia il cuneo (ad esempio: la usi soprattutto per SOAP), inverti A e B.
