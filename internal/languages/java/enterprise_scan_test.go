package java

import (
	"reflect"
	"testing"
)

func TestServletsInFileFindsAnnotatedAndSubclassedServlets(t *testing.T) {
	source := []byte(`package com.acme;

import jakarta.servlet.http.HttpServlet;

@WebServlet(name = "orders", urlPatterns = {"/orders/*", "*.do"})
public class OrderServlet extends HttpServlet {
    protected void doGet(HttpServletRequest req, HttpServletResponse resp) {}
    protected void doPost(jakarta.servlet.http.HttpServletRequest req, HttpServletResponse resp) {}
    void doPut(String notARequest) {}
}

public class PlainServlet extends javax.servlet.http.HttpServlet {
}

public class Helper {
    void doGet() {}
}
`)
	servlets := ServletsInFile("src/OrderServlet.java", source)
	if len(servlets) != 2 {
		t.Fatalf("servlets = %+v", servlets)
	}
	order := servlets[0]
	if order.Class != "com.acme.OrderServlet" || order.Short != "OrderServlet" || order.File != "src/OrderServlet.java" {
		t.Fatalf("order servlet = %+v", order)
	}
	if !reflect.DeepEqual(order.Patterns, []string{"/orders/*", "*.do"}) {
		t.Fatalf("patterns = %v", order.Patterns)
	}
	if len(order.Methods) != 2 || order.Methods[0].HTTP != "GET" || order.Methods[1].HTTP != "POST" {
		t.Fatalf("methods = %+v", order.Methods)
	}
	if servlets[1].Short != "PlainServlet" || len(servlets[1].Patterns) != 0 {
		t.Fatalf("plain servlet = %+v", servlets[1])
	}
	if got := ServletsInFile("A.java", []byte("class A {}")); got != nil {
		t.Fatalf("no servlet expected, got %+v", got)
	}
}

func TestWebServicesInFile(t *testing.T) {
	source := []byte(`package com.acme.ws;

@WebService(serviceName = "Orders", targetNamespace = "urn:acme", wsdlLocation = "WEB-INF/wsdl/orders.wsdl")
public class OrderEndpoint {
    @WebMethod(operationName = "PlaceOrder")
    public String place(String id) { return id; }
    @WebMethod(exclude = true)
    public void hidden() {}
    public void helper() {}
}

@WebService
public interface Billing {
    String bill(String id);
    void refund(String id);
}

@WebServiceProvider
public class RawProvider {
    public Object invoke(Object request) { return request; }
}
`)
	endpoints := WebServicesInFile("Orders.java", source)
	if len(endpoints) != 3 {
		t.Fatalf("endpoints = %+v", endpoints)
	}
	order := endpoints[0]
	if order.ServiceName != "Orders" || order.Namespace != "urn:acme" || order.WSDLLocation != "WEB-INF/wsdl/orders.wsdl" || order.Interface {
		t.Fatalf("order endpoint = %+v", order)
	}
	if len(order.Operations) != 1 || order.Operations[0].Name != "PlaceOrder" || order.Operations[0].Method != "place" {
		t.Fatalf("annotated operations = %+v", order.Operations)
	}
	billing := endpoints[1]
	if billing.ServiceName != "BillingService" || !billing.Interface || len(billing.Operations) != 2 {
		t.Fatalf("billing endpoint = %+v", billing)
	}
	if endpoints[2].ServiceName != "RawProviderService" {
		t.Fatalf("provider = %+v", endpoints[2])
	}
	if WebServicesInFile("A.java", []byte("class A {}")) != nil {
		t.Fatal("a file without WebService must yield nothing")
	}
}

func TestMessageDrivenBeansInFile(t *testing.T) {
	source := []byte(`package com.acme.mdb;

@MessageDriven(activationConfig = {
    @ActivationConfigProperty(propertyName = "destinationType", propertyValue = "jakarta.jms.Queue"),
    @ActivationConfigProperty(propertyName = "destination", propertyValue = "java:/jms/orders")
})
public class OrderListener {}

@MessageDriven(mappedName = "jms/prices", activationConfig = {
    @ActivationConfigProperty(propertyName = "destinationType", propertyValue = "javax.jms.Topic")
})
public class PriceListener {}

@MessageDriven
public class Unbound {}
`)
	beans := MessageDrivenBeansInFile("Listeners.java", source)
	want := []MessageDrivenBean{
		{Class: "com.acme.mdb.OrderListener", File: "Listeners.java", Destination: "java:/jms/orders", Kind: "queue"},
		{Class: "com.acme.mdb.PriceListener", File: "Listeners.java", Destination: "jms/prices", Kind: "topic"},
	}
	if len(beans) != len(want) {
		t.Fatalf("beans = %+v", beans)
	}
	for index := range want {
		beans[index].Line = 0
		if beans[index] != want[index] {
			t.Errorf("bean %d = %+v, want %+v", index, beans[index], want[index])
		}
	}
	if destinationKind("Other") != "" {
		t.Fatal("unknown destination type must have no kind")
	}
	if MessageDrivenBeansInFile("A.java", []byte("class A {}")) != nil {
		t.Fatal("no bean expected")
	}
}

