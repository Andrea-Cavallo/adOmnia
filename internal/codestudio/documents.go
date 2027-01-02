package codestudio

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/fileio"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/largefile"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/project"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/workspace"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/declared"
)

// ErrDocumentConflict refuses a save over a file that changed on disk after it was read.
var ErrDocumentConflict = errors.New("the file was modified externally; reload it, compare it or confirm the overwrite")

const (
	MaxDocumentBytes    = workspace.MaxDocumentBytes
	MaxDirectoryItems   = 1_000
	MaxQuickOpenFiles   = 100_000
	MaxQuickOpenResults = 100
)

type documentRecord struct {
	document  Document
	diskToken string
}

type DocumentManager struct {
	mu        sync.RWMutex
	documents map[DocumentID]documentRecord
	files     fileIndex
	// onIndexBuilt riceve durata e numero di file di ogni costruzione dell'indice Quick Open.
	onIndexBuilt func(elapsed time.Duration, entries int)
}

func NewDocumentManager() *DocumentManager {
	return &DocumentManager{documents: make(map[DocumentID]documentRecord), files: fileIndex{byRoot: make(map[string][]indexedFile), generation: make(map[string]uint64), cancels: make(map[string]context.CancelFunc)}}
}

// ListDirectory legge un solo livello del progetto e mantiene la navigazione confinata alla radice reale.
// Come watcher, ricerca e quick open, rispetta il `.gitignore` della radice oltre alle
// cartelle sempre escluse (`IgnoredDirectory`); "mostra ignorati" li rivela marcati tali.
func (m *DocumentManager) ListDirectory(proj Project, relativePath string, includeIgnored bool) ([]FileEntry, error) {
	directory, err := m.resolveDirectory(proj, relativePath)
	if err != nil {
		return nil, err
	}
	base, err := relativeDirectory(proj.RealPath, directory)
	if err != nil {
		return nil, err
	}
	// A folder of 50k generated files must not allocate 50k entries: the explorer shows at most
	// MaxDirectoryItems, so read it in chunks and stop as soon as the visible limit is reached.
	// Yazi does the same with its scanner: entries are produced until the consumer says stop.
	file, err := os.Open(directory) // #nosec G304 -- path resolved and confined to the project root above
	if err != nil {
		return nil, fmt.Errorf("could not read the folder: %w", err)
	}
	defer file.Close()
	ignore := project.LoadGitIgnore(proj.RealPath)
	result := make([]FileEntry, 0, min(MaxDirectoryItems, directoryReadBatch))
	batchSize := directoryReadBatch
	for len(result) < MaxDirectoryItems {
		batch, readErr := file.ReadDir(batchSize)
		for _, entry := range batch {
			if len(result) >= MaxDirectoryItems {
				break
			}
			path := filepath.Join(directory, entry.Name())
			isDir := entry.IsDir()
			ignored := (isDir && skipWalkDirectory(path, entry.Name())) || gitIgnored(ignore, proj.RealPath, path, isDir)
			// Le cartelle ignorate restano nascoste come giÃ  accade per node_modules e build;
			// i file ignorati restano visibili ma marcati (es. .env, spesso in .gitignore).
			if ignored && isDir && !includeIgnored {
				continue
			}
			// No entry.Info(): name, kind, ignore state and language are everything the tree
			// renders. A stat per entry (bytes, mtime) is what Yazi defers to the size task.
			result = append(result, FileEntry{
				Name:         entry.Name(),
				RelativePath: joinRelative(base, entry.Name()),
				Directory:    isDir,
				Ignored:      ignored,
				Language:     languageForPath(entry.Name()),
			})
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, fmt.Errorf("could not read the folder: %w", readErr)
		}
		if len(batch) == 0 {
			break
		}
		// Folders that are actually large read the following chunks in bigger batches; a small
		// folder never pays for a 1,024-entry slice it does not need.
		batchSize = directoryReadBatchLarge
	}
	sortFileEntries(result)
	return result, nil
}

