package java

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/lsp"
)

const (
	camelCatalogTask   = "camel-catalog"
	camelCatalogFolder = "camel-catalog"
	camelCatalogPrefix = "org/apache/camel/catalog/components/"
	// Un descrittore di componente pesa pochi KB: oltre questo il file non è quello atteso.
	maxCatalogEntryBytes = 2 << 20
)

// La versione finisce in un URL e in un comando mostrato all'utente: solo numeri e qualificatori semplici.
var camelVersionRE = regexp.MustCompile(`^\d+\.\d+\.\d+([.-][A-Za-z0-9]+)?$`)

// CamelCatalogState dice alla UI se il catalogo della versione del progetto è già in locale.
type CamelCatalogState struct {
	Version   string `json:"version"`
	Installed bool   `json:"installed"`
	// Components è il numero di componenti nel catalogo caricato (0 se non installato).
	Components int `json:"components,omitzero"`
}

// CamelComponent è la scheda di un componente del Camel Catalog: ciò che serve a hover, completamento e validazione.
type CamelComponent struct {
	Scheme       string `json:"scheme"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	Syntax       string `json:"syntax"`
	Deprecated   bool   `json:"deprecated,omitzero"`
	ConsumerOnly bool   `json:"consumerOnly,omitzero"`
	ProducerOnly bool   `json:"producerOnly,omitzero"`
	// Lenient: il componente accetta parametri liberi (http, rest…), quindi un'opzione ignota non è un errore.
	Lenient bool          `json:"lenient,omitzero"`
	Options []CamelOption `json:"options"`
}

// CamelOption è un parametro di endpoint: `path` (parte dell'URI) o `parameter` (dopo `?`).
type CamelOption struct {
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`
	Type        string   `json:"type,omitempty"`
	Required    bool     `json:"required,omitzero"`
	Default     string   `json:"default,omitempty"`
	Description string   `json:"description,omitempty"`
	Enum        []string `json:"enum,omitempty"`
	Deprecated  bool     `json:"deprecated,omitzero"`
	Group       string   `json:"group,omitempty"`
}

// CamelCatalog sono i componenti di una versione di Camel, per schema (alias inclusi).
type CamelCatalog struct {
	Version    string
	Components map[string]*CamelComponent
}

// CamelCatalogJar è dove si trova il jar del catalogo di una versione nella cartella strumenti di adOmnia.
func CamelCatalogJar(toolsRoot, version string) string {
	return filepath.Join(toolsRoot, camelCatalogFolder, version, "camel-catalog-"+version+".jar")
}

// CamelCatalogInstallPlan è l'unico download visibile del catalogo: il jar ufficiale di quella versione,
// da Maven Central, nella cartella strumenti. Nessun sorgente del progetto lascia la macchina.
func CamelCatalogInstallPlan(toolsRoot, version string) (lsp.InstallPlan, error) {
	if toolsRoot == "" {
		return lsp.InstallPlan{}, errors.New("adOmnia tools folder not configured")
	}
	if !camelVersionRE.MatchString(version) {
		return lsp.InstallPlan{}, fmt.Errorf("the Camel version %q cannot be resolved from the build files", version)
	}
	folder := filepath.Dir(CamelCatalogJar(toolsRoot, version))
	name := filepath.Base(CamelCatalogJar(toolsRoot, version))
	url := mavenCentralBase + "/org/apache/camel/camel-catalog/" + version + "/" + name
	chain := fmt.Sprintf("curl -fL --retry 2 -o %s %s", name, url)
	executable, arguments := shellCommand(chain)
	return lsp.InstallPlan{
		Task: camelCatalogTask, Title: "Download the Camel " + version + " catalog?", Label: "Downloading Camel catalog…",
		Note:    "Downloads the official Apache Camel catalog " + version + " (Apache-2.0, a few MB) from Maven Central into adOmnia's tools folder. It describes every component, option and default of this Camel version, so endpoint URIs get documentation, completion and validation offline. The output appears in the Run console.",
		Command: chain, Executable: executable, Arguments: arguments, Directory: folder,
		Prepare:   func() error { return os.MkdirAll(folder, 0o755) },
		Languages: []string{ID},
	}, nil
}

var (
	catalogMu    sync.Mutex
	catalogCache = map[string]catalogEntry{}
)

