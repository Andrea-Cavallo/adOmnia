package codestudio

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/dap"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/java"
)

// camelCatalogPlan è il download del catalogo della versione Camel del progetto.
func (s *Service) camelCatalogPlan(sessionID string) (ServerInstallPreview, error) {
	index, err := s.CamelIndex(sessionID)
	if err != nil {
		return ServerInstallPreview{}, err
	}
	if !index.Detected {
		return ServerInstallPreview{}, errors.New("this project does not use Apache Camel")
	}
	return java.CamelCatalogInstallPlan(s.toolsRoot, index.CamelVersion())
}

// PreviewCamelCatalogInstall è il comando esatto che scarica il Camel Catalog, per la conferma.
func (s *Service) PreviewCamelCatalogInstall(sessionID string) (ServerInstallPreview, error) {
	return s.camelCatalogPlan(sessionID)
}

// InstallCamelCatalog scarica il catalogo della versione Camel del progetto dopo conferma esplicita, nella
// console Run. Il catalogo è un file di dati: nessun codice del progetto viene eseguito.
func (s *Service) InstallCamelCatalog(sessionID string, confirmed bool) (Execution, error) {
	if !confirmed {
		return Execution{}, errors.New("explicit confirmation required before downloading the Camel catalog")
	}
	session, err := s.session(sessionID)
	if err != nil {
		return Execution{}, err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return Execution{}, errors.New("trust the project before installing tools")
	}
	plan, err := s.camelCatalogPlan(sessionID)
	if err != nil {
		return Execution{}, err
	}
	return s.runInstallPlan(session, plan)
}

// CamelComponent è la scheda di un componente nel catalogo già scaricato (hover e completamento nell'editor).
func (s *Service) CamelComponent(sessionID, version, scheme string) (java.CamelComponent, error) {
	if _, err := s.session(sessionID); err != nil {
		return java.CamelComponent{}, err
	}
	catalog, err := java.LoadCamelCatalog(s.toolsRoot, version)
	if err != nil {
		return java.CamelComponent{}, err
	}
	component := catalog.Component(scheme)
	if component == nil {
		return java.CamelComponent{}, errors.New("unknown Camel component " + scheme)
	}
	return *component, nil
}

// CamelDebugStatus è ciò che serve per collegare il route debugger: adapter installato, JDK adatto, moduli con
// le dipendenze mancanti e le JVM locali a cui collegarsi.
type CamelDebugStatus struct {
	Installed bool                    `json:"installed"`
	JavaError string                  `json:"javaError,omitempty"`
	Modules   []java.CamelDebugModule `json:"modules"`
	JVMs      []java.JVMProcess       `json:"jvms"`
	JVMError  string                  `json:"jvmError,omitempty"`
}

// CamelDebugStatus legge lo stato senza avviare nulla oltre a `jcmd -l` (elenco delle JVM dell'utente).
// SECURITY(F-52849123e5): richiede AuthorizationPermitted perché ListJVMs esegue <javaHome>/bin/jcmd
// con javaHome letto da .adomnia/java.local.json nel progetto (controllato dall'autore del repo).
func (s *Service) CamelDebugStatus(sessionID string) (CamelDebugStatus, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return CamelDebugStatus{}, err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return CamelDebugStatus{}, errors.New("explicitly authorize the tools for this project")
	}
	index, err := s.CamelIndex(sessionID)
	if err != nil {
		return CamelDebugStatus{}, err
	}
	status := CamelDebugStatus{Installed: fileExists(java.CamelDebuggerJar(s.toolsRoot)), Modules: java.CamelDebugReadiness(session.Project.RealPath, index), JVMs: []java.JVMProcess{}}
	if _, err := java.CamelDebugJava(s.projectJavaHome(session.ID)); err != nil {
		status.JavaError = err.Error()
	}
	if jvms, err := java.ListJVMs(s.projectJavaHome(session.ID)); err != nil {
		status.JVMError = err.Error()
	} else {
		status.JVMs = jvms
	}
	return status, nil
}

