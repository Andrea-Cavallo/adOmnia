package java

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/dap"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/langserver"
	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

// Route debugger Camel: il Camel Debug Adapter ufficiale (camel-tooling, Apache-2.0) parla DAP su stdio e si
// collega al Backlog Debugger della JVM via JMX. Si ferma sui nodi della route (from, process, to…) e mostra
// Exchange, body, header, property e variable. L'app deve avere camel-debug sul classpath.

const (
	camelDAPVersion = "1.10.0"
	camelDAPTask    = "camel-debugger"
	camelDAPFolder  = "camel-dap"
	// CamelDebugMinJava è il JDK minimo che esegue l'adapter (compilato con release 17).
	CamelDebugMinJava = 17
)

var (
	camelDAPName = "camel-dap-server-" + camelDAPVersion + ".jar"
	// Il blocco dependencies di primo livello (quello di buildscript è indentato e non corrisponde).
	gradleDependenciesRE = regexp.MustCompile(`(?m)^dependencies\s*\{`)
)

// CamelDebuggerJar è dove si trova l'adapter nella cartella strumenti di adOmnia.
func CamelDebuggerJar(toolsRoot string) string {
	return filepath.Join(toolsRoot, camelDAPFolder, camelDAPVersion, camelDAPName)
}

// CamelDebuggerInstallPlan è l'unico download visibile dell'adapter, versione fissata, da Maven Central.
func CamelDebuggerInstallPlan(toolsRoot string) (lsp.InstallPlan, error) {
	if toolsRoot == "" {
		return lsp.InstallPlan{}, errors.New("adOmnia tools folder not configured")
	}
	folder := filepath.Dir(CamelDebuggerJar(toolsRoot))
	url := mavenCentralBase + "/com/github/camel-tooling/camel-dap-server/" + camelDAPVersion + "/" + camelDAPName
	chain := fmt.Sprintf("curl -fL --retry 2 -o %s %s", camelDAPName, url)
	executable, arguments := shellCommand(chain)
	return lsp.InstallPlan{
		Task: camelDAPTask, Title: "Install the Camel route debugger?", Label: "Installing Camel debugger…",
		Note:    "Downloads the Camel Debug Adapter " + camelDAPVersion + " (camel-tooling, Apache-2.0, about 8 MB) from Maven Central into adOmnia's tools folder. It stops a running Camel application on route nodes and shows the Exchange (body, headers, properties). It runs on JDK " + strconv.Itoa(CamelDebugMinJava) + "+ and talks to your application only through local JMX. The output appears in the Run console.",
		Command: chain, Executable: executable, Arguments: arguments, Directory: folder,
		Prepare:   func() error { return os.MkdirAll(folder, 0o755) },
		Languages: []string{ID},
	}, nil
}

// CamelDebugTarget è la JVM a cui collegarsi: un PID locale (JMX locale via Attach API) o un URL JMX.
type CamelDebugTarget struct {
	PID     int    `json:"pid,omitzero"`
	JMXURL  string `json:"jmxUrl,omitempty"`
	Display string `json:"display,omitempty"`
}

// CamelDebugAdapterSpec descrive la sessione: `java -jar camel-dap-server.jar` su stdio, poi `attach`.
// routeFiles sono i file con route Camel (assoluti): solo i loro breakpoint arrivano all'adapter, che abbina
// i nodi per numero di riga senza guardare il file.
func CamelDebugAdapterSpec(javaBinary, jar string, target CamelDebugTarget, routeFiles []string, workingDirectory string) (dap.AdapterSpec, error) {
	if javaBinary == "" || jar == "" {
		return dap.AdapterSpec{}, errors.New("the Camel debugger needs a JDK and the adapter jar")
	}
	arguments := map[string]any{}
	title := "Camel routes"
	switch {
	case target.PID > 0:
		arguments["attach_pid"] = strconv.Itoa(target.PID)
		title = fmt.Sprintf("Camel routes · pid %d", target.PID)
	case strings.HasPrefix(target.JMXURL, "service:jmx:"):
		arguments["attach_jmx_url"] = target.JMXURL
		title = "Camel routes · " + target.JMXURL
	default:
		return dap.AdapterSpec{}, errors.New("choose a running Camel JVM (a PID) or a JMX URL (service:jmx:…)")
	}
	if target.Display != "" {
		title = "Camel routes · " + target.Display
	}
	accepted := map[string]bool{}
	for _, file := range routeFiles {
		accepted[normalizedSource(file)] = true
	}
	return dap.AdapterSpec{
		AdapterID: "apache.camel", Executable: javaBinary, Arguments: []string{"-jar", jar},
		WorkingDirectory: workingDirectory, Transport: dap.Stdio, Detach: true, ResumeBeforeDetach: true, Title: title,
		Launch:        func(string) (string, map[string]any) { return "attach", arguments },
		AcceptsSource: func(path string) bool { return accepted[normalizedSource(path)] },
		ExplainError: func(err error) error {
			return fmt.Errorf("%w. The application needs Camel 3.16+ and camel-debug on the classpath (Java → Camel Routes… → Debug routes checks it)", err)
		},
	}, nil
}