type catalogEntry struct {
	catalog *CamelCatalog
	size    int64
	modTime int64
}

// LoadCamelCatalog legge il catalogo di una versione dal jar scaricato. Il risultato resta in memoria
// finché il jar non cambia: hover e completamento non riaprono lo zip.
func LoadCamelCatalog(toolsRoot, version string) (*CamelCatalog, error) {
	if !camelVersionRE.MatchString(version) {
		return nil, fmt.Errorf("invalid Camel version %q", version)
	}
	path := CamelCatalogJar(toolsRoot, version)
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("the Camel %s catalog is not downloaded", version)
	}
	catalogMu.Lock()
	defer catalogMu.Unlock()
	if cached, ok := catalogCache[path]; ok && cached.size == info.Size() && cached.modTime == info.ModTime().UnixNano() {
		return cached.catalog, nil
	}
	catalog, err := readCamelCatalog(path, version)
	if err != nil {
		return nil, err
	}
	catalogCache[path] = catalogEntry{catalog: catalog, size: info.Size(), modTime: info.ModTime().UnixNano()}
	return catalog, nil
}

func readCamelCatalog(path, version string) (*CamelCatalog, error) {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("the Camel catalog jar is unreadable (download it again): %w", err)
	}
	defer func() { _ = archive.Close() }() // read-only
	catalog := &CamelCatalog{Version: version, Components: map[string]*CamelComponent{}}
	for _, file := range archive.File {
		if !strings.HasPrefix(file.Name, camelCatalogPrefix) || !strings.HasSuffix(file.Name, ".json") || file.UncompressedSize64 > maxCatalogEntryBytes {
			continue
		}
		component, aliases, err := readCatalogComponent(file)
		if err != nil || component == nil {
			continue // un descrittore illeggibile non toglie gli altri
		}
		catalog.Components[component.Scheme] = component
		for _, alias := range aliases {
			if _, taken := catalog.Components[alias]; !taken {
				catalog.Components[alias] = component
			}
		}
	}
	if len(catalog.Components) == 0 {
		return nil, errors.New("the Camel catalog jar has no component descriptors")
	}
	return catalog, nil
}

type catalogJSON struct {
	Component struct {
		Scheme             string `json:"scheme"`
		AlternativeSchemes string `json:"alternativeSchemes"`
		Title              string `json:"title"`
		Description        string `json:"description"`
		Syntax             string `json:"syntax"`
		Deprecated         bool   `json:"deprecated"`
		ConsumerOnly       bool   `json:"consumerOnly"`
		ProducerOnly       bool   `json:"producerOnly"`
		LenientProperties  bool   `json:"lenientProperties"`
	} `json:"component"`
	Properties map[string]struct {
		Index        int      `json:"index"`
		Kind         string   `json:"kind"`
		Group        string   `json:"group"`
		Required     bool     `json:"required"`
		Type         string   `json:"type"`
		Enum         []string `json:"enum"`
		Deprecated   bool     `json:"deprecated"`
		Description  string   `json:"description"`
		DefaultValue any      `json:"defaultValue"`
	} `json:"properties"`
}

func readCatalogComponent(file *zip.File) (*CamelComponent, []string, error) {
	reader, err := file.Open()
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = reader.Close() }() // read-only
	data, err := io.ReadAll(io.LimitReader(reader, maxCatalogEntryBytes))
	if err != nil {
		return nil, nil, err
	}
	var raw catalogJSON
	if err := json.Unmarshal(data, &raw); err != nil || raw.Component.Scheme == "" {
		return nil, nil, err
	}
	component := &CamelComponent{
		Scheme: raw.Component.Scheme, Title: raw.Component.Title, Description: raw.Component.Description, Syntax: raw.Component.Syntax,
		Deprecated: raw.Component.Deprecated, ConsumerOnly: raw.Component.ConsumerOnly, ProducerOnly: raw.Component.ProducerOnly,
		Lenient: raw.Component.LenientProperties,
	}
	type indexed struct {
		index  int
		option CamelOption
	}
	options := make([]indexed, 0, len(raw.Properties))
	for name, property := range raw.Properties {
		option := CamelOption{Name: name, Kind: property.Kind, Type: property.Type, Required: property.Required, Description: property.Description,
			Enum: property.Enum, Deprecated: property.Deprecated, Group: property.Group}
		if property.DefaultValue != nil {
			option.Default = fmt.Sprint(property.DefaultValue)
		}
		options = append(options, indexed{property.Index, option})
	}
	sort.Slice(options, func(i, j int) bool { return options[i].index < options[j].index })
	for _, item := range options {
		component.Options = append(component.Options, item.option)
	}
	var aliases []string
	for alias := range strings.SplitSeq(raw.Component.AlternativeSchemes, ",") {
		if alias = strings.TrimSpace(alias); alias != "" && alias != component.Scheme {
			aliases = append(aliases, alias)
		}
	}
	return component, aliases, nil
}

