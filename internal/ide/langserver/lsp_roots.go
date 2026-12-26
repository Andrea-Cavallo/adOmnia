package langserver

import (
	"fmt"
	"path/filepath"
	"sort"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/language"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
)

func (m *LSPManager) ensure(session Session, languageID string) *lspSession {
	return m.ensureUnit(session, languageID, "")
}

// unitServerLanguage dice se il linguaggio va servito da un server per unità. Il core non nomina
// linguaggi: lo dichiara l'adapter con language.UnitServers.
func (m *LSPManager) unitServerLanguage(languageID string) bool {
	if m.languages == nil {
		return false
	}
	adapter, ok := m.languages.Get(languageID)
	if !ok {
		return false
	}
	perUnit, ok := adapter.(language.UnitServers)
	return ok && perUnit.ServersPerUnit()
}

// unitRoots sono le radici delle unità del linguaggio, in ordine stabile. Un linguaggio senza unità
// riconosciute resta un solo server alla radice del progetto, come per gli altri linguaggi.
func unitRoots(session Session, languageID string) []string {
	seen := make(map[string]bool, 2)
	roots := make([]string, 0, 2)
	for _, unit := range session.Project.Units {
		if unit.Language != languageID || unit.Root == "" {
			continue
		}
		root := filepath.Clean(unit.Root)
		if seen[root] {
			continue
		}
		seen[root] = true
		roots = append(roots, root)
	}
	if len(roots) == 0 {
		return []string{filepath.Clean(session.Project.RealPath)}
	}
	sort.Strings(roots)
	return roots
}

// serverRoots sono le radici dei server di un linguaggio: quelle raggruppate dall'adapter con
// language.ServerRoots quando il suo server copre più unità, altrimenti una per unità. Il core non
// conosce i linguaggi: un rust-analyzer per workspace Cargo nasce da qui.
func (m *LSPManager) serverRoots(session Session, languageID string) []string {
	if m.languages == nil {
		return unitRoots(session, languageID)
	}
	if adapter, ok := m.languages.Get(languageID); ok {
		if grouped, ok := adapter.(language.ServerRoots); ok {
			if roots := cleanRoots(grouped.ServerRoots(filepath.Clean(session.Project.RealPath), unitsOf(session, languageID))); len(roots) > 0 {
				return roots
			}
		}
	}
	return unitRoots(session, languageID)
}

// unitsOf restituisce le unità della lingua nella sessione, senza modificare lo slice condiviso.
func unitsOf(session Session, languageID string) []project.Unit {
	units := make([]project.Unit, 0, len(session.Project.Units))
	for _, unit := range session.Project.Units {
		if unit.Language == languageID && unit.Root != "" {
			units = append(units, unit)
		}
	}
	return units
}

// cleanRoots normalizza le radici dei server: percorsi puliti, senza duplicati e in ordine stabile,
// così l'ordine di avvio non dipende dalla mappa dell'adapter.
func cleanRoots(roots []string) []string {
	seen := make(map[string]bool, len(roots))
	cleaned := make([]string, 0, len(roots))
	for _, root := range roots {
		if root == "" {
			continue
		}
		key := filepath.Clean(root)
		if seen[key] {
			continue
		}
		seen[key] = true
		cleaned = append(cleaned, key)
	}
	sort.Strings(cleaned)
	return cleaned
}

// serverRootForPath è la radice del server che serve il file: la più profonda tra le radici dei server
// del linguaggio, o la radice del progetto se il file non appartiene a nessuna.
func (m *LSPManager) serverRootForPath(session Session, languageID, path string) string {
	return deepestRoot(session, m.serverRoots(session, languageID), path)
}

// unitRootForPath è la radice dell'unità del linguaggio che contiene il file (la più profonda), o la
// radice del progetto se il file non appartiene a nessuna unità.
func unitRootForPath(session Session, languageID, path string) string {
	return deepestRoot(session, unitRoots(session, languageID), path)
}

func deepestRoot(session Session, roots []string, path string) string {
	root := filepath.Clean(session.Project.RealPath)
	for _, candidate := range roots {
		if len(candidate) <= len(root) || project.EnsureWithin(candidate, path) != nil {
			continue
		}
		root = candidate
	}
	return root
}

