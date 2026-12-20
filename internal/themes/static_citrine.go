package themes

import (
	_ "embed"
	"encoding/json/v2"
	"log"
)

//go:embed skins/static-citrine.json
var staticCitrineJSON []byte

// One JSON source is shared by the desktop catalog, browser fallback and exported skin.
func staticCitrineTheme() Theme {
	return loadEmbeddedTheme(staticCitrineJSON, Theme{ID: "builtin-static-citrine", Name: "Static Citrine"})
}

func loadEmbeddedTheme(raw []byte, fallback Theme) Theme {
	var theme Theme
	if err := json.Unmarshal(raw, &theme); err != nil {
		log.Printf("[themes] embedded theme %s: %v", fallback.ID, err)
		return fallback
	}
	return theme
}
