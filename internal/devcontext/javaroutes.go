package devcontext

import (
	"bytes"
	"encoding/json"
	"maps"
	"strconv"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/languages/java"
)

// detectJavaFile: gli endpoint Spring MVC (@RestController, @RequestMapping…) diventano route come quelle Go,
// così API Workspace, Mock, cURL e Live Session funzionano uguale a prescindere dal linguaggio.
func detectJavaFile(rel string, data []byte) []Entity {
	hasType := bytes.Contains(data, []byte("class ")) || bytes.Contains(data, []byte("record ")) || bytes.Contains(data, []byte("interface "))
	if !hasType && !bytes.Contains(data, []byte("Mapping")) && !bytes.Contains(data, []byte("@Path")) && !bytes.Contains(data, []byte("@GET")) {
		return nil // cheap exit: most sources are not controllers or DTOs
	}
	out := append(append(detectServlets(rel, data), detectJavaEnterprise(rel, data)...), detectJPAEntities(rel, data)...)
	if constants := java.StringConstantsInFile(data); len(constants) > 0 {
		// Un'unica entità per progetto: merge unisce le costanti di tutti i file (vince il primo in ordine).
		out = append(out, entity(javaConstantsKind, "project", "Java constants", ConfidenceInferred, constants, Source{"springroutes", rel, 0}))
	}
	if bytes.Contains(data, []byte("Mapping")) || bytes.Contains(data, []byte("@Path")) || bytes.Contains(data, []byte("@GET")) {
		out = append(out, javaRoutes(rel, data)...)
	}
	// Controllers/services are not request DTOs: skipping them keeps the scan
	// close to its previous cost in large Java projects.
	component := false
	for _, marker := range []string{"@RestController", "@Controller", "@Service", "@Repository", "@Configuration", "@Component", "@Path", "Servlet", "WebService", "MessageDriven", "Stateless", "Stateful", "@Entity"} {
		if bytes.Contains(data, []byte(marker)) {
			component = true
			break
		}
	}
	if !component {
		for _, body := range java.BodyDeclsInFile(rel, data) {
			attrs := map[string]string{"name": body.Name, "fullName": body.FullName, "example": body.Example}
			if fields, err := json.Marshal(body.Fields); err == nil {
				attrs["fields"] = string(fields)
			}
			out = append(out, Entity{
				ID: bodyDeclKind + ":" + rel + ":" + strconv.Itoa(body.Line), Kind: bodyDeclKind, Label: body.Name,
				Attrs:      attrs,
				Sources:    []Source{{Detector: "javabodies", File: rel, Line: body.Line}},
				Confidence: ConfidenceInferred,
			})
		}
	}
	return out
}

func javaRoutes(rel string, data []byte) []Entity {
	var out []Entity
	for _, endpoint := range java.EndpointsInFile(rel, data) {
		method := endpoint.Method
		if method == "" {
			method = "ANY"
		}
		attrs := map[string]string{
			"declName": endpoint.Class + "." + endpoint.Member,
			"declFile": rel,
			"declLine": strconv.Itoa(endpoint.Line),
		}
		if params := javaRequestParams(endpoint.Params); params != "" {
			attrs["requestParams"] = params
		}
		if endpoint.BodyType != "" {
			attrs["requestBodyType"] = endpoint.BodyType
			if endpoint.BodyArray {
				attrs["requestBodyArray"] = "true"
			}
			contentType := "application/json"
			if endpoint.Consumes != "" {
				contentType = strings.TrimSpace(strings.Split(endpoint.Consumes, ",")[0])
			}
			attrs["requestContentType"] = contentType
		}
		path := endpoint.Path
		if path == "" || path[0] != '/' {
			path = "/" + path
		}
		out = append(out, routeEntity(method, path, ConfidenceInferred, attrs, Source{"springroutes", rel, endpoint.Line}))
	}
	return out
}

// javaConstantsKind è interna: serve solo a linkJavaConstants e non esce dallo snapshot.
const javaConstantsKind = "javaconstants"

// linkJavaConstants risolve i mapping scritti con costanti (`@GetMapping(Api.SHIPMENTS)`) con le costanti
// `static final String` di tutto il progetto: la costante può stare in un altro file.
func linkJavaConstants(entities []Entity) []Entity {
	var constants map[string]string
	rest := make([]Entity, 0, len(entities))
	for _, e := range entities {
		if e.Kind == javaConstantsKind {
			constants = e.Attrs
			continue
		}
		rest = append(rest, e)
	}
	out := make([]Entity, 0, len(rest))
	changed := false
	for _, e := range rest {
		if e.Kind != "route" || !java.HasConstantMarker(e.Attrs["path"]) {
			out = append(out, e)
			continue
		}
		path, resolved := java.ResolveConstants(e.Attrs["path"], constants)
		// `/` + costante che inizia già con `/` (classe e metodo uniti prima di conoscere il valore).
		for strings.Contains(path, "//") {
			path = strings.ReplaceAll(path, "//", "/")
		}
		attrs := make(map[string]string, len(e.Attrs)+1)
		maps.Copy(attrs, e.Attrs)
		if !resolved {
			attrs["unresolvedConstants"] = "true"
		}
		moved := routeEntity(e.Attrs["method"], path, e.Confidence, attrs, e.Sources[0])
		moved.Sources = append([]Source(nil), e.Sources...)
		out = append(out, moved)
		changed = true
	}
	if !changed {
		return out
	}
	return merge(out)
}

func javaRequestParams(params []java.SpringParam) string {
	if len(params) == 0 {
		return ""
	}
	data, err := json.Marshal(params)
	if err != nil {
		return ""
	}
	return string(data)
}
