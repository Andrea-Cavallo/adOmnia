package main

import (
	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/diagrams"
	"github.com/Andrea-Cavallo/adOmnia/internal/flowintel"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/apicontract"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/graph"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/golang"
)

// AnalyzeErrorHandling analizza la gestione degli errori del progetto (richiede un progetto autorizzato).
func (g *GoIDE) AnalyzeErrorHandling(sessionID string) (codestudio.ErrorHandlingReport, error) {
	return g.service.AnalyzeErrorHandling(sessionID)
}

// AnalyzeArchitecture costruisce package graph, call graph, moduli, interfacce ed entry point (progetto autorizzato).
func (g *GoIDE) AnalyzeArchitecture(sessionID string) (codestudio.ArchitectureResult, error) {
	return g.service.AnalyzeArchitecture(sessionID)
}

// WorkspaceGraphSummary costruisce (o riprende dal disco) il Semantic Workspace Graph e ne dà il riassunto.
func (g *GoIDE) WorkspaceGraphSummary(sessionID string, rebuild bool) (codestudio.GraphSummary, error) {
	return g.service.WorkspaceGraphSummary(sessionID, rebuild)
}

// WorkspaceGraph restituisce il Semantic Workspace Graph intero (visualizzazione, export).
func (g *GoIDE) WorkspaceGraph(sessionID string) (graph.Graph, error) {
	return g.service.WorkspaceGraph(sessionID)
}

// DiagramWorkspace normalizza il grafo semantico e i flow in un modello unico per Diagram Studio.
func (g *GoIDE) DiagramWorkspace(sessionID string, refresh bool) (diagrams.WorkspaceAnalysis, error) {
	return g.service.DiagramWorkspace(sessionID, refresh)
}

// GraphImpact: cosa può rompere una modifica alla funzione che contiene relPath:line.
func (g *GoIDE) GraphImpact(sessionID, relPath string, line int) (graph.Impact, error) {
	return g.service.GraphImpact(sessionID, relPath, line)
}

// GraphImpactOf: impatto di un nodo del grafo già noto.
func (g *GoIDE) GraphImpactOf(sessionID, nodeID string) (graph.Impact, error) {
	return g.service.GraphImpactOf(sessionID, nodeID)
}

// GraphSearch cerca nel grafo per nome, filtrando per tipo di nodo.
func (g *GoIDE) GraphSearch(sessionID, query string, kinds []string, limit int) ([]graph.Node, error) {
	return g.service.GraphSearch(sessionID, query, kinds, limit)
}

// SecurityExposures dice da quali route, RPC e topic si raggiunge ogni finding di sicurezza.
func (g *GoIDE) SecurityExposures(sessionID string, locations []codestudio.FindingLocation) ([]codestudio.SecurityExposure, error) {
	return g.service.SecurityExposures(sessionID, locations)
}

// GraphRiskMap è il rischio di modifica di ogni package del progetto.
func (g *GoIDE) GraphRiskMap(sessionID string) (codestudio.GraphRiskMap, error) {
	return g.service.RiskMap(sessionID)
}

// ArchitectureDrift verifica le regole di .adomnia/architecture.json sul workspace graph.
func (g *GoIDE) ArchitectureDrift(sessionID string) (graph.DriftReport, error) {
	return g.service.ArchitectureDrift(sessionID)
}

// CreateArchitectureRules crea .adomnia/architecture.json da un modello, se manca.
func (g *GoIDE) CreateArchitectureRules(sessionID string) (string, error) {
	return g.service.CreateArchitectureRules(sessionID)
}

// CompareArchitecture confronta l'architettura di oggi con un branch, tag o commit.
func (g *GoIDE) CompareArchitecture(sessionID, ref string) (codestudio.ArchitectureDiff, error) {
	return g.service.CompareArchitecture(sessionID, ref)
}

// PackageHeatmap dà fan-in, fan-out e blast radius dei package e gli import del progetto.
func (g *GoIDE) PackageHeatmap(sessionID string) (codestudio.PackageHeatmap, error) {
	return g.service.PackageHeatmap(sessionID)
}

// APIContractDrift confronta route e DTO del codice con il contratto OpenAPI del progetto.
func (g *GoIDE) APIContractDrift(sessionID string) (codestudio.APIContractReport, error) {
	return g.service.APIContractDrift(sessionID)
}

// CompareAPI elenca le modifiche all'API (e quelle che rompono i client) rispetto a un ref Git.
func (g *GoIDE) CompareAPI(sessionID, ref string) ([]apicontract.Issue, error) {
	return g.service.CompareAPI(sessionID, ref)
}

// EventContractDrift confronta producer, consumer e schemi dei messaggi.
func (g *GoIDE) EventContractDrift(sessionID string) (codestudio.EventContractReport, error) {
	return g.service.EventContractDrift(sessionID)
}

// CompareEvents elenca le modifiche ai messaggi prodotti rispetto a un ref Git.
func (g *GoIDE) CompareEvents(sessionID, ref string) ([]apicontract.Issue, error) {
	return g.service.CompareEvents(sessionID, ref)
}