// PreviewCamelDebuggerInstall è il comando esatto che scarica il Camel Debug Adapter, per la conferma.
func (s *Service) PreviewCamelDebuggerInstall(sessionID string) (ServerInstallPreview, error) {
	if _, err := s.session(sessionID); err != nil {
		return ServerInstallPreview{}, err
	}
	return java.CamelDebuggerInstallPlan(s.toolsRoot)
}

// InstallCamelDebugger scarica il Camel Debug Adapter dopo conferma esplicita, nella console Run.
func (s *Service) InstallCamelDebugger(sessionID string, confirmed bool) (Execution, error) {
	if !confirmed {
		return Execution{}, errors.New("explicit confirmation required before downloading the Camel debugger")
	}
	session, err := s.session(sessionID)
	if err != nil {
		return Execution{}, err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return Execution{}, errors.New("trust the project before installing tools")
	}
	plan, err := java.CamelDebuggerInstallPlan(s.toolsRoot)
	if err != nil {
		return Execution{}, err
	}
	return s.runInstallPlan(session, plan)
}

// CamelDebugSetup prepara l'aggiunta di camel-debug al build file del modulo come anteprima (nessuna scrittura).
func (s *Service) CamelDebugSetup(sessionID, moduleRoot string) (WorkspaceChange, error) {
	status, err := s.CamelDebugStatus(sessionID)
	if err != nil {
		return WorkspaceChange{}, err
	}
	session, err := s.session(sessionID)
	if err != nil {
		return WorkspaceChange{}, err
	}
	for _, module := range status.Modules {
		if module.Root == moduleRoot {
			return java.CamelDebugSetupChange(session.Project.RealPath, module)
		}
	}
	return WorkspaceChange{}, fmt.Errorf("%q is not a Camel module of this project", moduleRoot)
}

// StartCamelDebug collega il route debugger a una JVM Camel in esecuzione (PID locale o URL JMX). Solo i
// file con route ricevono breakpoint: l'adapter abbina i nodi per riga senza guardare il file.
func (s *Service) StartCamelDebug(sessionID string, target java.CamelDebugTarget) (DebugSessionInfo, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return DebugSessionInfo{}, err
	}
	if session.Project.Authorization != AuthorizationPermitted {
		return DebugSessionInfo{}, errors.New("explicitly authorize the tools for this project")
	}
	jar := java.CamelDebuggerJar(s.toolsRoot)
	if !fileExists(jar) {
		return DebugSessionInfo{}, errors.New("install the Camel route debugger first (Java → Camel Routes… → Debug routes)")
	}
	javaBinary, err := java.CamelDebugJava(s.projectJavaHome(session.ID))
	if err != nil {
		return DebugSessionInfo{}, err
	}
	index, err := s.CamelIndex(sessionID)
	if err != nil {
		return DebugSessionInfo{}, err
	}
	routeFiles := make([]string, 0, len(index.Routes))
	for _, route := range index.Routes {
		routeFiles = append(routeFiles, filepath.Join(session.Project.RealPath, filepath.FromSlash(route.File)))
	}
	spec, err := java.CamelDebugAdapterSpec(javaBinary, jar, target, routeFiles, session.Project.RealPath)
	if err != nil {
		return DebugSessionInfo{}, err
	}
	s.seedBreakpoints(session)
	return s.debug.DebugManager.Start(dap.Launch{SessionID: session.ID, Root: session.Project.RealPath, Spec: spec})
}

// CamelJBangConfiguration propone la run configuration Camel JBang di un progetto di sole route (nessun build
// file). Non la salva: lo fa la UI, così compare tra le configurazioni del progetto.
func (s *Service) CamelJBangConfiguration(sessionID string) (RunConfiguration, error) {
	session, err := s.session(sessionID)
	if err != nil {
		return RunConfiguration{}, err
	}
	index, err := s.CamelIndex(sessionID)
	if err != nil {
		return RunConfiguration{}, err
	}
	config, err := java.CamelJBangConfiguration(session.Project.RealPath, index)
	if err != nil {
		return RunConfiguration{}, err
	}
	config.SessionID = session.ID
	return fromCoreConfiguration(config), nil
}