func normalizedSource(path string) string {
	return strings.ToLower(filepath.ToSlash(filepath.Clean(path)))
}

// CamelDebugJava sceglie il JDK che esegue l'adapter: quello del progetto se è almeno 17, altrimenti il più
// recente installato che lo sia.
func CamelDebugJava(projectHome string) (string, error) {
	if projectHome != "" {
		if major := Major(releaseVersion(projectHome)); major >= CamelDebugMinJava {
			return javaBinaryIn(projectHome), nil
		}
	}
	for _, jdk := range DiscoverJDKs() {
		if jdk.Available && jdk.Major >= CamelDebugMinJava && jdk.Binary != "" {
			return jdk.Binary, nil
		}
	}
	return "", fmt.Errorf("the Camel debugger needs JDK %d or newer: install one or select it in Java → JDK", CamelDebugMinJava)
}

func javaBinaryIn(home string) string {
	name := "java"
	if filepath.Separator == '\\' {
		name += ".exe"
	}
	return filepath.Join(home, "bin", name)
}

// CamelDebugDependency è una dipendenza che serve al route debugger e manca al modulo.
type CamelDebugDependency struct {
	GroupID    string `json:"groupId"`
	ArtifactID string `json:"artifactId"`
	// Version è vuota quando un BOM la gestisce già.
	Version string `json:"version,omitempty"`
}

// CamelDebugModule dice se un modulo Camel è pronto per il route debugger.
type CamelDebugModule struct {
	Root      string                 `json:"root"`
	BuildFile string                 `json:"buildFile"`
	Runtime   string                 `json:"runtime"`
	Missing   []CamelDebugDependency `json:"missing"`
}

// camelDebugArtifacts è la dipendenza del debugger per runtime: camel-debug attiva il Backlog Debugger e apre il
// connettore JMX locale che l'adapter usa (verificato su Camel 4.14: non serve altro).
func camelDebugArtifacts(runtime string) []CamelDebugDependency {
	switch runtime {
	case "quarkus":
		return []CamelDebugDependency{{GroupID: "org.apache.camel.quarkus", ArtifactID: "camel-quarkus-debug"}}
	case "spring-boot":
		return []CamelDebugDependency{{GroupID: "org.apache.camel.springboot", ArtifactID: "camel-debug-starter"}}
	}
	return []CamelDebugDependency{{GroupID: "org.apache.camel", ArtifactID: "camel-debug"}}
}

// CamelDebugReadiness controlla, per ogni modulo Camel, le dipendenze del debugger nel build file.
func CamelDebugReadiness(projectRoot string, index CamelIndex) []CamelDebugModule {
	modules := make([]CamelDebugModule, 0, len(index.Modules))
	for _, module := range index.Modules {
		data, err := readLimited(filepath.Join(projectRoot, filepath.FromSlash(module.BuildFile)))
		if err != nil {
			continue
		}
		text := string(data)
		managed := camelVersionManaged(text)
		ready := CamelDebugModule{Root: module.Root, BuildFile: module.BuildFile, Runtime: module.Runtime, Missing: []CamelDebugDependency{}}
		for _, dependency := range camelDebugArtifacts(module.Runtime) {
			if strings.Contains(text, dependency.ArtifactID) {
				continue
			}
			// Camel Quarkus ha una numerazione sua (3.x) diversa da Camel (4.x): la versione la dà sempre il BOM di
			// Quarkus, mai quella di Camel.
			if !managed && module.Runtime != "quarkus" {
				dependency.Version = module.Version
			}
			ready.Missing = append(ready.Missing, dependency)
		}
		modules = append(modules, ready)
	}
	return modules
}

// camelVersionManaged è vero se un BOM (Camel, Camel Spring Boot, Quarkus) dà la versione alle dipendenze Camel.
func camelVersionManaged(buildFile string) bool {
	for _, bom := range []string{"camel-bom", "camel-spring-boot-bom", "camel-spring-boot-dependencies", "quarkus-camel-bom", "quarkus-bom", "camel-quarkus-bom", "platform("} {
		if strings.Contains(buildFile, bom) {
			return true
		}
	}
	return false
}

// CamelDebugDependencyEdit restituisce il build file con le dipendenze aggiunte: prima di `</dependencies>` del
// progetto (non quello di dependencyManagement) in un pom, nel blocco `dependencies {` di Gradle. Il resto del
// file resta identico; l'host lo mostra come diff prima di scriverlo.
func CamelDebugDependencyEdit(buildFile, content string, missing []CamelDebugDependency) (string, error) {
	if len(missing) == 0 {
		return content, nil
	}
	if strings.HasSuffix(buildFile, "pom.xml") {
		return insertPomDependencies(content, missing)
	}
	return insertGradleDependencies(content, missing, strings.HasSuffix(buildFile, ".kts"))
}