// InspectBinary compila un package main e ne mostra dimensioni, moduli, metadati e asset.
func (g *GoIDE) InspectBinary(sessionID, target string) (golang.BinaryReport, error) {
	return g.service.InspectBinary(sessionID, target)
}

// CompareBinary confronta la dimensione del binario per package con un branch o commit.
func (g *GoIDE) CompareBinary(sessionID, target, ref string) (codestudio.BinaryComparison, error) {
	return g.service.CompareBinary(sessionID, target, ref)
}

// DependencyWhy spiega con `go mod why -m` perché il progetto dipende da un modulo.
func (g *GoIDE) DependencyWhy(sessionID, module string) (codestudio.DependencyWhy, error) {
	return g.service.DependencyWhy(sessionID, module)
}

// SaveRuntimeSnapshot salva un'istantanea runtime in .adomnia/snapshots.
func (g *GoIDE) SaveRuntimeSnapshot(sessionID, label, content string) (string, error) {
	return g.service.SaveRuntimeSnapshot(sessionID, label, content)
}

// ListRuntimeSnapshots elenca le istantanee runtime del progetto.
func (g *GoIDE) ListRuntimeSnapshots(sessionID string) ([]codestudio.RuntimeSnapshotFile, error) {
	return g.service.ListRuntimeSnapshots(sessionID)
}

// LoadRuntimeSnapshot legge un'istantanea runtime.
func (g *GoIDE) LoadRuntimeSnapshot(sessionID, name string) (string, error) {
	return g.service.LoadRuntimeSnapshot(sessionID, name)
}

// StartupAnalysis misura l'avvio di un package main (init, connessioni, porta, health).
func (g *GoIDE) StartupAnalysis(sessionID, target, health string, timeoutSeconds int) (codestudio.StartupReport, error) {
	return g.service.StartupAnalysis(sessionID, target, health, timeoutSeconds)
}

// ShutdownAnalysis avvia un package main, gli manda l'interrupt e osserva l'arresto.
func (g *GoIDE) ShutdownAnalysis(sessionID, target, health string, graceSeconds int) (codestudio.ShutdownReport, error) {
	return g.service.ShutdownAnalysis(sessionID, target, health, graceSeconds)
}

// MemoryModelAt spiega gli archi happens-before della funzione sotto il cursore.
func (g *GoIDE) MemoryModelAt(sessionID, relPath string, line int) (codestudio.MemoryModelReport, error) {
	return g.service.MemoryModelAt(sessionID, relPath, line)
}

// GraphSearchReady cerca nel grafo già pronto, senza ricostruirlo (Search Everywhere).
func (g *GoIDE) GraphSearchReady(sessionID, query string, kinds []string, limit int) ([]graph.Node, error) {
	return g.service.GraphSearchReady(sessionID, query, kinds, limit)
}

// Documentation legge la documentazione dei package Go e dei file .proto del progetto (solo parsing).
func (g *GoIDE) Documentation(sessionID string) (codestudio.DocumentationReport, error) {
	return g.service.Documentation(sessionID)
}

// FlowOverview elenca flow e subflow del progetto (Flow Intelligence).
func (g *GoIDE) FlowOverview(sessionID string, refresh bool) (*flowintel.Overview, error) {
	return g.service.FlowOverview(sessionID, refresh)
}

// FlowSearch filtra i flow per testo e bundle.
func (g *GoIDE) FlowSearch(sessionID, query, bundle string, limit int) ([]flowintel.FlowEntry, error) {
	return g.service.FlowSearch(sessionID, query, bundle, limit)
}

// FlowTrace percorre un flow verso valle, verso monte o entrambi.
func (g *GoIDE) FlowTrace(sessionID, id, direction string, depth int) (*flowintel.Trace, error) {
	return g.service.FlowTrace(sessionID, id, direction, depth)
}

// FlowFindPaths trova i percorsi di esecuzione tra due nodi.
func (g *GoIDE) FlowFindPaths(sessionID, from, to string, depth, limit int) ([]flowintel.Path, error) {
	return g.service.FlowFindPaths(sessionID, from, to, depth, limit)
}

// FlowImpact elenca flow, bundle, servizi ed esterni che una modifica può rompere.
func (g *GoIDE) FlowImpact(sessionID, id string, depth int) (*flowintel.Impact, error) {
	return g.service.FlowImpact(sessionID, id, depth)
}

// FlowExplain spiega un nodo: relazioni, affidabilità e righe di sorgente.
func (g *GoIDE) FlowExplain(sessionID, id string) (*flowintel.Explanation, error) {
	return g.service.FlowExplain(sessionID, id)
}

// FlowRuntime correla il framework Equinox in esecuzione con il grafo dei flow (ACTIVE,
// servizi registrati e consumer). Richiede il runtime già avviato dal Control Center.
func (g *GoIDE) FlowRuntime(sessionID string) (*flowintel.RuntimeEvidence, error) {
	return g.service.FlowRuntime(sessionID)
}
