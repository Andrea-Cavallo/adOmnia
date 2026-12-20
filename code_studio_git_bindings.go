package main

import (
	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/git"
)

// PrivateRepoCredentialStatus dice se il gestore credenziali di Git conosce l'host (mai il token).
func (g *GoIDE) PrivateRepoCredentialStatus(host string) (codestudio.PrivateRepoCredential, error) {
	return g.service.PrivateRepoCredentialStatus(host)
}

// SavePrivateRepoCredential affida username e token di un host privato al gestore credenziali di Git.
func (g *GoIDE) SavePrivateRepoCredential(host, username, token string) (codestudio.PrivateRepoCredential, error) {
	return g.service.SavePrivateRepoCredential(host, username, token)
}

// RemovePrivateRepoCredential toglie le credenziali di un host dal gestore credenziali di Git.
func (g *GoIDE) RemovePrivateRepoCredential(host string) error {
	return g.service.RemovePrivateRepoCredential(host)
}

// GoAuthWithGitCredentials è il valore GOAUTH che fa usare a go le credenziali di Git.
func (g *GoIDE) GoAuthWithGitCredentials() string {
	return g.service.GoAuthWithGitCredentials()
}

// TestModuleRegistry prova il primo GOPROXY della sessione (registry interno) con proxy, CA e credenziali.
func (g *GoIDE) TestModuleRegistry(sessionID string) (codestudio.ModuleRegistryCheck, error) {
	return g.service.TestModuleRegistry(sessionID)
}

// VCSStatus legge branch e modifiche del repository Git del progetto, senza operazioni di rete.
func (g *GoIDE) VCSStatus(sessionID string) (codestudio.VCSStatus, error) {
	return g.service.VCSStatus(sessionID)
}
func (g *GoIDE) VCSSelectRepository(sessionID, root string) (codestudio.VCSStatus, error) {
	return g.service.VCSSelectRepository(sessionID, root)
}

// VCSFileAtRevision restituisce il file a una revisione (HEAD per il gutter diff).
func (g *GoIDE) VCSFileAtRevision(sessionID, relativePath, revision string) (string, error) {
	return g.service.VCSFileAtRevision(sessionID, relativePath, revision)
}

// VCSFileHistory elenca i commit che hanno toccato il file.
func (g *GoIDE) VCSFileHistory(sessionID, relativePath string) ([]codestudio.VCSCommit, error) {
	return g.service.VCSFileHistory(sessionID, relativePath)
}

// AffectedTestPackages aggiunge ai package indicati quelli del modulo che li importano (anche nei test).
func (g *GoIDE) AffectedTestPackages(sessionID, moduleDirectory string, packages []string) ([]string, error) {
	return g.service.AffectedTestPackages(sessionID, moduleDirectory, packages)
}

// VCSChangedSymbols elenca le dichiarazioni Go aggiunte, modificate o rimosse rispetto a HEAD.
func (g *GoIDE) VCSChangedSymbols(sessionID string) ([]codestudio.VCSChangedSymbol, error) {
	return g.service.VCSChangedSymbols(sessionID)
}

// VCSPatchLines restituisce le righe Go aggiunte o modificate dal merge-base con base.
func (g *GoIDE) VCSPatchLines(sessionID, base string) (map[string][]git.LineRange, error) {
	return g.service.VCSPatchLines(sessionID, base)
}

// VCSLineHistory elenca i commit che hanno modificato le righe start..end del file.
func (g *GoIDE) VCSLineHistory(sessionID, relativePath string, start, end int) ([]codestudio.VCSCommit, error) {
	return g.service.VCSLineHistory(sessionID, relativePath, start, end)
}

// VCSBlame restituisce autore e commit di ogni riga del file.
func (g *GoIDE) VCSBlame(sessionID, relativePath string) ([]codestudio.VCSBlameLine, error) {
	return g.service.VCSBlame(sessionID, relativePath)
}

// VCSCommitFiles registra solo i file indicati.
func (g *GoIDE) VCSCommitFiles(sessionID, message string, relativePaths []string) (git.CommitResult, error) {
	return g.service.VCSCommitFiles(sessionID, message, relativePaths)
}

// VCSCheckout passa a un branch locale esistente.
func (g *GoIDE) VCSCheckout(sessionID, branch string) error {
	return g.service.VCSCheckout(sessionID, branch)
}

// VCSStage aggiunge o rimuove file dall'index Git.
func (g *GoIDE) VCSStage(sessionID string, relativePaths []string, staged bool) error {
	return g.service.VCSStage(sessionID, relativePaths, staged)
}

// VCSRevert scarta le modifiche dei file selezionati dopo conferma nella UI.
func (g *GoIDE) VCSRevert(sessionID string, relativePaths []string) error {
	return g.service.VCSRevert(sessionID, relativePaths)
}

// VCSPull aggiorna il branch corrente da origin.
func (g *GoIDE) VCSPull(sessionID string) error { return g.service.VCSPull(sessionID) }

// VCSPush pubblica il branch corrente su origin.
func (g *GoIDE) VCSPush(sessionID string) error { return g.service.VCSPush(sessionID) }

// CreateGist pubblica un file tramite GitHub CLI dopo la conferma nel frontend.
func (g *GoIDE) CreateGist(sessionID, relativePath, description string, public bool) (string, error) {
	return g.service.CreateGist(sessionID, relativePath, description, public)
}

// CloneRepository clona un repository Git in parent/<nome> e restituisce la cartella, da aprire come progetto.
func (g *GoIDE) CloneRepository(remoteURL, parent string) (string, error) {
	destination, err := codestudio.CloneDestination(parent, remoteURL)
	if err != nil {
		return "", err
	}
	if err := git.Clone(remoteURL, destination); err != nil {
		return "", err
	}
	return destination, nil
}
