package rust

import "strings"

const (
	macroExpansionMethod = "rust-analyzer/expandMacro"
	// procMacrosDisabledAnswer is how rust-analyzer expands a procedural macro while procMacro.enable is off.
	procMacrosDisabledAnswer = "proc-macro expansion is disabled"
	proceduralMacrosOff      = "Procedural macros are off while Low-Resource Mode is on. Turn it off from View > Low-Resource Mode to expand them."
)

// macroExpansionRefusal implements lsp.ServerSpec.MacroExpansionRefusal: in Low-Resource Mode the adapter itself
// switches procedural macros off (rustAnalyzerSettings), and the user is told where to turn them on again.
func macroExpansionRefusal(projectRoot string) func(expansion string) string {
	return func(expansion string) string {
		if expansion != "" && !strings.Contains(expansion, procMacrosDisabledAnswer) {
			return ""
		}
		if !ProjectLowResources(projectRoot) {
			return ""
		}
		return proceduralMacrosOff
	}
}