// sortFileEntries mette le cartelle prima dei file, ciascuno in ordine alfabetico.
func sortFileEntries(entries []FileEntry) {
	slices.SortFunc(entries, func(left, right FileEntry) int {
		if left.Directory != right.Directory {
			if left.Directory {
				return -1
			}
			return 1
		}
		return compareFolded(left.Name, right.Name)
	})
}

// directoryReadBatch is the chunk read at a time from a folder: big enough to amortize the syscall,
// small enough that a huge directory never materializes a DirEntry slice of its own size.
const (
	directoryReadBatch      = 256
	directoryReadBatchLarge = 1024
)

// relativeDirectory is the slash path of directory inside the project root, "" for the root itself.
func relativeDirectory(root, directory string) (string, error) {
	relative, err := filepath.Rel(root, directory)
	if err != nil {
		return "", fmt.Errorf("could not read the folder: %w", err)
	}
	relative = filepath.ToSlash(relative)
	if relative == "." {
		return "", nil
	}
	return strings.TrimSuffix(relative, "/"), nil
}

// joinRelative appends a name to a slash-relative folder path ("" is the root).
func joinRelative(base, name string) string {
	if base == "" {
		return name
	}
	return base + "/" + name
}

// compareFolded orders two names case-insensitively without allocating a lowercase copy on every
// comparison (sort calls this O(n log n) times on a folder with thousands of entries).
func compareFolded(left, right string) int {
	// ASCII fast path: file names are almost always ASCII, and decoding a rune per byte for every
	// sort comparison costs more than the comparison itself.
	index := 0
	for index < len(left) && index < len(right) {
		leftByte, rightByte := left[index], right[index]
		if leftByte >= utf8.RuneSelf || rightByte >= utf8.RuneSelf {
			return compareFoldedUnicode(left[index:], right[index:])
		}
		if leftByte >= 'A' && leftByte <= 'Z' {
			leftByte += 'a' - 'A'
		}
		if rightByte >= 'A' && rightByte <= 'Z' {
			rightByte += 'a' - 'A'
		}
		if leftByte != rightByte {
			if leftByte < rightByte {
				return -1
			}
			return 1
		}
		index++
	}
	switch {
	case len(left) == len(right):
		return 0
	case index == len(left):
		return -1
	default:
		return 1
	}
}

// compareFoldedUnicode is the full case-folding comparison for names with non-ASCII characters.
func compareFoldedUnicode(left, right string) int {
	for left != "" && right != "" {
		leftRune, leftSize := utf8.DecodeRuneInString(left)
		rightRune, rightSize := utf8.DecodeRuneInString(right)
		leftRune, rightRune = unicode.ToLower(leftRune), unicode.ToLower(rightRune)
		if leftRune != rightRune {
			if leftRune < rightRune {
				return -1
			}
			return 1
		}
		left, right = left[leftSize:], right[rightSize:]
	}
	switch {
	case left == "" && right == "":
		return 0
	case left == "":
		return -1
	default:
		return 1
	}
}

