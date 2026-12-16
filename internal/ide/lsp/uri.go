package lsp

import (
	"net/url"
	"path/filepath"
	"strings"
)

const (
	fileScheme = "file"
	uncPrefix  = "//"
)

// FileURI converte un percorso assoluto in URI file://.
//   - Windows con unità: "C:\x" diventa "file:///C:/x".
//   - UNC (WSL, share di rete): "\\wsl.localhost\Ubuntu\x" diventa "file://wsl.localhost/Ubuntu/x",
//     con il server come authority. "file:////server/..." non è un URI valido per Monaco (UriError).
func FileURI(path string) string {
	normalized := filepath.ToSlash(path)
	if host, rest, ok := splitUNC(normalized); ok {
		return (&url.URL{Scheme: fileScheme, Host: strings.ToLower(host), Path: rest}).String()
	}
	if len(normalized) >= 2 && normalized[1] == ':' {
		normalized = "/" + normalized
	}
	return (&url.URL{Scheme: fileScheme, Path: normalized}).String()
}

// PathFromFileURI è l'inverso di FileURI: un URI con authority torna percorso UNC, "file:///C:/x"
// torna "C:\x". Restituisce "" se l'URI non è un file://.
func PathFromFileURI(uri string) string {
	parsed, err := url.Parse(uri)
	if err != nil || parsed.Scheme != fileScheme {
		return ""
	}
	path := parsed.Path
	if parsed.Host != "" {
		return filepath.FromSlash(uncPrefix + parsed.Host + path)
	}
	if len(path) >= 3 && path[0] == '/' && path[2] == ':' {
		path = path[1:]
	}
	return filepath.FromSlash(path)
}

// splitUNC separa "//server/share/x" in "server" e "/share/x". Un percorso che inizia con un solo
// "/" (o con tre) non è UNC.
func splitUNC(slashed string) (host, rest string, ok bool) {
	if !strings.HasPrefix(slashed, uncPrefix) || strings.HasPrefix(slashed, uncPrefix+"/") {
		return "", "", false
	}
	host, rest, found := strings.Cut(slashed[len(uncPrefix):], "/")
	if host == "" {
		return "", "", false
	}
	if !found {
		return host, "/", true
	}
	return host, "/" + rest, true
}
