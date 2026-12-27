package loadtest

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/httpexec"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	k6 "github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

func (b *k6Adapter) mapExecRequest(request httpexec.HTTPExecRequest, id string) (k6.Request, error) {
	if err := validateK6BrowserEmulation(request); err != nil {
		return k6.Request{}, err
	}
	if request.BodyBase64 != "" {
		return k6.Request{}, errors.New("binary HTTP bodies are not supported by k6 export")
	}
	if strings.TrimSpace(request.ClientCertPEM) != "" || strings.TrimSpace(request.ClientCertPassphrase) != "" {
		return k6.Request{}, errors.New("client certificates are not represented by k6.Plan")
	}
	if len(request.HostsMap) != 0 {
		return k6.Request{}, errors.New("hosts-map transport is not represented by k6.Plan")
	}
	if request.PSD2 != nil && request.PSD2.Enabled {
		return k6.Request{}, errors.New("PSD2 signing is not represented by k6.Plan")
	}
	if request.StripAuthOnRedirect != nil && !*request.StripAuthOnRedirect {
		return k6.Request{}, errors.New("disabling redirect credential stripping is not safe in k6 export")
	}
	if request.MaxRedirects < 0 {
		return k6.Request{}, errors.New("max redirects cannot be negative")
	}
	method := strings.ToUpper(strings.TrimSpace(request.Method))
	if method == "" {
		method = "GET"
	}
	mappedURL, err := b.mapK6URL(request.URL)
	if err != nil {
		return k6.Request{}, err
	}
	headers, err := b.mapK6HeaderMap(request.Headers)
	if err != nil {
		return k6.Request{}, err
	}
	body, err := b.protectK6Text(request.Body, k6SensitiveBody(request.Body))
	if err != nil {
		return k6.Request{}, err
	}
	timeout, err := k6EffectiveTimeout(request.TimeoutMs)
	if err != nil {
		return k6.Request{}, err
	}
	if request.SkipTLSVerify {
		b.insecure = true
	}
	return k6.Request{
		ID: id, Name: strings.TrimSpace(method + " " + mappedURL), Type: "http",
		Method: method, URL: mappedURL, Headers: headers,
		BodyType: k6ExecBodyType(request.Headers, request.Body), Body: body,
		TimeoutMs: timeout, VerifyTLS: !request.SkipTLSVerify,
		Redirects: k6ExecRedirects(request),
	}, nil
}

func (b *k6Adapter) mapContractRequest(request requestcontract.Request, id string) (k6.Request, error) {
	if b.transport != nil && (strings.TrimSpace(b.transport.ClientCertPEM) != "" || strings.TrimSpace(b.transport.ClientCertPassphrase) != "" || len(b.transport.HostsMap) != 0) {
		return k6.Request{}, errors.New("client certificates and hosts-map transport are not represented by k6.Plan")
	}
	requestType := strings.ToLower(strings.TrimSpace(request.Type))
	if requestType == "" {
		requestType = "http"
	}
	if requestType != "http" && requestType != "graphql" {
		return k6.Request{}, fmt.Errorf("request type %q is not supported by k6 export", requestType)
	}
	if strings.EqualFold(strings.TrimSpace(request.Auth.Type), "inherit") {
		return k6.Request{}, errors.New("resolve inherited request auth before k6 export")
	}
	method := strings.ToUpper(strings.TrimSpace(request.Method))
	if method == "" {
		method = "GET"
	}
	rawURL := normalizeK6PathParams(request.URL, request.PathParams)
	mappedURL, err := b.mapK6URL(rawURL)
	if err != nil {
		return k6.Request{}, err
	}
	query, err := b.mapK6Rows(request.Params)
	if err != nil {
		return k6.Request{}, err
	}
	pathParams, err := b.mapK6Rows(request.PathParams)
	if err != nil {
		return k6.Request{}, err
	}
	headers, err := b.mapK6Rows(request.Headers)
	if err != nil {
		return k6.Request{}, err
	}
	bodyType, body, form, err := b.mapK6ContractBody(request)
	if err != nil {
		return k6.Request{}, err
	}
	auth, err := b.mapK6Auth(request.Auth)
	if err != nil {
		return k6.Request{}, err
	}
	timeout, err := k6EffectiveTimeout(request.Timeout)
	if err != nil {
		return k6.Request{}, err
	}
	name := strings.TrimSpace(request.Name)
	if name == "" {
		name = strings.TrimSpace(method + " " + mappedURL)
	}
	return k6.Request{
		ID: id, Name: name, Type: requestType, Method: method, URL: mappedURL,
		PathParams: pathParams, Query: query, Headers: headers,
		BodyType: bodyType, Body: body, Form: form, Auth: auth,
		TimeoutMs: timeout, VerifyTLS: !b.insecure, Redirects: k6ContractRedirects(request.Follow),
		HasScripts: strings.TrimSpace(request.Scripts.Pre) != "" || strings.TrimSpace(request.Scripts.Post) != "" || strings.TrimSpace(request.Scripts.Tests) != "",
	}, nil
}