// OpenDocument legge un file testuale e crea un'identitÃ  stabile nella sessione indicata.
func (m *DocumentManager) OpenDocument(session Session, relativePath string) (OpenDocument, error) {
	// Without a limit here: images and editable texts check their own, a larger text opens read-only in blocks.
	path, err := m.resolveProjectPathLimit(session.Project, relativePath, math.MaxInt64)
	if err != nil {
		return OpenDocument{}, err
	}
	mediaType, isImage := imageMimeType(path)
	content, dataURL, info, token := "", "", (os.FileInfo)(nil), ""
	isLarge := false
	if isImage {
		dataURL, token, info, err = readImageFile(path)
	} else if info, err = os.Stat(path); err == nil && info.Size() > MaxDocumentBytes {
		isLarge, token, err = true, largefile.Token(info), largefile.CheckText(path)
	} else {
		content, info, token, err = readTextFile(path)
	}
	if err != nil {
		return OpenDocument{}, err
	}
	rel, _ := filepath.Rel(session.Project.RealPath, path)
	documentID := stableDocumentID(session.ID, path)
	language := languageForPath(path)
	if isImage {
		language = "image"
	}
	if isLarge {
		language = largefile.Language
	}
	document := Document{
		ID:           documentID,
		SessionID:    session.ID,
		URI:          fileURI(path),
		Path:         path,
		RelativePath: filepath.ToSlash(rel),
		Name:         filepath.Base(path),
		Language:     language,
		MediaType:    mediaType,
		Version:      1,
		ReadOnly:     isImage || isLarge,
	}
	m.mu.Lock()
	if existing, ok := m.documents[documentID]; ok {
		document.Version = existing.document.Version
	}
	m.documents[documentID] = documentRecord{document: document, diskToken: token}
	m.mu.Unlock()
	return OpenDocument{Document: document, Content: content, DiskToken: token, ModifiedAt: info.ModTime().UTC(), DataURL: dataURL}, nil
}

// SaveDocument scrive atomicamente un buffer e rifiuta sovrascritture di modifiche esterne non confermate.
func (m *DocumentManager) SaveDocument(session Session, documentID DocumentID, content, expectedDiskToken string, force bool) (OpenDocument, error) {
	if int64(len(content)) > MaxDocumentBytes {
		return OpenDocument{}, fmt.Errorf("document too large: limit %d bytes", MaxDocumentBytes)
	}
	m.mu.RLock()
	record, ok := m.documents[documentID]
	m.mu.RUnlock()
	if !ok || record.document.SessionID != session.ID {
		return OpenDocument{}, fmt.Errorf("Code Studio document not found")
	}
	if record.document.ReadOnly {
		return OpenDocument{}, fmt.Errorf("SDK and module cache sources are read-only")
	}
	path, err := m.ResolveProjectPath(session.Project, record.document.Path)
	if err != nil {
		return OpenDocument{}, err
	}
	_, info, currentToken, err := readTextFile(path)
	if err != nil {
		return OpenDocument{}, err
	}
	if !force && expectedDiskToken != "" && currentToken != expectedDiskToken {
		return OpenDocument{}, ErrDocumentConflict
	}
	if err := atomicWriteFile(path, []byte(content), info.Mode().Perm()); err != nil {
		if errors.Is(err, syscall.ENOSPC) {
			return OpenDocument{}, fmt.Errorf("the disk is full: %s was not changed and your edits are still in the editor: %w", record.document.Name, err)
		}
		return OpenDocument{}, err
	}
	savedContent, savedInfo, token, err := readTextFile(path)
	if err != nil {
		return OpenDocument{}, err
	}
	record.document.Version++
	record.document.Dirty = false
	record.diskToken = token
	m.mu.Lock()
	m.documents[documentID] = record
	m.mu.Unlock()
	return OpenDocument{Document: record.document, Content: savedContent, DiskToken: token, ModifiedAt: savedInfo.ModTime().UTC()}, nil
}

// CheckDocument confronta il token noto dal frontend con lo stato corrente del file su disco.
func (m *DocumentManager) CheckDocument(session Session, documentID DocumentID, expectedDiskToken string) (DocumentDiskState, error) {
	m.mu.RLock()
	record, ok := m.documents[documentID]
	m.mu.RUnlock()
	if !ok || record.document.SessionID != session.ID {
		return DocumentDiskState{}, fmt.Errorf("Code Studio document not found")
	}
	if record.document.ReadOnly {
		return DocumentDiskState{DocumentID: documentID, DiskToken: expectedDiskToken}, nil
	}
	path, err := m.ResolveProjectPath(session.Project, record.document.Path)
	if err != nil {
		return DocumentDiskState{}, err
	}
	content, info, token, err := readTextFile(path)
	if err != nil {
		return DocumentDiskState{}, err
	}
	changed := expectedDiskToken != "" && token != expectedDiskToken
	state := DocumentDiskState{DocumentID: documentID, Changed: changed, DiskToken: token, ModifiedAt: info.ModTime().UTC()}
	if changed {
		state.Content = content
	}
	return state, nil
}

