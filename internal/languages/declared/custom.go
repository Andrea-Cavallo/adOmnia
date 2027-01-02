package declared

import idetesting "github.com/Andrea-Cavallo/adOmnia/internal/ide/testing"

// NativeConfig describes a native-code language that has its own package. It gets the behaviour
// of a table row; the package embeds the result and overrides what is specific to its language.
type NativeConfig struct {
	// ID is also the editor language id and the LSP languageId.
	ID, Name  string
	Extension string // lower case, with the dot
	// Server is the language server: command and arguments.
	Server []string
	Hint   string // how to install the server
	// Manifest is the lower-case file name that makes a folder a project unit.
	Manifest string
	// RunCommand runs the project of a unit.
	RunCommand []string
	Test       TestConfig
}

// TestConfig is how a NativeConfig language runs the tests of a unit.
type TestConfig struct {
	Command string
	Args    []string
	// Parser reads the output of the runner.
	Parser func() idetesting.EventParser
	// Rerun narrows the arguments to one test.
	Rerun func(name string, args []string) []string
}

// NewNative returns the shared native adapter of config.
func NewNative(config NativeConfig) Native {
	return Native{adapter{definition{
		id: config.ID, name: config.Name, editor: config.ID, extensions: same(config.ID, config.Extension),
		servers: []server{{command: config.Server[0], args: config.Server[1:]}}, hint: config.Hint, native: true,
		manifests: []string{config.Manifest}, run: config.RunCommand,
		test: &tester{command: config.Test.Command, args: config.Test.Args, parser: config.Test.Parser, rerun: config.Test.Rerun},
	}}}
}
