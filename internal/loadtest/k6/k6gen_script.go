package k6

import (
	"bytes"
	"sort"
	"strconv"
	"strings"
)

func (g *generator) scenario() []string {
	executor := LoadExecutor{Type: "constant-vus", VUs: 1, DurationMs: 60000}
	if len(g.plan.Test.Scenarios) > 0 {
		executor = g.plan.Test.Scenarios[0].Executor
	}
	fields := []string{"executor: " + jsString(executor.Type)}
	stages := func() string {
		items := make([]string, 0, len(executor.Stages))
		for _, stage := range executor.Stages {
			items = append(items, "{ duration: "+jsString(k6Duration(stage.DurationMs))+", target: "+strconv.Itoa(stage.Target)+" }")
		}
		return "stages: [" + strings.Join(items, ", ") + "]"
	}
	timeUnit := executor.TimeUnitMs
	if timeUnit <= 0 {
		timeUnit = 1000
	}
	switch executor.Type {
	case "constant-vus":
		fields = append(fields, "vus: "+strconv.Itoa(executor.VUs), "duration: "+jsString(k6Duration(executor.DurationMs)))
	case "ramping-vus":
		fields = append(fields, "startVUs: 0", stages())
	case "constant-arrival-rate":
		fields = append(fields, "rate: "+strconv.Itoa(executor.Rate), "timeUnit: "+jsString(k6Duration(timeUnit)), "duration: "+jsString(k6Duration(executor.DurationMs)), "preAllocatedVUs: "+strconv.Itoa(executor.PreAllocatedVUs))
		if executor.MaxVUs > 0 {
			fields = append(fields, "maxVUs: "+strconv.Itoa(executor.MaxVUs))
		}
	case "ramping-arrival-rate":
		fields = append(fields, "startRate: 0", "timeUnit: "+jsString(k6Duration(timeUnit)), "preAllocatedVUs: "+strconv.Itoa(executor.PreAllocatedVUs))
		if executor.MaxVUs > 0 {
			fields = append(fields, "maxVUs: "+strconv.Itoa(executor.MaxVUs))
		}
		fields = append(fields, stages())
	default:
		g.warn(0, "The load model %q is not known to k6.", executor.Type)
	}
	return fields
}

