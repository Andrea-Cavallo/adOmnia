package k6

import (
	"bytes"
	jsonv1 "encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var templateName = regexp.MustCompile(`\{\{([^{}]*)\}\}`)

func rawContentType(bodyType string) (string, bool) {
	switch bodyType {
	case "json", "graphql":
		return "application/json", true
	case "text":
		return "text/plain", true
	case "javascript":
		return "application/javascript", true
	case "xml":
		return "application/xml", true
	case "html":
		return "text/html", true
	default:
		return "", false
	}
}

func dynamicHelper(name string) (string, bool) {
	switch name {
	case "$guid", "$randomUUID":
		return "uuid", true
	case "$timestamp":
		return "() => String(Math.floor(Date.now() / 1000))", true
	case "$isoTimestamp":
		return "() => new Date().toISOString().replace(/\\.\\d{3}Z$/, 'Z')", true
	case "$randomInt":
		return "() => String(Math.floor(Math.random() * 1001))", true
	case "$randomBoolean":
		return "() => String(Math.random() < 0.5)", true
	case "$randomAlphaNumeric":
		return "() => 'abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789'.charAt(Math.floor(Math.random() * 62))", true
	case "$randomEmail", "$randomExampleEmail":
		return "() => 'user' + Math.floor(Math.random() * 1e9) + '@example.com'", true
	default:
		return "", false
	}
}

type generator struct {
	plan       Plan
	options    Options
	out        bytes.Buffer
	indent     int
	warnings   []ExportWarning
	warned     map[string]bool
	variables  map[string]Variable
	columns    map[string]bool
	extracted  map[string]bool
	defaults   map[string]string
	seen       map[string]bool
	dynamics   map[string]bool
	secrets    []string
	needs      map[string]bool
	tokens     []Request
	localNames map[string]bool
	stepTags   map[string]string
	stepOrder  []ExportStep
	insecure   bool
}

// Generate builds a k6 script entirely in memory. Ordinary secrets, including literal auth
// values, are omitted unless Options.InlineSecrets is true. Linked secrets always remain external.
func Generate(plan Plan, options Options) ExportResult {
	if !options.InlineSecrets {
		plan = protectPlanLiteralAuthSecrets(plan)
	}
	g := &generator{
		plan:      plan,
		options:   options,
		warned:    map[string]bool{},
		variables: map[string]Variable{},
		columns:   map[string]bool{},
		extracted: map[string]bool{},
		defaults:  map[string]string{},
		seen:      map[string]bool{},
		dynamics:  map[string]bool{},
		needs:     map[string]bool{},
		stepTags:  map[string]string{},
	}
	for _, variable := range plan.Variables {
		g.variables[variable.Name] = variable
	}
	for _, row := range plan.Data {
		for column := range row {
			g.columns[column] = true
		}
	}
	steps := g.steps()
	for _, step := range steps {
		if len(plan.Requests[step.RequestID].Variables) > 0 {
			g.needs["locals"] = true
		}
		for _, extract := range step.Extract {
			if extract.Var != "" {
				g.extracted[extract.Var] = true
			}
		}
	}

	g.insecure = plan.Test.Settings.Insecure
	body := g.defaultFunction(steps)
	g.writeScript(body)
	result := ExportResult{
		Script:   g.out.String(),
		FileName: fileName(plan.Test.Name),
		Warnings: g.warnings,
		Steps:    g.stepOrder,
	}
	if options.SeparateData {
		result.FileName = "script.k6.js"
		result.Files = []ExportFile{{Path: result.FileName, Content: result.Script}}
		if len(plan.Data) > 0 {
			result.Files = append(result.Files, ExportFile{Path: "data.json", Content: jsValue(plan.Data) + "\n"})
		}
	}
	return result
}

// ThresholdKey returns the k6 summary metric key for a threshold and optional step tag.
func ThresholdKey(threshold LoadThreshold, tag string) string {
	if tag == "" {
		return threshold.Metric
	}
	return threshold.Metric + "{step:" + tag + "}"
}

// ThresholdExpression formats a threshold using k6's summary and console expression syntax.
func ThresholdExpression(threshold LoadThreshold) string {
	return threshold.Stat + threshold.Op + strconv.FormatFloat(threshold.Value, 'f', -1, 64)
}

func (g *generator) steps() []LoadStep {
	if len(g.plan.Test.Scenarios) == 0 {
		g.warn(0, "The load test has no flow, so the script sends no requests.")
		return nil
	}
	if len(g.plan.Test.Scenarios) > 1 {
		g.warn(0, "Only the first flow is exported.")
	}
	return g.plan.Test.Scenarios[0].Steps
}

func (g *generator) warn(step int, format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	key := strconv.Itoa(step) + "|" + message
	if g.warned[key] {
		return
	}
	g.warned[key] = true
	g.warnings = append(g.warnings, ExportWarning{Level: "warn", Step: step, Message: message})
}

func (g *generator) info(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	if g.warned["info|"+message] {
		return
	}
	g.warned["info|"+message] = true
	g.warnings = append(g.warnings, ExportWarning{Level: "info", Message: message})
}

func jsString(value string) string {
	return scriptJSON(value)
}

func jsValue(value any) string {
	return scriptJSON(value)
}

// scriptJSON retains encoding/json v1 escaping so existing k6 script goldens and
// JavaScript-safe handling of U+2028 and U+2029 remain byte-compatible.
func scriptJSON(value any) string {
	var buf bytes.Buffer
	encoder := jsonv1.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		// Current inputs are strings, string slices and string maps. Null keeps the script
		// valid if a future caller violates that JSON-only contract.
		return "null"
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

func (g *generator) text(step int, value string) string {
	if !strings.Contains(value, "{{") {
		return jsString(value)
	}
	g.scan(step, value, 0)
	g.needs["t"] = true
	return "t(" + jsString(value) + ")"
}

func (g *generator) objectKey(step int, value string) string {
	if strings.Contains(value, "{{") {
		return "[" + g.text(step, value) + "]"
	}
	return jsString(value)
}

func (g *generator) scan(step int, value string, depth int) {
	if depth > 10 {
		return
	}
	for _, match := range templateName.FindAllStringSubmatch(value, -1) {
		name := templateVariableKey(match[1])
		if name == "" {
			continue
		}
		if _, hasDefault := g.variables[name]; !hasDefault && (g.extracted[name] || g.columns[name] || g.localNames[name]) {
			continue
		}
		if strings.HasPrefix(name, "$") {
			if _, ok := dynamicHelper(name); ok {
				g.dynamics[name] = true
			} else {
				g.warn(step, "{{%s}} has no k6 equivalent and is sent as written.", name)
			}
			continue
		}
		variable, ok := g.variables[name]
		if !ok {
			g.warn(step, "{{%s}} is not set in the environment, the collection or globals. Pass it when running: k6 run -e %s=…", name, name)
			continue
		}
		if g.seen[name] {
			continue
		}
		g.seen[name] = true
		if variable.Secret && (!g.options.InlineSecrets || variable.Linked) {
			g.secrets = append(g.secrets, name)
			continue
		}
		g.defaults[name] = variable.Value
		g.scan(step, variable.Value, depth+1)
	}
}

func fileName(name string) string {
	slug := slugify(name, "-")
	if slug == "" {
		slug = "load-test"
	}
	return slug + ".k6.js"
}

func slugify(value, separator string) string {
	var out strings.Builder
	pending := false
	for _, r := range strings.ToLower(value) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if pending && out.Len() > 0 {
				out.WriteString(separator)
			}
			pending = false
			out.WriteRune(r)
			continue
		}
		pending = true
	}
	return out.String()
}

