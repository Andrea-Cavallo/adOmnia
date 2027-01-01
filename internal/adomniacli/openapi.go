package adomniacli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/collectionfs"
	"github.com/Andrea-Cavallo/adOmnia/internal/oassync"
)

const openAPICheckTimeout = 35 * time.Second

var openAPIVariablePattern = regexp.MustCompile(`\{\{([^{}]+)\}\}`)

type openAPIRepeatFlag []string

func (f *openAPIRepeatFlag) String() string { return "" }

func (f *openAPIRepeatFlag) Set(value string) error {
	*f = append(*f, value)
	return nil
}

type openAPICheckOptions struct {
	workspace     string
	collection    string
	source        string
	spec          string
	sourceKind    string
	pinnedVersion string
	reporter      string
	out           string
	insecure      bool
	headers       openAPIRepeatFlag
	variables     openAPIRepeatFlag
	positional    []string
}

// OpenAPI runs the `adomnia openapi` subcommands; today: spec drift checks.
func OpenAPI(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, openAPIUsage)
		return 2
	}
	if isOpenAPIHelp(args[0]) {
		fmt.Fprint(stdout, openAPIUsage)
		return 0
	}
	if args[0] != "check" {
		fmt.Fprintf(stderr, "adomnia openapi: unknown command %q (try adomnia openapi check)\n", args[0])
		return 2
	}
	return runOpenAPICheck(args[1:], stdout, stderr)
}

func runOpenAPICheck(args []string, stdout, stderr io.Writer) int {
	if hasOpenAPIHelp(args) {
		fmt.Fprint(stdout, openAPICheckUsage)
		return 0
	}
	options, err := parseOpenAPICheckOptions(args, stderr)
	if err != nil {
		return 2
	}
	if err := validateOpenAPICheckOptions(options); err != nil {
		fmt.Fprintf(stderr, "adomnia openapi check: %v\n%s", err, openAPICheckUsage)
		return 2
	}
	root, err := filepath.Abs(options.workspace)
	if err != nil {
		return openAPICheckError(stderr, err)
	}
	collectionDir, err := resolveOpenAPICollectionDir(root, options)
	if err != nil {
		return openAPICheckError(stderr, err)
	}
	collection, err := collectionfs.ImportCollection(collectionDir)
	if err != nil {
		return openAPICheckError(stderr, fmt.Errorf("reading collection folder: %w", err))
	}
	values, err := openAPICLIValues(collection, options.variables)
	if err != nil {
		return openAPICheckError(stderr, err)
	}
	source, fetchOptions, err := openAPICLISource(options, values)
	if err != nil {
		return openAPICheckError(stderr, err)
	}
	request, err := oassync.MapCollectionSource(collection, root, collectionDir, source)
	if err != nil {
		return openAPICheckError(stderr, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), openAPICheckTimeout)
	defer cancel()
	diff, err := oassync.CheckCollectionDrift(ctx, request, collection, fetchOptions)
	if err != nil {
		return openAPICheckError(stderr, err)
	}
	rendered, err := renderOpenAPIDiff(diff, options.reporter)
	if err != nil {
		return openAPICheckError(stderr, err)
	}
	if err := emitOpenAPIReport(rendered, options.out, stdout); err != nil {
		return openAPICheckError(stderr, fmt.Errorf("writing report: %w", err))
	}
	if diff.InSync {
		return 0
	}
	return 1
}

