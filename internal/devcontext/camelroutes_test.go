package devcontext

import (
	"strings"
	"testing"
)

func camelEntityIDs(entities []Entity) string {
	ids := make([]string, 0, len(entities))
	for _, entity := range entities {
		ids = append(ids, entity.ID)
	}
	return strings.Join(ids, " | ")
}

func TestCamelRoutesBecomeRouteAndTopicEntities(t *testing.T) {
	src := []byte(`package demo;
import org.apache.camel.builder.RouteBuilder;
public class Funding extends RouteBuilder {
    public void configure() {
        rest("/api/funding").get("/{id}").to("direct:get").post().to("direct:create");
        from("platform-http:/hooks/payment?httpMethodRestrict=POST").routeId("hook").to("kafka:payments");
        from("kafka:callbacks").routeId("callbacks").to("jms:queue:audit");
        from("direct:create").to("kafka:{{topic}}");
    }
}
`)
	entities, _ := detectFile("src/main/java/demo/Funding.java", src, nil, AdapterHints{})
	got := camelEntityIDs(entities)
	for _, want := range []string{"route:GET /api/funding/{id}", "route:POST /api/funding", "route:POST /hooks/payment", "topic:payments", "topic:callbacks", "topic:audit"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if strings.Contains(got, "{{topic}}") {
		t.Errorf("placeholder topic must not be invented: %s", got)
	}
	for _, entity := range entities {
		if entity.ID == "route:POST /hooks/payment" && (entity.Attrs["declFile"] == "" || entity.Attrs["declLine"] != "6" || entity.Attrs["framework"] != "camel") {
			t.Errorf("route location missing: %+v", entity.Attrs)
		}
		if entity.ID == "topic:callbacks" && entity.Attrs["consumer"] != "true" {
			t.Errorf("consumer topic not marked: %+v", entity.Attrs)
		}
	}
}

func TestCamelYAMLAndXMLRestDSLBecomeRoutes(t *testing.T) {
	yamlRoutes, _ := detectFile("src/main/resources/camel/api.camel.yaml", []byte(`- rest:
    path: /orders
    get:
      - path: /{id}
        to: direct:order
- route:
    from:
      uri: rest:delete:/orders/{id}
      steps:
        - to: kafka:deleted
`), nil, AdapterHints{})
	if got := camelEntityIDs(yamlRoutes); !strings.Contains(got, "route:GET /orders/{id}") || !strings.Contains(got, "route:DELETE /orders/{id}") || !strings.Contains(got, "topic:deleted") {
		t.Fatalf("yaml entities = %s", got)
	}
	rel := "src/main/resources/camel/routes.xml"
	if !interesting(rel) {
		t.Fatal("Camel XML routes are not scanned")
	}
	xmlRoutes, _ := detectFile(rel, []byte(`<routes xmlns="http://camel.apache.org/schema/spring">
  <rest path="/customers"><put path="/{id}"><to uri="direct:update"/></put></rest>
</routes>`), nil, AdapterHints{})
	if got := camelEntityIDs(xmlRoutes); got != "route:PUT /customers/{id}" {
		t.Fatalf("xml entities = %s", got)
	}
}
