package main

import (
	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/largefile"
)

// ListDirectory carica un singolo livello dell'albero file.
func (g *GoIDE) ListDirectory(sessionID, relativePath string, includeIgnored bool) ([]codestudio.FileEntry, error) {
	return g.service.ListDirectory(sessionID, relativePath, includeIgnored)
}

// StartDirectoryStream returns the first page of a folder; the rest arrives as a `directory.entries`
// event. The JS side calls it by name (`main.GoIDE.StartDirectoryStream`) and falls back to
// ListDirectory when the runtime does not expose the method.
func (g *GoIDE) StartDirectoryStream(sessionID, relativePath string, includeIgnored bool) (codestudio.DirectoryStreamStart, error) {
	return g.service.StartDirectoryStream(sessionID, relativePath, includeIgnored)
}

// OpenDocument apre un documento testuale o un'immagine confinato al progetto.
func (g *GoIDE) OpenDocument(sessionID, relativePath string) (codestudio.OpenDocument, error) {
	return g.service.OpenDocument(sessionID, relativePath)
}

// ScanLargeFile extends the row index of a text file too large for the editor.
func (g *GoIDE) ScanLargeFile(sessionID, relativePath string, from largefile.Position) (largefile.Index, error) {
	return g.service.ScanLargeFile(sessionID, relativePath, from)
}

// ReadLargeFile returns one block of rows of a text file too large for the editor.
func (g *GoIDE) ReadLargeFile(sessionID, relativePath string, from largefile.Position) (largefile.Block, error) {
	return g.service.ReadLargeFile(sessionID, relativePath, from)
}

// ReadFileDataURL legge un'immagine del progetto come data URL, per gli asset del Markdown.
func (g *GoIDE) ReadFileDataURL(sessionID, relativePath string) (string, error) {
	return g.service.ReadFileDataURL(sessionID, relativePath)
}

// ReadTextFile reads a small UTF-8 configuration file (.taplo.toml, .editorconfig) without opening it.
func (g *GoIDE) ReadTextFile(sessionID, relativePath string) (string, error) {
	return g.service.ReadTextFile(sessionID, relativePath)
}

// SaveDocument salva atomicamente il buffer con protezione dalle modifiche esterne.
func (g *GoIDE) SaveDocument(sessionID, documentID, content, diskToken string, force bool) (codestudio.OpenDocument, error) {
	return g.service.SaveDocument(sessionID, documentID, content, diskToken, force)
}

// CheckDocument rileva cambiamenti su disco senza sovrascrivere il buffer.
func (g *GoIDE) CheckDocument(sessionID, documentID, diskToken string) (codestudio.DocumentDiskState, error) {
	return g.service.CheckDocument(sessionID, documentID, diskToken)
}

// CloseDocument rilascia la risorsa documento indicata.
func (g *GoIDE) CloseDocument(sessionID, documentID string) error {
	return g.service.CloseDocument(sessionID, documentID)
}

// QuickOpen cerca file del progetto con limite dei risultati.
func (g *GoIDE) QuickOpen(sessionID, query string, limit int) ([]codestudio.QuickOpenResult, error) {
	return g.service.QuickOpen(sessionID, query, limit)
}

// CreateFiles crea file nuovi nel progetto, tutti o nessuno.
func (g *GoIDE) CreateFiles(sessionID string, files []codestudio.NewFile) error {
	return g.service.CreateFiles(sessionID, files)
}

// CreateDirectory crea una cartella nel progetto.
func (g *GoIDE) CreateDirectory(sessionID, relativePath string) error {
	return g.service.CreateDirectory(sessionID, relativePath)
}

// MovePath rinomina o sposta un file o una cartella del progetto, senza sovrascrivere.
func (g *GoIDE) MovePath(sessionID, from, to string) error {
	return g.service.MovePath(sessionID, from, to)
}

// DuplicatePath copia un file o una cartella del progetto in un nuovo percorso.
func (g *GoIDE) DuplicatePath(sessionID, from, to string) error {
	return g.service.DuplicatePath(sessionID, from, to)
}

// RevealPath mostra un elemento del progetto nel file manager del sistema.
func (g *GoIDE) RevealPath(sessionID, relativePath string) error {
	return g.service.RevealPath(sessionID, relativePath)
}

// DeletePath elimina un file o una cartella del progetto dopo la conferma nella UI.
func (g *GoIDE) DeletePath(sessionID, relativePath string) error {
	return g.service.DeletePath(sessionID, relativePath)
}

// ListLocalHistory elenca le versioni salvate di un file.
func (g *GoIDE) ListLocalHistory(sessionID, relativePath string) ([]codestudio.HistoryRevision, error) {
	return g.service.ListLocalHistory(sessionID, relativePath)
}

// LocalHistoryContent restituisce il testo di una versione della local history.
func (g *GoIDE) LocalHistoryContent(sessionID, relativePath, revisionID string) (string, error) {
	return g.service.LocalHistoryContent(sessionID, relativePath, revisionID)
}

// WatcherStatus indica se il progetto è osservato per intero o solo in parte.
func (g *GoIDE) WatcherStatus(sessionID string) (codestudio.WatcherStatus, error) {
	return g.service.WatcherStatus(sessionID)
}

// ComparePaths confronta due file di testo o due cartelle del progetto.
func (g *GoIDE) ComparePaths(sessionID, leftRelativePath, rightRelativePath string) (codestudio.PathComparison, error) {
	return g.service.ComparePaths(sessionID, leftRelativePath, rightRelativePath)
}

// UpdateDocumentBuffer sincronizza il buffer non salvato con gopls.
func (g *GoIDE) UpdateDocumentBuffer(sessionID, documentID string, version int, text string) error {
	return g.service.UpdateDocumentBuffer(sessionID, documentID, version, text)
}

// OpenExternalDocument apre in sola lettura un sorgente dell'SDK Go o della module cache.
func (g *GoIDE) OpenExternalDocument(sessionID, path string) (codestudio.OpenDocument, error) {
	return g.service.OpenExternalDocument(sessionID, path)
}
