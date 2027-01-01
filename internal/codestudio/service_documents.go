package codestudio

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"time"
	"unicode/utf8"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/largefile"
)

// ListDirectory carica in modo lazy un livello dell'albero del progetto.
func (s *Service) ListDirectory(sessionID, relativePath string, includeIgnored bool) ([]FileEntry, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return nil, err
	}
	// Separato da fileIndexBuild: le letture dell'Explorer e la scansione di Quick Open si contano a parte.
	defer s.noteLoad("explorerList", time.Now())
	return s.documents.ListDirectory(session.Project, relativePath, includeIgnored)
}

// OpenDocument apre un file confinato alla sessione indicata.
func (s *Service) OpenDocument(sessionID, relativePath string) (OpenDocument, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return OpenDocument{}, err
	}
	document, err := s.documents.OpenDocument(session, relativePath)
	if err != nil {
		return OpenDocument{}, err
	}
	// Le immagini non sono testi e i file grandi non hanno contenuto qui: restano fuori dal language server e dalle integrazioni di codice.
	if document.Document.Language != "image" && document.Document.Language != largefile.Language {
		s.lsp.TrackDocument(session, document.Document, document.Content, false)
		s.observeDocuments(func(observer DocumentObserver) { observer.DocumentOpened(session, document.Document, document.Content) })
	}
	s.emit("document.opened", session.ID, string(document.Document.ID), document.Document)
	return document, nil
}

// ScanLargeFile extends the row index of a text file too large for the editor.
func (s *Service) ScanLargeFile(sessionID, relativePath string, from largefile.Position) (largefile.Index, error) {
	path, err := s.largeFilePath(sessionID, relativePath)
	if err != nil {
		return largefile.Index{}, err
	}
	return largefile.Scan(path, from)
}

// ReadLargeFile returns one block of rows of a text file too large for the editor.
func (s *Service) ReadLargeFile(sessionID, relativePath string, from largefile.Position) (largefile.Block, error) {
	path, err := s.largeFilePath(sessionID, relativePath)
	if err != nil {
		return largefile.Block{}, err
	}
	return largefile.Read(path, from)
}

func (s *Service) largeFilePath(sessionID, relativePath string) (string, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return "", err
	}
	return s.documents.resolveProjectPathLimit(session.Project, relativePath, math.MaxInt64)
}

// ReadFileDataURL legge un'immagine del progetto come data URL, senza aprire una tab.
func (s *Service) ReadFileDataURL(sessionID, relativePath string) (string, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return "", err
	}
	path, err := s.documents.ResolveProjectPath(session.Project, relativePath)
	if err != nil {
		return "", err
	}
	if _, ok := imageMimeType(path); !ok {
		return "", fmt.Errorf("the file is not a supported image")
	}
	dataURL, _, _, err := readImageFile(path)
	if err != nil {
		return "", err
	}
	return dataURL, nil
}

// ReadTextFile reads a small UTF-8 text file from the project without opening an editor document.
// It exists for configuration discovery (.taplo.toml, .editorconfig) and keeps the same path
// confinement as the document APIs.
func (s *Service) ReadTextFile(sessionID, relativePath string) (string, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return "", err
	}
	path, err := s.documents.ResolveProjectPath(session.Project, relativePath)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "", fmt.Errorf("%s is not a readable file", relativePath)
	}
	const maxConfigBytes = 256 << 10
	if info.Size() > maxConfigBytes {
		return "", fmt.Errorf("%s is too large to read as configuration", relativePath)
	}
	data, err := os.ReadFile(path) // #nosec G304 -- path resolved and confined by ResolveProjectPath
	if err != nil {
		return "", err
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return "", fmt.Errorf("%s is not a UTF-8 text file", relativePath)
	}
	return string(data), nil
}

// SaveDocument salva un documento con controllo delle modifiche esterne.
func (s *Service) SaveDocument(sessionID, documentID, content, diskToken string, force bool) (OpenDocument, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return OpenDocument{}, err
	}
	s.recordOriginalBeforeSave(session, DocumentID(documentID))
	document, err := s.documents.SaveDocument(session, DocumentID(documentID), content, diskToken, force)
	if err != nil {
		return OpenDocument{}, err
	}
	_ = s.history.Record(session.ID, document.Document.RelativePath, content, "Saved")
	s.lsp.DocumentSaved(session.ID, DocumentID(documentID))
	s.observeDocuments(func(observer DocumentObserver) { observer.DocumentSaved(DocumentID(documentID)) })
	s.emit("document.saved", session.ID, documentID, document.Document)
	return document, nil
}

// CheckDocument rileva modifiche esterne senza sovrascrivere il buffer dell'editor.
func (s *Service) CheckDocument(sessionID, documentID, diskToken string) (DocumentDiskState, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return DocumentDiskState{}, err
	}
	return s.documents.CheckDocument(session, DocumentID(documentID), diskToken)
}

// CloseDocument rilascia un documento già gestito dal frontend.
func (s *Service) CloseDocument(sessionID, documentID string) error {
	if _, err := s.session(sessionID); err != nil {
		return err
	}
	s.documents.CloseDocument(SessionID(sessionID), DocumentID(documentID))
	s.lsp.UntrackDocument(SessionID(sessionID), DocumentID(documentID))
	s.observeDocuments(func(observer DocumentObserver) { observer.DocumentClosed(DocumentID(documentID)) })
	s.emit("document.closed", SessionID(sessionID), documentID, nil)
	return nil
}

// QuickOpen cerca file per percorso con risultati limitati.
func (s *Service) QuickOpen(sessionID, query string, limit int) ([]QuickOpenResult, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return nil, err
	}
	defer s.noteLoad("quickOpen", time.Now())
	return s.documents.QuickOpen(session.Project, query, limit)
}
