package codestudio

import (
	"context"
	"fmt"
	"path/filepath"
	"time"
)

// DetectToolchain rileva Go soltanto in risposta a un'azione esplicita.
func (s *Service) DetectToolchain(sessionID string) (ToolchainInfo, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return ToolchainInfo{}, err
	}
	info := s.toolchain.Detect(session.ID, session.Project.RealPath)
	s.emit("toolchain.detected", session.ID, string(session.ID), info)
	if info.Available && !info.Cached {
		_ = s.saveState()
	}
	return info, nil
}

// EnsureToolchain detects Go once in an authorized project that has not looked for it yet. A missing Go is not
// an error here: whoever needs it says so.
func (s *Service) EnsureToolchain(sessionID string) error {
	session, err := s.session(sessionID)
	if err != nil {
		return err
	}
	if _, detected := s.toolchain.LastDetected(session.ID); detected || session.Project.Authorization != AuthorizationPermitted {
		return nil
	}
	_, err = s.DetectToolchain(sessionID)
	return err
}

// ConfigureToolchain registra una configurazione runtime convalidata per la sessione.
func (s *Service) ConfigureToolchain(sessionID string, config ToolchainConfiguration) error {
	if _, err := s.session(sessionID); err != nil {
		return err
	}
	if err := s.toolchain.Configure(SessionID(sessionID), config); err != nil {
		return err
	}
	return s.saveState()
}

// RestoreToolBinaries applies the tool paths saved for a remote host without validating them: detection reports
// one that is gone, and nothing falls back to another binary. Empty means automatic search.
func (s *Service) RestoreToolBinaries(sessionID, goBinary, gopls, dlv string) error {
	session, err := s.session(sessionID)
	if err != nil {
		return err
	}
	s.toolchain.RestoreBinary(session.ID, goBinary)
	s.goplsMu.Lock()
	s.goplsBinaries[session.ID], s.delveBinaries[session.ID] = gopls, dlv
	s.goplsMu.Unlock()
	return nil
}

// ToolchainSettings restituisce la configurazione del progetto e quella globale per l'editor della toolchain.
func (s *Service) ToolchainSettings(sessionID string) (ToolchainSettings, error) {
	if _, err := s.session(sessionID); err != nil {
		return ToolchainSettings{}, err
	}
	return s.toolchain.Settings(SessionID(sessionID)), nil
}

// ConfigureGlobalToolchain imposta la toolchain predefinita dei progetti senza configurazione propria.
func (s *Service) ConfigureGlobalToolchain(config ToolchainConfiguration) error {
	if err := s.restore(); err != nil {
		return err
	}
	if err := s.toolchain.ConfigureGlobal(config); err != nil {
		return err
	}
	return s.saveState()
}

// UseGlobalToolchain elimina la configurazione del progetto: la sessione torna alla toolchain globale.
func (s *Service) UseGlobalToolchain(sessionID string) error {
	if _, err := s.session(sessionID); err != nil {
		return err
	}
	s.toolchain.ResetSession(SessionID(sessionID))
	return s.saveState()
}

// ListToolchainReleases legge su richiesta le versioni ufficiali compatibili con la piattaforma.
func (s *Service) ListToolchainReleases(sessionID string) ([]ToolchainRelease, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return nil, err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return nil, fmt.Errorf("explicitly authorize the tools before accessing the network")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return s.installer.ListReleases(ctx)
}

// ListInstalledToolchains restituisce le versioni Go locali gestite da adOmnia.
func (s *Service) ListInstalledToolchains(sessionID string) ([]InstalledToolchain, error) {
	if _, err := s.session(sessionID); err != nil {
		return nil, err
	}
	return s.installer.ListInstalled()
}

// InstallToolchain avvia un download ufficiale soltanto dopo conferma esplicita.
func (s *Service) InstallToolchain(request InstallToolchainRequest) (ToolchainInstallation, error) {
	session, err := s.session(string(request.SessionID))
	if err != nil {
		return ToolchainInstallation{}, err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return ToolchainInstallation{}, fmt.Errorf("explicitly authorize the tools before installing")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	releases, err := s.installer.ListReleases(ctx)
	cancel()
	if err != nil {
		return ToolchainInstallation{}, err
	}
	var selected ToolchainRelease
	for _, release := range releases {
		if release.Version == request.Version {
			selected = release
			break
		}
	}
	if selected.Version == "" {
		return ToolchainInstallation{}, fmt.Errorf("Go version not in the official catalog")
	}
	return s.installer.Start(request, selected, func(binary string, installErr error) {
		if installErr != nil || !request.Activate {
			return
		}
		_ = s.configureInstalledToolchain(SessionID(request.SessionID), binary)
	})
}

// CancelToolchainInstall annulla il download o l'estrazione indicati.
func (s *Service) CancelToolchainInstall(installID string) error {
	return s.installer.Cancel(installID)
}

// SelectInstalledToolchain seleziona una versione locale per la sessione senza modificare il PATH globale.
func (s *Service) SelectInstalledToolchain(sessionID, version string) error {
	if _, err := s.session(sessionID); err != nil {
		return err
	}
	installed, err := s.installer.ListInstalled()
	if err != nil {
		return err
	}
	for _, candidate := range installed {
		if candidate.Version == version {
			return s.configureInstalledToolchain(SessionID(sessionID), candidate.GoBinary)
		}
	}
	return fmt.Errorf("installed Go toolchain not found")
}

func (s *Service) configureInstalledToolchain(sessionID SessionID, binary string) error {
	config := s.toolchain.Configuration(sessionID)
	config.GoBinary = binary
	if config.Environment == nil {
		config.Environment = make(map[string]string)
	}
	config.Environment["GOROOT"] = filepath.Dir(filepath.Dir(binary))
	config.Environment["GOTOOLCHAIN"] = "local"
	if err := s.toolchain.Configure(sessionID, config); err != nil {
		return err
	}
	return s.saveState()
}

// RemoveInstalledToolchain elimina una versione non in uso dopo conferma esplicita.
func (s *Service) RemoveInstalledToolchain(version string, confirmed bool) error {
	installed, err := s.installer.ListInstalled()
	if err != nil {
		return err
	}
	for _, candidate := range installed {
		if candidate.Version == version && s.toolchain.UsesBinary(candidate.GoBinary) {
			return fmt.Errorf("the toolchain is selected by a session: choose another one before removing it")
		}
	}
	return s.installer.Remove(version, confirmed)
}
