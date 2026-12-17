package java

import (
	"errors"
	"path/filepath"
	"slices"

	"github.com/Andrea-Cavallo/adOmnia/internal/ide/run"
)

// camelDebugDependency è aggiunta al run JBang: costa un download la prima volta e permette di collegare
// subito il route debugger (Java → Debug Camel Routes…) senza riavviare.
const camelDebugDependency = "--dep=org.apache.camel:camel-debug"

// CamelJBangConfiguration è la run configuration di un progetto Camel senza build file (route YAML/XML/Java
// eseguite da Camel JBang): `camel run …` con la CLI installata, altrimenti `jbang camel@apache/camel run …`.
// Un progetto Maven/Gradle si avvia con le sue configurazioni (Camel Main, Quarkus dev, Spring Boot).
func CamelJBangConfiguration(projectRoot string, index CamelIndex) (run.Configuration, error) {
	if len(index.Modules) > 0 {
		return run.Configuration{}, errors.New("this project builds with Maven or Gradle: run it with its Camel Main, Quarkus or Spring Boot configuration")
	}
	files := []string{}
	for _, route := range index.Routes {
		if !slices.Contains(files, route.File) {
			files = append(files, route.File)
		}
	}
	if len(files) == 0 {
		return run.Configuration{}, errors.New("no Camel route found to run")
	}
	for _, name := range []string{"application.properties", "application.yaml"} {
		if isFile(filepath.Join(projectRoot, name)) {
			files = append(files, name)
		}
	}
	var target string
	var arguments []string
	switch {
	case foundOnPath("camel"):
		target, arguments = "camel", append([]string{"run"}, files...)
	case foundOnPath("jbang"):
		target, arguments = "jbang", append([]string{"camel@apache/camel", "run"}, files...)
	default:
		return run.Configuration{}, errors.New("Camel JBang is not installed: install JBang (jbang.dev), then `jbang app install camel@apache/camel`")
	}
	return run.Configuration{
		Language: ID, Name: "Camel JBang", Kind: "command", Target: target,
		ProgramArguments: append(arguments, camelDebugDependency),
	}, nil
}

func foundOnPath(name string) bool {
	_, err := lookPath(name)
	return err == nil
}