// ensureUnit restituisce, creandolo, il server del linguaggio per una sessione e una unità. Per i
// linguaggi con un solo server per sessione unitRoot è vuota: il server parte dalla radice del
// progetto con tutte le cartelle delle unità. Per gli altri parte dalla radice dell'unità e riceve
// una sola cartella: è ciò che tiene separati interpreti e import di unità diverse.
func (m *LSPManager) ensureUnit(session Session, languageID, unitRoot string) *lspSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := lspKey{session: session.ID, language: languageID, unit: unitRoot}
	if existing, ok := m.sessions[key]; ok {
		return existing
	}
	root, name := session.Project.RealPath, session.Project.Name
	var folders []string
	if unitRoot == "" {
		folders = workspaceFolderRoots(session.Project.RealPath, session.Project.Units, languageID)
	} else {
		root, name = unitRoot, filepath.Base(unitRoot)
	}
	created := &lspSession{
		id: session.ID, language: languageID, unit: unitRoot, root: root, rootURI: lsp.FileURI(root), name: name,
		folders:   folders,
		status:    LanguageServerStatus{SessionID: session.ID, Language: languageID, State: LanguageServerStopped},
		documents: make(map[DocumentID]*trackedDocument), byURI: make(map[string]DocumentID),
		codeActions: make(map[string]lsp.CodeAction), diagnostics: make(map[string][]lsp.Diagnostic),
	}
	m.sessions[key] = created
	return created
}

// server restituisce il server principale del linguaggio (il primo in ordine di unità).
func (m *LSPManager) server(sessionID SessionID, languageID string) (*lspSession, bool) {
	states := m.statesOf(sessionID, languageID)
	if len(states) == 0 {
		return nil, false
	}
	return states[0], true
}

// statesOf restituisce i server del linguaggio nella sessione, ordinati per unità: di norma uno solo,
// uno per unità per i linguaggi che dichiarano un server per unità.
func (m *LSPManager) statesOf(sessionID SessionID, languageID string) []*lspSession {
	m.mu.Lock()
	result := make([]*lspSession, 0, 1)
	for key, state := range m.sessions {
		if key.session == sessionID && key.language == languageID {
			result = append(result, state)
		}
	}
	m.mu.Unlock()
	sort.Slice(result, func(i, j int) bool { return result[i].unit < result[j].unit })
	return result
}

// servers restituisce i language server della sessione, ordinati per linguaggio (risultati stabili).
func (m *LSPManager) servers(sessionID SessionID) []*lspSession {
	m.mu.Lock()
	result := make([]*lspSession, 0, 1)
	for key, state := range m.sessions {
		if key.session == sessionID {
			result = append(result, state)
		}
	}
	m.mu.Unlock()
	sort.Slice(result, func(i, j int) bool { return result[i].language < result[j].language })
	return result
}

// forDocument restituisce il server che ha sincronizzato il documento.
func (m *LSPManager) forDocument(sessionID SessionID, documentID DocumentID) (*lspSession, bool) {
	for _, state := range m.servers(sessionID) {
		state.mu.Lock()
		_, tracked := state.documents[documentID]
		state.mu.Unlock()
		if tracked {
			return state, true
		}
	}
	return nil, false
}

// forPath restituisce il server del linguaggio che possiede il file, anche se non è aperto. Con i
// server per unità è quello dell'unità che contiene il file.
func (m *LSPManager) forPath(sessionID SessionID, path string) (*lspSession, bool) {
	owner, _, ok := m.languages.ForPath(path)
	if !ok {
		return nil, false
	}
	state, found := chooseByPath(m.statesOf(sessionID, owner.ID()), path)
	if found {
		m.armIdle(state)
	}
	return state, found
}

// chooseByPath sceglie il server dell'unità che contiene il path (la radice più profonda); senza
// corrispondenze usa il primo, così i linguaggi a server unico restano identici a prima.
func chooseByPath(states []*lspSession, path string) (*lspSession, bool) {
	if len(states) == 0 {
		return nil, false
	}
	best, bestLength := states[0], -1
	for _, state := range states {
		state.mu.Lock()
		root := state.root
		state.mu.Unlock()
		if project.EnsureWithin(root, path) != nil || len(root) <= bestLength {
			continue
		}
		best, bestLength = state, len(root)
	}
	return best, true
}

func aggregateStatus(sessionID SessionID, languageID string, states []*lspSession) LanguageServerStatus {
	if len(states) == 0 {
		return LanguageServerStatus{SessionID: sessionID, Language: languageID, State: LanguageServerStopped}
	}
	statuses := make([]LanguageServerStatus, 0, len(states))
	for _, state := range states {
		state.mu.Lock()
		statuses = append(statuses, state.status)
		state.mu.Unlock()
	}
	// Priorità: pronto, in avvio, in crash, fermo. Il primo esemplare fornisce gli altri campi.
	for _, wanted := range []LanguageServerState{LanguageServerReady, LanguageServerStarting, LanguageServerCrashed, LanguageServerStopped} {
		for _, status := range statuses {
			if status.State == wanted {
				return status
			}
		}
	}
	return statuses[0]
}

