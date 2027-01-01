package plugins

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// PluginContributes is the public extension API of a plugin: what it adds to the IDE beyond hooks and
// actions. Everything that runs code points at an action of the same manifest, so it goes through the
// sandbox, permissions and limits like any other action.
type PluginContributes struct {
	// Commands appear in the Code Studio command palette and Plugins menu.
	Commands []ContributedCommand `json:"commands,omitempty"`
	// CodeActions appear in the editor lightbulb / context menu and may rewrite the selection or the file.
	CodeActions []ContributedCodeAction `json:"codeActions,omitempty"`
	// Analyzers run on save and return diagnostics shown as editor markers and in Problems.
	Analyzers []ContributedAnalyzer `json:"analyzers,omitempty"`
	// Templates are file trees under the plugin directory offered by New Project.
	Templates []ContributedTemplate `json:"templates,omitempty"`
	// Languages register file extensions and an optional language server (any LSP over stdio).
	Languages []ContributedLanguage `json:"languages,omitempty"`
	// Adapters teach service detection about frameworks, brokers and databases by Go module path.
	Adapters []ContributedAdapter `json:"adapters,omitempty"`
	// Skins are data-only visual themes: a theme JSON plus an optional stylesheet,
	// both inside the plugin directory. No code runs for a skin.
	Skins []ContributedSkin `json:"skins,omitempty"`
	// Views are plugin UIs: a web page of the package hosted in a sandboxed
	// iframe, talking to the host through the adomnia bridge.
	Views []ContributedView `json:"views,omitempty"`
	// StatusBar items live in the app status bar; clicking one runs Action.
	StatusBar []ContributedStatusBar `json:"statusBar,omitempty"`
}

// ContributedCommand runs Action with the IDE context (project, file, selection).
type ContributedCommand struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Action string `json:"action"`
}

// ContributedCodeAction runs Action on the current file and selection; empty Languages = every language.
type ContributedCodeAction struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Action    string   `json:"action"`
	Languages []string `json:"languages,omitempty"`
}

// ContributedAnalyzer runs Action with the saved file's text and returns {diagnostics: [...]}.
type ContributedAnalyzer struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Action    string   `json:"action"`
	Languages []string `json:"languages,omitempty"`
}

// ContributedTemplate is a project template: Directory (inside the plugin) is copied into the new project.
type ContributedTemplate struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Directory   string `json:"directory"`
}

// ContributedLanguage adds a language to the IDE: file extensions, the Monaco grammar to reuse
// for highlighting, and a language server started on demand for trusted projects.
type ContributedLanguage struct {
	ID         string                     `json:"id"`
	Name       string                     `json:"name"`
	Extensions []string                   `json:"extensions"`
	Monaco     string                     `json:"monaco,omitempty"`
	Server     *ContributedLanguageServer `json:"server,omitempty"`
}

// ContributedLanguageServer is an executable on the PATH speaking LSP over stdio.
type ContributedLanguageServer struct {
	Command   string   `json:"command"`
	Arguments []string `json:"args,omitempty"`
}

// ContributedAdapter recognizes a framework, broker or database from the project's direct Go dependencies
// and teaches service detection what that dependency means: which handler parameter types and route
// registration methods mark a framework, which topic-bearing methods mark a broker, which query methods
// mark a database.
type ContributedAdapter struct {
	Kind    string   `json:"kind"` // framework, broker, database
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Modules []string `json:"modules"`
	// Framework hints (kind=framework): parameter types that mark a handler and route registration methods.
	HandlerTypes []string `json:"handlerTypes,omitempty"`
	RouteMethods []string `json:"routeMethods,omitempty"`
	// Broker hints (kind=broker): the protocol name and the topic-bearing methods.
	Broker       string   `json:"broker,omitempty"`
	TopicMethods []string `json:"topicMethods,omitempty"`
	// Database hints (kind=database): query methods whose string argument is SQL.
	SQLMethods []string `json:"sqlMethods,omitempty"`
}

