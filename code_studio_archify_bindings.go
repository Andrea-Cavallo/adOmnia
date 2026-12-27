package main

import (
	"context"
	"fmt"

	"github.com/Andrea-Cavallo/adOmnia/internal/archify"
)

// Binding di Archify per Diagram Studio. Il binding resta sottile: installazione, esecuzione
// della CLI e lettura dei risultati vivono in internal/archify e internal/codestudio.
// L'installazione è un'azione esplicita dell'utente: il frontend mostra prima il piano di
// download e passa qui solo la conferma.

// ArchifyStatus dice se Archify e Node.js sono pronti e dove è installato.
func (g *GoIDE) ArchifyStatus() (string, error) {
	status, err := archify.Detect()
	if err != nil {
		return "", err
	}
	return asJSON(status)
}

// ArchifyInstallPlan è il download da mostrare nella conferma.
func (g *GoIDE) ArchifyInstallPlan() (string, error) {
	plan, err := archify.PlanInstall()
	if err != nil {
		return "", err
	}
	return asJSON(plan)
}

// ArchifyInstall scarica la release pinnata di Archify; confirmed deve essere true.
func (g *GoIDE) ArchifyInstall(confirmed bool) (string, error) {
	if !confirmed {
		return "", fmt.Errorf("installing Archify needs explicit confirmation")
	}
	status, err := archify.Install(context.Background())
	if err != nil {
		return "", err
	}
	return asJSON(status)
}

// ArchifyAnalyze esegue l'analisi Archify sul progetto della sessione Code Studio e
// restituisce la receipt con il path del workbench HTML.
func (g *GoIDE) ArchifyAnalyze(ctx context.Context, sessionID string) (string, error) {
	result, err := g.service.ArchifyAnalyze(ctx, sessionID)
	if err != nil {
		return "", err
	}
	return asJSON(result)
}

// ArchifyResultHTML restituisce il workbench HTML dell'ultima analisi della sessione,
// per il pannello in-app di Diagram Studio.
func (g *GoIDE) ArchifyResultHTML(sessionID string) (string, error) {
	return g.service.ArchifyResultHTML(sessionID)
}

// ArchifyOpenResult apre il workbench HTML dell'ultima analisi nel browser predefinito.
func (g *GoIDE) ArchifyOpenResult(sessionID string) error {
	return g.service.ArchifyOpenResult(sessionID)
}
