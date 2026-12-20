package main

import (
	"context"

	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
)

// SecurityScan analizza offline i file del progetto: segreti e regole statiche di sicurezza.
func (g *GoIDE) SecurityScan(sessionID string) (codestudio.SecurityReport, error) {
	return g.service.SecurityScan(sessionID)
}

// SuppressSecurityFinding sopprime un finding con motivazione (salvata in .adomnia/security.json).
func (g *GoIDE) SuppressSecurityFinding(sessionID string, finding codestudio.SecurityFinding, reason string) error {
	return g.service.SuppressSecurityFinding(sessionID, finding, reason)
}

// UnsuppressSecurityFinding toglie una soppressione registrata dal pannello.
func (g *GoIDE) UnsuppressSecurityFinding(sessionID, fingerprint string) error {
	return g.service.UnsuppressSecurityFinding(sessionID, fingerprint)
}

// SaveSecurityBaseline accetta i finding attuali: le scansioni successive mostrano solo i nuovi.
func (g *GoIDE) SaveSecurityBaseline(sessionID string) (int, error) {
	return g.service.SaveSecurityBaseline(sessionID)
}

// ClearSecurityBaseline rimuove la baseline di sicurezza.
func (g *GoIDE) ClearSecurityBaseline(sessionID string) error {
	return g.service.ClearSecurityBaseline(sessionID)
}

// DetectSonarScanner cerca sonar-scanner per la sessione.
func (g *GoIDE) DetectSonarScanner(sessionID string) (codestudio.SonarScannerInfo, error) {
	return g.service.DetectSonarScanner(sessionID)
}

// ConfigureSonarScanner imposta un binario sonar-scanner personalizzato; vuoto ripristina la ricerca automatica.
func (g *GoIDE) ConfigureSonarScanner(sessionID, binary string) error {
	return g.service.ConfigureSonarScanner(sessionID, binary)
}

// SonarConfigFor restituisce la configurazione SonarQube (senza token) della sessione.
func (g *GoIDE) SonarConfigFor(sessionID string) (codestudio.SonarConfig, error) {
	return g.service.SonarConfigFor(sessionID)
}

// SaveSonarConfig salva server, chiave e percorsi; il token è separato e resta in memoria.
func (g *GoIDE) SaveSonarConfig(sessionID string, config codestudio.SonarConfig) (codestudio.SonarConfig, error) {
	return g.service.SaveSonarConfig(sessionID, config)
}

// SetSonarToken memorizza il token SonarQube in memoria per la sessione (mai persistito).
func (g *GoIDE) SetSonarToken(sessionID, token string) error {
	return g.service.SetSonarToken(sessionID, token)
}

// RunSonarScan esegue sonar-scanner e importa gli issue dalla Web API.
func (g *GoIDE) RunSonarScan(ctx context.Context, sessionID, token string) (codestudio.SonarScanResult, error) {
	return g.service.RunSonarScan(ctx, sessionID, token)
}

// FetchSonarIssues importa gli issue già presenti sul server, senza rieseguire la scansione.
func (g *GoIDE) FetchSonarIssues(ctx context.Context, sessionID, token string) (codestudio.SonarScanResult, error) {
	return g.service.FetchSonarIssues(ctx, sessionID, token)
}

// SaveSonarBaseline registra gli issue attuali come accettati.
func (g *GoIDE) SaveSonarBaseline(ctx context.Context, sessionID, token string) (int, error) {
	return g.service.SaveSonarBaseline(ctx, sessionID, token)
}

// ClearSonarBaseline rimuove la baseline SonarQube.
func (g *GoIDE) ClearSonarBaseline(sessionID string) error {
	return g.service.ClearSonarBaseline(sessionID)
}