// ContributedSkin is a data-only visual skin: Theme is the theme JSON inside the
// plugin directory (same shape as the themes module), Styles an optional stylesheet
// whose rules key off [data-skin='<id>'], like the built-in skin stylesheets.
type ContributedSkin struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Theme  string `json:"theme"`
	Styles string `json:"styles,omitempty"`
}

// ContributedView is a plugin UI: Web is an HTML page inside the plugin
// directory, hosted in a sandboxed iframe (opaque origin, no network) that
// talks to the host through the window.adomnia bridge. Location selects where
// the view mounts: "panel" in the plugin panel area, "dialog" as a modal.
// More locations (code-studio tool windows) join as their host UI lands.
type ContributedView struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Location string `json:"location"`
	Web      string `json:"web"`
}

// viewLocations are the mount points a contributed view can declare.
var viewLocations = map[string]bool{"panel": true, "dialog": true}

// ContributedStatusBar is a status bar item: Text is shown in the app status
// bar and clicking the item runs Action, which must be a declared action.
type ContributedStatusBar struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	Tooltip string `json:"tooltip,omitempty"`
	Action  string `json:"action"`
}

var (
	contributionIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,63}$`)
	extensionPattern      = regexp.MustCompile(`^\.[a-zA-Z0-9_+-]{1,16}$`)
	commandNamePattern    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.+-]{0,127}$`)
	modulePathPattern     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._~/-]{1,255}$`)
	languageIDPattern     = regexp.MustCompile(`^[a-z][a-z0-9+#._-]{0,31}$`)
	handlerTypePattern    = regexp.MustCompile(`^\*?[A-Za-z_]\w*(\.[A-Za-z_]\w*)+$`)
	brokerNamePattern     = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
)

// Reserved language IDs belong to built-in adapters: a plugin cannot replace Go.
var reservedLanguages = map[string]bool{"go": true, "generic": true}

// contributesValidator tracks declared actions and already-seen contribution ids while validating.
type contributesValidator struct {
	actions map[string]bool
	seen    map[string]bool
}

func (v *contributesValidator) unique(kind, id string) error {
	key := kind + ":" + id
	if v.seen[key] {
		return fmt.Errorf("contributes.%s: duplicate id %q", kind, id)
	}
	v.seen[key] = true
	return nil
}

func (v *contributesValidator) needsAction(kind, id, action string) error {
	if err := v.unique(kind, id); err != nil {
		return err
	}
	if !contributionIDPattern.MatchString(id) {
		return fmt.Errorf("contributes.%s: invalid id %q", kind, id)
	}
	if !v.actions[action] {
		return fmt.Errorf("contributes.%s %s: action %q is not declared in actions", kind, id, action)
	}
	return nil
}

func validateContributes(manifest *PluginManifest) error {
	c := &manifest.Contributes
	v := &contributesValidator{actions: map[string]bool{}, seen: map[string]bool{}}
	for _, action := range manifest.Actions {
		v.actions[action.ID] = true
	}
	for i := range c.Commands {
		if err := v.needsAction("commands", c.Commands[i].ID, c.Commands[i].Action); err != nil {
			return err
		}
		if strings.TrimSpace(c.Commands[i].Title) == "" {
			c.Commands[i].Title = c.Commands[i].ID
		}
	}
	for i := range c.CodeActions {
		if err := v.needsAction("codeActions", c.CodeActions[i].ID, c.CodeActions[i].Action); err != nil {
			return err
		}
		if strings.TrimSpace(c.CodeActions[i].Title) == "" {
			c.CodeActions[i].Title = c.CodeActions[i].ID
		}
	}
	for i := range c.Analyzers {
		if err := v.needsAction("analyzers", c.Analyzers[i].ID, c.Analyzers[i].Action); err != nil {
			return err
		}
		if strings.TrimSpace(c.Analyzers[i].Name) == "" {
			c.Analyzers[i].Name = c.Analyzers[i].ID
		}
	}
	for _, template := range c.Templates {
		if err := v.validateTemplate(template); err != nil {
			return err
		}
	}
	for _, language := range c.Languages {
		if err := v.validateLanguage(language); err != nil {
			return err
		}
	}
	for _, adapter := range c.Adapters {
		if err := v.validateAdapter(adapter); err != nil {
			return err
		}
	}
	for i := range c.Skins {
		if err := v.validateSkin(c.Skins[i]); err != nil {
			return err
		}
		if strings.TrimSpace(c.Skins[i].Name) == "" {
			c.Skins[i].Name = c.Skins[i].ID
		}
	}
	for i := range c.Views {
		if err := v.validateView(c.Views[i]); err != nil {
			return err
		}
		if strings.TrimSpace(c.Views[i].Title) == "" {
			c.Views[i].Title = c.Views[i].ID
		}
	}
	for i := range c.StatusBar {
		if err := v.validateStatusBar(c.StatusBar[i]); err != nil {
			return err
		}
	}
	return nil
}

