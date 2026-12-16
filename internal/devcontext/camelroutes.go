package devcontext

import (
	"path"
	"strconv"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/languages/java"
)

// detectCamel: gli endpoint HTTP delle route Apache Camel (REST DSL, platform-http, servlet…) diventano route
// e i loro endpoint Kafka/JMS/AMQP/NATS diventano topic, come per Spring, Go e Rust: API Workspace, Mock,
// cURL, OpenAPI, Live Session e Broker li vedono senza sapere che dietro c'è Camel.
func detectCamel(rel string, data []byte) []Entity {
	switch strings.ToLower(path.Ext(rel)) {
	case ".java", ".yaml", ".yml", ".xml":
	default:
		return nil
	}
	endpoints, topics := java.CamelEntitiesInFile(rel, data)
	var out []Entity
	for _, endpoint := range endpoints {
		attrs := map[string]string{"declName": "Camel " + endpoint.Route, "declFile": rel, "declLine": strconv.Itoa(endpoint.Line), "framework": "camel"}
		out = append(out, routeEntity(endpoint.Method, endpoint.Path, ConfidenceInferred, attrs, Source{"camelroutes", rel, endpoint.Line}))
	}
	for _, topic := range topics {
		attrs := map[string]string{"broker": topic.Broker, "language": "java", "framework": "camel", "declFile": rel, "declLine": strconv.Itoa(topic.Line)}
		if topic.Consumer {
			attrs["consumer"] = "true"
		}
		out = append(out, entity("topic", topic.Name, topic.Name, ConfidenceInferred, attrs, Source{"camelroutes", rel, topic.Line}))
	}
	return out
}

// isCamelXML: le route XML DSL vivono in file con `.camel.` nel nome o sotto una cartella `camel` delle risorse;
// gli altri XML (pom, descriptor) non vengono letti per Camel.
func isCamelXML(rel string) bool {
	lower := strings.ToLower(rel)
	return strings.HasSuffix(lower, ".xml") && (strings.Contains(path.Base(lower), ".camel.") || strings.Contains(lower, "/camel/") || strings.Contains(path.Base(lower), "camel-context"))
}
