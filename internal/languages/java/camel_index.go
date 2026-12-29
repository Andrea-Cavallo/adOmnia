package java

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Limiti della scansione Camel: stessi criteri dell'indice Spring, l'apertura del progetto non aspetta mai.
const (
	maxCamelFiles  = 6_000
	maxCamelFileKB = 512
)

// CamelIndex è ciò che si sa delle integrazioni Apache Camel di un progetto leggendo solo il filesystem:
// nessun build, nessun avvio, nessuna rete. Il sorgente resta la fonte di verità; l'indice lo descrive.
type CamelIndex struct {
	// Detected è falso per un progetto senza Camel: la UI non mostra nulla di Camel.
	Detected    bool              `json:"detected"`
	Modules     []CamelModule     `json:"modules"`
	Routes      []CamelRoute      `json:"routes"`
	Rest        []CamelRest       `json:"rest"`
	Links       []CamelLink       `json:"links"`
	Diagnostics []CamelDiagnostic `json:"diagnostics"`
	// Catalog è il Camel Catalog della versione del progetto: assente se la versione non si risolve.
	Catalog *CamelCatalogState `json:"catalog,omitempty"`
	Skipped int                `json:"skipped,omitzero"`
}

// CamelModule è un modulo Maven/Gradle con Camel tra le dipendenze dichiarate.
type CamelModule struct {
	// Root è la cartella del modulo relativa al progetto ("." per la radice).
	Root      string `json:"root"`
	BuildFile string `json:"buildFile"`
	// Runtime è "spring-boot", "quarkus", "main" o "core" (solo camel-core o componenti).
	Runtime string `json:"runtime"`
	// Version è la versione Camel risolta dal build file (o ereditata dal modulo padre); vuota se non si risolve.
	Version    string   `json:"version,omitempty"`
	Components []string `json:"components,omitempty"`
}

// CamelRoute è una route trovata nei sorgenti, con i suoi passi nell'ordine scritto.
type CamelRoute struct {
	// Key identifica la route nel progetto: due moduli possono avere lo stesso route ID.
	Key         string      `json:"key"`
	ID          string      `json:"id"`
	GeneratedID bool        `json:"generatedId,omitzero"`
	Module      string      `json:"module"`
	DSL         string      `json:"dsl"` // "java" | "yaml" | "xml"
	Template    bool        `json:"template,omitzero"`
	From        string      `json:"from"`
	FromDynamic bool        `json:"fromDynamic,omitzero"`
	Steps       []CamelStep `json:"steps"`
	File        string      `json:"file"`
	Line        int         `json:"line"`
	Column      int         `json:"column"`
}

// CamelStep è un EIP o un endpoint della route. Depth è l'annidamento (rami di choice, corpo di split…).
type CamelStep struct {
	Kind string `json:"kind"`
	// Label è l'argomento come scritto (URI, espressione, bean), accorciato.
	Label string `json:"label,omitempty"`
	// URI è l'endpoint statico del passo, solo quando è risolvibile senza eseguire nulla.
	URI string `json:"uri,omitempty"`
	// Dynamic è vero quando la destinazione si decide a runtime (toD, recipientList, concatenazioni…).
	Dynamic bool `json:"dynamic,omitzero"`
	Depth   int  `json:"depth"`
	Line    int  `json:"line"`
	Column  int  `json:"column"`
}

// CamelRest è un endpoint REST DSL con la route che lo serve.
type CamelRest struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Target string `json:"target,omitempty"`
	// Route è la Key della route consumer di Target, se si risolve.
	Route  string `json:"route,omitempty"`
	Module string `json:"module"`
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
}

// CamelLink collega un passo producer alla route che consuma lo stesso endpoint interno (direct, seda…).
// È un collegamento statico: endpoint dinamici e broker esterni (Kafka, JMS) non producono link certi.
type CamelLink struct {
	From string `json:"from"`
	Step int    `json:"step"`
	To   string `json:"to"`
	URI  string `json:"uri"`
}

// CamelDiagnostic è un problema visibile senza avviare il CamelContext.
type CamelDiagnostic struct {
	Severity string `json:"severity"` // "error" | "warning"
	Message  string `json:"message"`
	Route    string `json:"route,omitempty"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitzero"`
	Column   int    `json:"column,omitzero"`
}

