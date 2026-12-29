package themes

import _ "embed"

//go:embed skins/glass.json
var glassJSON []byte

func glassTheme() Theme {
	return loadEmbeddedTheme(glassJSON, Theme{ID: "builtin-glass", Name: "Glass"})
}
