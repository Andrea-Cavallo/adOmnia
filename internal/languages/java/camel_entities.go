package java

import (
	"net/url"
	"path/filepath"
	"sort"
	"strings"
)

// CamelHTTPEndpoint è un endpoint HTTP servito da Camel: REST DSL o un consumer HTTP (`platform-http:`…).
type CamelHTTPEndpoint struct {
	Method string
	Path   string
	// Route è l'ID della route che lo serve (o il target REST, `direct:x`).
	Route string
	Line  int
}

// CamelTopic è un endpoint di broker (Kafka, JMS, AMQP, NATS) usato da una route.
type CamelTopic struct {
	Name     string
	Broker   string
	Consumer bool
	Line     int
}

// Schemi dei consumer HTTP: il path è nell'URI.
var camelHTTPConsumers = map[string]bool{"platform-http": true, "servlet": true, "undertow": true, "jetty": true, "netty-http": true}

// Componenti di messaggistica → broker come lo chiamano le altre entità topic.
var camelBrokers = map[string]string{"kafka": "kafka", "jms": "jms", "activemq": "jms", "artemis": "jms", "sjms": "jms", "sjms2": "jms",
	"amqp": "amqp", "rabbitmq": "amqp", "spring-rabbitmq": "amqp", "nats": "nats"}

// CamelEntitiesInFile legge le route Camel di un file (Java, YAML o XML DSL) e ne restituisce ciò che il
// resto di adOmnia sa usare: endpoint HTTP (API Workspace, Mock, OpenAPI, Live Session) e topic (Kafka, Broker).
func CamelEntitiesInFile(rel string, data []byte) ([]CamelHTTPEndpoint, []CamelTopic) {
	if !mentionsCamel(rel, data) {
		return nil, nil
	}
	var routes []CamelRoute
	var rest []CamelRest
	switch strings.ToLower(filepath.Ext(rel)) {
	case ".java":
		routes, rest = parseCamelJava(string(data))
	case ".yaml", ".yml":
		routes, rest = parseCamelYAML(data)
	case ".xml":
		routes, rest = parseCamelXML(data)
	}
	var endpoints []CamelHTTPEndpoint
	for _, endpoint := range rest {
		endpoints = append(endpoints, CamelHTTPEndpoint{Method: endpoint.Method, Path: endpoint.Path, Route: endpoint.Target, Line: endpoint.Line})
	}
	var topics []CamelTopic
	for _, route := range routes {
		if !route.FromDynamic {
			if method, path, ok := camelHTTPConsumer(route.From); ok {
				endpoints = append(endpoints, CamelHTTPEndpoint{Method: method, Path: path, Route: route.ID, Line: route.Line})
			}
			if topic, ok := camelTopic(route.From, true, route.Line); ok {
				topics = append(topics, topic)
			}
		}
		for _, step := range route.Steps {
			if step.URI != "" && !step.Dynamic {
				if topic, ok := camelTopic(step.URI, false, step.Line); ok {
					topics = append(topics, topic)
				}
			}
		}
	}
	return endpoints, topics
}

// camelHTTPConsumer estrae metodo e path da `rest:get:/orders`, `platform-http:/x?httpMethodRestrict=POST`,
// `undertow:http://0.0.0.0:8080/x`. I placeholder `{{…}}` non si risolvono qui: niente path inventati.
func camelHTTPConsumer(uri string) (method, path string, ok bool) {
	scheme, rest, found := strings.Cut(uri, ":")
	if !found || strings.Contains(rest, "{{") {
		return "", "", false
	}
	rest, query, _ := strings.Cut(rest, "?")
	method = "ANY"
	switch {
	case scheme == "rest":
		verb, remainder, found := strings.Cut(rest, ":")
		if !found || camelRestVerbs[strings.ToLower(verb)] == "" {
			return "", "", false
		}
		base, sub, _ := strings.Cut(remainder, ":")
		return camelRestVerbs[strings.ToLower(verb)], joinRestPath(base, sub), true
	case camelHTTPConsumers[scheme]:
		rest = strings.TrimPrefix(rest, "//")
		if strings.HasPrefix(rest, "http://") || strings.HasPrefix(rest, "https://") {
			parsed, err := url.Parse(rest)
			if err != nil {
				return "", "", false
			}
			rest = parsed.Path
		}
		if values, err := url.ParseQuery(query); err == nil && values.Get("httpMethodRestrict") != "" && !strings.Contains(values.Get("httpMethodRestrict"), ",") {
			method = strings.ToUpper(values.Get("httpMethodRestrict"))
		}
		return method, joinRestPath(rest, ""), true
	}
	return "", "", false
}

// camelTopic riconosce `kafka:orders`, `jms:queue:orders`, `rabbitmq:exchange`… e il broker che lo serve.
func camelTopic(uri string, consumer bool, line int) (CamelTopic, bool) {
	scheme, rest, found := strings.Cut(uri, ":")
	broker := camelBrokers[scheme]
	if !found || broker == "" {
		return CamelTopic{}, false
	}
	rest, _, _ = strings.Cut(strings.TrimPrefix(rest, "//"), "?")
	rest = strings.TrimPrefix(strings.TrimPrefix(rest, "queue:"), "topic:")
	if rest == "" || strings.Contains(rest, "{{") || strings.Contains(rest, "${") {
		return CamelTopic{}, false
	}
	return CamelTopic{Name: rest, Broker: broker, Consumer: consumer, Line: line}, true
}

func sortRest(endpoints []CamelRest) {
	sort.Slice(endpoints, func(i, j int) bool { return endpoints[i].Line < endpoints[j].Line })
}