// OpenExternalDocument apre in sola lettura un file dell'SDK Go o della module cache, confinato alle radici consentite.
func (m *DocumentManager) OpenExternalDocument(session Session, path string, allowedRoots []string) (OpenDocument, error) {
	realPath, err := resolveExternalPath(path, allowedRoots)
	if err != nil {
		return OpenDocument{}, err
	}
	mediaType, isImage := imageMimeType(realPath)
	content, dataURL, info, token := "", "", (os.FileInfo)(nil), ""
	if isImage {
		dataURL, token, info, err = readImageFile(realPath)
	} else {
		content, info, token, err = readTextFile(realPath)
	}
	if err != nil {
		return OpenDocument{}, err
	}
	language := languageForPath(realPath)
	if isImage {
		language = "image"
	}
	document := Document{
		ID: stableDocumentID(session.ID, realPath), SessionID: session.ID, URI: fileURI(realPath), Path: realPath,
		RelativePath: filepath.ToSlash(realPath), Name: filepath.Base(realPath), Language: language,
		MediaType: mediaType, Version: 1, ReadOnly: true, External: true,
	}
	m.mu.Lock()
	m.documents[document.ID] = documentRecord{document: document, diskToken: token}
	m.mu.Unlock()
	return OpenDocument{Document: document, Content: content, DiskToken: token, ModifiedAt: info.ModTime().UTC(), DataURL: dataURL}, nil
}

// ListExternalDirectory legge un livello di una cartella fuori dal progetto (SDK Go, module cache,
// replace locale), confinata alle radici consentite. RelativePath è il percorso assoluto con "/",
// come per i documenti esterni.
func (m *DocumentManager) ListExternalDirectory(path string, allowedRoots []string) ([]FileEntry, error) {
	directory, err := resolveExternalPath(path, allowedRoots)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(directory) // #nosec G304 -- path confined to the allowed roots above
	if err != nil {
		return nil, fmt.Errorf("could not read the folder: %w", err)
	}
	result := make([]FileEntry, 0, min(len(entries), MaxDirectoryItems))
	for _, entry := range entries[:min(len(entries), MaxDirectoryItems)] {
		full := filepath.Join(directory, entry.Name())
		isDir := entry.IsDir()
		// Un link non è una cartella per ReadDir: si segue qui, poi la sua lettura ripassa dal confine.
		if entry.Type()&os.ModeSymlink != 0 {
			if info, statErr := os.Stat(full); statErr == nil {
				isDir = info.IsDir()
			}
		}
		result = append(result, FileEntry{Name: entry.Name(), RelativePath: filepath.ToSlash(full), Directory: isDir, Language: languageForPath(entry.Name())})
	}
	sortFileEntries(result)
	return result, nil
}

// resolveExternalPath risolve i link di un percorso esterno e lo confina alle radici consentite.
func resolveExternalPath(path string, allowedRoots []string) (string, error) {
	abs, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return "", fmt.Errorf("invalid path: %w", err)
	}
	realPath, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("could not resolve the file: %w", err)
	}
	if !withinAnyRoot(realPath, allowedRoots) {
		return "", fmt.Errorf("the file does not belong to the project, the Go SDK, the module cache or a local replacement")
	}
	return realPath, nil
}

func withinAnyRoot(path string, roots []string) bool {
	for _, root := range roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		resolved, err := filepath.EvalSymlinks(root)
		if err != nil {
			continue
		}
		if ensureWithinRoot(resolved, path) == nil {
			return true
		}
	}
	return false
}

