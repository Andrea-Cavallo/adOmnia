// Package helperbin embeds the prebuilt Linux Remote SSH helpers into the desktop executable.
//
// `wails3 task remote-ssh:build` copies bin/remote-ssh (both binaries + digest manifest) into
// helpers/ before the desktop build; the copies are gitignored, so a fresh clone contains only
// PLACEHOLDER and Source falls back to the helpers on disk (wails3 dev, tests). Release builds
// embed both architectures: the manifest digest is verified before any byte is sent to a server.
package helperbin

import (
	"embed"
	"io/fs"

	"github.com/Andrea-Cavallo/adOmnia/internal/remotessh/client"
)

//go:embed helpers
var embedded embed.FS

// Embedded reports whether this build carries the helpers or only the committed placeholder.
func Embedded() bool {
	_, err := fs.Stat(embedded, "helpers/manifest.json")
	return err == nil
}

// Source resolves a helper from the embedded manifest, falling back to Fallback (disk) when this
// build embedded none. A present but corrupt embedded manifest is an error, never a silent
// fallback: a mismatched helper must never be transferred.
type Source struct{ Fallback client.HelperSource }

// For returns the embedded helper of arch, verified against the embedded manifest.
func (s Source) For(arch string) (client.Bundle, error) {
	data, err := fs.ReadFile(embedded, "helpers/manifest.json")
	if err != nil {
		if s.Fallback != nil {
			return s.Fallback.For(arch)
		}
		return client.Bundle{}, client.MissingHelperError(arch)
	}
	return client.BundleFromManifest(data, func(name string) ([]byte, error) {
		return fs.ReadFile(embedded, "helpers/"+name)
	}, arch)
}
