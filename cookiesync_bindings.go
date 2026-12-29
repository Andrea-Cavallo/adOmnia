package main

import (
	"context"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/cookiesync"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// CookieSyncService is the thin Wails facade for the internal cookie bridge.
// It is not registered in main.go yet: see docs/ISSUES.md for the missing wiring.
type CookieSyncService struct {
	service   *cookiesync.Service
	installer *cookiesync.ExtensionInstaller
	cookies   *cookiesync.WorkspaceCookieStore

	installerMu sync.Mutex
}

// NewCookieSyncService constructs the production adapters and their facade.
func NewCookieSyncService() *CookieSyncService {
	facade := &CookieSyncService{cookies: cookiesync.NewWorkspaceCookieStore()}
	facade.installer = cookiesync.NewExtensionInstaller(dataDir(), Version)
	facade.service = cookiesync.NewService(cookiesync.Dependencies{
		Store:   cookiesync.NewLocalStore(),
		Cookies: facade.cookies,
		Version: Version,
	})
	return facade
}

// StartCookieSync starts the loopback bridge with the supplied wire-compatible
// configuration, including its optional workspaceId.
func (s *CookieSyncService) StartCookieSync(config cookiesync.Config) cookiesync.Status {
	if s == nil || s.service == nil {
		return cookiesync.Status{Error: "cookie sync is unavailable"}
	}
	return s.service.Start(context.Background(), config)
}

// StopCookieSync stops the listener and live extension sessions.
func (s *CookieSyncService) StopCookieSync() cookiesync.Status {
	if s == nil || s.service == nil {
		return cookiesync.Status{}
	}
	return s.service.Stop(context.Background())
}

// CookieSyncStatus returns the current bridge and pairing status.
func (s *CookieSyncService) CookieSyncStatus() cookiesync.Status {
	if s == nil || s.service == nil {
		return cookiesync.Status{Error: "cookie sync is unavailable"}
	}
	return s.service.Status(context.Background())
}

// SetCookieSyncDomains replaces the normalized domain allowlist.
func (s *CookieSyncService) SetCookieSyncDomains(domains []string) cookiesync.Status {
	if s == nil || s.service == nil {
		return cookiesync.Status{Error: "cookie sync is unavailable"}
	}
	return s.service.SetDomains(context.Background(), domains)
}

// SetCookieSyncWorkspace selects the workspace receiving subsequent changes.
func (s *CookieSyncService) SetCookieSyncWorkspace(workspaceID string) cookiesync.Status {
	if s == nil || s.service == nil {
		return cookiesync.Status{}
	}
	return s.service.SetWorkspace(workspaceID)
}

// ApproveCookieSyncPairing approves the matching local pairing prompt.
func (s *CookieSyncService) ApproveCookieSyncPairing(requestID string) cookiesync.Status {
	if s == nil || s.service == nil {
		return cookiesync.Status{Error: "cookie sync is unavailable"}
	}
	return s.service.ApprovePairing(requestID)
}

// DenyCookieSyncPairing denies the matching local pairing prompt.
func (s *CookieSyncService) DenyCookieSyncPairing(requestID string) cookiesync.Status {
	if s == nil || s.service == nil {
		return cookiesync.Status{Error: "cookie sync is unavailable"}
	}
	return s.service.DenyPairing(requestID)
}

// RevokeCookieSyncPairing rotates the capability and disconnects paired browsers.
func (s *CookieSyncService) RevokeCookieSyncPairing() cookiesync.Status {
	if s == nil || s.service == nil {
		return cookiesync.Status{Error: "cookie sync is unavailable"}
	}
	return s.service.RevokePairing(context.Background())
}

// InstallBrowserExtension prepares the embedded extension for browserName.
// It does not claim that a browser was launched or that pairing was performed.
func (s *CookieSyncService) InstallBrowserExtension(browserName string) cookiesync.ExtensionInstallResult {
	if s == nil {
		return cookiesync.ExtensionInstallResult{Browser: browserName, Error: "cookie sync installer is unavailable"}
	}
	installer := s.installerSnapshot()
	if installer == nil {
		return cookiesync.ExtensionInstallResult{Browser: browserName, Error: "cookie sync installer is unavailable"}
	}
	return installer.Install(context.Background(), browserName)
}

// ServiceStartup refreshes only extension copies the user already installed.
func (s *CookieSyncService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	if s == nil {
		return nil
	}
	installer := s.installerSnapshot()
	if installer == nil {
		return nil
	}
	return installer.RefreshInstalled(ctx)
}

// ServiceShutdown releases the bridge and its owned goroutines.
func (s *CookieSyncService) ServiceShutdown() error {
	if s == nil || s.service == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.service.Close(ctx)
}

func (s *CookieSyncService) installerSnapshot() *cookiesync.ExtensionInstaller {
	if s == nil {
		return nil
	}
	s.installerMu.Lock()
	defer s.installerMu.Unlock()
	if s.installer == nil {
		return nil
	}
	snapshot := *s.installer
	return &snapshot
}