// CloseDocument rilascia il documento indicato senza toccare il file su disco.
// Get restituisce un documento aperto della sessione.
func (m *DocumentManager) Get(sessionID SessionID, documentID DocumentID) (Document, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	record, ok := m.documents[documentID]
	if !ok || record.document.SessionID != sessionID {
		return Document{}, false
	}
	return record.document, true
}

func (m *DocumentManager) CloseDocument(sessionID SessionID, documentID DocumentID) {
	m.mu.Lock()
	if record, ok := m.documents[documentID]; ok && record.document.SessionID == sessionID {
		delete(m.documents, documentID)
	}
	m.mu.Unlock()
}

// CloseSession rilascia tutti i documenti posseduti dalla sessione.
func (m *DocumentManager) CloseSession(sessionID SessionID) {
	m.mu.Lock()
	for id, record := range m.documents {
		if record.document.SessionID == sessionID {
			delete(m.documents, id)
		}
	}
	m.mu.Unlock()
}

// ResolveProjectPath convalida un percorso esistente rispetto alla radice reale del progetto.
func (m *DocumentManager) ResolveProjectPath(project Project, candidate string) (string, error) {
	return m.resolveProjectPathLimit(project, candidate, MaxDocumentBytes)
}

func (m *DocumentManager) resolveProjectPathLimit(project Project, candidate string, limit int64) (string, error) {
	root := project.RealPath
	if root == "" {
		return "", fmt.Errorf("real project root unavailable")
	}
	path := candidate
	if !filepath.IsAbs(path) {
		path = filepath.Join(root, filepath.FromSlash(path))
	}
	abs, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return "", fmt.Errorf("invalid document path: %w", err)
	}
	realPath, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("could not resolve the document: %w", err)
	}
	if err := ensureWithinRoot(root, realPath); err != nil {
		return "", err
	}
	info, err := os.Stat(realPath)
	if err != nil {
		return "", fmt.Errorf("could not read the document: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("the requested path is a folder")
	}
	if info.Size() > limit {
		return "", fmt.Errorf("document too large: limit %d bytes", limit)
	}
	return realPath, nil
}

func (m *DocumentManager) resolveDirectory(project Project, relativePath string) (string, error) {
	candidate := filepath.FromSlash(relativePath)
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(project.RealPath, candidate)
	}
	abs, err := filepath.Abs(filepath.Clean(candidate))
	if err != nil {
		return "", fmt.Errorf("invalid folder path: %w", err)
	}
	realPath, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("could not resolve the folder: %w", err)
	}
	if err := ensureWithinRoot(project.RealPath, realPath); err != nil {
		return "", err
	}
	info, err := os.Stat(realPath)
	if err != nil {
		return "", fmt.Errorf("could not read the folder: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("the requested path is not a folder")
	}
	return realPath, nil
}

func ensureWithinRoot(root, candidate string) error {
	return project.EnsureWithin(root, candidate)
}

// imageMimeType restituisce il MIME di un'immagine supportata dall'anteprima, se il percorso ne ha l'estensione.
func imageMimeType(path string) (string, bool) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return "image/png", true
	case ".jpg", ".jpeg":
		return "image/jpeg", true
	case ".gif":
		return "image/gif", true
	case ".webp":
		return "image/webp", true
	case ".bmp":
		return "image/bmp", true
	case ".ico":
		return "image/x-icon", true
	case ".avif":
		return "image/avif", true
	case ".svg":
		return "image/svg+xml", true
	default:
		return "", false
	}
}

// readImageFile legge un'immagine come data URL base64, con lo stesso limite dei documenti testuali.
func readImageFile(path string) (string, string, os.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", "", nil, fmt.Errorf("could not read the image: %w", err)
	}
	if info.IsDir() {
		return "", "", nil, fmt.Errorf("the path is a folder")
	}
	if info.Size() > MaxDocumentBytes {
		return "", "", nil, fmt.Errorf("image too large: limit %d bytes", MaxDocumentBytes)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", nil, fmt.Errorf("could not read the image: %w", err)
	}
	mime, ok := imageMimeType(path)
	if !ok {
		mime = "application/octet-stream"
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), diskToken(data, info), info, nil
}