func (v *contributesValidator) validateTemplate(template ContributedTemplate) error {
	if err := v.unique("templates", template.ID); err != nil {
		return err
	}
	if !contributionIDPattern.MatchString(template.ID) || strings.TrimSpace(template.Name) == "" {
		return fmt.Errorf("contributes.templates: id and name are required")
	}
	if _, ok := cleanPluginRelativePath(template.Directory); !ok {
		return fmt.Errorf("contributes.templates %s: directory must be a relative path inside the plugin", template.ID)
	}
	return nil
}

// cleanPluginRelativePath validates a manifest path that must stay inside the
// plugin directory: relative, no drive letters, no traversal segments.
func cleanPluginRelativePath(path string) (string, bool) {
	clean := strings.ReplaceAll(path, "\\", "/")
	if clean == "" || strings.HasPrefix(clean, "/") || strings.Contains(clean, ":") || strings.Split(clean, "/")[0] == ".." || strings.Contains(clean, "/../") {
		return "", false
	}
	return clean, true
}

// validateSkin checks a data-only skin contribution: unique id, a theme JSON
// and an optional stylesheet, both relative paths inside the plugin directory.
func (v *contributesValidator) validateSkin(skin ContributedSkin) error {
	if err := v.unique("skins", skin.ID); err != nil {
		return err
	}
	if !contributionIDPattern.MatchString(skin.ID) {
		return fmt.Errorf("contributes.skins: invalid id %q", skin.ID)
	}
	theme, ok := cleanPluginRelativePath(skin.Theme)
	if !ok || !strings.HasSuffix(strings.ToLower(theme), ".json") {
		return fmt.Errorf("contributes.skins %s: theme must be a .json file inside the plugin", skin.ID)
	}
	if skin.Styles != "" {
		styles, ok := cleanPluginRelativePath(skin.Styles)
		if !ok || !strings.HasSuffix(strings.ToLower(styles), ".css") {
			return fmt.Errorf("contributes.skins %s: styles must be a .css file inside the plugin", skin.ID)
		}
	}
	return nil
}

// validateView checks a web view contribution: unique id, a known mount
// location and an HTML page inside the plugin directory.
func (v *contributesValidator) validateView(view ContributedView) error {
	if err := v.unique("views", view.ID); err != nil {
		return err
	}
	if !contributionIDPattern.MatchString(view.ID) {
		return fmt.Errorf("contributes.views: invalid id %q", view.ID)
	}
	if !viewLocations[view.Location] {
		return fmt.Errorf("contributes.views %s: location must be one of panel, dialog", view.ID)
	}
	web, ok := cleanPluginRelativePath(view.Web)
	if !ok || !strings.HasSuffix(strings.ToLower(web), ".html") {
		return fmt.Errorf("contributes.views %s: web must be an .html file inside the plugin", view.ID)
	}
	return nil
}

// validateStatusBar checks a status bar contribution: unique id, non-empty
// text and a declared action to run on click.
func (v *contributesValidator) validateStatusBar(item ContributedStatusBar) error {
	if err := v.needsAction("statusBar", item.ID, item.Action); err != nil {
		return err
	}
	if strings.TrimSpace(item.Text) == "" {
		return fmt.Errorf("contributes.statusBar %s: text is required", item.ID)
	}
	return nil
}

