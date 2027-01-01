package copilot

import (
	"github.com/Andrea-Cavallo/adOmnia/internal/aipolicy"

	"bufio"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// AIIgnoreFile è il file per progetto con i percorsi da non inviare mai a un provider AI.
const AIIgnoreFile = ".adomnia/aiignore"

// builtinSensitivePatterns: segreti che non devono lasciare la macchina anche senza aiignore.
var builtinSensitivePatterns = []string{
	".env", ".env.*", "*.pem", "*.key", "*.p12", "*.pfx", "*.jks", "*.keystore",
	"id_rsa*", "id_ed25519*", "*.kdbx", ".npmrc", ".netrc", ".pgpass", "credentials", "credentials.json",
	"secrets/**", ".ssh/**", ".aws/**", ".gnupg/**",
}

// ContextFilter decide se un file del progetto può essere mostrato a Copilot.
type ContextFilter struct {
	patterns []string
	// blockAll: la politica AI del progetto non permette questo provider, o aiignore non si legge.
	blockAll bool
}

// LoadContextFilter unisce i pattern predefiniti a quelli di <root>/.adomnia/aiignore (sintassi glob, "dir/**").
// Copilot è un servizio cloud: con .adomnia/ai-policy.json "local-only" o "off" non vede nulla.
func LoadContextFilter(root string) ContextFilter {
	return LoadContextFilterFor(root, false)
}

// LoadContextFilterFor applica anche la politica AI del progetto per un provider locale o cloud.
func LoadContextFilterFor(root string, localProvider bool) ContextFilter {
	filter := loadIgnorePatterns(root)
	filter.blockAll = filter.blockAll || !aipolicy.Allows(aipolicy.Load(root), localProvider)
	return filter
}

// ExcludedPaths returns the relative paths the project's AI filter hides from a provider.
func ExcludedPaths(root string, relativePaths []string, localProvider bool) []string {
	filter := LoadContextFilterFor(root, localProvider)
	excluded := []string{}
	for _, relativePath := range relativePaths {
		if filter.Excluded(relativePath) {
			excluded = append(excluded, relativePath)
		}
	}
	return excluded
}

func loadIgnorePatterns(root string) ContextFilter {
	patterns := append([]string(nil), builtinSensitivePatterns...)
	file, err := os.Open(filepath.Join(root, filepath.FromSlash(AIIgnoreFile)))
	if errors.Is(err, fs.ErrNotExist) {
		return ContextFilter{patterns: patterns}
	}
	if err != nil {
		// The project has rules that cannot be read: nothing may leave until they can.
		return ContextFilter{patterns: patterns, blockAll: true}
	}
	defer func() { _ = file.Close() }()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		pattern := ignorePattern(line)
		if pattern == "" || strings.HasPrefix(line, "#") {
			continue
		}
		patterns = append(patterns, pattern)
		if !strings.HasSuffix(pattern, "/**") {
			// The name may be a directory: like gitignore, its contents are excluded too.
			patterns = append(patterns, pattern+"/**")
		}
	}
	return ContextFilter{patterns: patterns, blockAll: scanner.Err() != nil}
}

// ignorePattern normalizes an aiignore line: "dir/" means the whole directory, like "dir/**", and a
// leading "**/", "/" or "./" adds nothing because every pattern matches at any depth.
func ignorePattern(line string) string {
	pattern := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(filepath.ToSlash(line), "./"), "/"), "**/")
	if strings.HasSuffix(pattern, "/") {
		pattern += "**"
	}
	return pattern
}

// Excluded vale per il percorso relativo al progetto (con /) o per il solo nome del file.
// Il confronto è case-insensitive: su filesystem case-insensitive .ENV deve essere
// escluso come .env.
func (f ContextFilter) Excluded(relativePath string) bool {
	if f.blockAll {
		return true
	}
	relative := strings.ToLower(strings.TrimPrefix(filepath.ToSlash(relativePath), "./"))
	for _, pattern := range f.patterns {
		pattern = strings.ToLower(pattern)
		if prefix, ok := strings.CutSuffix(pattern, "/**"); ok {
			if relative == prefix || strings.Contains("/"+relative, "/"+prefix+"/") || insideDirectory(relative, prefix) {
				return true
			}
			continue
		}
		if matchesPathEnd(relative, pattern) {
			return true
		}
	}
	return false
}

// matchesPathEnd reports whether the last segments of relative match the glob: "*.pem" and
// "config/*.json" exclude a file at any depth.
func matchesPathEnd(relative, glob string) bool {
	segments := strings.Split(relative, "/")
	start := len(segments) - strings.Count(glob, "/") - 1
	if start < 0 {
		return false
	}
	matched, _ := path.Match(glob, strings.Join(segments[start:], "/"))
	return matched
}

// insideDirectory reports whether relative lies in a directory whose path, at any depth, matches the
// glob ("build-*", "apps/*/private").
func insideDirectory(relative, glob string) bool {
	segments := strings.Split(relative, "/")
	size := strings.Count(glob, "/") + 1
	for start := 0; start+size < len(segments); start++ {
		if matched, _ := path.Match(glob, strings.Join(segments[start:start+size], "/")); matched {
			return true
		}
	}
	return false
}
