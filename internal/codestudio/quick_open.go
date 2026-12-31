package codestudio

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	ideproject "github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"golang.org/x/sync/singleflight"
)

// fileIndex tiene in memoria l'elenco dei file di ogni progetto per Quick Open: si costruisce alla
// prima ricerca (una sola costruzione per root anche con ricerche concorrenti) e il watcher lo aggiorna a delta.
type fileIndex struct {
	mu     sync.Mutex
	byRoot map[string][]indexedFile
	// generation cresce a ogni modifica o invalidazione: una costruzione partita prima non salva un elenco vecchio.
	generation map[string]uint64
	builds     singleflight.Group
	// cancels ferma la costruzione in corso di una root quando l'ultimo progetto che la usa si chiude.
	cancels map[string]context.CancelFunc
}

// indexedFile tiene due stringhe (una sola se il percorso è già minuscolo): il nome è una porzione del percorso.
type indexedFile struct {
	relative      string
	lowerRelative string
	nameAt        int32
	lowerNameAt   int32 // diverso da nameAt quando la forma minuscola di una cartella ha un'altra lunghezza in byte
}

func newIndexedFile(relative string) indexedFile {
	lower := strings.ToLower(relative)
	return indexedFile{
		relative: relative, lowerRelative: lower,
		nameAt:      int32(strings.LastIndexByte(relative, '/') + 1), // #nosec G115 -- un percorso di file sta in un int32
		lowerNameAt: int32(strings.LastIndexByte(lower, '/') + 1),    // #nosec G115 -- come sopra
	}
}

func (f *indexedFile) name() string      { return f.relative[f.nameAt:] }
func (f *indexedFile) lowerName() string { return f.lowerRelative[f.lowerNameAt:] }

// InvalidateFileIndex scarta l'elenco dei file del progetto; la ricerca successiva lo ricostruisce.
func (m *DocumentManager) InvalidateFileIndex(root string) {
	m.files.mu.Lock()
	m.invalidateLocked(root)
	m.files.mu.Unlock()
}

// CancelFileIndexBuild interrompe la scansione in corso della root: nessuno aspetterà più il suo elenco.
func (m *DocumentManager) CancelFileIndexBuild(root string) {
	m.files.mu.Lock()
	cancel := m.files.cancels[root]
	m.files.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (m *DocumentManager) invalidateLocked(root string) {
	delete(m.files.byRoot, root)
	m.files.generation[root]++
}

// ApplyFileChanges aggiorna l'indice con i file creati ed eliminati dal batch del watcher, senza rileggere
// il progetto. Cartelle nuove, overflow o indice al limite fanno ricadere sulla ricostruzione.
func (m *DocumentManager) ApplyFileChanges(root string, batch FilesChanged) {
	if batch.Overflow {
		m.InvalidateFileIndex(root)
		return
	}
	removed := map[string]bool{}
	var created []string
	for _, change := range batch.Changes {
		switch change.Kind {
		case FileDeleted:
			removed[change.RelativePath] = true
		case FileCreated:
			// Stat fuori dal lock: una cartella nuova porta con sé un sottoalbero da leggere.
			info, err := os.Stat(change.Path)
			if err != nil {
				continue
			}
			if info.IsDir() {
				m.InvalidateFileIndex(root)
				return
			}
			created = append(created, change.RelativePath)
		}
	}
	m.files.mu.Lock()
	defer m.files.mu.Unlock()
	current, ok := m.files.byRoot[root]
	if !ok {
		// Nessun indice: basta impedire che una costruzione in corso salvi l'elenco di prima.
		m.files.generation[root]++
		return
	}
	if len(removed) == 0 && len(created) == 0 {
		return
	}
	next := applyFileDelta(current, removed, created)
	if len(next) >= MaxQuickOpenFiles {
		m.invalidateLocked(root)
		return
	}
	// Elenco nuovo, mai modificato in place: le ricerche in corso tengono il loro.
	m.files.byRoot[root] = next
	m.files.generation[root]++
}

func applyFileDelta(current []indexedFile, removed map[string]bool, created []string) []indexedFile {
	next := make([]indexedFile, 0, len(current)+len(created))
	present := make(map[string]bool, len(created))
	for _, relative := range created {
		present[relative] = false
	}
	for _, file := range current {
		if removedOrInside(file.relative, removed) {
			continue
		}
		if _, isCreated := present[file.relative]; isCreated {
			present[file.relative] = true
		}
		next = append(next, file)
	}
	for _, relative := range created {
		if !present[relative] && !removed[relative] {
			present[relative] = true
			next = append(next, newIndexedFile(relative))
		}
	}
	return next
}

// removedOrInside è vero se il file è stato eliminato o sta sotto una cartella eliminata o rinominata.
func removedOrInside(relative string, removed map[string]bool) bool {
	if removed[relative] {
		return true
	}
	for index := strings.IndexByte(relative, '/'); index >= 0; index = nextSlash(relative, index) {
		if removed[relative[:index]] {
			return true
		}
	}
	return false
}

func nextSlash(value string, after int) int {
	next := strings.IndexByte(value[after+1:], '/')
	if next < 0 {
		return -1
	}
	return after + 1 + next
}

func (m *DocumentManager) projectFiles(project Project) ([]indexedFile, error) {
	root := project.RealPath
	m.files.mu.Lock()
	cached, ok := m.files.byRoot[root]
	m.files.mu.Unlock()
	if ok {
		return cached, nil
	}
	built, err, _ := m.files.builds.Do(root, func() (any, error) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		m.files.mu.Lock()
		generation := m.files.generation[root]
		m.files.cancels[root] = cancel
		m.files.mu.Unlock()
		defer func() {
			m.files.mu.Lock()
			delete(m.files.cancels, root)
			m.files.mu.Unlock()
		}()
		started := time.Now()
		files, err := walkProjectFiles(ctx, root)
		if err != nil {
			return nil, err
		}
		m.files.mu.Lock()
		if m.files.generation[root] == generation {
			m.files.byRoot[root] = files
		}
		m.files.mu.Unlock()
		if m.onIndexBuilt != nil {
			m.onIndexBuilt(time.Since(started), len(files))
		}
		return files, nil
	})
	if err != nil {
		return nil, err
	}
	return built.([]indexedFile), nil
}

