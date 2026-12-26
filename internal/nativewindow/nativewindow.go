// Package nativewindow opens adOmnia modules drawn by FluidUI, Wails' GPU
// toolkit, in their own native window with no WebView (issue #421).
//
// The modules are experimental: they are offered only when ADOMNIA_FLUIDUI=1,
// and the WebView panels stay the default and the fallback.
package nativewindow

import (
	"errors"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// FeatureFlagEnv turns the experimental native modules on.
const FeatureFlagEnv = "ADOMNIA_FLUIDUI"

// ErrNotEnabled is returned while the feature flag is off.
var ErrNotEnabled = errors.New("native FluidUI windows are experimental: start adOmnia with " + FeatureFlagEnv + "=1")

// Status says whether native modules can open, and why not.
type Status struct {
	Enabled   bool   `json:"enabled"`
	Supported bool   `json:"supported"`
	Reason    string `json:"reason"`
}

// Available reports the feature flag and the platform support together.
func Available() Status {
	status := Status{Enabled: flagOn(), Supported: platformSupported}
	switch {
	case !status.Supported:
		status.Reason = platformReason
	case !status.Enabled:
		status.Reason = ErrNotEnabled.Error()
	}
	return status
}

func flagOn() bool {
	value := os.Getenv(FeatureFlagEnv)
	return value == "1" || value == "true"
}

// Opener opens native module windows for one desktop application.
type Opener struct {
	app *application.App
}

// New returns an Opener bound to app.
func New(app *application.App) *Opener { return &Opener{app: app} }

func (o *Opener) ready() error {
	if o == nil || o.app == nil {
		return errors.New("desktop runtime is not initialized")
	}
	status := Available()
	if !status.Supported || !status.Enabled {
		return errors.New(status.Reason)
	}
	return nil
}