func insertPomDependencies(content string, missing []CamelDebugDependency) (string, error) {
	newline := "\n"
	if strings.Contains(content, "\r\n") {
		newline = "\r\n"
	}
	// Il </dependencies> del progetto è l'ultimo fuori da <dependencyManagement>, <profiles> e dai plugin.
	at := projectDependenciesEnd(content)
	if at < 0 {
		return "", errors.New("the pom.xml has no <dependencies> section at project level: add camel-debug by hand")
	}
	indent := lineIndent(content, at)
	var block strings.Builder
	block.WriteString(indent + "  <!-- Camel route debugger (adOmnia): development only, remove before a production build -->" + newline)
	for _, dependency := range missing {
		block.WriteString(indent + "  <dependency>" + newline)
		block.WriteString(indent + "    <groupId>" + dependency.GroupID + "</groupId>" + newline)
		block.WriteString(indent + "    <artifactId>" + dependency.ArtifactID + "</artifactId>" + newline)
		if dependency.Version != "" {
			block.WriteString(indent + "    <version>" + dependency.Version + "</version>" + newline)
		}
		block.WriteString(indent + "  </dependency>" + newline)
	}
	lineStart := strings.LastIndex(content[:at], "\n") + 1
	return content[:lineStart] + block.String() + content[lineStart:], nil
}

// projectDependenciesEnd è l'indice del `</dependencies>` che chiude le dipendenze del progetto, -1 se non c'è.
func projectDependenciesEnd(content string) int {
	masked := maskSection(content, "dependencyManagement")
	masked = maskSection(masked, "profiles")
	masked = maskSection(masked, "build")
	return strings.LastIndex(masked, "</dependencies>")
}

// maskSection sostituisce con spazi il contenuto di <tag>…</tag>, mantenendo gli indici del testo originale.
func maskSection(content, tag string) string {
	start := strings.Index(content, "<"+tag+">")
	end := strings.Index(content, "</"+tag+">")
	if start < 0 || end < start {
		return content
	}
	return content[:start] + strings.Repeat(" ", end-start) + content[end:]
}

func lineIndent(content string, at int) string {
	lineStart := strings.LastIndex(content[:at], "\n") + 1
	line := content[lineStart:at]
	return line[:len(line)-len(strings.TrimLeft(line, " \t"))]
}

func insertGradleDependencies(content string, missing []CamelDebugDependency, kotlin bool) (string, error) {
	match := gradleDependenciesRE.FindStringIndex(content)
	if match == nil {
		return "", errors.New("the Gradle build has no top-level dependencies { } block: add camel-debug by hand")
	}
	at := match[1]
	var block strings.Builder
	block.WriteString("\n    // Camel route debugger (adOmnia): development only, remove before a production build")
	for _, dependency := range missing {
		coordinate := dependency.GroupID + ":" + dependency.ArtifactID
		if dependency.Version != "" {
			coordinate += ":" + dependency.Version
		}
		if kotlin {
			block.WriteString("\n    implementation(\"" + coordinate + "\")")
		} else {
			block.WriteString("\n    implementation '" + coordinate + "'")
		}
	}
	return content[:at] + block.String() + content[at:], nil
}

// CamelDebugSetupChange è l'aggiunta delle dipendenze mancanti al build file del modulo, come modifica da
// mostrare in anteprima: niente viene scritto finché l'utente non la applica.
func CamelDebugSetupChange(projectRoot string, module CamelDebugModule) (langserver.WorkspaceChange, error) {
	change := langserver.WorkspaceChange{Label: "Add the Camel route debugger to " + module.BuildFile, Files: []langserver.FileChange{}}
	if len(module.Missing) == 0 {
		return change, nil
	}
	path := filepath.Join(projectRoot, filepath.FromSlash(module.BuildFile))
	data, err := readLimited(path)
	if err != nil {
		return change, fmt.Errorf("cannot read %s: %w", module.BuildFile, err)
	}
	original := string(data)
	updated, err := CamelDebugDependencyEdit(module.BuildFile, original, module.Missing)
	if err != nil {
		return change, err
	}
	endLine, endColumn := langserver.EditorPositionAt(original, len(original))
	change.Files = append(change.Files, langserver.FileChange{
		URI: lsp.FileURI(path), Path: path, RelativePath: module.BuildFile, NewContent: updated, OriginalContent: original,
		Edits: []langserver.EditorTextEdit{{Range: langserver.EditorRange{StartLine: 1, StartColumn: 1, EndLine: endLine, EndColumn: endColumn}, Text: updated}},
	})
	return change, nil
}
