package main

import (
	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/eclipsepde"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/java"
)

func (g *GoIDE) PreviewQuarkusExtension(sessionID, content, extension string) (string, error) {
	return g.service.PreviewQuarkusExtension(sessionID, content, extension)
}

// PomDependencies elenca le coordinate del pom.xml aperto con le posizioni delle versioni (testo dell'editor).
func (g *GoIDE) PomDependencies(sessionID, content string) ([]java.PomDependency, error) {
	return g.service.PomDependencies(sessionID, content)
}

// PomVersions cerca su Maven Central le versioni stabili delle coordinate indicate (azione esplicita dell'utente).
func (g *GoIDE) PomVersions(sessionID string, current map[string]string) ([]java.VersionInfo, error) {
	return g.service.PomVersions(sessionID, current)
}

// JavaJDKs elenca i JDK installati, quello del progetto e la versione che il progetto richiede.
func (g *GoIDE) JavaJDKs(sessionID string) (codestudio.JavaJDKReport, error) {
	return g.service.JavaJDKs(sessionID)
}

// JavaDependencyTree è l'albero delle dipendenze Maven di un modulo (mvn dependency:tree): lancia Maven.
func (g *GoIDE) JavaDependencyTree(sessionID, module string) ([]java.TreeNode, error) {
	return g.service.JavaDependencyTree(sessionID, module)
}

// JavaLibraries elenca le librerie Java del progetto (External Libraries): per Maven legge il repository
// locale, per Gradle il grafo risolto e la cache Gradle.
func (g *GoIDE) JavaLibraries(sessionID string) (codestudio.JavaLibraries, error) {
	return g.service.JavaLibraries(sessionID)
}

// JavaLibrarySource prepara il codice di una libreria Maven/Gradle dal suo jar dei sorgenti, in sola lettura.
func (g *GoIDE) JavaLibrarySource(sessionID, groupID, artifactID, version string) (codestudio.DependencySource, error) {
	return g.service.JavaLibrarySource(sessionID, groupID, artifactID, version)
}

// DecompileJavaJar decompiles a .jar into a read-only cache and describes it like library sources.
func (g *GoIDE) DecompileJavaJar(sessionID, jar string) (codestudio.DependencySource, error) {
	return g.service.DecompileJavaJar(sessionID, jar)
}

// PreviewJavaDecompilerInstall shows the command that installs the Java decompiler (Vineflower).
func (g *GoIDE) PreviewJavaDecompilerInstall(sessionID string) (codestudio.ServerInstallPreview, error) {
	return g.service.PreviewJavaDecompilerInstall(sessionID)
}

// InstallJavaDecompiler installs Vineflower in adOmnia's tools folder after confirmation.
func (g *GoIDE) InstallJavaDecompiler(sessionID string, confirmed bool) (codestudio.Execution, error) {
	return g.service.InstallJavaDecompiler(sessionID, confirmed)
}

// DownloadJavaLibrarySources scarica il jar dei sorgenti di una libreria (Maven o Gradle, in base al progetto).
func (g *GoIDE) DownloadJavaLibrarySources(sessionID, groupID, artifactID, version string) error {
	return g.service.DownloadJavaLibrarySources(sessionID, groupID, artifactID, version)
}

// JavaOsgiWorkspace elenca i bundle OSGi/PDE del progetto e come si risolvono sulla target platform.
func (g *GoIDE) JavaOsgiWorkspace(sessionID string) (*eclipsepde.WorkspaceReport, error) {
	return g.service.JavaOsgiWorkspace(sessionID)
}

// SetJavaOsgiTarget sceglie la target platform del progetto: cartella di bundle, Eclipse installato o file .target.
func (g *GoIDE) SetJavaOsgiTarget(sessionID, path string) (*eclipsepde.WorkspaceReport, error) {
	return g.service.SetJavaOsgiTarget(sessionID, path)
}

// ReindexJavaOsgiTarget rilegge tutti i manifest della target platform, ignorando la cache.
func (g *GoIDE) ReindexJavaOsgiTarget(sessionID string) (*eclipsepde.WorkspaceReport, error) {
	return g.service.ReindexJavaOsgiTarget(sessionID)
}

