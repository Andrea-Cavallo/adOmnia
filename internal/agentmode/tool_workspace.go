package agentmode

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionfs"
	"github.com/Andrea-Cavallo/adOmnia/internal/collectionresolve"
	"github.com/Andrea-Cavallo/adOmnia/internal/requestcontract"
)

const (
	maxToolVariables        = 64
	maxToolVariableKeyBytes = 128
	maxToolVariableBytes    = 64 * 1024
)

var toolSecretName = regexp.MustCompile(`(?i)(password|passwd|secret|token|api[-_ ]?key|authorization|passphrase|private[-_ ]?key|credential|cookie)`)

type workspaceView struct {
	ref        ThreadRef
	thread     Thread
	snapshot   WorkspaceSnapshot
	requests   []collectionresolve.ResolvedRequest
	hosts      []string
	secretKeys map[string]bool
	redactor   *adapterRedactor
}

func (b *ScopedToolBridge) loadWorkspace(ctx context.Context, ref ThreadRef, thread Thread) (workspaceView, error) {
	snapshot, err := b.workspace.LoadWorkspace(ctx, ref, thread)
	if err != nil {
		return workspaceView{}, err
	}
	snapshotRef, err := prepareRef(snapshot.Ref)
	if err != nil || keyForRef(snapshotRef) != keyForRef(ref) {
		return workspaceView{}, fmt.Errorf("%w: workspace result ref", ErrToolScope)
	}
	if snapshot.CollectionRef != thread.Collection {
		return workspaceView{}, fmt.Errorf("%w: workspace result collection", ErrToolScope)
	}
	requests, err := collectionresolve.ResolveRequests(snapshot.Collection)
	if err != nil {
		return workspaceView{}, err
	}
	secretKeys := workspaceSecretKeys(snapshot)
	view := workspaceView{
		ref: ref, thread: thread, snapshot: snapshot, requests: requests,
		secretKeys: secretKeys, redactor: newAdapterRedactor(workspaceSecretValues(snapshot, requests)),
	}
	if err := view.redactor.validate(); err != nil {
		return workspaceView{}, err
	}
	view.hosts = workspaceHostCandidates(snapshot, requests)
	return view, nil
}

func workspaceSecretKeys(snapshot WorkspaceSnapshot) map[string]bool {
	keys := map[string]bool{}
	collect := func(variables []requestcontract.Variable) {
		for _, variable := range variables {
			if variable.Enabled && (variable.Secret || toolSecretName.MatchString(variable.Key)) {
				keys[variable.Key] = true
			}
		}
	}
	collect(snapshot.Collection.Variables)
	walkCollectionNodes(snapshot.Collection.Children, func(node collectionfs.Node) {
		collect(node.Variables)
	})
	for _, environment := range snapshot.Environments {
		collect(environment.Variables)
	}
	return keys
}

func workspaceSecretValues(snapshot WorkspaceSnapshot, requests []collectionresolve.ResolvedRequest) []string {
	var secrets []string
	collectVariables := func(variables []requestcontract.Variable) {
		for _, variable := range variables {
			if variable.Enabled && variable.Value != "" && (variable.Secret || toolSecretName.MatchString(variable.Key)) {
				secrets = append(secrets, variable.Value)
			}
		}
	}
	collectVariables(snapshot.Collection.Variables)
	collectAuth := func(auth requestcontract.Auth) {
		for _, value := range []string{
			auth.Token, auth.Username, auth.Password, auth.OAuth2ClientSecret, auth.OAuth2RefreshToken,
			auth.AWSAccessKeyID, auth.AWSSecretKey, auth.AWSSessionToken,
		} {
			if value != "" {
				secrets = append(secrets, value)
			}
		}
	}
	collectAuth(snapshot.Collection.Auth)
	walkCollectionNodes(snapshot.Collection.Children, func(node collectionfs.Node) {
		collectVariables(node.Variables)
		collectAuth(node.Auth)
		secrets = appendRowSecrets(secrets, node.Headers)
	})
	for _, environment := range snapshot.Environments {
		collectVariables(environment.Variables)
	}
	for _, request := range requests {
		collectAuth(request.Request.Auth)
		secrets = appendRowSecrets(secrets, request.Request.Headers)
		secrets = appendRowSecrets(secrets, request.Request.Params)
		for _, body := range request.Request.Bodies {
			secrets = appendRowSecrets(secrets, body.Form)
		}
	}
	return secrets
}

func appendRowSecrets(secrets []string, rows []requestcontract.KVRow) []string {
	for _, row := range rows {
		if row.Enabled && row.Value != "" && toolSecretName.MatchString(row.Key) {
			secrets = append(secrets, row.Value)
		}
	}
	return secrets
}

