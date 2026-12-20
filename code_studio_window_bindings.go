package main

import (
	"fmt"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/codestudiowindow"
)

// OpenSessionWindow sposta il progetto in una finestra Code Studio separata, o
// mette a fuoco quella già aperta. Il frontend chiamante deve aver salvato i
// buffer del progetto: restano nella finestra che li possiede.
func (g *GoIDE) OpenSessionWindow(sessionID string) (string, error) {
	if g.windows == nil {
		return "", fmt.Errorf("runtime desktop non inizializzato")
	}
	sessions, err := g.service.ListSessions()
	if err != nil {
		return "", err
	}
	name := ""
	for _, session := range sessions {
		if string(session.ID) == sessionID {
			name = session.Project.Name
		}
	}
	if name == "" {
		return "", fmt.Errorf("sessione %q non trovata", sessionID)
	}
	windowID, err := codestudiowindow.WindowIDFor(sessionID)
	if err != nil {
		return "", err
	}
	if _, err := g.service.ClaimSessionWindow(sessionID, windowID, true); err != nil {
		return "", err
	}
	if _, err := g.windows.Open(sessionID, name); err != nil {
		g.service.ReleaseWindow(windowID)
		return "", err
	}
	return windowID, nil
}

// ClaimSessionWindow verifica o assegna la proprietà del progetto a una finestra.
func (g *GoIDE) ClaimSessionWindow(sessionID, windowID string, force bool) (codestudio.SessionWindow, error) {
	return g.service.ClaimSessionWindow(sessionID, windowID, force)
}

// ListSessionWindows elenca i progetti aperti in finestre separate.
func (g *GoIDE) ListSessionWindows() []codestudio.SessionWindow {
	return g.service.ListSessionWindows()
}

// FocusSessionWindow porta in primo piano la finestra separata indicata.
func (g *GoIDE) FocusSessionWindow(windowID string) error {
	if g.windows == nil {
		return fmt.Errorf("runtime desktop non inizializzato")
	}
	return g.windows.Focus(windowID)
}

// CloseSessionWindow chiude la finestra separata, con conferma se ha buffer
// non salvati; il progetto torna alla finestra principale.
func (g *GoIDE) CloseSessionWindow(windowID string) error {
	if g.windows == nil {
		return fmt.Errorf("runtime desktop non inizializzato")
	}
	return g.windows.RequestClose(windowID)
}

// ConfirmSessionWindowClose chiude la finestra dopo che ha salvato o scartato i buffer.
func (g *GoIDE) ConfirmSessionWindowClose(windowID string) error {
	if g.windows == nil {
		return fmt.Errorf("runtime desktop non inizializzato")
	}
	return g.windows.ConfirmClose(windowID)
}

// SetWindowDirtyDocumentCount sincronizza i buffer non salvati di una finestra separata.
func (g *GoIDE) SetWindowDirtyDocumentCount(windowID string, count int) {
	if g.windows != nil {
		g.windows.SetDirtyCount(windowID, count)
	}
}

// SelectProjectFolder apre il selettore nativo senza leggere o eseguire il progetto scelto.
func (g *GoIDE) SelectProjectFolder() (string, error) {
	if g.desktop == nil {
		return "", fmt.Errorf("runtime desktop non inizializzato")
	}
	path, err := g.desktop.Dialog.OpenFile().
		CanChooseFiles(false).
		CanChooseDirectories(true).
		SetTitle("Apri progetto Go").
		PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(path), nil
}

// SelectFolder apre il selettore nativo di cartelle con il titolo indicato, senza leggerne il contenuto.
func (g *GoIDE) SelectFolder(title string) (string, error) {
	if g.desktop == nil {
		return "", fmt.Errorf("runtime desktop non inizializzato")
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Scegli una cartella"
	}
	path, err := g.desktop.Dialog.OpenFile().
		CanChooseFiles(false).
		CanChooseDirectories(true).
		SetTitle(title).
		PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(path), nil
}

// SelectFolders apre il selettore nativo di più cartelle con il titolo indicato: è il modo rapido per
// importare in un solo gesto i plug-in sparsi sul disco. Elenco vuoto se l'utente annulla.
func (g *GoIDE) SelectFolders(title string) ([]string, error) {
	if g.desktop == nil {
		return nil, fmt.Errorf("runtime desktop non inizializzato")
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Scegli le cartelle"
	}
	paths, err := g.desktop.Dialog.OpenFile().
		CanChooseFiles(false).
		CanChooseDirectories(true).
		SetTitle(title).
		PromptForMultipleSelection()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(paths))
	for _, path := range paths {
		if trimmed := strings.TrimSpace(path); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out, nil
}

// SelectFile apre il selettore nativo di un file con il filtro indicato (es. "Target definitions", "*.target"),
// senza leggerne il contenuto.
func (g *GoIDE) SelectFile(title, filterLabel, pattern string) (string, error) {
	if g.desktop == nil {
		return "", fmt.Errorf("runtime desktop non inizializzato")
	}
	dialog := g.desktop.Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).SetTitle(strings.TrimSpace(title))
	if pattern = strings.TrimSpace(pattern); pattern != "" {
		dialog = dialog.AddFilter(strings.TrimSpace(filterLabel), pattern)
	}
	path, err := dialog.PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(path), nil
}

// SelectProjectParent apre il selettore nativo per la cartella che conterrà un nuovo progetto.
func (g *GoIDE) SelectProjectParent() (string, error) {
	if g.desktop == nil {
		return "", fmt.Errorf("runtime desktop non inizializzato")
	}
	path, err := g.desktop.Dialog.OpenFile().
		CanChooseFiles(false).
		CanChooseDirectories(true).
		SetTitle("Scegli cartella per il nuovo progetto Go").
		PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(path), nil
}