// BuildCamelIndex costruisce l'indice Camel di un progetto. Un progetto senza Camel costa una scansione
// dei soli build file e dei sorgenti che nominano `org.apache.camel`.
func BuildCamelIndex(projectRoot string) CamelIndex {
	index := CamelIndex{}
	sources, buildFiles, configFiles, skipped := camelSources(projectRoot)
	index.Skipped = skipped
	index.Modules = camelModules(projectRoot, buildFiles)
	for _, path := range sources {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		file := relativeToRoot(projectRoot, path)
		module := moduleOf(index.Modules, file)
		var routes []CamelRoute
		var rest []CamelRest
		switch strings.ToLower(filepath.Ext(path)) {
		case ".java":
			routes, rest = parseCamelJava(string(data))
		case ".yaml", ".yml":
			routes, rest = parseCamelYAML(data)
		case ".xml":
			routes, rest = parseCamelXML(data)
		}
		for i := range routes {
			routes[i].File, routes[i].Module = file, module
		}
		for i := range rest {
			rest[i].File, rest[i].Module = file, module
		}
		index.Routes = append(index.Routes, routes...)
		index.Rest = append(index.Rest, rest...)
	}
	resolveCamelPlaceholders(index.Routes, index.Rest, camelPropertiesOf(projectRoot, configFiles, index.Modules))
	assignRouteKeys(index.Routes)
	index.Links, index.Diagnostics = linkCamelRoutes(index.Routes, index.Rest)
	index.Detected = len(index.Modules) > 0 || len(index.Routes) > 0
	if index.Modules == nil {
		index.Modules = []CamelModule{}
	}
	if index.Routes == nil {
		index.Routes = []CamelRoute{}
	}
	return index
}

// camelSources raccoglie i build file e i sorgenti che possono contenere route: Java che importa Camel,
// YAML/XML DSL sotto le risorse o con suffisso `.camel.*`.
func camelSources(projectRoot string) (sources, buildFiles, configFiles []string, skipped int) {
	scanned := 0
	_ = filepath.WalkDir(projectRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if path != projectRoot && (ignoredDirectory(entry.Name()) || depth(projectRoot, path) > maxScanDepth+6) {
				return filepath.SkipDir
			}
			return nil
		}
		// Committed symlinks report their own size and would bypass the caps:
		// refuse non-regular entries (same hardening as the Spring scan).
		if !entry.Type().IsRegular() {
			skipped++
			return nil
		}
		if scanned++; scanned > maxCamelFiles {
			skipped++
			return filepath.SkipAll
		}
		name := entry.Name()
		if name == "pom.xml" || name == "build.gradle" || name == "build.gradle.kts" {
			buildFiles = append(buildFiles, path)
			return nil
		}
		if isSpringConfigFile(name) && inSpringResources(path) && len(configFiles) < maxSpringConfigs {
			info, err := entry.Info()
			if err != nil || info.Size() > maxSpringFileKB<<10 {
				skipped++
				return nil
			}
			configFiles = append(configFiles, path)
			return nil
		}
		if !camelCandidate(path) {
			return nil
		}
		info, err := entry.Info()
		if err != nil || info.Size() > maxCamelFileKB<<10 {
			skipped++
			return nil
		}
		if data, err := readLimited(path); err == nil && mentionsCamel(path, data) {
			sources = append(sources, path)
		}
		return nil
	})
	sort.Strings(sources)
	sort.Strings(buildFiles)
	sort.Strings(configFiles)
	return sources, buildFiles, configFiles, skipped
}

func camelCandidate(path string) bool {
	slashed := filepath.ToSlash(path)
	lower := strings.ToLower(slashed)
	switch {
	case strings.HasSuffix(lower, ".java"):
		return inSpringSources(path)
	case strings.Contains(lower, ".camel."):
		return true
	case strings.HasSuffix(lower, ".yaml") || strings.HasSuffix(lower, ".yml") || strings.HasSuffix(lower, ".xml"):
		return strings.Contains(slashed, "/src/main/resources/") || strings.Contains(slashed, "/src/test/resources/")
	}
	return false
}

