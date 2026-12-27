package k6

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

func (g *generator) urlExpr(number int, request Request) string {
	expr := strings.Join(pathParts(request.URL, request.PathParams, func(s string) string { return g.text(number, s) }, func(s string) string {
		g.needs["pathSegment"] = true
		return "pathSegment(" + g.text(number, s) + ")"
	}), " + ")
	if len(request.PathParams) > 0 {
		expr = "(" + expr + ")"
	}
	query := make([]string, 0, len(request.Query)+1)
	for _, pair := range request.Query {
		query = append(query, "["+g.text(number, pair.Key)+", "+g.text(number, pair.Value)+"]")
	}
	auth := strings.ToLower(strings.TrimSpace(request.Auth.Type))
	if auth == "apikey" && request.Auth.KeyIn == "query" && request.Auth.KeyName != "" {
		query = append(query, "["+g.text(number, request.Auth.KeyName)+", "+g.text(number, request.Auth.KeyValue)+"]")
	}
	if len(query) > 0 {
		g.needs["q"] = true
		expr = "q(" + expr + ", [" + strings.Join(query, ", ") + "])"
	}
	if auth == "digest" {
		g.needs["withUser"] = true
		expr = "withUser(" + expr + ", " + g.text(number, request.Auth.Username) + ", " + g.text(number, request.Auth.Password) + ")"
	}
	return expr
}

func pathParts(rawURL string, params []Pair, literal, parameter func(string) string) []string {
	pathEnd := len(rawURL)
	if cut := strings.IndexAny(rawURL, "?#"); cut >= 0 {
		pathEnd = cut
	}
	pathStart := 0
	if schema := strings.Index(rawURL[:pathEnd], "://"); schema >= 0 {
		pathStart = schema + 3
	}
	firstSlash := strings.IndexByte(rawURL[pathStart:pathEnd], '/')
	if firstSlash < 0 || len(params) == 0 {
		return []string{literal(rawURL)}
	}
	offset := pathStart + firstSlash + 1
	last := 0
	var parts []string
	values := map[string]string{}
	for _, param := range params {
		if param.Key != "" && param.Value != "" {
			values[param.Key] = param.Value
		}
	}
	for segment := range strings.SplitSeq(rawURL[offset:pathEnd], "/") {
		if name, ok := strings.CutPrefix(segment, ":"); ok && values[name] != "" {
			parts = append(parts, literal(rawURL[last:offset]), parameter(values[name]))
			last = offset + len(segment)
		}
		offset += len(segment) + 1
	}
	if last < len(rawURL) || len(parts) == 0 {
		parts = append(parts, literal(rawURL[last:]))
	}
	return parts
}

func (g *generator) bodyExpr(number int, request Request) string {
	if _, ok := rawContentType(request.BodyType); ok {
		if request.Body == "" {
			return "null"
		}
		return g.text(number, request.Body)
	}
	switch request.BodyType {
	case "urlencoded", "form":
		fields := make([]string, 0, len(request.Form))
		skipped := false
		for _, field := range request.Form {
			if field.IsFile {
				skipped = true
				continue
			}
			fields = append(fields, "["+g.text(number, field.Key)+", "+g.text(number, field.Value)+"]")
		}
		if request.BodyType == "form" {
			g.warn(number, "The multipart form of %s is sent URL-encoded.", request.Name)
		}
		if skipped {
			g.warn(number, "File fields of %s are not exported.", request.Name)
		}
		if len(fields) == 0 {
			return "null"
		}
		g.needs["form"] = true
		return "formBody([" + strings.Join(fields, ", ") + "])"
	case "binary":
		g.warn(number, "The file body of %s is not exported.", request.Name)
	}
	return "null"
}