func parseOpenAPICheckOptions(args []string, stderr io.Writer) (openAPICheckOptions, error) {
	options := openAPICheckOptions{}
	flags := flag.NewFlagSet("adomnia openapi check", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.StringVar(&options.workspace, "workspace", ".", "root for the collection and relative spec paths")
	flags.StringVar(&options.collection, "collection", "", "collection folder, or name/ID with a local snapshot")
	flags.StringVar(&options.source, "source", "", "current spec URL or file")
	flags.StringVar(&options.spec, "spec", "", "current local spec file, instead of --source")
	flags.StringVar(&options.sourceKind, "source-kind", "", "source kind: file or url (inferred by default)")
	flags.StringVar(&options.pinnedVersion, "pinned-version", "", "required revision metadata for a URL source")
	flags.StringVar(&options.reporter, "reporter", "cli", "reporter: cli or json")
	flags.StringVar(&options.out, "out", "", "write the report to this file instead of stdout")
	flags.BoolVar(&options.insecure, "insecure", false, "skip TLS verification for this explicit fetch")
	flags.Var(&options.headers, "header", "request header as Name=Value or Name: Value (repeatable)")
	flags.Var(&options.variables, "var", "variable as KEY=VALUE (repeatable)")
	flags.Usage = func() { fmt.Fprint(stderr, openAPICheckUsage) }
	positional, err := parseOpenAPIPositionals(flags, args)
	options.positional = positional
	return options, err
}

func parseOpenAPIPositionals(flags *flag.FlagSet, args []string) ([]string, error) {
	positional := []string{}
	for len(args) > 0 {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		args = flags.Args()
		if len(args) == 0 {
			return positional, nil
		}
		positional = append(positional, args[0])
		args = args[1:]
	}
	return positional, nil
}

func validateOpenAPICheckOptions(options openAPICheckOptions) error {
	if len(options.positional) > 1 {
		return errors.New("only one collection folder may be checked")
	}
	if options.collection != "" && len(options.positional) == 1 {
		return errors.New("pass the collection folder either positionally or with --collection, not both")
	}
	if options.collection == "" && len(options.positional) == 0 {
		return errors.New("a collection folder is required")
	}
	if options.source == "" && options.spec == "" {
		return errors.New("an OpenAPI source is required; pass --source or --spec")
	}
	if options.source != "" && options.spec != "" {
		return errors.New("--source and --spec are mutually exclusive")
	}
	if options.reporter != "cli" && options.reporter != "json" {
		return fmt.Errorf("unknown reporter %q (use cli or json)", options.reporter)
	}
	switch strings.ToLower(strings.TrimSpace(options.sourceKind)) {
	case "", "file", "url":
		return nil
	default:
		return fmt.Errorf("unknown source kind %q (use file or url)", options.sourceKind)
	}
}

func resolveOpenAPICollectionDir(root string, options openAPICheckOptions) (string, error) {
	target := options.collection
	if len(options.positional) == 1 {
		target = options.positional[0]
	}
	requested := strings.TrimSpace(target)
	if requested == "" {
		return "", errors.New("a collection folder is required")
	}
	candidate := requested
	if !filepath.IsAbs(candidate) {
		candidate = filepath.Join(root, candidate)
	}
	absolute, err := filepath.Abs(candidate)
	if err != nil {
		return "", fmt.Errorf("resolving collection folder: %w", err)
	}
	info, statErr := os.Stat(absolute)
	if statErr == nil {
		if !info.IsDir() {
			return "", fmt.Errorf("collection target %s is not a folder", absolute)
		}
		return absolute, nil
	}
	if !errors.Is(statErr, os.ErrNotExist) || filepath.IsAbs(requested) {
		return "", fmt.Errorf("reading collection folder: %w", statErr)
	}
	matched, lookupErr := findOpenAPICollectionByName(root, requested)
	if lookupErr != nil {
		return "", lookupErr
	}
	if matched != "" {
		return matched, nil
	}
	return "", fmt.Errorf("reading collection folder: %w", statErr)
}

func findOpenAPICollectionByName(root, name string) (string, error) {
	snapshots, err := oassync.ListPinnedSnapshots(root)
	if err != nil {
		return "", fmt.Errorf("resolving collection name: %w", err)
	}
	matched := ""
	for _, snapshot := range snapshots {
		collection, err := collectionfs.ImportCollection(snapshot.CollectionDir)
		if err != nil {
			continue
		}
		if strings.TrimSpace(collection.Name) != name && strings.TrimSpace(collection.ID) != name {
			continue
		}
		if matched != "" && matched != snapshot.CollectionDir {
			return "", fmt.Errorf("collection %q is ambiguous; pass its folder instead", name)
		}
		matched = snapshot.CollectionDir
	}
	return matched, nil
}

func openAPICLIValues(collection collectionfs.Collection, overrides openAPIRepeatFlag) (map[string]string, error) {
	values := map[string]string{}
	for _, variable := range collection.Variables {
		if variable.Enabled && strings.TrimSpace(variable.Key) != "" {
			values[variable.Key] = variable.Value
		}
	}
	for _, item := range overrides {
		key, value, ok := strings.Cut(item, "=")
		if !ok || strings.TrimSpace(key) == "" {
			return nil, errors.New("--var expects KEY=VALUE")
		}
		values[strings.TrimSpace(key)] = value
	}
	return values, nil
}

func openAPICLISource(options openAPICheckOptions, values map[string]string) (oassync.Source, oassync.FetchOptions, error) {
	location := options.source
	kind := strings.ToLower(strings.TrimSpace(options.sourceKind))
	if options.spec != "" {
		location = options.spec
		kind = "file"
	}
	resolvedLocation, err := expandOpenAPIVariables(location, values)
	if err != nil {
		return oassync.Source{}, oassync.FetchOptions{}, fmt.Errorf("resolving spec source: %w", err)
	}
	if options.spec != "" && isOpenAPIHTTPURL(resolvedLocation) {
		return oassync.Source{}, oassync.FetchOptions{}, errors.New("--spec expects a local file; use --source for a URL")
	}
	if kind == "" {
		kind = "file"
		if isOpenAPIHTTPURL(resolvedLocation) {
			kind = "url"
		}
	}
	pinnedVersion, err := expandOpenAPIVariables(options.pinnedVersion, values)
	if err != nil {
		return oassync.Source{}, oassync.FetchOptions{}, fmt.Errorf("resolving pinned version: %w", err)
	}
	source := oassync.Source{Kind: oassync.SourceKind(kind), Location: resolvedLocation, PinnedVersion: pinnedVersion}
	if err := source.Validate(); err != nil {
		return oassync.Source{}, oassync.FetchOptions{}, err
	}
	headers, err := openAPICLIHeaders(options.headers, values)
	if err != nil {
		return oassync.Source{}, oassync.FetchOptions{}, err
	}
	return source, oassync.FetchOptions{Headers: headers, SkipTLSVerification: options.insecure}, nil
}

func openAPICLIHeaders(rows openAPIRepeatFlag, values map[string]string) ([]oassync.SourceHeader, error) {
	headers := make([]oassync.SourceHeader, 0, len(rows))
	for _, row := range rows {
		key, value, ok := splitOpenAPIHeader(row)
		if !ok || strings.TrimSpace(key) == "" {
			return nil, errors.New("--header expects Name=Value or Name: Value")
		}
		resolvedKey, err := expandOpenAPIVariables(strings.TrimSpace(key), values)
		if err != nil {
			return nil, fmt.Errorf("resolving header name: %w", err)
		}
		resolvedValue, err := expandOpenAPIVariables(value, values)
		if err != nil {
			return nil, fmt.Errorf("resolving header %s: %w", resolvedKey, err)
		}
		headers = append(headers, oassync.SourceHeader{Key: resolvedKey, Value: resolvedValue, Enabled: true})
	}
	return headers, nil
}

func splitOpenAPIHeader(row string) (string, string, bool) {
	equals := strings.Index(row, "=")
	colon := strings.Index(row, ":")
	if colon >= 0 && (equals < 0 || colon < equals) {
		return row[:colon], row[colon+1:], true
	}
	if equals >= 0 {
		return row[:equals], row[equals+1:], true
	}
	return "", "", false
}

func expandOpenAPIVariables(value string, values map[string]string) (string, error) {
	missing := []string{}
	expanded := openAPIVariablePattern.ReplaceAllStringFunc(value, func(token string) string {
		key := strings.TrimSpace(token[2 : len(token)-2])
		replacement, ok := values[key]
		if !ok {
			missing = append(missing, key)
			return token
		}
		return replacement
	})
	if len(missing) > 0 {
		sort.Strings(missing)
		return "", fmt.Errorf("the spec source uses unset variable %q", missing[0])
	}
	if strings.Contains(expanded, "{{") {
		return "", errors.New("the spec source contains an unresolved variable template")
	}
	return expanded, nil
}

func isOpenAPIHTTPURL(value string) bool {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil {
		return false
	}
	return strings.EqualFold(parsed.Scheme, "http") || strings.EqualFold(parsed.Scheme, "https")
}

func isOpenAPIHelp(value string) bool {
	switch value {
	case "help", "-h", "--help", "-help":
		return true
	default:
		return false
	}
}

func hasOpenAPIHelp(args []string) bool {
	return slices.ContainsFunc(args, isOpenAPIHelp)
}

func openAPICheckError(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "adomnia openapi check: %v\n", err)
	return 2
}
