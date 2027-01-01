package devcontext

import (
	"path/filepath"
	"testing"
)

func detectCovContextGo(t *testing.T, rel, source string, hints AdapterHints) []Entity {
	t.Helper()
	entities, err := detectGoFile(rel, []byte(source), hints)
	if err != nil {
		t.Fatal(err)
	}
	return entities
}

func TestCovContextLiteralCallsRespectMethodAndArgumentBoundaries(t *testing.T) {
	hints := AdapterHints{
		Brokers: map[string]BrokerHint{
			"github.com/apache/pulsar-client-go/pulsar": {Broker: "pulsar", TopicMethods: []string{"Produce"}},
		},
		Databases: map[string]DatabaseHint{
			"example.com/orm": {SQLMethods: []string{"QueryRaw"}},
		},
	}
	got := byID(detectCovContextGo(t, "internal/store.go", `package store
import (
	"os"
	"example.com/orm"
	"github.com/apache/pulsar-client-go/pulsar"
)
func run(db *orm.DB, client *pulsar.Client, name string) {
	Query("SELECT * FROM ignored_plain")
	_ = os.Getenv("")
	_ = os.Getenv("PORT")
	db.QueryRaw(ctx, name, "SELECT * FROM ignored_argument")
	db.QueryRaw(ctx, "SELECT * FROM payments")
	client.Produce()
	client.Other("ignored")
	client.Produce("")
	client.Produce("orders")
}
`, hints))
	if got["envvar:PORT"].ID == "" || got["envvar:"].ID != "" {
		t.Errorf("environment literal boundaries: %v", keys(got))
	}
	if got["table:payments"].ID == "" {
		t.Errorf("valid plugin SQL query missing: %v", keys(got))
	}
	for _, id := range []string{"table:ignored_plain", "table:ignored_argument", "topic:ignored", "topic:"} {
		if got[id].ID != "" {
			t.Errorf("unsupported call produced %s", id)
		}
	}
	if got["topic:orders"].Attrs["broker"] != "pulsar" {
		t.Errorf("valid plugin topic missing: %v", keys(got))
	}
}

func TestCovContextAMQPPublishQueueAndConsumeTopics(t *testing.T) {
	got := byID(detectCovContextGo(t, "events/amqp.go", `package events
import "github.com/rabbitmq/amqp091-go"
func publish(ch *amqp.Channel) {
	ch.Publish("events", "order.created", false, false, nil)
	ch.Publish("fallback", "", false, false, nil)
	ch.QueueDeclare("jobs", false, false, false, false, nil)
	ch.Consume("orders", "", false, false, false, false, nil)
	ch.Publish("too", "few")
}
`, AdapterHints{}))
	for _, name := range []string{"order.created", "fallback", "jobs", "orders"} {
		if got["topic:"+name].Attrs["broker"] != "amqp" {
			t.Errorf("AMQP topic %q missing or wrong: %+v", name, got["topic:"+name])
		}
	}
	if len(got) != 4 {
		t.Fatalf("short publish must not invent a topic: %v", keys(got))
	}
}

func TestCovContextKafkaCompositeLiteralGuards(t *testing.T) {
	got := byID(detectCovContextGo(t, "events/kafka.go", `package events
import kafka "github.com/segmentio/kafka-go"
func register() {
	_ = kafka.Unknown{Topic: "ignored-unknown"}
	_ = kafka.Writer{"positional"}
	_ = kafka.Writer{Topic: ""}
	_ = kafka.Writer{Topic: "valid"}
	_ = Writer{Topic: "ignored-local"}
}
`, AdapterHints{}))
	if got["topic:valid"].Attrs["producer"] != "true" || len(got) != 1 {
		t.Fatalf("unknown, positional, empty, and local literals must be ignored: %v", keys(got))
	}
}

func TestCovContextRequestBindingRejectsEmptyAndDynamicInputs(t *testing.T) {
	entities := detectCovContextGo(t, "api/binding.go", `package api
import "github.com/gin-gonic/gin"
type Body struct { Name string }
func empty(c *gin.Context) {
	_ = c.Query("")
	_ = c.Param("")
	_ = c.GetHeader("")
}
func plain(c *gin.Context, body *Body) {
	Decode(body)
	c.ShouldBindJSON(body.Field)
	c.ShouldBindJSON(*body)
}
`, AdapterHints{})
	found := map[string]bool{}
	for _, entity := range entities {
		if entity.Kind != handlerDeclKind {
			continue
		}
		found[entity.Label] = true
		if entity.Attrs["requestParams"] != "" || entity.Attrs["requestBodyType"] != "" {
			t.Errorf("%s fabricated request metadata: %+v", entity.Label, entity.Attrs)
		}
	}
	if !found["empty"] || !found["plain"] {
		t.Fatalf("handler declarations missing: %+v", entities)
	}
}

func TestCovContextIncompleteMainPackageDoesNotInventService(t *testing.T) {
	entities := detectCovContextGo(t, "cmd/api/main.go", `package main
var registration = "value"
func assembly()
func helper() {}
`, AdapterHints{})
	for _, entity := range entities {
		if entity.Kind == "service" || entity.Kind == "grpc" || entity.Kind == "websocket" {
			t.Fatalf("incomplete main package produced a runtime entity: %+v", entity)
		}
	}
}

func TestCovContextEmptyGoFileIsIgnored(t *testing.T) {
	if entities := detectCovContextGo(t, "empty.go", "", AdapterHints{}); len(entities) != 0 {
		t.Fatalf("empty Go input produced entities: %+v", entities)
	}
}

func TestCovContextMissingGoFileIsIgnored(t *testing.T) {
	rel := filepath.Join(t.TempDir(), "missing.go")
	entities, err := detectGoFile(rel, nil, AdapterHints{})
	if err != nil || len(entities) != 0 {
		t.Fatalf("missing Go source must be ignored: entities=%+v err=%v", entities, err)
	}
}

func TestCovContextAliasedWebSocketImport(t *testing.T) {
	got := byID(detectCovContextGo(t, "api/socket.go", `package api
import ws "github.com/gorilla/websocket"
func dial() {
	ws.DefaultDialer.Dial("wss://example.test/socket", nil)
}
`, AdapterHints{}))
	client := got["websocket:client:wss://example.test/socket"]
	if client.ID == "" || client.Attrs["role"] != "client" || client.Attrs["url"] != "wss://example.test/socket" {
		t.Fatalf("aliased WebSocket import was not detected: %v", keys(got))
	}
}