// ImportJavaOsgiPlugins copia i progetti plug-in scelti in plugins/ del workspace, così più
// repository convivono nello stesso progetto e si compilano insieme.
func (g *GoIDE) ImportJavaOsgiPlugins(sessionID string, sources []string) (codestudio.OsgiImportResult, error) {
	return g.service.ImportJavaOsgiPlugins(sessionID, sources)
}

// JavaOsgiTychoTarget legge il target platform dichiarato dal pom.xml Tycho del progetto e, con
// create, scrive .adomnia/tycho.target e lo rende attivo.
func (g *GoIDE) JavaOsgiTychoTarget(sessionID string, create bool) (codestudio.OsgiTychoResult, error) {
	return g.service.JavaOsgiTychoTarget(sessionID, create)
}

// CancelJavaOsgiImport ferma l'import in corso: quello che aveva copiato viene rimosso.
func (g *GoIDE) CancelJavaOsgiImport(sessionID string) {
	g.service.CancelJavaOsgiImport(sessionID)
}

// RemoveJavaOsgiPlugin rimuove un bundle importato in plugins/ del workspace, mai un progetto
// dell'utente che sta altrove.
func (g *GoIDE) RemoveJavaOsgiPlugin(sessionID, name string) (*eclipsepde.WorkspaceReport, error) {
	return g.service.RemoveJavaOsgiPlugin(sessionID, name)
}

// PreviewJavaOsgiP2 elenca i repository p2 del file .target attivo, senza rete.
func (g *GoIDE) PreviewJavaOsgiP2(sessionID string) (*eclipsepde.P2Preview, error) {
	return g.service.PreviewJavaOsgiP2(sessionID)
}

// DownloadJavaOsgiP2 scarica i bundle delle location p2 del .target attivo, dopo conferma esplicita.
func (g *GoIDE) DownloadJavaOsgiP2(sessionID string, confirmed bool) (*eclipsepde.P2DownloadResult, error) {
	return g.service.DownloadJavaOsgiP2(sessionID, confirmed)
}

// CancelJavaOsgiP2 interrompe il download p2 in corso del progetto.
func (g *GoIDE) CancelJavaOsgiP2(sessionID string) {
	g.service.CancelJavaOsgiP2(sessionID)
}

// IsJavaOsgiProject dice se il progetto contiene bundle OSGi.
func (g *GoIDE) IsJavaOsgiProject(sessionID string) (bool, error) {
	return g.service.IsJavaOsgiProject(sessionID)
}

// StartJavaOsgiBuild compila i bundle con il compilatore della target platform sulla JVM del progetto.
func (g *GoIDE) StartJavaOsgiBuild(sessionID string) (codestudio.Execution, error) {
	return g.service.StartJavaOsgiBuild(sessionID)
}

// StartJavaOsgiDebug avvia in Equinox con JDWP i bundle (file "") o l'applicazione di un .product/.launch
// e vi collega il debugger Java.
func (g *GoIDE) StartJavaOsgiDebug(sessionID, file string) (codestudio.DebugSessionInfo, error) {
	return g.service.StartJavaOsgiDebug(sessionID, file)
}

// ExportJavaOsgiBundles esporta bundle e feature come jar in dest; con publish ne fa un repository p2.
func (g *GoIDE) ExportJavaOsgiBundles(sessionID, dest string, publish bool) (codestudio.OsgiExportResult, error) {
	return g.service.ExportJavaOsgiBundles(sessionID, dest, publish)
}

// ListJavaOsgiApps elenca i .product e i .launch PDE che avviano un'applicazione Eclipse.
func (g *GoIDE) ListJavaOsgiApps(sessionID string) ([]eclipsepde.AppLaunch, error) {
	return g.service.ListJavaOsgiApps(sessionID)
}

// StartJavaOsgiApp avvia l'applicazione Eclipse di un .product o .launch.
func (g *GoIDE) StartJavaOsgiApp(sessionID, file string) (codestudio.OsgiRunResult, error) {
	return g.service.StartJavaOsgiApp(sessionID, file)
}

// StartJavaOsgiRun avvia i bundle in Equinox sulla JVM del progetto.
func (g *GoIDE) StartJavaOsgiRun(sessionID string) (codestudio.OsgiRunResult, error) {
	return g.service.StartJavaOsgiRun(sessionID)
}

