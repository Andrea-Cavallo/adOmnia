package devcontext

import "testing"

func TestCovContextJavaDetectionValidationAndRequestMetadata(t *testing.T) {
	t.Run("non Java content", func(t *testing.T) {
		if got := detectJavaFile("Broken.java", []byte("not java at all")); len(got) != 0 {
			t.Fatalf("non-Java content produced entities: %+v", got)
		}
	})
	t.Run("any method and relative path", func(t *testing.T) {
		got := byID(detectJavaFile("AnyController.java", []byte(`package demo;
@RestController
@RequestMapping("api")
public class AnyController {
	@RequestMapping("health")
	public void health() {}
}
`)))
		if got["route:ANY /api/health"].ID == "" {
			t.Fatalf("method-less mapping must be ANY and normalize its path: %v", keys(got))
		}
	})
	t.Run("array body and consumes", func(t *testing.T) {
		got := byID(detectJavaFile("OrderController.java", []byte(`package demo;
@RestController
public class OrderController {
	@PostMapping(value = "/orders", consumes = "application/xml")
	public void create(@RequestBody List<Order> orders) {}
}
`)))
		route := got["route:POST /orders"]
		if route.Attrs["requestBodyArray"] != "true" || route.Attrs["requestContentType"] != "application/xml" {
			t.Fatalf("Java array body metadata = %+v", route.Attrs)
		}
	})
}

func TestCovContextWebDescriptorSkipsIncompleteAndLinksJSP(t *testing.T) {
	rel := "src/main/webapp/WEB-INF/web.xml"
	entities := detectWebXML(rel, []byte(`<web-app xmlns="http://java.sun.com/xml/ns/javaee">
	<servlet-mapping><servlet-name>incomplete</servlet-name><url-pattern>/incomplete</url-pattern></servlet-mapping>
	<servlet-mapping><servlet-name>pages</servlet-name><url-pattern>/home</url-pattern></servlet-mapping>
	<servlet><servlet-name>pages</servlet-name><jsp-file>/index.jsp</jsp-file></servlet>
</web-app>`))
	if len(entities) != 1 || entities[0].Attrs["jspFile"] != "/index.jsp" {
		t.Fatalf("incomplete mapping must be skipped and JSP mapping retained: %+v", entities)
	}
	got := byID(linkServlets(entities))
	route := got["route:ANY /home"]
	if route.ID == "" || route.Attrs["declName"] != "/index.jsp" || route.Attrs["declFile"] != rel {
		t.Fatalf("JSP mapping did not link to its page: %+v", route)
	}
	if got["route:ANY /incomplete"].ID != "" {
		t.Fatal("mapping without a class or JSP file produced a route")
	}
}

func TestCovContextServletWithoutMethodsDefaultsToAny(t *testing.T) {
	got := servletSnapshot(t, map[string]string{
		"AnyServlet.java": `package demo;
@WebServlet("/any")
public class AnyServlet extends HttpServlet {}
`,
	})
	route := got["route:ANY /any"]
	if route.ID == "" || route.Confidence != ConfidenceInferred || route.Attrs["declName"] == "" {
		t.Fatalf("servlet without doGet/doPost must answer ANY: %+v", route)
	}
}

func TestCovContextSoapInterfaceIsNotAnImplementation(t *testing.T) {
	entities := detectJavaEnterprise("OrderApi.java", []byte(`package demo;
@WebService
public interface OrderApi {
	String find(String id);
}
`))
	if len(entities) != 0 {
		t.Fatalf("service endpoint interface must not become an implementation: %+v", entities)
	}
}

func TestCovContextJDBCRequiresAServer(t *testing.T) {
	for _, url := range []string{"not a JDBC URL", "jdbc:sqlite::memory:"} {
		if entity, ok := jdbcDatasource(url, "user", Source{}); ok {
			t.Errorf("embedded or invalid JDBC URL %q produced %+v", url, entity)
		}
	}
}

func TestCovContextEARContextRootOwnership(t *testing.T) {
	descriptor := detectEARDescriptor("ear/META-INF/application.xml", []byte(`<application>
	<module><web><web-uri>root.war</web-uri><context-root>/</context-root></web></module>
	<module><web><web-uri>billing.war</web-uri><context-root>/billing</context-root></web></module>
</application>`))
	if len(descriptor) != 1 || descriptor[0].Attrs["contextRoot"] != "/billing" {
		t.Fatalf("root context must be skipped without dropping named modules: %+v", descriptor)
	}
	module := descriptor[0]
	newRoute := func(path, declFile, sourceFile string) Entity {
		attrs := map[string]string{}
		if declFile != "" {
			attrs["declFile"] = declFile
		}
		return routeEntity("GET", path, ConfidenceInferred, attrs, Source{Detector: "jsp", File: sourceFile, Line: 1})
	}
	matched := newRoute("/orders", "", "billing/WebContent/orders/list.jsp")
	alreadyPrefixed := newRoute("/billing/health", "billing/WebContent/health.jsp", "billing/WebContent/health.jsp")
	noFolder := newRoute("/plain", "", "plain.jsp")
	noMatch := newRoute("/other", "other/WebContent/index.jsp", "other/WebContent/index.jsp")
	table := entity("table", "payments", "payments", ConfidenceInferred, nil, Source{})
	got := byID(linkEARContextRoots([]Entity{module, table, matched, alreadyPrefixed, noFolder, noMatch}))
	if route := got["route:GET /billing/orders"]; route.ID == "" || route.Attrs["contextRoot"] != "/billing" {
		t.Errorf("source fallback did not associate the route with its WAR: %+v", route)
	}
	if route := got["route:GET /billing/health"]; route.ID == "" || route.Attrs["contextRoot"] != "" {
		t.Errorf("already prefixed route changed: %+v", route)
	}
	for _, id := range []string{"route:GET /plain", "route:GET /other", "table:payments"} {
		if got[id].ID == "" {
			t.Errorf("unrelated entity %s was dropped or moved: %v", id, keys(got))
		}
	}
}

func TestCovContextRustProtocolFallbacks(t *testing.T) {
	t.Run("compile protos", func(t *testing.T) {
		entities := detectRustGrpc("build.rs", []byte(`fn main() {
	tonic_build::compile_protos("proto/orders.proto");
}
`))
		if len(entities) != 1 || entities[0].ID != "grpc:proto/orders.proto" || entities[0].Attrs["proto"] != "proto/orders.proto" || entities[0].Attrs["service"] != "" {
			t.Fatalf("compile_protos fallback = %+v", entities)
		}
	})
	t.Run("unlinked websocket and SSE", func(t *testing.T) {
		entities := detectRustWebSocket("src/events.rs", []byte(`async fn socket(ws: WebSocketUpgrade) {}
async fn events() -> Sse<impl Stream> {}
`))
		if len(entities) != 2 {
			t.Fatalf("websocket and SSE entities = %+v", entities)
		}
		byLabel := map[string]Entity{}
		for _, entity := range entities {
			byLabel[entity.Label] = entity
			if entity.Attrs["path"] != "" {
				t.Errorf("unlinked handler invented a path: %+v", entity)
			}
		}
		if byLabel["socket"].Attrs["sse"] != "" || byLabel["events"].Attrs["sse"] != "true" {
			t.Fatalf("SSE metadata = %+v", entities)
		}
	})
}
