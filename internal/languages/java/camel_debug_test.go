package java

import (
	"path/filepath"
	"strings"
	"testing"
)

const pomWithManagementAndPlugins = `<project>
  <dependencyManagement>
    <dependencies>
      <dependency><groupId>org.apache.camel</groupId><artifactId>camel-bom</artifactId><version>4.14.0</version></dependency>
    </dependencies>
  </dependencyManagement>
  <dependencies>
    <dependency><groupId>org.apache.camel</groupId><artifactId>camel-main</artifactId></dependency>
  </dependencies>
  <build>
    <plugins>
      <plugin>
        <artifactId>some-plugin</artifactId>
        <dependencies>
          <dependency><groupId>x</groupId><artifactId>y</artifactId></dependency>
        </dependencies>
      </plugin>
    </plugins>
  </build>
</project>
`

func TestCamelDebugDependencyGoesIntoTheProjectDependencies(t *testing.T) {
	edited, err := CamelDebugDependencyEdit("pom.xml", pomWithManagementAndPlugins, []CamelDebugDependency{{GroupID: "org.apache.camel", ArtifactID: "camel-debug"}})
	if err != nil {
		t.Fatal(err)
	}
	debug := strings.Index(edited, "<artifactId>camel-debug</artifactId>")
	main := strings.Index(edited, "<artifactId>camel-main</artifactId>")
	build := strings.Index(edited, "<build>")
	if debug < main || debug > build || strings.Count(edited, "camel-debug") != 1 {
		t.Fatalf("camel-debug must land in the project <dependencies>, after camel-main and before <build>:\n%s", edited)
	}
	if !strings.HasPrefix(edited, strings.Split(pomWithManagementAndPlugins, "  <dependencies>\n    <dependency><groupId>org.apache.camel</groupId><artifactId>camel-main")[0]) {
		t.Fatal("the text before the change must stay identical")
	}
	if strings.Contains(edited[debug:build], "<version>") {
		t.Fatal("a managed dependency gets no version")
	}
	if _, err := CamelDebugDependencyEdit("pom.xml", "<project></project>", []CamelDebugDependency{{ArtifactID: "camel-debug"}}); err == nil {
		t.Fatal("a pom without project dependencies must be refused, not guessed")
	}
}

func TestCamelDebugDependencyInGradle(t *testing.T) {
	gradle := "buildscript {\n    dependencies {\n        classpath 'x:y:1'\n    }\n}\ndependencies {\n    implementation 'org.apache.camel:camel-main:4.14.0'\n}\n"
	edited, err := CamelDebugDependencyEdit("build.gradle", gradle, []CamelDebugDependency{{GroupID: "org.apache.camel", ArtifactID: "camel-debug", Version: "4.14.0"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(edited, "dependencies {\n    // Camel route debugger") || !strings.Contains(edited, "implementation 'org.apache.camel:camel-debug:4.14.0'") || strings.Index(edited, "camel-debug") < strings.Index(edited, "buildscript") {
		t.Fatalf("gradle = %s", edited)
	}
	kts, err := CamelDebugDependencyEdit("build.gradle.kts", "dependencies {\n}\n", []CamelDebugDependency{{GroupID: "g", ArtifactID: "a"}})
	if err != nil || !strings.Contains(kts, `implementation("g:a")`) {
		t.Fatalf("kts = %q, %v", kts, err)
	}
}

func TestCamelDebugReadinessPerRuntime(t *testing.T) {
	index := BuildCamelIndex("testdata/camel-multimodule")
	modules := CamelDebugReadiness("testdata/camel-multimodule", index)
	missing := map[string]string{}
	for _, module := range modules {
		if len(module.Missing) != 1 {
			t.Fatalf("%s missing = %+v", module.Root, module.Missing)
		}
		missing[module.Root] = module.Missing[0].ArtifactID + "@" + module.Missing[0].Version
	}
	// Il modulo Spring Boot eredita la versione dal BOM del padre: il suo pom non lo dichiara, quindi la versione va scritta.
	if missing["funding-spring"] != "camel-debug-starter@4.14.0" || missing["payments-quarkus"] != "camel-quarkus-debug@" {
		t.Fatalf("missing = %v", missing)
	}
}

func TestCamelDebugAdapterSpec(t *testing.T) {
	route := filepath.Join("C:", "p", "src", "main", "java", "R.java")
	spec, err := CamelDebugAdapterSpec("java", "dap.jar", CamelDebugTarget{PID: 42}, []string{route}, ".")
	if err != nil {
		t.Fatal(err)
	}
	command, arguments := spec.Launch("")
	if command != "attach" || arguments["attach_pid"] != "42" || spec.Arguments[0] != "-jar" {
		t.Fatalf("launch = %s %v %v", command, arguments, spec.Arguments)
	}
	if !spec.AcceptsSource(strings.ToUpper(route)) || spec.AcceptsSource(filepath.Join("C:", "p", "Other.java")) {
		t.Fatal("only route files receive breakpoints (the adapter matches nodes by line only)")
	}
	jmx, err := CamelDebugAdapterSpec("java", "dap.jar", CamelDebugTarget{JMXURL: "service:jmx:rmi:///jndi/rmi://localhost:1099/jmxrmi/camel"}, nil, ".")
	if _, arguments := jmx.Launch(""); err != nil || arguments["attach_jmx_url"] == nil {
		t.Fatalf("jmx = %v, %v", arguments, err)
	}
	if _, err := CamelDebugAdapterSpec("java", "dap.jar", CamelDebugTarget{JMXURL: "http://x"}, nil, "."); err == nil {
		t.Fatal("a non-JMX URL must be refused")
	}
}
