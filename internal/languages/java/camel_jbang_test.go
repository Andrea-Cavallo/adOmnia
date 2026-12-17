package java

import (
	"strings"
	"testing"
)

func TestCamelJBangConfiguration(t *testing.T) {
	root := writeFixture(t, map[string]string{
		"orders.camel.yaml":      "- route:\n    id: orders\n    from:\n      uri: timer:orders\n      steps:\n        - to: direct:audit\n",
		"application.properties": "camel.main.name = orders\n",
	})
	index := BuildCamelIndex(root)

	withSystemTools(t, "jbang")
	config, err := CamelJBangConfiguration(root, index)
	if err != nil {
		t.Fatal(err)
	}
	if config.Target != "jbang" || strings.Join(config.ProgramArguments, " ") != "camel@apache/camel run orders.camel.yaml application.properties --dep=org.apache.camel:camel-debug" {
		t.Fatalf("jbang = %s %v", config.Target, config.ProgramArguments)
	}

	withSystemTools(t, "camel", "jbang")
	if config, _ = CamelJBangConfiguration(root, index); config.Target != "camel" || config.ProgramArguments[0] != "run" {
		t.Fatalf("the Camel CLI wins: %s %v", config.Target, config.ProgramArguments)
	}

	withSystemTools(t)
	if _, err := CamelJBangConfiguration(root, index); err == nil || !strings.Contains(err.Error(), "jbang.dev") {
		t.Fatalf("missing JBang must explain how to install it: %v", err)
	}
	if _, err := CamelJBangConfiguration("testdata/camel-main", BuildCamelIndex("testdata/camel-main")); err == nil {
		t.Fatal("a Maven project runs with its own configuration, not JBang")
	}
}