func (b *k6Adapter) mapK6URL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("URL is empty")
	}
	parsed, err := url.Parse(raw)
	if err == nil && parsed.User != nil {
		return "", errors.New("URL credentials must be moved to secret variables before k6 export")
	}
	if err == nil {
		for key := range parsed.Query() {
			if k6SensitiveName(key) {
				return b.k6SecretReference(raw, isK6LinkedValue(raw))
			}
		}
	}
	return b.protectK6Text(raw, false)
}

func (b *k6Adapter) mapK6HeaderMap(headers map[string]string) ([]k6.Pair, error) {
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	out := make([]k6.Pair, 0, len(keys))
	for _, key := range keys {
		if strings.TrimSpace(key) == "" {
			return nil, errors.New("HTTP header name is empty")
		}
		mappedKey, err := b.protectK6Text(key, false)
		if err != nil {
			return nil, err
		}
		value, err := b.protectK6Text(headers[key], k6SensitiveName(key))
		if err != nil {
			return nil, err
		}
		out = append(out, k6.Pair{Key: mappedKey, Value: value})
	}
	return out, nil
}

func (b *k6Adapter) mapK6Rows(rows []requestcontract.KVRow) ([]k6.Pair, error) {
	out := make([]k6.Pair, 0, len(rows))
	for _, row := range rows {
		if !row.Enabled || strings.TrimSpace(row.Key) == "" {
			continue
		}
		key, err := b.protectK6Text(row.Key, false)
		if err != nil {
			return nil, err
		}
		value, err := b.protectK6Text(row.Value, k6SensitiveName(row.Key))
		if err != nil {
			return nil, err
		}
		out = append(out, k6.Pair{Key: key, Value: value})
	}
	return out, nil
}

func (b *k6Adapter) mapK6ContractBody(request requestcontract.Request) (string, string, []k6.FormField, error) {
	if request.ActiveBodyIdx < 0 || request.ActiveBodyIdx >= len(request.Bodies) {
		return "none", "", nil, nil
	}
	body := request.Bodies[request.ActiveBodyIdx]
	switch strings.ToLower(strings.TrimSpace(body.Type)) {
	case "", "none":
		return "none", "", nil, nil
	case "raw":
		mapped, err := b.protectK6Text(body.Raw, k6SensitiveBody(body.Raw))
		return k6RawBodyType(request.Headers, body.Raw), mapped, nil, err
	case "urlencoded", "formdata":
		bodyType := "urlencoded"
		if strings.EqualFold(body.Type, "formdata") {
			bodyType = "form"
		}
		form := make([]k6.FormField, 0, len(body.Form))
		for _, row := range body.Form {
			if !row.Enabled || strings.TrimSpace(row.Key) == "" {
				continue
			}
			key, err := b.protectK6Text(row.Key, false)
			if err != nil {
				return "", "", nil, err
			}
			value, err := b.protectK6Text(row.Value, k6SensitiveName(row.Key))
			if err != nil {
				return "", "", nil, err
			}
			form = append(form, k6.FormField{Key: key, Value: value, IsFile: bodyType == "form" && strings.HasPrefix(strings.TrimSpace(row.Value), "@file:")})
		}
		return bodyType, "", form, nil
	case "graphql":
		raw, err := k6GraphQLBody(body)
		if err != nil {
			return "", "", nil, err
		}
		mapped, err := b.protectK6Text(raw, k6SensitiveBody(raw))
		return "graphql", mapped, nil, err
	default:
		return "", "", nil, fmt.Errorf("body type %q is not supported by k6 export", body.Type)
	}
}

func k6GraphQLBody(body requestcontract.Body) (string, error) {
	query, err := jsonutil.Marshal(body.Raw)
	if err != nil {
		return "", fmt.Errorf("encode GraphQL query: %w", err)
	}
	var out strings.Builder
	out.WriteString(`{"query":`)
	out.Write(query)
	if strings.TrimSpace(body.GraphqlVariables) != "" {
		out.WriteString(`,"variables":`)
		out.WriteString(body.GraphqlVariables)
	}
	out.WriteString(`}`)
	return out.String(), nil
}

func (b *k6Adapter) mapK6Auth(auth requestcontract.Auth) (k6.AuthConfig, error) {
	typeName := strings.ToLower(strings.TrimSpace(auth.Type))
	out := k6.AuthConfig{Type: typeName}
	switch typeName {
	case "", "none":
		return out, nil
	case "bearer":
		value, err := b.protectK6Text(auth.Token, true)
		out.Token = value
		return out, err
	case "basic", "digest":
		username, err := b.protectK6Text(auth.Username, false)
		if err != nil {
			return out, err
		}
		password, err := b.protectK6Text(auth.Password, true)
		out.Username, out.Password = username, password
		return out, err
	case "apikey":
		name, err := b.protectK6Text(auth.Username, false)
		if err != nil {
			return out, err
		}
		value, err := b.protectK6Text(auth.Token, true)
		if strings.TrimSpace(name) == "" {
			name = "X-API-Key"
		}
		out.KeyName, out.KeyValue, out.KeyIn = name, value, "header"
		return out, err
	case "oauth2":
		return b.mapK6OAuth2(auth, out)
	case "aws4", "jwt":
		// The k6 generator emits an explicit unsupported-auth warning. Do not
		// copy signing keys into a plan that cannot use them.
		return out, nil
	default:
		// Keep the type so generation reports the unsupported mode instead of
		// silently treating it as no auth or as another supported mode.
		return out, nil
	}
}

