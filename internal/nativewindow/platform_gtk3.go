//go:build linux && gtk3

package nativewindow

// The toolkit is not linked into this build at all: it could not draw here and
// would only add about 12 MB to the binary.

// The Linux build ships on GTK3/WebKitGTK 4.1 for older distributions, and
// FluidUI draws only in a GTK4 host there.
const platformSupported = false

const platformReason = "this Linux build uses GTK3; native FluidUI windows need the GTK4 build"

// OpenLogViewer always refuses on this build; the WebView Log Inspector stays.
func (o *Opener) OpenLogViewer(string) error { return o.ready() }