func TestSOAPEndpointMappings(t *testing.T) {
	data := []byte(`<endpoints>
  <endpoint name="orders" implementation="com.acme.OrderEndpoint" url-pattern="/orders"/>
  <endpoint name="remote" implementation="com.acme.Remote" url-pattern="http://elsewhere/x"/>
</endpoints>
<beans>
  <jaxws:endpoint id="billing" implementor="com.acme.Billing" address="/billing"/>
  <jaxws:server id="srv" serviceBean="#billingBean" address="/srv"/>
  <jaxws:endpoint id="broken" implementor="com.acme.NoAddress"/>
</beans>`)
	got := SOAPEndpointMappings(data)
	want := []SOAPEndpointMapping{
		{Class: "com.acme.OrderEndpoint", URL: "/orders", Line: 2},
		{Class: "com.acme.Billing", URL: "/billing", Line: 6},
		{Class: "#billingBean", URL: "/srv", Line: 7},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mappings = %+v, want %+v", got, want)
	}
}

func TestWSDLServices(t *testing.T) {
	services, namespace := WSDLServices([]byte(`<wsdl:definitions name="x" targetNamespace="urn:acme:orders">
<wsdl:service name="OrderService"/><service name="Legacy"></service></wsdl:definitions>`))
	if !reflect.DeepEqual(services, []string{"OrderService", "Legacy"}) || namespace != "urn:acme:orders" {
		t.Fatalf("services = %v namespace = %q", services, namespace)
	}
	if services, namespace := WSDLServices([]byte("<x/>")); services != nil || namespace != "" {
		t.Fatalf("empty WSDL = %v %q", services, namespace)
	}
}

func TestPersistenceUnits(t *testing.T) {
	data := []byte(`<?xml version="1.0"?>
<persistence>
  <persistence-unit name="orders">
    <jta-data-source>java:/OrdersDS</jta-data-source>
    <properties>
      <property name="hibernate.connection.url" value=" jdbc:postgresql://db:5432/orders "/>
      <property name="jakarta.persistence.jdbc.user" value="app"/>
    </properties>
  </persistence-unit>
  <persistence-unit name="reports">
    <non-jta-data-source>java:/ReportsDS</non-jta-data-source>
  </persistence-unit>
  <persistence-unit name="broken"><properties><property`)
	units := PersistenceUnits(data)
	if len(units) != 2 {
		t.Fatalf("units = %+v", units)
	}
	if units[0] != (PersistenceUnit{Name: "orders", Line: 3, DataSource: "java:/OrdersDS", URL: "jdbc:postgresql://db:5432/orders", User: "app"}) {
		t.Fatalf("orders = %+v", units[0])
	}
	if units[1].Name != "reports" || units[1].DataSource != "java:/ReportsDS" || units[1].URL != "" {
		t.Fatalf("reports = %+v", units[1])
	}
}