func (b *k6Adapter) mapK6OAuth2(auth requestcontract.Auth, out k6.AuthConfig) (k6.AuthConfig, error) {
	if strings.TrimSpace(auth.OAuth2RefreshToken) != "" {
		return out, errors.New("OAuth2 refresh-token grants are not represented by k6.Plan")
	}
	out.OAuth2GrantType = strings.TrimSpace(auth.OAuth2GrantType)
	if out.OAuth2GrantType == "" {
		out.OAuth2GrantType = "client_credentials"
	}
	fields := []struct {
		value     string
		sensitive bool
		dest      *string
	}{
		{auth.Token, true, &out.Token},
		{auth.OAuth2TokenURL, false, &out.OAuth2TokenURL},
		{auth.OAuth2ClientID, false, &out.OAuth2ClientID},
		{auth.OAuth2ClientSecret, true, &out.OAuth2Secret},
		{auth.OAuth2Scope, false, &out.OAuth2Scope},
		{auth.Username, false, &out.OAuth2Username},
		{auth.Password, true, &out.OAuth2Password},
	}
	for _, field := range fields {
		value, err := b.protectK6Text(field.value, field.sensitive)
		if err != nil {
			return out, err
		}
		*field.dest = value
	}
	return out, nil
}

func k6EffectiveTimeout(ms int) (int, error) {
	if ms < 0 {
		return 0, errors.New("request timeout cannot be negative")
	}
	if ms == 0 {
		return k6DefaultTimeoutMs, nil
	}
	return ms, nil
}

func k6ExecRedirects(request httpexec.HTTPExecRequest) *int {
	if !request.FollowRedirects {
		zero := 0
		return &zero
	}
	if request.MaxRedirects > 0 {
		max := request.MaxRedirects
		return &max
	}
	return nil
}

func k6ContractRedirects(follow *bool) *int {
	if follow != nil && !*follow {
		zero := 0
		return &zero
	}
	return nil
}

func k6RawBodyType(headers []requestcontract.KVRow, body string) string {
	if body == "" {
		return "none"
	}
	contentType := ""
	for _, header := range headers {
		if header.Enabled && strings.EqualFold(strings.TrimSpace(header.Key), "Content-Type") {
			contentType = header.Value
			break
		}
	}
	return k6ContentTypeBodyType(contentType)
}

func k6ExecBodyType(headers map[string]string, body string) string {
	if body == "" {
		return "none"
	}
	for key, value := range headers {
		if strings.EqualFold(key, "Content-Type") {
			return k6ContentTypeBodyType(value)
		}
	}
	return k6ContentTypeBodyType("")
}

func k6ContentTypeBodyType(contentType string) string {
	mediaType := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	switch mediaType {
	case "application/json", "text/json":
		return "json"
	case "application/graphql":
		return "graphql"
	case "application/javascript", "text/javascript":
		return "javascript"
	case "application/xml", "text/xml":
		return "xml"
	case "text/html":
		return "html"
	default:
		return "text"
	}
}

var k6PathParameterPattern = regexp.MustCompile(`\{([A-Za-z_][A-Za-z0-9_-]*)\}`)

// validateK6BrowserEmulation prevents an export from silently weakening the
// browser rules requested on an httpexec send. k6 can emit Origin headers, but
// it cannot enforce the fetch CORS, CSP, credential and cookie state machine.
func validateK6BrowserEmulation(request httpexec.HTTPExecRequest) error {
	if !request.BrowserEmulation && strings.TrimSpace(request.BrowserOrigin) == "" &&
		!request.BrowserWithCredentials && !request.BrowserEnforceCORS &&
		!request.BrowserEnforceCSP && strings.TrimSpace(request.BrowserCSP) == "" {
		return nil
	}
	return errors.New("browser emulation requires the native load-test engine; k6 export cannot enforce browser origin, CORS, CSP or cookie rules")
}

func normalizeK6PathParams(raw string, rows []requestcontract.KVRow) string {
	values := map[string]bool{}
	for _, row := range rows {
		if row.Enabled && row.Key != "" {
			values[row.Key] = true
		}
	}
	matches := k6PathParameterPattern.FindAllStringIndex(raw, -1)
	if len(matches) == 0 {
		return raw
	}
	var out strings.Builder
	last := 0
	for _, match := range matches {
		if match[0] > 0 && raw[match[0]-1] == '{' || match[1] < len(raw) && raw[match[1]] == '}' {
			continue
		}
		key := raw[match[0]+1 : match[1]-1]
		if !values[key] {
			continue
		}
		out.WriteString(raw[last:match[0]])
		out.WriteString(":" + key)
		last = match[1]
	}
	out.WriteString(raw[last:])
	return out.String()
}