func (g *generator) thresholds() []string {
	byKey := map[string][]string{}
	for _, threshold := range g.plan.Test.Thresholds {
		tag := ""
		if threshold.Step != "" {
			found, ok := g.stepTags[threshold.Step]
			if !ok {
				g.warn(0, "A threshold applies to a step that is not exported, so it is left out.")
				continue
			}
			tag = found
		}
		key := ThresholdKey(threshold, tag)
		expression := ThresholdExpression(threshold)
		if threshold.AbortOnFail {
			byKey[key] = append(byKey[key], "{ threshold: "+jsString(expression)+", abortOnFail: true }")
		} else {
			byKey[key] = append(byKey[key], jsString(expression))
		}
	}
	for _, tag := range g.stepTags {
		for _, metric := range []string{"http_req_duration", "http_req_failed", "http_reqs", "checks"} {
			key := metric + "{step:" + tag + "}"
			if _, ok := byKey[key]; !ok {
				byKey[key] = []string{}
			}
		}
	}
	keys := make([]string, 0, len(byKey))
	for key := range byKey {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	lines := make([]string, 0, len(keys))
	for _, key := range keys {
		lines = append(lines, jsString(key)+": ["+strings.Join(byKey[key], ", ")+"],")
	}
	return lines
}

func (g *generator) writeScript(body string) {
	setupBody := g.setup()
	g.line("import http from 'k6/http';")
	g.line("import { check, group, sleep } from 'k6';")
	if g.needs["encoding"] {
		g.line("import encoding from 'k6/encoding';")
	}
	if len(g.plan.Data) > 0 {
		g.line("import { SharedArray } from 'k6/data';")
	}
	if g.needs["exec"] {
		g.line("import exec from 'k6/execution';")
	}
	g.line("")
	g.line("export const options = {")
	g.indent++
	g.line("scenarios: {")
	g.indent++
	g.line("main: {")
	g.indent++
	for _, field := range g.scenario() {
		g.line("%s,", field)
	}
	g.indent--
	g.line("},")
	g.indent--
	g.line("},")
	g.line("thresholds: {")
	g.indent++
	for _, line := range g.thresholds() {
		g.line("%s", line)
	}
	g.indent--
	g.line("},")
	g.line("summaryTrendStats: %s,", jsValue([]string{"avg", "min", "med", "max", "p(90)", "p(95)", "p(99)"}))
	if g.insecure {
		g.line("insecureSkipTLSVerify: true,")
	}
	g.indent--
	g.line("};")
	g.line("")

	names := make([]string, 0, len(g.defaults))
	for name := range g.defaults {
		names = append(names, name)
	}
	sort.Strings(names)
	g.line("const DEFAULTS = {")
	g.indent++
	for _, name := range names {
		g.line("%s: %s,", jsString(name), jsString(g.defaults[name]))
	}
	g.indent--
	g.line("};")
	if len(g.plan.Data) > 0 {
		if g.options.SeparateData {
			g.line("const DATA = new SharedArray('data', () => JSON.parse(open('./data.json')));")
		} else {
			g.line("const DATA = new SharedArray('data', () => %s);", jsValue(g.plan.Data))
		}
	}
	dynamicNames := make([]string, 0, len(g.dynamics))
	for name := range g.dynamics {
		dynamicNames = append(dynamicNames, name)
	}
	sort.Strings(dynamicNames)
	g.line("const DYNAMIC = {")
	g.indent++
	for _, name := range dynamicNames {
		helper, ok := dynamicHelper(name)
		if !ok {
			continue
		}
		g.line("%s: %s,", jsString(name), helper)
	}
	g.indent--
	g.line("};")
	g.line("")
	g.line("const vu = Object.create(null);")
	g.line("const done = {};")
	g.line("let row = {};")
	if g.needs["locals"] {
		g.line("let local;")
	}
	g.line("")
	g.writeHelpers()
	if setupBody != "" {
		g.out.WriteString(setupBody)
		g.line("")
	}
	if setupBody != "" {
		g.line("export default function (data) {")
	} else {
		g.line("export default function () {")
	}
	g.out.WriteString(body)
	g.line("}")

	sort.Strings(g.secrets)
	for _, name := range g.secrets {
		if g.variables[name].Linked {
			g.info("%s comes from a secret manager and is not written into the script. Pass it when running: k6 run -e %s=…", name, name)
			continue
		}
		g.info("%s is secret and is not written into the script. Pass it when running: k6 run -e %s=…", name, name)
	}
}

func (g *generator) setup() string {
	if len(g.tokens) == 0 {
		return ""
	}
	saved := g.out
	g.out = bytes.Buffer{}
	g.line("export function setup() {")
	g.indent++
	g.line("const tokens = [];")
	for index, request := range g.tokens {
		g.writeRequestScope(0, request)
		cfg := request.Auth
		grant := strings.ToLower(strings.TrimSpace(cfg.OAuth2GrantType))
		fields := []string{"grant_type: " + jsString(grant)}
		if grant == "password" {
			fields = append(fields, "username: "+g.text(0, cfg.OAuth2Username), "password: "+g.text(0, cfg.OAuth2Password))
		}
		if cfg.OAuth2Scope != "" {
			fields = append(fields, "scope: "+g.text(0, cfg.OAuth2Scope))
		}
		if cfg.OAuth2Audience != "" {
			fields = append(fields, "audience: "+g.text(0, cfg.OAuth2Audience))
		}
		headers := ""
		if strings.EqualFold(cfg.OAuth2ClientAuth, "body") {
			fields = append(fields, "client_id: "+g.text(0, cfg.OAuth2ClientID), "client_secret: "+g.text(0, cfg.OAuth2Secret))
		} else {
			g.needs["encoding"] = true
			headers = ", { headers: { Authorization: 'Basic ' + encoding.b64encode(" + g.text(0, cfg.OAuth2ClientID+":"+cfg.OAuth2Secret) + ") } }"
		}
		g.line("const token%d = http.post(%s, { %s }%s);", index, g.text(0, cfg.OAuth2TokenURL), strings.Join(fields, ", "), headers)
		g.line("check(token%d, { 'token received': (r) => r.status === 200 });", index)
		g.line("tokens.push(token%d.json('access_token'));", index)
	}
	g.line("return { tokens };")
	g.indent--
	g.line("}")
	out := g.out.String()
	g.out = saved
	return out
}

func (g *generator) writeHelpers() {
	g.line("function env(name, depth) {")
	g.line("  const raw = __ENV[name] !== undefined ? __ENV[name] : DEFAULTS[name];")
	g.line("  return raw === undefined ? undefined : t(String(raw), depth + 1);")
	g.line("}")
	g.line("")
	g.line("function lookup(name, depth) {")
	g.line("  if (vu[name] !== undefined) return String(vu[name]);")
	g.line("  if (Object.prototype.hasOwnProperty.call(row, name)) return String(row[name]);")
	if g.needs["locals"] {
		g.line("  if (local && local[name] !== undefined) return local[name];")
	}
	g.line("  if (Object.prototype.hasOwnProperty.call(DYNAMIC, name)) return DYNAMIC[name]();")
	g.line("  return env(name, depth);")
	g.line("}")
	g.line("")
	g.line("function t(text, depth = 0) {")
	g.line("  if (depth > 10) return text;")
	g.line("  return text.replace(/\\{\\{([^{}]*)\\}\\}/g, (match, key) => {")
	g.line("    const value = lookup(key.trim().replace(/^vault:\\s*/, ''), depth);")
	g.line("    return value === undefined ? match : value;")
	g.line("  });")
	g.line("}")
	g.line("")
	if g.dynamics["$guid"] || g.dynamics["$randomUUID"] {
		g.line("function uuid() {")
		g.line("  return 'xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx'.replace(/[xy]/g, (c) => {")
		g.line("    const r = Math.floor(Math.random() * 16);")
		g.line("    return (c === 'x' ? r : (r & 0x3) | 0x8).toString(16);")
		g.line("  });")
		g.line("}")
		g.line("")
	}
	if g.needs["pathSegment"] {
		g.line("function pathSegment(value) {")
		g.line("  return value.replace(/%%[0-9a-fA-F]{2}|[^a-zA-Z0-9._~!$&'()*+,;=:@{}-]/gu, c => c.length === 3 && c[0] === '%%' ? c : encodeURIComponent(c));")
		g.line("}")
		g.line("")
	}
	if g.needs["form"] {
		g.line("function formBody(pairs) {")
		g.line("  const encode = value => encodeURIComponent(value).replace(/%%20/g, '+').replace(/[!'()*]/g, c => '%%' + c.charCodeAt(0).toString(16).toUpperCase());")
		g.line("  return pairs.map(([key, value]) => encode(key) + '=' + encode(value)).join('&');")
		g.line("}")
		g.line("")
	}
	if g.needs["q"] {
		g.line("function q(url, pairs) {")
		g.line("  const query = pairs.map(([key, value]) => encodeURIComponent(key) + '=' + encodeURIComponent(value)).join('&');")
		g.line("  if (!query) return url;")
		g.line("  const [base, ...fragment] = url.split('#');")
		g.line("  return base + (base.includes('?') ? '&' : '?') + query + (fragment.length ? '#' + fragment.join('#') : '');")
		g.line("}")
		g.line("")
	}
	if g.needs["withUser"] {
		g.line("function withUser(url, user, password) {")
		g.line("  return url.replace('://', '://' + encodeURIComponent(user) + ':' + encodeURIComponent(password) + '@');")
		g.line("}")
		g.line("")
	}
	if g.needs["jsonAt"] {
		g.line("function jsonAt(res, path) {")
		g.line("  try {")
		g.line("    return path ? res.json(path) : res.json();")
		g.line("  } catch (error) {")
		g.line("    return undefined;")
		g.line("  }")
		g.line("}")
		g.line("")
	}
	if g.needs["header"] {
		g.line("function header(res, name) {")
		g.line("  const key = Object.keys(res.headers).find((candidate) => candidate.toLowerCase() === name.toLowerCase());")
		g.line("  return key === undefined ? undefined : res.headers[key];")
		g.line("}")
		g.line("")
	}
}
