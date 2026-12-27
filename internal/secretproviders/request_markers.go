package secretproviders

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
	"github.com/Andrea-Cavallo/adOmnia/internal/secrets"
)

var requestVariablePattern = regexp.MustCompile(`\{\{([^{}]+)\}\}`)

type requestMarkerTarget struct {
	label  string
	target *string
}

// ResolveRequestMarkers resolves markers before requestcontract builds and
// validates the outgoing payload. Only enabled request fields, the active body,
// applicable auth fields, and variables referenced by those fields are read.
func ResolveRequestMarkers(ctx context.Context, resolver MarkerResolver, workspaces []string, req *requestcontract.Request, vars map[string]string) error {
	if req == nil {
		return errors.New("secret resolution needs a request")
	}
	targets := requestMarkerTargets(req)
	referenced := referencedRequestVariables(targets, vars)
	if !requestTargetsContainMarkers(targets) && !requestVarsContainMarkers(vars, referenced) {
		return nil
	}
	if ctx == nil {
		return errors.New("secret resolution needs a context")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if resolver == nil {
		return errors.New("secret resolution needs a resolver")
	}
	for _, name := range sortedRequestVariables(referenced) {
		value := vars[name]
		if !secrets.ContainsMarker(value) {
			continue
		}
		resolved, err := resolveText(ctx, resolver, workspaces, value)
		if err != nil {
			return fmt.Errorf("variable %s: %w", name, err)
		}
		vars[name] = resolved
	}
	for _, target := range targets {
		if !secrets.ContainsMarker(*target.target) {
			continue
		}
		resolved, err := resolveText(ctx, resolver, workspaces, *target.target)
		if err != nil {
			return fmt.Errorf("%s: %w", target.label, err)
		}
		*target.target = resolved
	}
	return nil
}

func requestTargetsContainMarkers(targets []requestMarkerTarget) bool {
	for _, target := range targets {
		if secrets.ContainsMarker(*target.target) {
			return true
		}
	}
	return false
}

func requestVarsContainMarkers(vars map[string]string, referenced map[string]bool) bool {
	for name := range referenced {
		if secrets.ContainsMarker(vars[name]) {
			return true
		}
	}
	return false
}

func sortedRequestVariables(referenced map[string]bool) []string {
	names := make([]string, 0, len(referenced))
	for name := range referenced {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func referencedRequestVariables(targets []requestMarkerTarget, vars map[string]string) map[string]bool {
	referenced := map[string]bool{}
	if len(vars) == 0 {
		return referenced
	}
	for _, target := range targets {
		for _, match := range requestVariablePattern.FindAllStringSubmatch(*target.target, -1) {
			name := strings.TrimSpace(match[1])
			if strings.HasPrefix(name, "adomniaRef:") || strings.HasPrefix(name, "vault:") {
				continue
			}
			if _, ok := vars[name]; ok {
				referenced[name] = true
			}
		}
	}
	return referenced
}

func requestMarkerTargets(req *requestcontract.Request) []requestMarkerTarget {
	targets := []requestMarkerTarget{{label: "URL", target: &req.URL}}
	targets = appendRowTargets(targets, "query", req.Params)
	targets = appendRowTargets(targets, "path parameter", req.PathParams)
	targets = appendRowTargets(targets, "header", req.Headers)
	targets = appendBodyTargets(targets, req)
	return appendAuthTargets(targets, &req.Auth)
}

func appendRowTargets(targets []requestMarkerTarget, label string, rows []requestcontract.KVRow) []requestMarkerTarget {
	for index := range rows {
		if !rows[index].Enabled {
			continue
		}
		targets = append(targets,
			requestMarkerTarget{label: label + " name", target: &rows[index].Key},
			requestMarkerTarget{label: label + " value", target: &rows[index].Value},
		)
	}
	return targets
}

func appendBodyTargets(targets []requestMarkerTarget, req *requestcontract.Request) []requestMarkerTarget {
	if req.ActiveBodyIdx < 0 || req.ActiveBodyIdx >= len(req.Bodies) {
		return targets
	}
	body := &req.Bodies[req.ActiveBodyIdx]
	switch body.Type {
	case "raw":
		return append(targets, requestMarkerTarget{label: "body", target: &body.Raw})
	case "urlencoded", "formdata":
		return appendRowTargets(targets, "form", body.Form)
	case "graphql":
		return append(targets,
			requestMarkerTarget{label: "GraphQL query", target: &body.Raw},
			requestMarkerTarget{label: "GraphQL variables", target: &body.GraphqlVariables},
			requestMarkerTarget{label: "GraphQL operation name", target: &body.GraphqlOperationName},
		)
	default:
		return targets
	}
}

func appendAuthTargets(targets []requestMarkerTarget, auth *requestcontract.Auth) []requestMarkerTarget {
	add := func(label string, target *string) {
		targets = append(targets, requestMarkerTarget{label: label, target: target})
	}
	switch auth.Type {
	case "bearer":
		add("bearer token", &auth.Token)
	case "basic":
		add("basic auth username", &auth.Username)
		add("basic auth password", &auth.Password)
	case "apikey":
		add("API key name", &auth.Username)
		add("API key", &auth.Token)
	case "oauth2":
		add("OAuth2 token URL", &auth.OAuth2TokenURL)
		add("OAuth2 client ID", &auth.OAuth2ClientID)
		add("OAuth2 client secret", &auth.OAuth2ClientSecret)
		add("OAuth2 scope", &auth.OAuth2Scope)
		add("OAuth2 refresh token", &auth.OAuth2RefreshToken)
		add("OAuth2 username", &auth.Username)
		add("OAuth2 password", &auth.Password)
	case "aws4":
		add("AWS4 access key", &auth.AWSAccessKeyID)
		add("AWS4 secret key", &auth.AWSSecretKey)
		add("AWS4 region", &auth.AWSRegion)
		add("AWS4 service", &auth.AWSService)
		add("AWS4 session token", &auth.AWSSessionToken)
	}
	return targets
}