func mentionsCamel(path string, data []byte) bool {
	text := string(data)
	switch strings.ToLower(filepath.Ext(path)) {
	case ".java":
		return strings.Contains(text, "org.apache.camel")
	case ".xml":
		return strings.Contains(text, "camel.apache.org/schema") || (strings.Contains(text, "<route") && strings.Contains(text, "<from"))
	default:
		return strings.Contains(text, "from:") && (strings.Contains(text, "route:") || strings.Contains(text, "- from:"))
	}
}

// camelModules legge i build file con Camel. Un modulo figlio senza versione eredita quella del padre più vicino.
func camelModules(projectRoot string, buildFiles []string) []CamelModule {
	var modules []CamelModule
	aggregators := map[string]bool{}
	for _, path := range buildFiles {
		data, err := readLimited(path)
		if err != nil || !strings.Contains(string(data), "org.apache.camel") {
			continue
		}
		root := filepath.ToSlash(filepath.Dir(relativeToRoot(projectRoot, path)))
		if len(modules) > 0 && modules[len(modules)-1].Root == root {
			continue // build.gradle e build.gradle.kts nello stesso modulo
		}
		aggregators[root] = strings.Contains(string(data), "<packaging>pom</packaging>")
		modules = append(modules, camelModuleOf(root, relativeToRoot(projectRoot, path), data))
	}
	for i := range modules {
		if modules[i].Version != "" {
			continue
		}
		if parent, ok := parentModule(modules, modules[i].Root); ok {
			modules[i].Version = parent.Version
		}
	}
	// Un pom aggregatore che porta solo i BOM (Camel, Spring Boot, Quarkus) serve a dare la versione ai figli:
	// non è un'applicazione Camel.
	return slices.DeleteFunc(modules, func(module CamelModule) bool {
		return (module.Runtime == "core" || aggregators[module.Root]) && len(module.Components) == 0 && hasChildModule(modules, module.Root)
	})
}

func hasChildModule(modules []CamelModule, root string) bool {
	return slices.ContainsFunc(modules, func(other CamelModule) bool { return other.Root != root && isUnder(other.Root, root) })
}

func camelModuleOf(root, buildFile string, data []byte) CamelModule {
	text := string(data)
	module := CamelModule{Root: root, BuildFile: buildFile, Runtime: "core"}
	switch {
	case strings.Contains(text, "camel-quarkus"):
		module.Runtime = "quarkus"
	case strings.Contains(text, "org.apache.camel.springboot") || strings.Contains(text, "camel-spring-boot"):
		module.Runtime = "spring-boot"
	case strings.Contains(text, "camel-main"):
		module.Runtime = "main"
	}
	var dependencies []PomDependency
	if strings.HasSuffix(buildFile, "pom.xml") {
		dependencies, _ = ParsePomDependencies(data)
	} else {
		dependencies, _ = ParseGradleDependencies(data)
	}
	components := map[string]bool{}
	for _, dependency := range dependencies {
		if !strings.HasPrefix(dependency.GroupID, "org.apache.camel") {
			continue
		}
		// La versione di camel-quarkus non è quella di Camel: la si usa solo come ultima risorsa.
		if module.Version == "" && dependency.Resolved != "" && !strings.Contains(dependency.GroupID, "quarkus") {
			module.Version = dependency.Resolved
		}
		if name := camelComponentName(dependency.ArtifactID); name != "" {
			components[name] = true
		}
	}
	if module.Version == "" && module.Runtime == "quarkus" {
		module.Version = camelVersionOfQuarkusPlatform(dependencies)
	}
	for name := range components {
		module.Components = append(module.Components, name)
	}
	sort.Strings(module.Components)
	return module
}

// camelComponentName riduce `camel-quarkus-kafka` / `camel-kafka-starter` a "kafka"; esclude BOM e runtime.
func camelComponentName(artifact string) string {
	name := strings.TrimPrefix(artifact, "camel-")
	if name == artifact {
		return ""
	}
	name = strings.TrimPrefix(name, "quarkus-")
	name = strings.TrimSuffix(name, "-starter")
	switch name {
	case "", "bom", "core", "main", "spring-boot", "spring-boot-bom", "spring-boot-dependencies", "dependencies", "parent", "quarkus-bom", "test", "test-junit5", "test-spring-junit5", "junit5",
		"maven-plugin", "debug", "management", "package-maven-plugin", "report-maven-plugin":
		return ""
	}
	return name
}