// Component è la scheda dello schema (o di un suo alias, `https` → http).
func (c *CamelCatalog) Component(scheme string) *CamelComponent {
	if c == nil {
		return nil
	}
	return c.Components[strings.ToLower(scheme)]
}

// ValidateCamelURIs confronta gli endpoint statici dell'indice con il catalogo della versione del progetto:
// componente sconosciuto o deprecato, opzione che il componente non ha, valore fuori dall'enumerazione.
// Gli endpoint dinamici non si validano: il loro valore si conosce solo a runtime.
func ValidateCamelURIs(index CamelIndex, catalog *CamelCatalog) []CamelDiagnostic {
	if catalog == nil {
		return nil
	}
	var diagnostics []CamelDiagnostic
	for _, route := range index.Routes {
		if !route.FromDynamic {
			diagnostics = append(diagnostics, catalog.validateURI(route.From, route, route.Line, route.Column)...)
		}
		for _, step := range route.Steps {
			if step.URI != "" && !step.Dynamic {
				diagnostics = append(diagnostics, catalog.validateURI(step.URI, route, step.Line, step.Column)...)
			}
		}
	}
	return diagnostics
}

func (c *CamelCatalog) validateURI(uri string, route CamelRoute, line, column int) []CamelDiagnostic {
	scheme, rest, ok := strings.Cut(uri, ":")
	if !ok || scheme == "" || strings.ContainsAny(scheme, "{$ ") {
		return nil
	}
	report := func(severity, message string) CamelDiagnostic {
		return CamelDiagnostic{Severity: severity, Message: message, Route: route.Key, File: route.File, Line: line, Column: column}
	}
	component := c.Component(scheme)
	if component == nil {
		return []CamelDiagnostic{report("warning", fmt.Sprintf("%q is not a component of the Camel %s catalog", scheme, c.Version))}
	}
	var diagnostics []CamelDiagnostic
	if component.Deprecated {
		diagnostics = append(diagnostics, report("warning", fmt.Sprintf("The %s component is deprecated in Camel %s", component.Title, c.Version)))
	}
	_, query, hasQuery := strings.Cut(rest, "?")
	if !hasQuery || component.Lenient {
		return diagnostics
	}
	options := map[string]CamelOption{}
	for _, option := range component.Options {
		if option.Kind == "parameter" {
			options[option.Name] = option
		}
	}
	for pair := range strings.SplitSeq(query, "&") {
		name, value, _ := strings.Cut(pair, "=")
		if name == "" || strings.ContainsAny(name, "{$") {
			continue
		}
		option, known := options[name]
		switch {
		case !known && !prefixedOption(component, name):
			diagnostics = append(diagnostics, report("warning", fmt.Sprintf("%s has no option %q in Camel %s", component.Title, name, c.Version)))
		case known && len(option.Enum) > 0 && value != "" && !strings.ContainsAny(value, "{$#") && !slices.ContainsFunc(option.Enum, func(candidate string) bool { return strings.EqualFold(candidate, value) }):
			diagnostics = append(diagnostics, report("warning", fmt.Sprintf("%s=%s: expected one of %s", name, value, strings.Join(option.Enum, ", "))))
		}
	}
	return diagnostics
}

// prefixedOption riconosce le opzioni "multiValue" (`additionalProperties.x`, `scheduler.x`…): il catalogo
// ne descrive solo il prefisso.
func prefixedOption(component *CamelComponent, name string) bool {
	head, _, dotted := strings.Cut(name, ".")
	if !dotted {
		return false
	}
	for _, option := range component.Options {
		if option.Kind == "parameter" && (option.Name == head || strings.HasPrefix(option.Name, head)) {
			return true
		}
	}
	return false
}
