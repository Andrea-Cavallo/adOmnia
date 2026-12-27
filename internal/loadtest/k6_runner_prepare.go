package loadtest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	k6 "github.com/Andrea-Cavallo/adOmnia/internal/loadtest/k6"
)

const k6ReportFileName = "report.html"

type k6PreparedRun struct {
	scenario        Scenario
	plan            k6.Plan
	processOptions  k6.ProcessOptions
	version         string
	startedAt       time.Time
	redactionValues []string
}

func (r *K6Runner) prepare(ctx context.Context, adapt func() (Scenario, k6.Plan, error)) (k6PreparedRun, error) {
	scenario, plan, err := adapt()
	if err != nil {
		return k6PreparedRun{}, err
	}
	if err := ctx.Err(); err != nil {
		return k6PreparedRun{}, err
	}
	if r.options.AuthorizeProcess == nil {
		return k6PreparedRun{}, errors.New("k6 run needs process authorization")
	}
	if err := r.options.AuthorizeProcess(ctx); err != nil {
		return k6PreparedRun{}, fmt.Errorf("authorize k6 process: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return k6PreparedRun{}, err
	}
	redactionValues := k6SecretValues(plan.RuntimeVariables())
	if err := resolveK6LinkedValues(ctx, &plan, r.options.ResolveLinkedSecret, &redactionValues); err != nil {
		return k6PreparedRun{}, err
	}
	export := ExportPlan(plan, k6.Options{SeparateData: true})
	if export.Error != "" {
		return k6PreparedRun{}, redactK6RunError(errors.New(export.Error), redactionValues)
	}
	environment, secrets, err := k6RunnerEnvironment(plan, r.options.IncludeReport)
	if err != nil {
		return k6PreparedRun{}, redactK6RunError(err, redactionValues)
	}
	redactionValues = append(redactionValues, secrets...)
	info := k6.Discover(ctx, r.options.Executable)
	if !info.Found {
		if info.Error == "" {
			info.Error = "k6 discovery failed"
		}
		return k6PreparedRun{}, redactK6RunError(errors.New(info.Error), redactionValues)
	}
	if err := ctx.Err(); err != nil {
		return k6PreparedRun{}, err
	}
	return k6PreparedRun{
		scenario: scenario,
		plan:     plan,
		processOptions: k6.ProcessOptions{
			Executable:  info.Path,
			Export:      export,
			Environment: environment,
			Secrets:     secrets,
			OnLine:      r.options.OnLine,
		},
		version:         info.Version,
		redactionValues: redactionValues,
	}, nil
}

func resolveK6LinkedValues(ctx context.Context, plan *k6.Plan, resolver K6LinkedSecretResolver, redactionValues *[]string) error {
	cache := map[string]string{}
	resolve := func(variable *k6.Variable) error {
		if !variable.Linked {
			if isK6LinkedValue(variable.Value) {
				return fmt.Errorf("linked secret variable %q was not marked for resolution", variable.Name)
			}
			return nil
		}
		if resolver == nil {
			return fmt.Errorf("linked secret variable %q needs a resolver", variable.Name)
		}
		if value, ok := cache[variable.Value]; ok {
			variable.Value = value
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		reference := variable.Value
		value, err := resolver(ctx, reference)
		if value != "" {
			*redactionValues = append(*redactionValues, value)
		}
		if err != nil {
			return redactK6RunError(fmt.Errorf("resolve linked secret variable %q: %w", variable.Name, err), *redactionValues)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if value == "" {
			return fmt.Errorf("linked secret variable %q resolved to an empty value", variable.Name)
		}
		if isK6LinkedValue(value) {
			return fmt.Errorf("linked secret variable %q resolved to another linked reference", variable.Name)
		}
		variable.Value = value
		cache[reference] = value
		return nil
	}
	for index := range plan.Variables {
		if err := resolve(&plan.Variables[index]); err != nil {
			return err
		}
	}
	for _, id := range slices.Sorted(maps.Keys(plan.Requests)) {
		request := plan.Requests[id]
		for index := range request.Variables {
			if err := resolve(&request.Variables[index]); err != nil {
				return err
			}
		}
		plan.Requests[id] = request
	}
	return nil
}

func k6SecretValues(variables []k6.Variable) []string {
	values := make([]string, 0, len(variables))
	for _, variable := range variables {
		if variable.Secret && variable.Value != "" {
			values = append(values, variable.Value)
		}
	}
	return values
}

func k6RunnerEnvironment(plan k6.Plan, includeReport bool) ([]string, []string, error) {
	dashboard := "false"
	if includeReport {
		dashboard = "true"
	}
	environment := []string{
		"K6_NO_USAGE_REPORT=true",
		"K6_WEB_DASHBOARD=" + dashboard,
		"K6_WEB_DASHBOARD_OPEN=false",
		"K6_WEB_DASHBOARD_EXPORT=" + k6ReportFileName,
		"K6_WEB_DASHBOARD_ADDRESS=127.0.0.1",
	}
	reserved := map[string]bool{}
	for _, entry := range environment {
		name, _, _ := strings.Cut(entry, "=")
		reserved[strings.ToUpper(name)] = true
	}
	reserved["K6_WEB_DASHBOARD_PORT"] = true
	if includeReport {
		port, err := freeK6DashboardPort()
		if err != nil {
			return nil, nil, fmt.Errorf("allocate k6 dashboard port: %w", err)
		}
		environment = append(environment, "K6_WEB_DASHBOARD_PORT="+strconv.Itoa(port))
	}
	variables := plan.RuntimeVariables()
	secrets := k6SecretValues(variables)
	for _, variable := range variables {
		if reserved[strings.ToUpper(variable.Name)] {
			return nil, nil, fmt.Errorf("variable %q is reserved by the k6 runner", variable.Name)
		}
		environment = append(environment, variable.Name+"="+variable.Value)
	}
	return environment, secrets, nil
}

func freeK6DashboardPort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		return 0, err
	}
	return port, nil
}

func redactK6RunError(err error, secrets []string) error {
	if err == nil {
		return nil
	}
	message := redactK6RunText(err.Error(), secrets)
	if message == err.Error() {
		return err
	}
	// Flatten only redacted errors so their cause chain cannot reintroduce a secret.
	return errors.New(message)
}

func redactK6RunText(text string, secrets []string) string {
	unique := map[string]struct{}{}
	for _, secret := range secrets {
		if secret != "" {
			unique[secret] = struct{}{}
		}
	}
	ordered := slices.Collect(maps.Keys(unique))
	slices.SortFunc(ordered, func(a, b string) int {
		if length := len(b) - len(a); length != 0 {
			return length
		}
		return strings.Compare(a, b)
	})
	for _, secret := range ordered {
		text = strings.ReplaceAll(text, secret, "[secret]")
	}
	return text
}