func walkCollectionNodes(nodes []collectionfs.Node, visit func(collectionfs.Node)) {
	for _, node := range nodes {
		visit(node)
		walkCollectionNodes(node.Children, visit)
	}
}

func workspaceHostCandidates(snapshot WorkspaceSnapshot, requests []collectionresolve.ResolvedRequest) []string {
	hosts := append([]string(nil), snapshot.WorkspaceHosts...)
	add := func(raw string) {
		if host := destinationHost(raw); host != "" {
			hosts = append(hosts, host)
		}
	}
	environments := append([]collectionfs.Environment{{}}, snapshot.Environments...)
	for _, request := range requests {
		add(request.Request.URL)
		for _, environment := range environments {
			values, _ := enabledVariables(environment.Variables, true)
			vars := mergeVariableMaps(request.Vars, values)
			add(requestcontract.SubstituteVars(request.Request.URL, vars))
			for _, value := range vars {
				add(value)
			}
		}
	}
	return hosts
}

func enabledVariables(variables []requestcontract.Variable, includeSecrets bool) (map[string]string, map[string]bool) {
	values := map[string]string{}
	secretKeys := map[string]bool{}
	for _, variable := range variables {
		if !variable.Enabled || strings.TrimSpace(variable.Key) == "" {
			continue
		}
		secret := variable.Secret || toolSecretName.MatchString(variable.Key)
		if secret {
			secretKeys[variable.Key] = true
		}
		if secret && !includeSecrets {
			continue
		}
		values[variable.Key] = variable.Value
	}
	return values, secretKeys
}

func mergeVariableMaps(base, overlay map[string]string) map[string]string {
	out := make(map[string]string, len(base)+len(overlay))
	maps.Copy(out, base)
	maps.Copy(out, overlay)
	return out
}

func (v *workspaceView) selectedEnvironment() (collectionfs.Environment, error) {
	name := strings.TrimSpace(v.thread.Environment)
	if name == "" {
		return collectionfs.Environment{}, nil
	}
	var found *collectionfs.Environment
	for index := range v.snapshot.Environments {
		environment := &v.snapshot.Environments[index]
		if environment.Name != name {
			continue
		}
		if found != nil {
			return collectionfs.Environment{}, fmt.Errorf("environment %q is ambiguous", name)
		}
		found = environment
	}
	if found == nil {
		return collectionfs.Environment{}, fmt.Errorf("environment %q is not in this workspace", name)
	}
	return *found, nil
}

func (v *workspaceView) variables(request *collectionresolve.ResolvedRequest, overrides map[string]string, includeSecrets bool) (map[string]string, error) {
	if err := v.validateOverrides(overrides); err != nil {
		return nil, err
	}
	values := map[string]string{}
	if request != nil {
		values = mergeVariableMaps(values, request.Vars)
	} else {
		root, _ := enabledVariables(v.snapshot.Collection.Variables, includeSecrets)
		values = mergeVariableMaps(values, root)
	}
	environment, err := v.selectedEnvironment()
	if err != nil {
		return nil, err
	}
	environmentValues, _ := enabledVariables(environment.Variables, includeSecrets)
	values = mergeVariableMaps(values, environmentValues)
	if !includeSecrets {
		for key := range v.secretKeys {
			delete(values, key)
		}
	}
	return mergeVariableMaps(values, overrides), nil
}

func (v *workspaceView) validateOverrides(overrides map[string]string) error {
	if len(overrides) > maxToolVariables {
		return fmt.Errorf("at most %d variable overrides are allowed", maxToolVariables)
	}
	for key, value := range overrides {
		if strings.TrimSpace(key) == "" || key != strings.TrimSpace(key) || len(key) > maxToolVariableKeyBytes || !utf8.ValidString(key) {
			return errors.New("variable override name is invalid")
		}
		for _, char := range key {
			if unicode.IsControl(char) {
				return errors.New("variable override name must not contain control characters")
			}
		}
		if toolSecretName.MatchString(key) || v.secretKeys[key] {
			return fmt.Errorf("secret variable %q must come from the saved scoped environment", key)
		}
		if len(value) > maxToolVariableBytes || !utf8.ValidString(value) {
			return fmt.Errorf("variable override %q is invalid or too large", key)
		}
		if strings.Contains(value, "vault:") || strings.Contains(value, "{{adomniaRef:") {
			return fmt.Errorf("variable override %q must not resolve secret markers", key)
		}
	}
	return nil
}