func (g *generator) line(format string, args ...any) {
	if format == "" {
		g.out.WriteByte('\n')
		return
	}
	g.out.WriteString(strings.Repeat("  ", g.indent))
	fmt.Fprintf(&g.out, format, args...)
	g.out.WriteByte('\n')
}

func (g *generator) stepTag(step LoadStep, request Request, used map[string]bool) string {
	name := step.Name
	if strings.TrimSpace(name) == "" {
		name = request.Name
	}
	tag := slugify(name, "_")
	if tag == "" {
		tag = "step"
	}
	candidate := tag
	for n := 2; used[candidate]; n++ {
		candidate = tag + "_" + strconv.Itoa(n)
	}
	used[candidate] = true
	return candidate
}

func (g *generator) defaultFunction(steps []LoadStep) string {
	saved := g.out
	g.out = bytes.Buffer{}
	g.indent = 1
	if len(g.plan.Data) > 0 {
		mode := "per-vu"
		if g.plan.Test.Data != nil {
			mode = g.plan.Test.Data.Mode
		}
		switch mode {
		case "per-iteration":
			g.needs["exec"] = true
			g.line("row = DATA[exec.scenario.iterationInTest %% DATA.length];")
		case "random":
			g.line("row = DATA[Math.floor(Math.random() * DATA.length)];")
		default:
			g.line("row = DATA[(__VU - 1) %% DATA.length];")
		}
	} else if g.plan.Test.Data != nil {
		message := g.plan.DataError
		if message == "" {
			message = "the file has no rows"
		}
		g.warn(0, "Test data %s is not exported: %s.", g.plan.Test.Data.Path, message)
	}
	used := map[string]bool{}
	for index, step := range steps {
		number := index + 1
		request, ok := g.plan.Requests[step.RequestID]
		if !ok {
			g.warn(number, "The request of this step is not in the collection, so the step is left out.")
			continue
		}
		switch request.Type {
		case "", "http", "graphql":
		default:
			g.warn(number, "%s is a %s request; only HTTP and GraphQL requests are exported.", request.Name, request.Type)
			continue
		}
		tag := g.stepTag(step, request, used)
		g.stepTags[step.ID] = tag
		g.stepOrder = append(g.stepOrder, ExportStep{StepID: step.ID, Tag: tag})
		g.writeStep(number, step, request, tag)
	}
	body := g.out.String()
	g.out = saved
	g.indent = 0
	return body
}

