package codestudio

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/Andrea-Cavallo/adOmnia/internal/archify"
)

// Diagram Studio può disegnare la codebase con Archify oltre che con l'analizzatore
// interno: qui si risolve la sessione, si verifica la trust del progetto e si delega la
// CLI al package archify. L'output sta nella cartella .adomnia del progetto, già esclusa
// dalle scansioni (path_compare.go), come gli snapshot runtime.

// archifyOutDir è la cartella di output di Archify dentro il workspace del progetto.
func archifyOutDir(root string) string {
	return filepath.Join(root, ".adomnia", "archify")
}

// archifyRoot risolve la sessione e restituisce la root del progetto, solo se trusted.
func (s *Service) archifyRoot(sessionID string) (string, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return "", err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return "", errors.New("Trust this project in Code Studio first: the analysis only runs for a trusted project")
	}
	return session.Project.RealPath, nil
}

// ArchifyAnalyze esegue l'analisi Archify sulla root del progetto della sessione e
// restituisce la receipt con il path del workbench HTML interattivo.
func (s *Service) ArchifyAnalyze(ctx context.Context, sessionID string) (archify.Result, error) {
	root, err := s.archifyRoot(sessionID)
	if err != nil {
		return archify.Result{}, err
	}
	return archify.Analyze(ctx, root, archifyOutDir(root))
}

// ArchifyResultHTML legge il workbench HTML dell'ultima analisi della sessione.
func (s *Service) ArchifyResultHTML(sessionID string) (string, error) {
	root, err := s.archifyRoot(sessionID)
	if err != nil {
		return "", err
	}
	return archify.ResultHTML(archifyOutDir(root))
}

// ArchifyOpenResult apre il workbench HTML dell'ultima analisi nel browser predefinito.
func (s *Service) ArchifyOpenResult(sessionID string) error {
	root, err := s.archifyRoot(sessionID)
	if err != nil {
		return err
	}
	return archify.OpenResult(archifyOutDir(root))
}
