package devcontext

import (
	"slices"
	"testing"
)

// Le route dichiarate con costanti di un'altra classe (anche annidata, anche costanti fatte di costanti)
// diventano route vere, come se fossero letterali.
func TestSpringRoutesResolveConstantsAcrossFiles(t *testing.T) {
	constants := `package demo;

public final class TrackingConstants {
    public static final String UNUSED = compute();

    public static final class Api {
        // "}" in un commento non chiude la classe
        public static final String BASE = "/tracking";
        public static final String SHIPMENTS = BASE + "/shipments";
        static final String BY_CODE = "/{trackingCode}";
        private Api() {}
    }
}
`
	controller := `package demo;

import static demo.TrackingConstants.Api.BY_CODE;

@RestController
@RequestMapping(TrackingConstants.Api.BASE)
public class TrackingController {
    @GetMapping(BY_CODE)
    public String one(@PathVariable String trackingCode) { return ""; }

    @PostMapping(value = Api.SHIPMENTS + "/{id}/events", produces = MediaType.APPLICATION_JSON_VALUE)
    public String event(@PathVariable String id) { return ""; }

    @GetMapping("/health")
    public String health() { return ""; }

    @DeleteMapping(Missing.PATH)
    public void gone() {}
}
`
	merged := merge(detectJavaFile("src/demo/TrackingController.java", []byte(controller)), detectJavaFile("src/demo/TrackingConstants.java", []byte(constants)))
	var routes []string
	unresolved := ""
	for _, e := range linkEntities(merged) {
		if e.Kind == javaConstantsKind {
			t.Fatal("the internal constants entity leaked into the snapshot")
		}
		if e.Kind == "route" {
			routes = append(routes, e.Attrs["method"]+" "+e.Attrs["path"])
			if e.Attrs["unresolvedConstants"] == "true" {
				unresolved = e.Attrs["path"]
			}
		}
	}
	slices.Sort(routes)
	want := []string{"DELETE /tracking/<Missing.PATH>", "GET /tracking/health", "GET /tracking/{trackingCode}", "POST /tracking/tracking/shipments/{id}/events"}
	if !slices.Equal(routes, want) {
		t.Fatalf("routes = %v\nwant    %v", routes, want)
	}
	if unresolved != "/tracking/<Missing.PATH>" {
		t.Fatalf("unknown constant must stay visible and flagged, got %q", unresolved)
	}
}