// JavaOsgiExplorer restituisce l'OSGi Control Center: bundle del workspace e della target
// platform con Activator, start level, stato e diagnostica.
func (g *GoIDE) JavaOsgiExplorer(sessionID string) (*eclipsepde.ExplorerReport, error) {
	return g.service.JavaOsgiExplorer(sessionID)
}

// RefreshJavaOsgiExplorer rilegge manifest, indice del target e diagnostica.
func (g *GoIDE) RefreshJavaOsgiExplorer(sessionID string) (*eclipsepde.ExplorerReport, error) {
	return g.service.RefreshJavaOsgiExplorer(sessionID)
}

// JavaOsgiSearch cerca tra nome, Activator, package e testo del manifest.
func (g *GoIDE) JavaOsgiSearch(sessionID, query string, limit int) ([]eclipsepde.SearchHit, error) {
	return g.service.JavaOsgiSearch(sessionID, query, limit)
}

// JavaOsgiBundleDetail spiega un bundle: stato, wiring, diagnostica, impatto e grafo.
func (g *GoIDE) JavaOsgiBundleDetail(sessionID, name string, depth int) (*eclipsepde.BundleDetail, error) {
	return g.service.JavaOsgiBundleDetail(sessionID, name, depth)
}

// JavaOsgiImpact elenca chi dipende da un bundle e cosa verificare prima di cambiarlo.
func (g *GoIDE) JavaOsgiImpact(sessionID, name string) (*eclipsepde.Impact, error) {
	return g.service.JavaOsgiImpact(sessionID, name)
}

// JavaOsgiLookupDependency (Dependency Explorer): chi esporta il package di una classe, chi la
// usa e chi la usa senza dichiararla nel MANIFEST.
func (g *GoIDE) JavaOsgiLookupDependency(sessionID, query string) (*eclipsepde.DependencyLookup, error) {
	return g.service.JavaOsgiLookupDependency(sessionID, query)
}

// JavaOsgiImpactForClass risolve una classe o interfaccia del workspace nel suo bundle e
// ne restituisce l'impatto.
func (g *GoIDE) JavaOsgiImpactForClass(sessionID, class string) (*eclipsepde.Impact, error) {
	return g.service.JavaOsgiImpactForClass(sessionID, class)
}

// JavaOsgiFocusedGraph restituisce il sottografo attorno a un bundle (dipendenze e consumer).
func (g *GoIDE) JavaOsgiFocusedGraph(sessionID, name string, depth int) (*eclipsepde.FocusGraph, error) {
	return g.service.JavaOsgiFocusedGraph(sessionID, name, depth)
}

// CompareJavaOsgiTarget confronta la target platform attiva con un'altra: bundle aggiunti,
// rimossi e cambiati di versione.
func (g *GoIDE) CompareJavaOsgiTarget(sessionID, path string) (*eclipsepde.TargetComparison, error) {
	return g.service.CompareJavaOsgiTarget(sessionID, path)
}

// ImportJavaOsgiJars copia JAR sciolti nella cartella della target platform attiva, dopo conferma.
func (g *GoIDE) ImportJavaOsgiJars(sessionID string, files []string, confirmed bool) (eclipsepde.LooseJarResult, error) {
	return g.service.ImportJavaOsgiJars(sessionID, files, confirmed)
}

// StartJavaOsgiRuntime avvia i bundle in Equinox con la console su una porta locale e
// restituisce lo stato reale del framework (ACTIVE, servizi, start level, tempi di avvio).
func (g *GoIDE) StartJavaOsgiRuntime(sessionID string) (*eclipsepde.RuntimeSnapshot, error) {
	return g.service.StartJavaOsgiRuntime(sessionID)
}

// JavaOsgiRuntimeSnapshot rilegge lo stato del framework in esecuzione.
func (g *GoIDE) JavaOsgiRuntimeSnapshot(sessionID string) (*eclipsepde.RuntimeSnapshot, error) {
	return g.service.JavaOsgiRuntimeSnapshot(sessionID)
}

// StopJavaOsgiRuntime ferma il framework e chiude la console.
func (g *GoIDE) StopJavaOsgiRuntime(sessionID string) error {
	return g.service.StopJavaOsgiRuntime(sessionID)
}

// PomManagedVersions: versioni ereditate da parent e BOM per le dipendenze senza <version>.
func (g *GoIDE) PomManagedVersions(sessionID, relativePath string) (map[string]codestudio.PomManagedVersion, error) {
	return g.service.PomManagedVersions(sessionID, relativePath)
}