func walkProjectFiles(ctx context.Context, root string) ([]indexedFile, error) {
	files := make([]indexedFile, 0, 256)
	ignore := ideproject.LoadGitIgnore(root)
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if walkErr != nil {
			if entry != nil && entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if path == root {
			return nil
		}
		if entry.IsDir() {
			if skipWalkDirectory(path, entry.Name()) || gitIgnored(ignore, root, path, true) {
				return filepath.SkipDir
			}
			return nil
		}
		if gitIgnored(ignore, root, path, false) {
			return nil
		}
		if len(files) >= MaxQuickOpenFiles {
			return filepath.SkipAll
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return nil
		}
		files = append(files, newIndexedFile(filepath.ToSlash(rel)))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("ricerca file fallita: %w", err)
	}
	return files, nil
}

// QuickOpen cerca file per nome e percorso: prima il nome esatto o il suo prefisso, poi le
// sottostringhe, infine le sottosequenze (es. "p250file7" trova pkg/p250/file7.go).
func (m *DocumentManager) QuickOpen(project Project, query string, limit int) ([]QuickOpenResult, error) {
	if limit <= 0 || limit > MaxQuickOpenResults {
		limit = MaxQuickOpenResults
	}
	files, err := m.projectFiles(project)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	// Solo i migliori limit, già ordinati: una lettera sola trova quasi tutto il progetto.
	matches := make([]scoredFile, 0, limit+1)
	for index := range files {
		score, ok := quickOpenScore(needle, &files[index])
		if !ok {
			continue
		}
		match := scoredFile{file: &files[index], score: score}
		if len(matches) == limit && compareScored(match, matches[limit-1]) >= 0 {
			continue
		}
		// A parità resta prima chi era già nell'elenco: l'ordine del progetto.
		at := sort.Search(len(matches), func(i int) bool { return compareScored(match, matches[i]) < 0 })
		matches = slices.Insert(matches, at, match)
		matches = matches[:min(limit, len(matches))]
	}
	results := make([]QuickOpenResult, 0, len(matches))
	for _, match := range matches {
		name := match.file.name()
		results = append(results, QuickOpenResult{Name: name, RelativePath: match.file.relative, Language: languageForPath(name)})
	}
	return results, nil
}

type scoredFile struct {
	file  *indexedFile
	score int
}

// compareScored mette prima il punteggio più alto, poi il percorso più corto.
func compareScored(left, right scoredFile) int {
	return cmp.Or(cmp.Compare(right.score, left.score), cmp.Compare(len(left.file.relative), len(right.file.relative)))
}

func quickOpenScore(needle string, file *indexedFile) (int, bool) {
	lowerName := file.lowerName()
	switch {
	case needle == "":
		return 0, true
	case lowerName == needle:
		return 1000, true
	case strings.HasPrefix(lowerName, needle):
		return 800, true
	case strings.Contains(lowerName, needle):
		return 600, true
	case strings.HasSuffix(file.lowerRelative, needle):
		return 500, true
	case strings.Contains(file.lowerRelative, needle):
		return 400, true
	}
	span, ok := subsequenceSpan(needle, file.lowerRelative)
	if !ok {
		return 0, false
	}
	// Sottosequenze compatte (lettere vicine) valgono di più di quelle sparse.
	return 200 - min(150, span-len(needle)), true
}

// subsequenceSpan restituisce la lunghezza del tratto che contiene i caratteri di needle in ordine.
func subsequenceSpan(needle, haystack string) (int, bool) {
	start, cursor := -1, 0
	for _, character := range needle {
		index := strings.IndexRune(haystack[cursor:], character)
		if index < 0 {
			return 0, false
		}
		if start < 0 {
			start = cursor + index
		}
		cursor += index + len(string(character))
	}
	return cursor - start, true
}
