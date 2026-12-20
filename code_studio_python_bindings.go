package main

import (
	"github.com/Andrea-Cavallo/adOmnia/internal/codestudio"
	"github.com/Andrea-Cavallo/adOmnia/internal/languages/python"
)

// PythonLibraries elenca i pacchetti installati nell'ambiente Python (External Libraries), senza eseguire
// l'interprete: legge site-packages e i metadati delle distribuzioni.
func (g *GoIDE) PythonLibraries(sessionID string) (codestudio.LanguageLibraries, error) {
	return g.service.PythonLibraries(sessionID)
}

// PythonLibrarySource prepara il codice di un pacchetto Python installato, in sola lettura.
func (g *GoIDE) PythonLibrarySource(sessionID, name string) (codestudio.DependencySource, error) {
	return g.service.PythonLibrarySource(sessionID, name)
}

// PythonInterpreters elenca gli interpreti Python candidati del progetto; con il progetto
// autorizzato riporta versione e strumenti presenti (pytest, debugpy, basedpyright).
func (g *GoIDE) PythonInterpreters(sessionID string) (codestudio.PythonInterpreterReport, error) {
	return g.service.PythonInterpreters(sessionID)
}
func (g *GoIDE) PythonUnitInterpreters(sessionID, unit string) (codestudio.PythonInterpreterReport, error) {
	return g.service.PythonUnitInterpreters(sessionID, unit)
}

// PythonDependencies elenca le dipendenze dichiarate dalle unità Python, con la versione risolta dal
// lockfile (poetry.lock/uv.lock): i dati della vista delle dipendenze, come per Go e Maven.
func (g *GoIDE) PythonDependencies(sessionID string) ([]codestudio.PythonUnitDependencies, error) {
	return g.service.PythonDependencies(sessionID)
}

// SetPythonInterpreter sceglie l'interprete Python del progetto (unit == "") o di un'unità;
// "" torna all'interpretazione automatica. La scelta resta locale alla macchina.
func (g *GoIDE) SetPythonInterpreter(sessionID, unit, path string) error {
	return g.service.SetPythonInterpreter(sessionID, unit, path)
}

// InstallPythonTool installa uno strumento (debugpy) nell'interprete scelto, con versione
// pinnata e comando visibile, solo dopo conferma esplicita.
func (g *GoIDE) InstallPythonTool(sessionID, interpreter, tool string, confirmed bool) (codestudio.Execution, error) {
	return g.service.InstallPythonTool(sessionID, interpreter, tool, confirmed)
}

// PythonEnvironment descrive l'ambiente dell'unità ("" = progetto) e le azioni esplicite
// disponibili: creare l'ambiente e installare le dipendenze dichiarate.
func (g *GoIDE) PythonEnvironment(sessionID, unit string) (python.EnvironmentPlan, error) {
	return g.service.PythonEnvironment(sessionID, unit)
}

// CreatePythonEnvironment crea `.venv` nell'unità con l'interprete scelto, solo su conferma.
func (g *GoIDE) CreatePythonEnvironment(sessionID, unit, interpreter string, confirmed bool) (codestudio.Execution, error) {
	return g.service.CreatePythonEnvironment(sessionID, unit, interpreter, confirmed)
}

// InstallPythonDependencies installa le dipendenze nell'ambiente dell'unità, solo su conferma.
func (g *GoIDE) InstallPythonDependencies(sessionID, unit string, confirmed bool) (codestudio.Execution, error) {
	return g.service.InstallPythonDependencies(sessionID, unit, confirmed)
}