// start è Start con il motivo scritto nel log di avvio.
func (m *LSPManager) start(session Session, options LanguageServerOptions, reason string) (LanguageServerStatus, error) {
	if options.Language == "" {
		return LanguageServerStatus{}, fmt.Errorf("language server language not specified")
	}
	if options.PerUnitSpec != nil {
		return m.startUnits(session, options, reason)
	}
	// Un linguaggio che dichiara un server per unità ma arriva qui senza factory (un chiamante che
	// costruisce la spec a mano) continua con un solo server alla radice del progetto: la UI resta
	// funzionante e l'isolamento per unità manca solo in quel percorso.
	state := m.ensureUnit(session, options.Language, "")
	return m.startState(session, state, options, reason)
}

// startUnits avvia un server per ogni unità del linguaggio, ognuno con la spec della propria unità:
// è così che due unità con ambienti diversi restano isolate. Un'unità che non parte non impedisce
// alle altre di funzionare; l'errore della prima finisce nel risultato e nel log della sua unità.
func (m *LSPManager) startUnits(session Session, options LanguageServerOptions, reason string) (LanguageServerStatus, error) {
	roots := m.serverRoots(session, options.Language)
	launch, skipped := capServerRoots(roots)
	for _, root := range skipped {
		state := m.ensureUnit(session, options.Language, root)
		stateOptions := options
		stateOptions.PerUnitSpec = nil
		state.mu.Lock()
		state.options = stateOptions
		state.mu.Unlock()
		m.trace(state, "not started: the project already runs %d language servers for this language (limit %d)", len(launch), maxUnitServers)
		m.setState(state, LanguageServerStopped, fmt.Sprintf("not started: language server limit reached (%d)", maxUnitServers))
	}
	started := make(map[string]bool, len(launch))
	// Gli stati nascono tutti prima delle spec, che possono richiedere secondi (configurazione CMake):
	// una chiusura o uno stop nel frattempo li trova e annulla anche le unità non ancora partite.
	pending := make([]pendingUnit, 0, len(launch))
	for _, root := range launch {
		started[root] = true
		pending = append(pending, newPendingUnit(m.ensureUnit(session, options.Language, root), root))
	}
	var firstErr error
	for _, unit := range pending {
		if err := m.startUnit(session, options, unit, reason); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	// Un file fuori da ogni unità resta sul server della radice del progetto: lo si avvia solo se ha
	// già documenti tracciati, per non aggiungere un server vuoto.
	projectRoot := filepath.Clean(session.Project.RealPath)
	if !started[projectRoot] && m.trackedDocuments(session.ID, options.Language, projectRoot) > 0 {
		unit := newPendingUnit(m.ensureUnit(session, options.Language, projectRoot), projectRoot)
		if err := m.startUnit(session, options, unit, reason); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return m.Status(session.ID, options.Language), firstErr
}

// capServerRoots limita i server avviati insieme per un linguaggio. Un monorepo con decine di unità
// non può avviare un processo per unità (ognuno con il proprio indice e la propria indicizzazione):
// oltre il limite le unità restano elencate, con il motivo nel loro log, invece di saturare la
// macchina. L'ordine delle radici è stabile, quindi la scelta è ripetibile.
func capServerRoots(roots []string) (launch, skipped []string) {
	if len(roots) <= maxUnitServers {
		return roots, nil
	}
	return roots[:maxUnitServers], roots[maxUnitServers:]
}

// pendingUnit è un server che aspetta la propria spec; epoch dice se nel frattempo è stato fermato.
type pendingUnit struct {
	state *lspSession
	root  string
	epoch uint64
}

func newPendingUnit(state *lspSession, root string) pendingUnit {
	state.mu.Lock()
	defer state.mu.Unlock()
	return pendingUnit{state: state, root: root, epoch: state.restartEpoch}
}

func (p pendingUnit) cancelled() bool {
	p.state.mu.Lock()
	defer p.state.mu.Unlock()
	return p.state.closed || p.state.restartEpoch != p.epoch
}

// startUnit avvia il server di una unità costruendone la spec con la radice dell'unità.
func (m *LSPManager) startUnit(session Session, options LanguageServerOptions, unit pendingUnit, reason string) error {
	if unit.cancelled() {
		return nil
	}
	spec, err := options.PerUnitSpec(unit.root)
	if unit.cancelled() {
		return nil
	}
	if err != nil {
		// L'unità senza spec (ambiente o server mancante) resta visibile nel suo log e nel suo stato.
		m.setState(unit.state, LanguageServerCrashed, err.Error())
		return fmt.Errorf("%s: %w", unit.root, err)
	}
	spec.PerUnitSpec = nil
	_, err = m.startState(session, unit.state, spec, reason)
	return err
}

// trackedDocuments conta i documenti già tracciati per un server identificato da (linguaggio, unità).
func (m *LSPManager) trackedDocuments(sessionID SessionID, languageID, unitRoot string) int {
	m.mu.Lock()
	state := m.sessions[lspKey{session: sessionID, language: languageID, unit: unitRoot}]
	m.mu.Unlock()
	if state == nil {
		return 0
	}
	state.mu.Lock()
	defer state.mu.Unlock()
	return len(state.documents)
}