func (g *generator) paramsExpr(number int, request Request, tag string) string {
	headers := make([]string, 0, len(request.Headers)+2)
	has := map[string]bool{}
	for _, header := range request.Headers {
		has[strings.ToLower(strings.TrimSpace(header.Key))] = true
		headers = append(headers, g.objectKey(number, header.Key)+": "+g.text(number, header.Value))
	}
	if contentType, ok := rawContentType(request.BodyType); ok && request.Body != "" && !has["content-type"] {
		headers = append(headers, jsString("Content-Type")+": "+jsString(contentType))
	}
	if (request.BodyType == "urlencoded" || request.BodyType == "form") && !has["content-type"] && slices.ContainsFunc(request.Form, func(f FormField) bool { return !f.IsFile }) {
		headers = append(headers, jsString("Content-Type")+": "+jsString("application/x-www-form-urlencoded"))
	}
	if auth := g.authHeader(number, request); auth != "" && !has["authorization"] {
		headers = append(headers, jsString("Authorization")+": "+auth)
	}
	auth := strings.ToLower(strings.TrimSpace(request.Auth.Type))
	if auth == "apikey" && request.Auth.KeyIn != "query" && request.Auth.KeyName != "" {
		headers = append(headers, g.objectKey(number, request.Auth.KeyName)+": "+g.text(number, request.Auth.KeyValue))
	}
	parts := []string{}
	if request.Redirects != nil {
		parts = append(parts, "redirects: "+strconv.Itoa(*request.Redirects))
	}
	if len(headers) > 0 {
		parts = append(parts, "headers: { "+strings.Join(headers, ", ")+" }")
	}
	parts = append(parts, "tags: { step: "+jsString(tag)+" }")
	timeout := g.plan.Test.Settings.TimeoutMs
	if timeout <= 0 {
		timeout = request.TimeoutMs
	}
	if timeout > 0 {
		parts = append(parts, "timeout: "+jsString(k6Duration(timeout)))
	}
	if auth == "digest" {
		parts = append(parts, "auth: 'digest'")
	}
	return "{ " + strings.Join(parts, ", ") + " }"
}

func (g *generator) authHeader(number int, request Request) string {
	cfg := request.Auth
	switch strings.ToLower(strings.TrimSpace(cfg.Type)) {
	case "", "none", "inherit", "apikey", "digest":
		return ""
	case "bearer":
		if cfg.Token == "" {
			return ""
		}
		return g.text(number, "Bearer "+cfg.Token)
	case "basic":
		g.needs["encoding"] = true
		return "'Basic ' + encoding.b64encode(" + g.text(number, cfg.Username+":"+cfg.Password) + ")"
	case "oauth2":
		grant := strings.ToLower(strings.TrimSpace(cfg.OAuth2GrantType))
		if (grant == "client_credentials" || grant == "password") && strings.TrimSpace(cfg.OAuth2TokenURL) != "" {
			index := g.tokenIndex(number, request)
			return "'Bearer ' + data.tokens[" + strconv.Itoa(index) + "]"
		}
		if cfg.Token != "" {
			g.warn(number, "%s uses the saved OAuth 2.0 token, which may expire during the test.", request.Name)
			return g.text(number, "Bearer "+cfg.Token)
		}
		g.warn(number, "The OAuth 2.0 %s grant of %s is not exported; the request is sent without auth.", strings.ReplaceAll(grant, "_", " "), request.Name)
		return ""
	case "jwt":
		g.warn(number, "JWT Bearer auth of %s is signed per request in adOmnia and is not exported; the request is sent without it.", request.Name)
		return ""
	default:
		g.warn(number, "%s auth of %s is not exported; the request is sent without it.", strings.ToUpper(cfg.Type[:1])+cfg.Type[1:], request.Name)
		return ""
	}
}

func (g *generator) tokenIndex(number int, request Request) int {
	cfg := request.Auth
	for index, existing := range g.tokens {
		if sameTokenSource(existing.Auth, cfg) && (len(existing.Variables) == 0 && len(request.Variables) == 0 || existing.ID == request.ID) {
			return index
		}
	}
	g.tokens = append(g.tokens, request)
	for _, value := range []string{cfg.OAuth2TokenURL, cfg.OAuth2ClientID, cfg.OAuth2Secret, cfg.OAuth2Scope, cfg.OAuth2Audience, cfg.OAuth2Username, cfg.OAuth2Password} {
		g.scan(number, value, 0)
	}
	return len(g.tokens) - 1
}

