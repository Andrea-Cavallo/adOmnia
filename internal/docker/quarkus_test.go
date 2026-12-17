package docker

import "testing"

func TestQuarkusDevServices(t *testing.T) {
	out := []byte(`{"Names":"broker","Labels":"org.testcontainers=true,quarkus-dev-service-kafka=kafka","State":"running","Ports":"9092"}
{"Names":"ordinary","Labels":"org.testcontainers=true"}
{"Names":"db","Labels":"io.quarkus.devservice.process-uuid=123"}
{"Names":"other","Labels":"name=quarkus-dev-service-kafka"}`)
	got := parseLabContainers(out, true)
	if len(got) != 2 || got[0].Name != "broker" || !got[0].Running || got[1].Name != "db" || len(parseLabContainers(out, false)) != 4 {
		t.Fatal(got)
	}
}
