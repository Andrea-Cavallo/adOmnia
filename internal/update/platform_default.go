//go:build !linux || gtk3

package update

import "runtime"

// updateOS is the platform key this build looks for in the update manifest.
const updateOS = runtime.GOOS
