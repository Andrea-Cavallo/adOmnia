package codestudio

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/fileio"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"

	"github.com/fsnotify/fsnotify"
)

const (
	// watchDebounce raggruppa le raffiche di eventi (salvataggi, git checkout) in una sola notifica.
	watchDebounce = 150 * time.Millisecond
	// watchMaxLatency evita che una raffica continua rimandi la notifica all'infinito.
	watchMaxLatency = time.Second
	// maxWatchedDirectories limita i watch per progetto: oltre, il progetto resta osservato solo in parte.
	maxWatchedDirectories = 4000
	// maxBatchPaths oltre questa soglia il batch diventa overflow: il frontend ricontrolla tutto.
	maxBatchPaths = 500
)

// FilesChanged è il payload dell'evento files.changed: modifiche raggruppate, o overflow se troppe.
type FilesChanged struct {
	Changes  []DiskChange `json:"changes"`
	Overflow bool         `json:"overflow"`
	// Limited indica che il progetto supera il limite di cartelle osservate.
	Limited bool `json:"limited"`
}

// WatchManager osserva le cartelle dei progetti aperti, una sessione per watcher, senza mai eseguire nulla.
type WatchManager struct {
	mu       sync.Mutex
	sessions map[SessionID]*sessionWatch
	sink     func(SessionID, FilesChanged)
	closed   bool
}

type sessionWatch struct {
	root     string
	ignore   *project.GitIgnore
	watcher  *fsnotify.Watcher
	done     chan struct{}
	stopped  chan struct{}
	watched  atomic.Int64
	limited  atomic.Bool
	ready    atomic.Bool
	pending  map[string]DiskChangeKind
	overflow bool
}

func NewWatchManager(sink func(SessionID, FilesChanged)) *WatchManager {
	return &WatchManager{sessions: make(map[SessionID]*sessionWatch), sink: sink}
}

// Watch avvia l'osservazione del progetto se non è già attiva; è idempotente.
// stillNeeded viene controllato prima di registrare: una sessione chiusa mentre
// l'avvio era in corso non deve lasciare un watcher attivo, perché la Stop che
// ha chiuso la sessione non avrebbe più nulla da fermare.
func (m *WatchManager) Watch(sessionID SessionID, root string, stillNeeded func() bool) error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		// Shutdown prevents late registrations.
		return nil
	}
	if _, exists := m.sessions[sessionID]; exists {
		m.mu.Unlock()
		return nil
	}
	if stillNeeded != nil && !stillNeeded() {
		m.mu.Unlock()
		return nil
	}
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		m.mu.Unlock()
		return err
	}
	state := &sessionWatch{root: root, watcher: watcher, done: make(chan struct{}), stopped: make(chan struct{}), pending: map[string]DiskChangeKind{}}
	m.sessions[sessionID] = state
	m.mu.Unlock()
	state.ignore = project.LoadGitIgnore(root)
	state.addTree(root)
	state.ready.Store(true)
	go m.run(sessionID, state)
	return nil
}

// Stop ferma l'osservazione della sessione e attende la fine del goroutine.
func (m *WatchManager) Stop(sessionID SessionID) {
	m.mu.Lock()
	state, ok := m.sessions[sessionID]
	delete(m.sessions, sessionID)
	m.mu.Unlock()
	if !ok {
		return
	}
	close(state.done)
	<-state.stopped
}

// Shutdown ferma tutti i watcher.
func (m *WatchManager) Shutdown() {
	m.mu.Lock()
	m.closed = true
	ids := make([]SessionID, 0, len(m.sessions))
	for id := range m.sessions {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	for _, id := range ids {
		m.Stop(id)
	}
}

// Watching indica se la sessione è osservata (per i test e la diagnostica).
func (m *WatchManager) Watching(sessionID SessionID) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, ok := m.sessions[sessionID]
	return ok && state.ready.Load()
}

// gitIgnored applica il .gitignore della radice a un percorso assoluto sotto di essa.
func gitIgnored(ignore *project.GitIgnore, root, path string, isDir bool) bool {
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return ignore.Ignored(filepath.ToSlash(relative), isDir)
}

// addTree aggiunge la cartella e le sottocartelle non ignorate, fino al limite.
func (w *sessionWatch) addTree(root string) {
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		select {
		case <-w.done:
			return filepath.SkipAll
		default:
		}
		if err != nil || !entry.IsDir() {
			return nil
		}
		if path != w.root && (skipWalkDirectory(path, entry.Name()) || gitIgnored(w.ignore, w.root, path, true)) {
			return filepath.SkipDir
		}
		if w.watched.Load() >= maxWatchedDirectories {
			w.limited.Store(true)
			return filepath.SkipAll
		}
		switch err := w.watcher.Add(path); {
		case err == nil:
			w.watched.Add(1)
		case errors.Is(err, syscall.ENOSPC):
			// Linux: fs.inotify.max_user_watches is exhausted, the rest of the tree is not observed.
			w.limited.Store(true)
			return filepath.SkipAll
		}
		return nil
	})
}

