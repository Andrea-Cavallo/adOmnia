package themes

import (
	_ "embed"
)

//go:embed skins/vice-sunset.json
var viceSunsetJSON []byte

func viceSunsetTheme() Theme {
	return loadEmbeddedTheme(viceSunsetJSON, Theme{ID: "builtin-vice-sunset", Name: "Vice Sunset"})
}