func (v *contributesValidator) validateLanguage(language ContributedLanguage) error {
	if err := v.unique("languages", language.ID); err != nil {
		return err
	}
	if !languageIDPattern.MatchString(language.ID) || reservedLanguages[strings.ToLower(language.ID)] {
		return fmt.Errorf("contributes.languages: invalid or reserved id %q", language.ID)
	}
	if len(language.Extensions) == 0 {
		return fmt.Errorf("contributes.languages %s: at least one extension is required", language.ID)
	}
	for _, extension := range language.Extensions {
		if !extensionPattern.MatchString(extension) || strings.EqualFold(extension, ".go") {
			return fmt.Errorf("contributes.languages %s: invalid extension %q", language.ID, extension)
		}
	}
	if language.Server != nil && !commandNamePattern.MatchString(language.Server.Command) {
		return fmt.Errorf("contributes.languages %s: the server command must be a program name on the PATH", language.ID)
	}
	return nil
}

// adapterHintList is one list of method/type hints that is only legal for a given adapter kind.
type adapterHintList struct {
	kind    string // adapter kind that may declare this hint
	label   string // used in the error message
	values  []string
	pattern *regexp.Regexp
}

func (v *contributesValidator) validateAdapter(adapter ContributedAdapter) error {
	if err := v.unique("adapters", adapter.ID); err != nil {
		return err
	}
	if adapter.Kind != "framework" && adapter.Kind != "broker" && adapter.Kind != "database" {
		return fmt.Errorf("contributes.adapters %s: kind must be framework, broker or database", adapter.ID)
	}
	if !contributionIDPattern.MatchString(adapter.ID) || strings.TrimSpace(adapter.Name) == "" || len(adapter.Modules) == 0 {
		return fmt.Errorf("contributes.adapters: id, name and modules are required")
	}
	for _, module := range adapter.Modules {
		if !modulePathPattern.MatchString(module) {
			return fmt.Errorf("contributes.adapters %s: invalid module path %q", adapter.ID, module)
		}
	}
	hints := []adapterHintList{
		{"framework", "route method", adapter.RouteMethods, commandNamePattern},
		{"framework", "handler type", adapter.HandlerTypes, handlerTypePattern},
		{"broker", "topic method", adapter.TopicMethods, commandNamePattern},
		{"database", "sql method", adapter.SQLMethods, commandNamePattern},
	}
	for _, hint := range hints {
		for _, value := range hint.values {
			if adapter.Kind != hint.kind || !hint.pattern.MatchString(value) {
				return fmt.Errorf("contributes.adapters %s: invalid %s %q", adapter.ID, hint.label, value)
			}
		}
	}
	if adapter.Broker != "" && (adapter.Kind != "broker" || !brokerNamePattern.MatchString(adapter.Broker)) {
		return fmt.Errorf("contributes.adapters %s: invalid broker %q", adapter.ID, adapter.Broker)
	}
	if adapter.Kind == "broker" && len(adapter.TopicMethods) > 0 && adapter.Broker == "" {
		return fmt.Errorf("contributes.adapters %s: a broker with topic methods needs a broker protocol name", adapter.ID)
	}
	return nil
}