// atomicWriteFile salva tramite il core condiviso (file temporaneo + rename con retry su Windows).
func atomicWriteFile(path string, data []byte, mode os.FileMode) error {
	return fileio.AtomicWriteFile(path, data, mode)
}

func stableDocumentID(sessionID SessionID, path string) DocumentID {
	sum := sha256.Sum256([]byte(string(sessionID) + "\x00" + filepath.Clean(path)))
	return DocumentID("document-" + hex.EncodeToString(sum[:12]))
}

func fileURI(path string) string { return lsp.FileURI(path) }

// languageByExtension maps file extensions to bundled Monaco language IDs.
var languageByExtension = map[string]string{
	".go": "go", ".s": "goasm",
	".json": "json", ".jsonc": "json", ".yaml": "yaml", ".yml": "yaml",
	".md": "markdown", ".markdown": "markdown", ".mmd": "mermaid", ".mermaid": "mermaid",
	".html": "html", ".htm": "html", ".tmpl": "html", ".gohtml": "html",
	".css": "css", ".scss": "scss", ".less": "less",
	".js": "javascript", ".mjs": "javascript", ".cjs": "javascript", ".jsx": "javascript",
	".ts": "typescript", ".tsx": "typescript", ".mts": "typescript",
	".xml": "xml", ".xsd": "xml", ".wsdl": "xml", ".svg": "xml",
	".sql": "sql", ".proto": "proto", ".graphql": "graphql", ".gql": "graphql",
	".sh": "shell", ".bash": "shell", ".zsh": "shell",
	".ps1": "powershell", ".psm1": "powershell", ".bat": "bat", ".cmd": "bat",
	".ini": "ini", ".toml": "toml", ".cfg": "ini", ".conf": "ini", ".properties": "properties",
	".gradle": "groovy", ".kts": "kotlin",
	".py": "python", ".rs": "rust", ".java": "java", ".kt": "kotlin",
	".c": "cpp", ".h": "cpp", ".cpp": "cpp", ".hpp": "cpp",
	".tf": "hcl", ".hcl": "hcl", ".lua": "lua", ".rb": "ruby", ".php": "php",
	".dockerfile": "dockerfile", ".mk": "makefile", ".blood": "blood",
	".http": "http", ".rest": "http",
	// MANIFEST.MF di JAR e bundle OSGi: colorazione dedicata in Code Studio.
	".mf": "manifest",
}

func languageForPath(path string) string {
	base := strings.ToLower(filepath.Base(path))
	switch {
	case base == "go.mod" || base == "go.work":
		return "go"
	case base == "go.sum" || base == "go.work.sum":
		return "gosum"
	case base == "cargo.lock" || base == "poetry.lock" || base == "uv.lock":
		return "toml"
	case base == ".env" || strings.HasPrefix(base, ".env."):
		return "ini"
	case base == "dockerfile" || strings.HasPrefix(base, "dockerfile.") || strings.HasSuffix(base, ".dockerfile") || base == "containerfile":
		return "dockerfile"
	case base == "makefile" || base == "gnumakefile" || strings.HasSuffix(base, ".mk"):
		return "makefile"
	}
	if language, ok := languageByExtension[filepath.Ext(base)]; ok {
		return language
	}
	if language, ok := declared.EditorLanguage(base); ok {
		return language
	}
	return "plaintext"
}

func isIgnoredDirectory(name string) bool {
	return project.IgnoredDirectory(name)
}

// skipWalkDirectory Ã¨ il filtro dei walk sul progetto: cartelle sempre escluse piÃ¹ gli output di build
// (target accanto a Cargo.toml/pom.xml, obj accanto a un progetto .NET).
func skipWalkDirectory(path, name string) bool {
	return project.SkipDirectory(filepath.Dir(path), name)
}