func (g *generator) writeStep(number int, step LoadStep, request Request, tag string) {
	if request.HasScripts {
		g.warn(number, "The pre-request and test scripts of %s are not exported. Add checks to the step instead.", request.Name)
	}
	if !request.VerifyTLS && !g.insecure {
		g.insecure = true
		g.warn(number, "%s skips TLS certificate checks, so the whole script does.", request.Name)
	}
	if step.Once {
		g.line("if (!done[%s]) {", jsString(step.ID))
		g.indent++
	}
	g.line("group(%s, () => {", jsString(tag))
	g.indent++
	g.writeRequestScope(number, request)
	g.line("const res = http.request(%s, %s, %s, %s);", jsString(request.Method), g.urlExpr(number, request), g.bodyExpr(number, request), g.paramsExpr(number, request, tag))
	g.writeChecks(number, step, tag)
	g.writeExtracts(number, step)
	g.indent--
	g.line("});")
	if step.ThinkTimeMs > 0 || step.ThinkJitterMs > 0 {
		wait := seconds(step.ThinkTimeMs)
		if step.ThinkJitterMs > 0 {
			g.line("sleep(%s + Math.random() * %s);", wait, seconds(step.ThinkJitterMs))
		} else {
			g.line("sleep(%s);", wait)
		}
	}
	if step.Once {
		g.line("done[%s] = true;", jsString(step.ID))
		g.indent--
		g.line("}")
	}
}

func (g *generator) writeRequestScope(step int, request Request) {
	if !g.needs["locals"] {
		return
	}
	g.localNames = map[string]bool{}
	g.line("local = Object.create(null);")
	for i, variable := range request.Variables {
		var expr string
		if variable.Secret && (!g.options.InlineSecrets || variable.Linked) {
			key := request.secretKey(i)
			g.info("Pass the secret request variable %s for %s as %s when running k6.", variable.Name, request.Name, key)
			g.scan(step, variable.Value, 0)
			expr = "t(__ENV[" + jsString(key) + "] ?? '')"
		} else {
			expr = g.text(step, variable.Value)
		}
		g.line("local[%s] = %s;", jsString(variable.Name), expr)
		g.localNames[variable.Name] = true
	}
}

func seconds(ms int) string {
	return strconv.FormatFloat(float64(ms)/1000, 'f', -1, 64)
}