func sameTokenSource(a, b AuthConfig) bool {
	return a.OAuth2GrantType == b.OAuth2GrantType && a.OAuth2TokenURL == b.OAuth2TokenURL &&
		a.OAuth2ClientID == b.OAuth2ClientID && a.OAuth2Secret == b.OAuth2Secret &&
		a.OAuth2Scope == b.OAuth2Scope && a.OAuth2Audience == b.OAuth2Audience &&
		a.OAuth2Username == b.OAuth2Username && a.OAuth2Password == b.OAuth2Password &&
		a.OAuth2ClientAuth == b.OAuth2ClientAuth
}

func (g *generator) writeChecks(number int, step LoadStep, tag string) {
	entries := []string{}
	for _, check := range step.Checks {
		switch check.Type {
		case "status":
			code, err := strconv.Atoi(strings.TrimSpace(check.Value))
			if err != nil {
				g.warn(number, "The status check %q is not a number and is left out.", check.Value)
				continue
			}
			entries = append(entries, jsString(fmt.Sprintf("status is %d", code))+": (r) => r.status === "+strconv.Itoa(code))
		case "jsonExists":
			path, err := jsonPathToGJSON(check.Path)
			if err != nil {
				g.warn(number, "%s; the check is left out.", err.Error())
				continue
			}
			g.needs["jsonAt"] = true
			entries = append(entries, jsString(check.Path+" exists")+": (r) => jsonAt(r, "+jsString(path)+") !== undefined")
		case "bodyContains":
			entries = append(entries, jsString(fmt.Sprintf("body contains %q", check.Value))+": (r) => typeof r.body === 'string' && r.body.includes("+g.text(number, check.Value)+")")
		default:
			g.warn(number, "The %q check is not exported.", check.Type)
		}
	}
	if len(entries) == 0 {
		return
	}
	g.line("check(res, {")
	g.indent++
	for _, entry := range entries {
		g.line("%s,", entry)
	}
	g.indent--
	g.line("}, { step: %s });", jsString(tag))
}

func (g *generator) writeExtracts(number int, step LoadStep) {
	for _, extract := range step.Extract {
		if extract.Var == "" {
			continue
		}
		target := "vu[" + jsString(extract.Var) + "]"
		switch extract.From {
		case "json":
			path, err := jsonPathToGJSON(extract.Path)
			if err != nil {
				g.warn(number, "%s; %s is not saved.", err.Error(), extract.Var)
				continue
			}
			g.needs["jsonAt"] = true
			g.line("%s = jsonAt(res, %s);", target, jsString(path))
		case "header":
			g.needs["header"] = true
			g.line("%s = header(res, %s);", target, jsString(extract.Path))
		case "regex":
			if _, err := extractionCaptureCount(extract.Path); err != nil {
				g.warn(number, "The pattern for %s is not valid; it is not saved.", extract.Var)
				continue
			}
			g.line("%s = ((typeof res.body === 'string' ? res.body : '').match(new RegExp(%s)) || [])[1];", target, jsString(extract.Path))
		default:
			g.warn(number, "%s is saved from %q, which is not exported.", extract.Var, extract.From)
		}
	}
}

func k6Duration(ms int) string {
	if ms <= 0 {
		return "0s"
	}
	if ms%1000 != 0 {
		return strconv.Itoa(ms) + "ms"
	}
	total := ms / 1000
	hours := total / 3600
	minutes := (total % 3600) / 60
	secs := total % 60
	var out strings.Builder
	if hours > 0 {
		out.WriteString(strconv.Itoa(hours) + "h")
	}
	if minutes > 0 {
		out.WriteString(strconv.Itoa(minutes) + "m")
	}
	if secs > 0 || out.Len() == 0 {
		out.WriteString(strconv.Itoa(secs) + "s")
	}
	return out.String()
}