func parentModule(modules []CamelModule, root string) (CamelModule, bool) {
	best, found := CamelModule{}, false
	for _, candidate := range modules {
		if candidate.Root != root && candidate.Version != "" && isUnder(root, candidate.Root) && (!found || len(candidate.Root) > len(best.Root)) {
			best, found = candidate, true
		}
	}
	return best, found
}

// moduleOf è il modulo Camel più interno che contiene il file; "." se nessuno.
func moduleOf(modules []CamelModule, file string) string {
	best := "."
	for _, module := range modules {
		if isUnder(file, module.Root) && (best == "." || len(module.Root) > len(best)) {
			best = module.Root
		}
	}
	return best
}

func isUnder(path, root string) bool {
	return root == "." || path == root || strings.HasPrefix(path, root+"/")
}

// assignRouteKeys dà a ogni route una chiave stabile per modulo; le route senza routeId ricevono l'ID
// che Camel genererebbe in modo simile (route1, route2… nell'ordine dei file).
func assignRouteKeys(routes []CamelRoute) {
	generated := map[string]int{}
	used := map[string]int{}
	for i := range routes {
		if routes[i].ID == "" {
			generated[routes[i].Module]++
			routes[i].ID = fmt.Sprintf("route%d", generated[routes[i].Module])
			routes[i].GeneratedID = true
		}
		key := routes[i].Module + "#" + routes[i].ID
		if used[key]++; used[key] > 1 {
			key = fmt.Sprintf("%s~%d", key, used[key]) // ID duplicato: la diagnostica lo segnala, la chiave resta unica
		}
		routes[i].Key = key
	}
}

// CamelVersion è la versione Camel del progetto per il catalogo: quella del primo modulo che la risolve.
func (index CamelIndex) CamelVersion() string {
	for _, module := range index.Modules {
		if module.Version != "" {
			return module.Version
		}
	}
	return ""
}

// WithCatalog aggiunge lo stato del catalogo e, se è scaricato, le diagnostiche sugli URI.
func (index CamelIndex) WithCatalog(toolsRoot string) CamelIndex {
	version := index.CamelVersion()
	if !index.Detected || version == "" || !camelVersionRE.MatchString(version) {
		return index
	}
	state := &CamelCatalogState{Version: version}
	if catalog, err := LoadCamelCatalog(toolsRoot, version); err == nil {
		state.Installed, state.Components = true, len(catalog.Components)
		index.Diagnostics = append(slices.Clone(index.Diagnostics), ValidateCamelURIs(index, catalog)...)
	}
	index.Catalog = state
	return index
}

// Le versioni Camel dentro il BOM della piattaforma Quarkus: camel-quarkus ha una numerazione sua (3.x).
var camelVersionInBOM = regexp.MustCompile(`<artifactId>camel-(?:core-engine|api)</artifactId>\s*<version>([^<$]+)</version>`)

// camelVersionOfQuarkusPlatform legge la versione di Camel dal BOM Camel della piattaforma Quarkus già presente
// nella repository Maven locale (dopo il primo build). Nessuna rete: senza il BOM in locale resta vuota.
func camelVersionOfQuarkusPlatform(dependencies []PomDependency) string {
	repository := DefaultSpringRepository()
	if repository == "" {
		return ""
	}
	for _, dependency := range dependencies {
		if (dependency.ArtifactID != "quarkus-camel-bom" && dependency.ArtifactID != "camel-quarkus-bom") || dependency.Resolved == "" || strings.Contains(dependency.Resolved, "$") {
			continue
		}
		pom := filepath.Join(repository, filepath.FromSlash(strings.ReplaceAll(dependency.GroupID, ".", "/")), dependency.ArtifactID, dependency.Resolved, dependency.ArtifactID+"-"+dependency.Resolved+".pom")
		info, err := os.Stat(pom)
		if err != nil || info.Size() > 8<<20 {
			continue
		}
		data, err := os.ReadFile(pom)
		if err != nil {
			continue
		}
		if match := camelVersionInBOM.FindSubmatch(data); match != nil {
			return string(match[1])
		}
	}
	return ""
}