// JavaMainClasses elenca le classi lanciabili: JDT LS se pronto, altrimenti la scansione dei sorgenti.
func (g *GoIDE) JavaMainClasses(sessionID string) ([]java.MainClassInfo, error) {
	return g.service.JavaMainClasses(sessionID)
}

// SetJavaJDK sceglie il JDK del progetto (stesso per Run, Debug e Test); "" torna al JDK di sistema.
func (g *GoIDE) SetJavaJDK(sessionID, home string) error {
	return g.service.SetJavaJDK(sessionID, home)
}

// SpringIndex è tutto ciò che si sa di un progetto Spring senza eseguirlo: proprietà di configurazione
// note, valori con il loro profilo, bean, iniezioni ed endpoint. Solo filesystem, senza rete.
func (g *GoIDE) SpringIndex(sessionID string) (java.SpringIndex, error) {
	return g.service.SpringIndex(sessionID)
}

// MyBatisIndex collega i metodi dei mapper agli statement XML (solo analisi dei sorgenti).
func (g *GoIDE) MyBatisIndex(sessionID string) (java.MyBatisIndex, error) {
	return g.service.MyBatisIndex(sessionID)
}

// JavaJVMs elenca le JVM locali (jcmd -l); JavaJVMSample le campiona (jstat -gc).
func (g *GoIDE) JavaJVMs(sessionID string) ([]java.JVMProcess, error) {
	return g.service.JavaJVMs(sessionID)
}

// JavaJVMSample campiona memoria e GC di una JVM locale.
func (g *GoIDE) JavaJVMSample(sessionID string, pid int) (java.JVMHeapSample, error) {
	return g.service.JavaJVMSample(sessionID, pid)
}

// JavaStartJFR avvia una registrazione Java Flight Recorder su una JVM locale.
func (g *GoIDE) JavaStartJFR(sessionID string, pid int) (codestudio.JavaJFRRecording, error) {
	return g.service.JavaStartJFR(sessionID, pid)
}

// JavaStopJFR ferma la registrazione avviata da JavaStartJFR.
func (g *GoIDE) JavaStopJFR(sessionID string, pid int, name string) error {
	return g.service.JavaStopJFR(sessionID, pid, name)
}

// CamelIndex descrive le route Apache Camel del progetto senza eseguirlo.
func (g *GoIDE) CamelIndex(sessionID string) (java.CamelIndex, error) {
	return g.service.CamelIndex(sessionID)
}

// PreviewCamelCatalogInstall mostra il comando che scarica il Camel Catalog della versione del progetto.
func (g *GoIDE) PreviewCamelCatalogInstall(sessionID string) (codestudio.ServerInstallPreview, error) {
	return g.service.PreviewCamelCatalogInstall(sessionID)
}

// InstallCamelCatalog scarica il Camel Catalog nella cartella strumenti dopo la conferma.
func (g *GoIDE) InstallCamelCatalog(sessionID string, confirmed bool) (codestudio.Execution, error) {
	return g.service.InstallCamelCatalog(sessionID, confirmed)
}

// CamelJBangConfiguration propone la run configuration Camel JBang di un progetto di sole route.
func (g *GoIDE) CamelJBangConfiguration(sessionID string) (codestudio.RunConfiguration, error) {
	return g.service.CamelJBangConfiguration(sessionID)
}

// CamelComponent descrive un componente Camel (opzioni, default, documentazione) dal catalogo locale.
func (g *GoIDE) CamelComponent(sessionID, version, scheme string) (java.CamelComponent, error) {
	return g.service.CamelComponent(sessionID, version, scheme)
}

// SpringEndpoints elenca gli endpoint HTTP MVC del progetto (route, metodo, posizione).
func (g *GoIDE) SpringEndpoints(sessionID string) ([]java.SpringEndpoint, error) {
	return g.service.SpringEndpoints(sessionID)
}

// SpringMetadataRefresh indicizza i metadata di configurazione degli jar già scaricati nella repository
// Maven locale. Lavoro pesante, solo su azione esplicita: riprende dalla cache.
func (g *GoIDE) SpringMetadataRefresh(sessionID string, limit int) (java.SpringMetadataReport, error) {
	return g.service.SpringMetadataRefresh(sessionID, limit)
}
