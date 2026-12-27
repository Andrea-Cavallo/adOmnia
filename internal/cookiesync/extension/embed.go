// Package extension embeds the adOmnia MV3 cookie sync browser assets.
package extension

import "embed"

// Files contains the browser-facing manifests, scripts, popup, and icons.
//
//go:embed manifest.json manifest.firefox.json background.js popup.html popup.js icons
var Files embed.FS
