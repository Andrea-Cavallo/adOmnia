//go:build linux && !gtk3

package update

// updateOS keeps the GTK4 Linux build on GTK4 packages (see selectAsset).
const updateOS = LinuxGTK4OS
