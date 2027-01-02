/** I percorsi in cui i toolchain tengono la libreria standard; nel dubbio non lo è, e chi la usa ne dice il nome. */
const STANDARD_LIBRARY_PATHS = [
  // GOROOT/src/net/http, anche in un toolchain scaricato come modulo. Un modulo ha un punto nel primo nome.
  /\/(?:go(?:lang)?(?:-?\d[\w.-]*)?|libexec|toolchain@[^/]+)\/src\/[^/.]+\/[^@]+$/i,
  /\/typescript\/lib\/lib\.[\w.]+\.d\.ts$/,
  /\/typeshed\/(?:[\w-]+\/)*stdlib\//,
  /\/python\d[\d.]*\/(?!(?:site|dist)-packages\/)/i,
  /\/rustlib\/src\/rust\/library\//,
]

export const isStandardLibraryPath = (path: string): boolean => STANDARD_LIBRARY_PATHS.some((pattern) => pattern.test(path.replace(/\\/g, '/')))