// Contribution is one contributed item with the plugin that owns it, as the IDE consumes it.
type Contribution struct {
	PluginID   string `json:"pluginId"`
	PluginName string `json:"pluginName"`
	// Kind is command, codeAction, analyzer, template, language, adapter, skin, view or statusBar.
	Kind         string                     `json:"kind"`
	ID           string                     `json:"id"`
	Title        string                     `json:"title"`
	Action       string                     `json:"action,omitempty"`
	Languages    []string                   `json:"languages,omitempty"`
	Description  string                     `json:"description,omitempty"`
	Directory    string                     `json:"directory,omitempty"`
	Extensions   []string                   `json:"extensions,omitempty"`
	Monaco       string                     `json:"monaco,omitempty"`
	Server       *ContributedLanguageServer `json:"server,omitempty"`
	AdapterKind  string                     `json:"adapterKind,omitempty"`
	Modules      []string                   `json:"modules,omitempty"`
	HandlerTypes []string                   `json:"handlerTypes,omitempty"`
	RouteMethods []string                   `json:"routeMethods,omitempty"`
	Broker       string                     `json:"broker,omitempty"`
	TopicMethods []string                   `json:"topicMethods,omitempty"`
	SQLMethods   []string                   `json:"sqlMethods,omitempty"`
	// Skin contributions: Theme and Styles are relative paths inside the plugin
	// directory, read through PluginManager.ReadPluginAsset.
	Theme  string `json:"theme,omitempty"`
	Styles string `json:"styles,omitempty"`
	// View contributions: Web is the HTML page inside the plugin directory and
	// Location its mount point (panel or dialog).
	Web      string `json:"web,omitempty"`
	Location string `json:"location,omitempty"`
	// Status bar contributions: Tooltip is the hover text; Action runs on click.
	Tooltip string `json:"tooltip,omitempty"`
}

// GetContributions lists what the enabled, healthy plugins add to the IDE, in a stable order.
func (pm *PluginManager) GetContributions() []Contribution {
	pm.refreshSignatures()
	pm.mu.RLock()
	defer pm.mu.RUnlock()
	var out []Contribution
	for _, inst := range pm.plugins {
		if !inst.Enabled || inst.Error != "" {
			continue
		}
		m := inst.Manifest
		base := Contribution{PluginID: m.ID, PluginName: m.Name}
		add := func(item Contribution) { out = append(out, item) }
		for _, c := range m.Contributes.Commands {
			item := base
			item.Kind, item.ID, item.Title, item.Action = "command", c.ID, c.Title, c.Action
			add(item)
		}
		for _, c := range m.Contributes.CodeActions {
			item := base
			item.Kind, item.ID, item.Title, item.Action, item.Languages = "codeAction", c.ID, c.Title, c.Action, c.Languages
			add(item)
		}
		for _, c := range m.Contributes.Analyzers {
			item := base
			item.Kind, item.ID, item.Title, item.Action, item.Languages = "analyzer", c.ID, c.Name, c.Action, c.Languages
			add(item)
		}
		for _, c := range m.Contributes.Templates {
			item := base
			item.Kind, item.ID, item.Title, item.Description = "template", c.ID, c.Name, c.Description
			item.Directory = joinInside(inst.InstallDir, c.Directory)
			add(item)
		}
		for _, c := range m.Contributes.Languages {
			item := base
			item.Kind, item.ID, item.Title, item.Extensions, item.Monaco, item.Server = "language", c.ID, c.Name, c.Extensions, c.Monaco, c.Server
			add(item)
		}
		for _, c := range m.Contributes.Adapters {
			item := base
			item.Kind, item.ID, item.Title, item.AdapterKind, item.Modules = "adapter", c.ID, c.Name, c.Kind, c.Modules
			item.HandlerTypes, item.RouteMethods = c.HandlerTypes, c.RouteMethods
			item.Broker, item.TopicMethods, item.SQLMethods = c.Broker, c.TopicMethods, c.SQLMethods
			add(item)
		}
		for _, c := range m.Contributes.Skins {
			item := base
			item.Kind, item.ID, item.Title = "skin", c.ID, c.Name
			item.Theme, item.Styles = c.Theme, c.Styles
			add(item)
		}
		for _, c := range m.Contributes.Views {
			item := base
			item.Kind, item.ID, item.Title = "view", c.ID, c.Title
			item.Web, item.Location = c.Web, c.Location
			add(item)
		}
		for _, c := range m.Contributes.StatusBar {
			item := base
			item.Kind, item.ID, item.Title = "statusBar", c.ID, c.Text
			item.Action, item.Tooltip = c.Action, c.Tooltip
			add(item)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		if out[i].PluginID != out[j].PluginID {
			return out[i].PluginID < out[j].PluginID
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// joinInside joins a validated relative directory to the plugin install directory.
func joinInside(installDir, relative string) string {
	return filepath.Join(installDir, filepath.FromSlash(strings.ReplaceAll(relative, "\\", "/")))
}
