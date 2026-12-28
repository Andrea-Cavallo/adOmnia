package devcontext

import (
	"path"
	"strings"
)

var skippedDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "target": true, "build": true, "dist": true,
	".gradle": true, ".idea": true, ".venv": true, "__pycache__": true, ".next": true, "bin": true,
	"obj": true, "testdata": true,
	// Elixir: compiled output and fetched dependencies are not the project's routes.
	"_build": true, "deps": true,
	// ambienti Python: il codice delle librerie installate non è del progetto e produrrebbe route finte.
	"venv": true, "site-packages": true, "dist-packages": true, "__pypackages__": true,
}

// interesting reports whether any detector reads rel, and rel is not inside a
// skipped or hidden directory.
func interesting(rel string) bool {
	// `.cargo/config.toml` è l'unico file sotto una cartella nascosta che leggiamo: il suo [env]
	// dichiara DATABASE_URL e altre variabili del crate (RS-7.3).
	if rel == ".cargo/config.toml" || strings.HasSuffix(rel, "/.cargo/config.toml") {
		return true
	}
	dir := path.Dir(rel)
	if dir != "." {
		for segment := range strings.SplitSeq(dir, "/") {
			if skippedDirs[segment] || strings.HasPrefix(segment, ".") {
				return false
			}
		}
	}
	base := path.Base(rel)
	switch {
	case base == "go.mod" || base == "Cargo.toml", isDotenv(base), isCompose(base), isMakefile(base), isSpringConfig(base), isWebDescriptor(base), isSOAPEndpointConfig(base),
		isPersistenceXML(base), isEARDescriptor(rel), isJSP(base), isCamelXML(rel):
		return true
	case strings.HasSuffix(base, "_test.go"):
		return false
	}
	switch path.Ext(base) {
	case ".go", ".java", ".py", ".rs", ".cs", ".php", ".rb", ".ex", ".swift", ".blood", ".proto", ".wsdl", ".yaml", ".yml", ".json", ".sql":
		return true
	}
	return false
}

// readable limits ReadContextFile to contract documents: never .env or code.
func readable(rel string) bool {
	switch path.Ext(rel) {
	case ".proto", ".wsdl", ".yaml", ".yml", ".json":
		return interesting(rel)
	}
	return false
}

func detectFile(rel string, data []byte, env map[string]string, hints AdapterHints) ([]Entity, []string) {
	var out []Entity
	var warnings []string
	add := func(entities []Entity, err error) {
		out = append(out, entities...)
		if err != nil {
			warnings = append(warnings, rel+": "+err.Error())
		}
	}
	base := path.Base(rel)
	switch {
	case base == "go.mod":
		add(detectGoMod(rel, data))
	case base == "Cargo.toml":
		add(detectCargoToml(rel, data))
	case isSpringConfig(base):
		out = append(out, detectSpringConfig(rel, data)...)
	case isWebDescriptor(base):
		out = append(out, detectWebXML(rel, data)...)
	case isSOAPEndpointConfig(base):
		out = append(out, detectSOAPEndpointConfig(rel, data)...)
	case isPersistenceXML(base):
		out = append(out, detectPersistenceXML(rel, data)...)
	case isEARDescriptor(rel):
		out = append(out, detectEARDescriptor(rel, data)...)
	case isJSP(base):
		out = append(out, detectJSP(rel)...)
	case strings.HasSuffix(base, ".go"):
		add(detectGoFile(rel, data, hints))
	case strings.HasSuffix(base, ".java"):
		out = append(out, detectJavaFile(rel, data)...)
	case strings.HasSuffix(base, ".py"):
		out = append(out, detectPythonFile(rel, data)...)
	case strings.HasSuffix(base, ".rs"):
		out = append(out, detectRustFile(rel, data)...)
	case strings.HasSuffix(base, ".cs"), strings.HasSuffix(base, ".php"), strings.HasSuffix(base, ".rb"),
		strings.HasSuffix(base, ".ex"), strings.HasSuffix(base, ".swift"), strings.HasSuffix(base, ".blood"):
		out = append(out, detectDeclaredFile(rel, data)...)
	case base == "config.toml":
		add(detectCargoConfig(rel, data), nil)
	case isDotenv(base):
		add(detectDotenv(rel, data))
	case isCompose(base):
		add(detectCompose(rel, data, env))
	case isMakefile(base):
		add(detectMakefile(rel, data))
	case strings.HasSuffix(base, ".sql"):
		add(detectSQLMigration(rel, data))
	case strings.HasSuffix(base, ".proto"), strings.HasSuffix(base, ".wsdl"):
		add(detectContractFile(rel, data))
	case strings.HasPrefix(strings.ToLower(base), "appsettings") && strings.HasSuffix(strings.ToLower(base), ".json"):
		add(detectAppSettings(rel, data))
	case base == "database.yml":
		add(detectRailsDatabase(rel, data))
	default:
		add(detectOpenAPI(rel, data))
	}
	out = append(out, detectCamel(rel, data)...)
	return out, warnings
}