func (m *WatchManager) run(sessionID SessionID, state *sessionWatch) {
	defer close(state.stopped)
	defer state.watcher.Close()
	var debounce, deadline <-chan time.Time
	flush := func() {
		debounce, deadline = nil, nil
		batch := state.drain()
		if (len(batch.Changes) > 0 || batch.Overflow) && m.sink != nil {
			m.sink(sessionID, batch)
		}
	}
	for {
		select {
		case <-state.done:
			return
		case event, ok := <-state.watcher.Events:
			if !ok {
				return
			}
			state.record(event)
			debounce = time.After(watchDebounce)
			if deadline == nil {
				deadline = time.After(watchMaxLatency)
			}
		case err, ok := <-state.watcher.Errors:
			if !ok {
				return
			}
			if errors.Is(err, fsnotify.ErrEventOverflow) {
				state.overflow = true
				// The lost events may include new folders: walk again so they are observed too.
				state.watched.Store(0)
				state.addTree(state.root)
				debounce = time.After(watchDebounce)
			}
		case <-debounce:
			flush()
		case <-deadline:
			flush()
		}
	}
}

// ignoredPath è vero per i percorsi che il progetto non osserva: cartelle ignorate (.git, node_modules…)
// a qualsiasi livello e voci di .gitignore. Su Windows l'osservazione della radice segnala come
// modificata una sua sottocartella quando ne cambia il contenuto: senza questo filtro ogni git status
// che riscriveva .git/index generava un files.changed, che rilanciava lo stato Git in un ciclo continuo.
func (w *sessionWatch) ignoredPath(path string) bool {
	relative, err := filepath.Rel(w.root, path)
	if err != nil || relative == "." || strings.HasPrefix(relative, "..") {
		return false
	}
	segments := strings.Split(filepath.ToSlash(relative), "/")
	if slices.ContainsFunc(segments[:len(segments)-1], isIgnoredDirectory) {
		return true
	}
	if isIgnoredDirectory(segments[len(segments)-1]) {
		return true
	}
	// Un percorso eliminato non si può più interrogare: vale sia come file sia come cartella.
	return gitIgnored(w.ignore, w.root, path, false) || gitIgnored(w.ignore, w.root, path, true)
}

// record accumula l'evento; le cartelle nuove entrano subito nell'osservazione.
func (w *sessionWatch) record(event fsnotify.Event) {
	// Our own atomic saves: the batch window can close between the creation and the rename, so the
	// create/delete pairing below is not enough to hide them.
	if w.ignoredPath(event.Name) || strings.HasPrefix(filepath.Base(event.Name), fileio.TemporaryPrefix) {
		return
	}
	kind := FileChanged
	switch {
	case event.Has(fsnotify.Create):
		kind = FileCreated
		if info, err := os.Stat(event.Name); err == nil && info.IsDir() && !isIgnoredDirectory(info.Name()) && !gitIgnored(w.ignore, w.root, event.Name, true) {
			w.addTree(event.Name)
		}
	case event.Has(fsnotify.Remove), event.Has(fsnotify.Rename):
		kind = FileDeleted
	case event.Has(fsnotify.Chmod):
		return
	}
	if w.overflow {
		return
	}
	if previous, seen := w.pending[event.Name]; seen && previous == FileCreated {
		// Creato e sparito nella stessa finestra (file temporanei dei salvataggi atomici): nessuna notizia.
		if kind == FileDeleted {
			delete(w.pending, event.Name)
			return
		}
		kind = FileCreated
	}
	w.pending[event.Name] = kind
	if len(w.pending) > maxBatchPaths {
		w.overflow = true
		w.pending = map[string]DiskChangeKind{}
	}
}

func (w *sessionWatch) drain() FilesChanged {
	batch := FilesChanged{Changes: make([]DiskChange, 0, len(w.pending)), Overflow: w.overflow, Limited: w.limited.Load()}
	for path, kind := range w.pending {
		relative := relativeWithin(w.root, path)
		if relative == "" {
			continue
		}
		batch.Changes = append(batch.Changes, DiskChange{Path: path, RelativePath: relative, Kind: kind})
	}
	sort.Slice(batch.Changes, func(left, right int) bool {
		return batch.Changes[left].RelativePath < batch.Changes[right].RelativePath
	})
	w.pending = map[string]DiskChangeKind{}
	w.overflow = false
	return batch
}

// WatcherStatus descrive quanto del progetto è osservato: oltre il limite le modifiche esterne possono sfuggire.
type WatcherStatus struct {
	Watching    bool `json:"watching"`
	Directories int  `json:"directories"`
	Limited     bool `json:"limited"`
	Limit       int  `json:"limit"`
}

// Status restituisce lo stato dell'osservazione della sessione.
func (m *WatchManager) Status(sessionID SessionID) WatcherStatus {
	m.mu.Lock()
	state := m.sessions[sessionID]
	m.mu.Unlock()
	if state == nil {
		return WatcherStatus{Limit: maxWatchedDirectories}
	}
	return WatcherStatus{Watching: true, Directories: int(state.watched.Load()), Limited: state.limited.Load(), Limit: maxWatchedDirectories}
}