func TestParseJDBCURL(t *testing.T) {
	cases := []struct {
		raw  string
		want JDBCDatabase
		ok   bool
	}{
		{"jdbc:postgresql://db:5432/orders?sslmode=require", JDBCDatabase{Vendor: "postgresql", Host: "db", Port: 5432, Database: "orders"}, true},
		{"jdbc:mysql://localhost/app", JDBCDatabase{Vendor: "mysql", Host: "localhost", Database: "app"}, true},
		{"jdbc:sqlserver://sql:1433;databaseName=Sales;encrypt=true", JDBCDatabase{Vendor: "sqlserver", Host: "sql", Port: 1433, Database: "Sales"}, true},
		{"jdbc:oracle:thin:@ora:1521:XE", JDBCDatabase{Vendor: "oracle", Host: "ora", Port: 1521, Database: "XE"}, true},
		{"jdbc:h2:mem:test", JDBCDatabase{Vendor: "h2"}, true},
		{"jdbc:sqlite:app.db", JDBCDatabase{Vendor: "sqlite", Database: "app.db"}, true},
		{"jdbc:sqlite:", JDBCDatabase{}, false},
		{"jdbc:postgresql:///nohost", JDBCDatabase{}, false},
		{"jdbc:", JDBCDatabase{}, false},
		{"jdbc::x", JDBCDatabase{}, false},
		{"http://x", JDBCDatabase{}, false},
	}
	for _, tc := range cases {
		got, ok := ParseJDBCURL(tc.raw)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("ParseJDBCURL(%q) = %+v, %v; want %+v, %v", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

func TestVendorFromDriverClass(t *testing.T) {
	for class, want := range map[string]string{
		"org.mariadb.jdbc.Driver":                      "mariadb",
		"org.postgresql.Driver":                        "postgresql",
		"com.mysql.cj.jdbc.Driver":                     "mysql",
		"com.microsoft.sqlserver.jdbc.SQLServerDriver": "sqlserver",
		"oracle.jdbc.OracleDriver":                     "oracle",
		"com.ibm.db2.jcc.DB2Driver":                    "db2",
		"org.sqlite.JDBC":                              "sqlite",
		"org.hsqldb.jdbc.JDBCDriver":                   "hsqldb",
		"org.h2.Driver":                                "h2",
		"org.apache.derby.jdbc.EmbeddedDriver":         "derby",
		"com.example.Unknown":                          "",
	} {
		if got := vendorFromDriverClass(class); got != want {
			t.Errorf("vendorFromDriverClass(%q) = %q, want %q", class, got, want)
		}
	}
}

func TestJPAEntitiesInFile(t *testing.T) {
	source := []byte(`package com.acme.model;

@Entity
@Table(name = "orders", schema = "sales")
public class Order {}

@Entity(name = "Customer")
public class CustomerEntity {}

@Entity
public class Invoice {}

@Entity
public interface NotAnEntity {}
`)
	entities := JPAEntitiesInFile("Order.java", source)
	tables := make([]string, 0, len(entities))
	for _, entity := range entities {
		tables = append(tables, entity.Table)
	}
	if !reflect.DeepEqual(tables, []string{"sales.orders", "Customer", "Invoice"}) {
		t.Fatalf("entities = %+v", entities)
	}
	if JPAEntitiesInFile("A.java", []byte("class A {}")) != nil {
		t.Fatal("no entity expected")
	}
}

func TestEARWebModules(t *testing.T) {
	data := []byte(`<application>
  <module><web><web-uri>billing.war</web-uri><context-root>/billing</context-root></web></module>
  <module><ejb>core.jar</ejb></module>
  <module><web><web-uri> </web-uri></web></module>
  <module><web><web-uri>broken`)
	modules := EARWebModules(data)
	if len(modules) != 1 || modules[0] != (EARWebModule{URI: "billing.war", ContextRoot: "/billing", Line: 2}) {
		t.Fatalf("modules = %+v", modules)
	}
}

func TestWebappPagePathAndModuleRoot(t *testing.T) {
	for path, want := range map[string]string{
		"shop/WebContent/index.jsp":                "/index.jsp",
		"shop/src/main/webapp/pages/a.html":        "/pages/a.html",
		"web/com/acme/web/page.jsp":                "/com/acme/web/page.jsp",
		"shop/WebContent/WEB-INF/views/secret.jsp": "",
		"shop/WebContent/META-INF/context.xml":     "",
		"shop/other/file.jsp":                      "",
	} {
		got, ok := WebappPagePath(path)
		if got != want || ok != (want != "") {
			t.Errorf("WebappPagePath(%q) = %q, %v; want %q", path, got, ok, want)
		}
	}
	for path, want := range map[string]string{
		"shop/WebContent/index.jsp":        "shop",
		"billing/src/main/java/com/A.java": "billing",
		"legacy/JavaSource/com/A.java":     "legacy",
		"WebContent/index.jsp":             "",
		"nothing/here.txt":                 "",
	} {
		if got := WebappModuleRoot(path); got != want {
			t.Errorf("WebappModuleRoot(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestBodyDeclsInFile(t *testing.T) {
	source := []byte(`package com.acme.dto;

public record OrderRequest(String id, int quantity, List<String> tags, BigDecimal total) {}

public class Customer {
    private static final long serialVersionUID = 1L;
    @JsonProperty("full_name")
    private String name;
    @JsonIgnore
    private String password;
    private boolean active;
    private Map<String, String> attributes;
    private LocalDate since;
    private Address address;
    private Object extra;
    private String[] aliases;
}

public enum Status { OPEN, CLOSED }

public class Empty {}
`)
	bodies := BodyDeclsInFile("dto/OrderRequest.java", source)
	examples := map[string]string{}
	for _, body := range bodies {
		examples[body.Name] = body.Example
	}
	want := map[string]string{
		"OrderRequest": `{"id":"","quantity":0,"tags":[],"total":0}`,
		"Customer":     `{"full_name":"","active":false,"attributes":{},"since":"1970-01-01T00:00:00Z","address":{},"extra":null,"aliases":[]}`,
	}
	if !reflect.DeepEqual(examples, want) {
		t.Fatalf("examples = %#v", examples)
	}
}

func TestCamelEntitiesInFile(t *testing.T) {
	javaRoute := []byte(`package com.acme;
import org.apache.camel.builder.RouteBuilder;
public class Routes extends RouteBuilder {
  public void configure() {
    rest("/api").get("/orders").to("direct:orders");
    from("platform-http:/hooks?httpMethodRestrict=POST").routeId("hooks").to("kafka:orders-in");
    from("kafka:orders?brokers=localhost:9092").routeId("consume").to("jms:queue:audit").to("log:x");
    from("rest:get:/status:/ping").routeId("ping").to("rabbitmq:{{exchange}}");
    from("undertow:http://0.0.0.0:8080/legacy").routeId("legacy").to("nats:events");
  }
}`)
	endpoints, topics := CamelEntitiesInFile("src/Routes.java", javaRoute)
	gotEndpoints := map[string]string{}
	for _, endpoint := range endpoints {
		gotEndpoints[endpoint.Method+" "+endpoint.Path] = endpoint.Route
	}
	wantEndpoints := map[string]string{
		"GET /api/orders":  "direct:orders",
		"POST /hooks":      "hooks",
		"GET /status/ping": "ping",
		"ANY /legacy":      "legacy",
	}
	if !reflect.DeepEqual(gotEndpoints, wantEndpoints) {
		t.Fatalf("endpoints = %#v", gotEndpoints)
	}
	gotTopics := map[string]bool{}
	for _, topic := range topics {
		gotTopics[topic.Broker+":"+topic.Name] = topic.Consumer
	}
	wantTopics := map[string]bool{"kafka:orders-in": false, "kafka:orders": true, "jms:audit": false, "nats:events": false}
	if !reflect.DeepEqual(gotTopics, wantTopics) {
		t.Fatalf("topics = %#v", gotTopics)
	}

	yamlRoute := []byte(`- rest:
    path: /api
    get:
      - path: /items
        to: direct:items
    post:
      - path: /items
        to:
          uri: direct:create
- route:
    id: feed
    from:
      uri: kafka:feed
      steps:
        - to: amqp:queue:out
`)
	endpoints, topics = CamelEntitiesInFile("camel/routes.yaml", yamlRoute)
	if len(endpoints) != 2 || endpoints[0].Method != "GET" || endpoints[0].Path != "/api/items" || endpoints[1].Route != "direct:create" {
		t.Fatalf("yaml endpoints = %+v", endpoints)
	}
	if len(topics) != 2 || !topics[0].Consumer || topics[1].Broker != "amqp" || topics[1].Name != "out" {
		t.Fatalf("yaml topics = %+v", topics)
	}

	if endpoints, topics := CamelEntitiesInFile("A.java", []byte("class A {}")); endpoints != nil || topics != nil {
		t.Fatal("a file without Camel must yield nothing")
	}
}

func TestCamelHTTPConsumerRejectsUnresolvable(t *testing.T) {
	for _, uri := range []string{"platform-http:{{base}}/x", "rest:trace:/x", "rest:get", "file:/tmp", "nocolon", "jetty:http://[::1/x"} {
		if _, _, ok := camelHTTPConsumer(uri); ok {
			t.Errorf("camelHTTPConsumer(%q) must fail", uri)
		}
	}
	for _, uri := range []string{"kafka:", "kafka:${header.x}", "log:x", "nocolon"} {
		if _, ok := camelTopic(uri, false, 1); ok {
			t.Errorf("camelTopic(%q) must fail", uri)
		}
	}
}
