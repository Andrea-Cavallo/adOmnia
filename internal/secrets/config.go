package secrets

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	TypeEnv               = "env"
	TypeVault             = "vault"
	TypeOnePassword       = "1password"
	TypeAWSSecretsManager = "aws-secrets-manager"
	TypeAWSParameterStore = "aws-ssm"
	TypeGCPSecretManager  = "gcp-secret-manager"
	TypeAzureKeyVault     = "azure-key-vault"
	TypeBitwarden         = "bitwarden"
	TypeDoppler           = "doppler"
	TypeInfisical         = "infisical"
	TypeCommand           = "command"
	TypeKeePassXC         = "keepassxc"
	TypePasswork          = "passwork"

	DefaultCacheTTL = 5 * time.Minute
	DefaultTimeout  = 10 * time.Second
	MaxCacheTTL     = 24 * time.Hour
	MinTimeout      = time.Second
	MaxTimeout      = 10 * time.Minute
	maxNameLength   = 80
)

var (
	providerIDPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	awsRegionPattern    = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-\d$`)
	gcpProjectPattern   = regexp.MustCompile(`^[a-z][a-z0-9-]{4,28}[a-z0-9]$|^[0-9]{6,20}$`)
	vaultMountPattern   = regexp.MustCompile(`^[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)*$`)
	awsRoleARNPattern   = regexp.MustCompile(`^arn:aws[a-z-]*:iam::\d{12}:role/[\w+=,.@/-]+$`)
	awsMFASerialPattern = regexp.MustCompile(`^arn:aws[a-z-]*:iam::\d{12}:mfa/[\w+=,.@/-]+$|^[A-Z0-9]{9,64}$`)
	guidPattern         = regexp.MustCompile(`^[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}$`)
	domainPattern       = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)+$`)

	passworkHostLabel    = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
	passworkNumericLabel = regexp.MustCompile(`^([0-9]+|0[xX][a-fA-F0-9]+)$`)
)

const (
	defaultKubernetesTokenPath = "/var/run/secrets/kubernetes.io/serviceaccount/token"
	defaultOIDCRedirectURI     = "http://localhost:8250/oidc/callback"
)

type AuthConfig struct {
	Method      string `json:"method,omitempty" yaml:"method,omitempty"`
	RoleID      string `json:"roleId,omitempty" yaml:"roleId,omitempty"`
	Role        string `json:"role,omitempty" yaml:"role,omitempty"`
	Mount       string `json:"mount,omitempty" yaml:"mount,omitempty"`
	TokenPath   string `json:"tokenPath,omitempty" yaml:"tokenPath,omitempty"`
	RedirectURI string `json:"redirectUri,omitempty" yaml:"redirectUri,omitempty"`
	TenantID    string `json:"tenantId,omitempty" yaml:"tenantId,omitempty"`
	ClientID    string `json:"clientId,omitempty" yaml:"clientId,omitempty"`
	Username    string `json:"username,omitempty" yaml:"username,omitempty"`
}

// Config describes an external secret provider and its persisted wire settings.
type Config struct {
	ID            string        `json:"id"`
	Type          string        `json:"type"`
	Name          string        `json:"name,omitempty"`
	Address       string        `json:"address,omitempty"`
	Namespace     string        `json:"namespace,omitempty"`
	CACert        string        `json:"caCert,omitempty"`
	SkipTLSVerify bool          `json:"skipTlsVerify,omitempty"`
	Account       string        `json:"account,omitempty"`
	Region        string        `json:"region,omitempty"`
	Profile       string        `json:"profile,omitempty"`
	Endpoint      string        `json:"endpoint,omitempty"`
	Project       string        `json:"project,omitempty"`
	Command       []string      `json:"command,omitempty"`
	RoleARN       string        `json:"roleArn,omitempty"`
	ExternalID    string        `json:"externalId,omitempty"`
	MFASerial     string        `json:"mfaSerial,omitempty"`
	Auth          AuthConfig    `json:"auth"`
	CacheTTL      time.Duration `json:"-"`
	Timeout       time.Duration `json:"-"`
}

func (c Config) DisplayName() string {
	if strings.TrimSpace(c.Name) != "" {
		return c.Name
	}
	return c.ID
}

func (c Config) Hash() string {
	material := struct {
		Type          string     `json:"type"`
		Address       string     `json:"address"`
		Namespace     string     `json:"namespace"`
		CACert        string     `json:"caCert"`
		SkipTLSVerify bool       `json:"skipTlsVerify"`
		Account       string     `json:"account,omitempty"`
		Region        string     `json:"region,omitempty"`
		Profile       string     `json:"profile,omitempty"`
		Endpoint      string     `json:"endpoint,omitempty"`
		Project       string     `json:"project,omitempty"`
		Command       []string   `json:"command,omitempty"`
		Auth          AuthConfig `json:"auth"`
		RoleARN       string     `json:"roleArn,omitempty"`
		ExternalID    string     `json:"externalId,omitempty"`
		MFASerial     string     `json:"mfaSerial,omitempty"`
	}{c.Type, strings.TrimRight(strings.TrimSpace(c.Address), "/"), strings.TrimSpace(c.Namespace), strings.TrimSpace(c.CACert), c.SkipTLSVerify, c.Account, c.Region, c.Profile, strings.TrimRight(c.Endpoint, "/"), c.Project, c.Command, c.Auth, c.RoleARN, c.ExternalID, c.MFASerial}
	encoded, _ := json.Marshal(material)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// ParseConfigs validates raw provider configs, rejecting invalid entries and duplicate IDs.
func ParseConfigs(raw []map[string]any) ([]Config, []error) {
	var configs []Config
	var problems []error
	seen := map[string]bool{}
	for index, item := range raw {
		config, err := ParseConfig(item)
		if err != nil {
			problems = append(problems, fmt.Errorf("secretProviders[%d]: %w", index, err))
			continue
		}
		if seen[config.ID] {
			problems = append(problems, fmt.Errorf("secretProviders[%d]: duplicate id %q", index, config.ID))
			continue
		}
		seen[config.ID] = true
		configs = append(configs, config)
	}
	return configs, problems
}

// ParseConfig validates and normalizes one raw provider config.
func ParseConfig(item map[string]any) (Config, error) {
	if kind, _ := item["type"].(string); strings.TrimSpace(kind) == TypePasswork {
		clean, err := passworkConfigFields(item)
		if err != nil {
			return Config{Type: TypePasswork}, err
		}
		item = clean
	}
	config := Config{
		ID:            strings.TrimSpace(stringField(item, "id")),
		Type:          strings.TrimSpace(stringField(item, "type")),
		Name:          strings.TrimSpace(stringField(item, "name")),
		Address:       strings.TrimSpace(stringField(item, "address")),
		Namespace:     strings.TrimSpace(stringField(item, "namespace")),
		CACert:        strings.TrimSpace(stringField(item, "caCert")),
		SkipTLSVerify: boolField(item, "skipTlsVerify"),
		Account:       strings.TrimSpace(stringField(item, "account")),
		Region:        strings.TrimSpace(stringField(item, "region")),
		Profile:       strings.TrimSpace(stringField(item, "profile")),
		Endpoint:      strings.TrimSpace(stringField(item, "endpoint")),
		Project:       strings.TrimSpace(stringField(item, "project")),
		Command:       stringListField(item, "command"),
		RoleARN:       strings.TrimSpace(stringField(item, "roleArn")),
		ExternalID:    strings.TrimSpace(stringField(item, "externalId")),
		MFASerial:     strings.TrimSpace(stringField(item, "mfaSerial")),
		CacheTTL:      DefaultCacheTTL,
		Timeout:       DefaultTimeout,
	}
	if auth, ok := item["auth"].(map[string]any); ok {
		config.Auth = AuthConfig{
			Method:      strings.TrimSpace(stringField(auth, "method")),
			RoleID:      strings.TrimSpace(stringField(auth, "roleId")),
			Role:        strings.TrimSpace(stringField(auth, "role")),
			Mount:       strings.Trim(strings.TrimSpace(stringField(auth, "mount")), "/"),
			TokenPath:   strings.TrimSpace(stringField(auth, "tokenPath")),
			RedirectURI: strings.TrimSpace(stringField(auth, "redirectUri")),
			TenantID:    strings.TrimSpace(stringField(auth, "tenantId")),
			ClientID:    strings.TrimSpace(stringField(auth, "clientId")),
			Username:    strings.TrimSpace(stringField(auth, "username")),
		}
	}
	if !providerIDPattern.MatchString(config.ID) {
		return config, fmt.Errorf("id %q must be lowercase letters, digits, - or _", config.ID)
	}
	if ttl, ok, err := durationField(item, "cacheTtl"); err != nil {
		return config, fmt.Errorf("provider %q: %w", config.ID, err)
	} else if ok {
		if ttl > MaxCacheTTL {
			return config, fmt.Errorf("provider %q: cacheTtl %s is longer than 24h; use session to keep values until adOmnia quits", config.ID, ttl)
		}
		config.CacheTTL = ttl
	}
	if timeout, ok, err := durationField(item, "timeout"); err != nil {
		return config, fmt.Errorf("provider %q: %w", config.ID, err)
	} else if ok {
		if timeout < MinTimeout || timeout > MaxTimeout {
			return config, fmt.Errorf("provider %q: timeout must be between 1s and 10m", config.ID)
		}
		config.Timeout = timeout
	}
	switch config.Type {
	case TypeEnv, TypePasswork:
	case TypeVault:
		normalized, err := normalizeVault(config)
		if err != nil {
			return normalized, err
		}
		config = normalized
	case TypeOnePassword:
	case TypeAWSSecretsManager, TypeAWSParameterStore:
		if err := validateAWS(config); err != nil {
			return config, err
		}
	case TypeGCPSecretManager:
		if config.Project == "" {
			return config, fmt.Errorf("provider %q: project is required", config.ID)
		}
		if !gcpProjectPattern.MatchString(config.Project) {
			return config, fmt.Errorf("provider %q: project %q is not a Google Cloud project id or number", config.ID, config.Project)
		}
		if err := requireURL(config, config.Endpoint, "endpoint", false); err != nil {
			return config, err
		}
	case TypeAzureKeyVault:
		normalized, err := normalizeAzure(config)
		if err != nil {
			return normalized, err
		}
		config = normalized
	case TypeBitwarden:
		if err := requireURL(config, config.Address, "address", false); err != nil {
			return config, err
		}
	case TypeDoppler:
		if err := requireURL(config, config.Address, "address", false); err != nil {
			return config, err
		}
	case TypeInfisical:
		if config.Project == "" {
			return config, fmt.Errorf("provider %q: project is required", config.ID)
		}
		if err := requireURL(config, config.Address, "address", false); err != nil {
			return config, err
		}
		switch config.Auth.Method {
		case "", "token":
			config.Auth.Method = "token"
		case "universal":
			if config.Auth.ClientID == "" {
				return config, fmt.Errorf("provider %q: auth.clientId is required for universal", config.ID)
			}
		default:
			return config, fmt.Errorf("provider %q: unsupported auth method %q", config.ID, config.Auth.Method)
		}
	case TypeKeePassXC:
	case TypeCommand:
		if len(config.Command) == 0 || strings.TrimSpace(config.Command[0]) == "" {
			return config, fmt.Errorf("provider %q: command is required, like [pass, show, \"{path}\"]", config.ID)
		}
	case "":
		return config, fmt.Errorf("provider %q: type is required", config.ID)
	default:
		return config, fmt.Errorf("provider %q: unsupported type %q", config.ID, config.Type)
	}
	if err := validateCommonFields(config); err != nil {
		return config, err
	}
	return config, nil
}

// normalizeVault checks the Vault settings and fills in the auth method defaults.
func normalizeVault(config Config) (Config, error) {
	if err := requireURL(config, config.Address, "address", true); err != nil {
		return config, err
	}
	if strings.HasPrefix(config.Namespace, "/") || strings.HasSuffix(config.Namespace, "/") {
		return config, fmt.Errorf("provider %q: namespace %q must not start or end with /", config.ID, config.Namespace)
	}
	if config.Auth.Mount != "" && !vaultMountPattern.MatchString(config.Auth.Mount) {
		return config, fmt.Errorf("provider %q: auth.mount %q must be a path like approle or auth/team-a", config.ID, config.Auth.Mount)
	}
	switch config.Auth.Method {
	case "", "token":
		config.Auth.Method = "token"
	case "approle":
		if config.Auth.RoleID == "" {
			return config, fmt.Errorf("provider %q: auth.roleId is required for approle", config.ID)
		}
		if config.Auth.Mount == "" {
			config.Auth.Mount = "approle"
		}
	case "kubernetes":
		if config.Auth.Role == "" {
			return config, fmt.Errorf("provider %q: auth.role is required for kubernetes", config.ID)
		}
		if config.Auth.Mount == "" {
			config.Auth.Mount = "kubernetes"
		}
		if config.Auth.TokenPath == "" {
			config.Auth.TokenPath = defaultKubernetesTokenPath
		}
	case "ldap", "userpass":
		if config.Auth.Mount == "" {
			config.Auth.Mount = config.Auth.Method
		}
	case "oidc":
		if config.Auth.Mount == "" {
			config.Auth.Mount = "oidc"
		}
		if config.Auth.RedirectURI == "" {
			config.Auth.RedirectURI = defaultOIDCRedirectURI
		}
		if err := validLoopbackRedirect(config.Auth.RedirectURI); err != nil {
			return config, fmt.Errorf("provider %q: auth.redirectUri %w", config.ID, err)
		}
	default:
		return config, fmt.Errorf("provider %q: unsupported auth method %q", config.ID, config.Auth.Method)
	}
	return config, nil
}

// validateAWS checks the region, endpoint and role settings.
func validateAWS(config Config) error {
	if config.Region == "" {
		return fmt.Errorf("provider %q: region is required", config.ID)
	}
	if !awsRegionPattern.MatchString(config.Region) {
		return fmt.Errorf("provider %q: region %q is not an AWS region like eu-central-1", config.ID, config.Region)
	}
	if err := requireURL(config, config.Endpoint, "endpoint", false); err != nil {
		return err
	}
	if config.RoleARN != "" && !awsRoleARNPattern.MatchString(config.RoleARN) {
		return fmt.Errorf("provider %q: roleArn %q is not an IAM role ARN like arn:aws:iam::123456789012:role/name", config.ID, config.RoleARN)
	}
	if config.ExternalID != "" && (config.RoleARN == "" || len(config.ExternalID) < 2 || len(config.ExternalID) > 1224) {
		return fmt.Errorf("provider %q: externalId needs roleArn and must be 2-1224 characters", config.ID)
	}
	if config.MFASerial != "" && !awsMFASerialPattern.MatchString(config.MFASerial) {
		return fmt.Errorf("provider %q: mfaSerial %q is not an MFA device ARN like arn:aws:iam::123456789012:mfa/name", config.ID, config.MFASerial)
	}
	return nil
}

// normalizeAzure checks the Key Vault settings and fills in the auth method default.
func normalizeAzure(config Config) (Config, error) {
	if err := requireURL(config, config.Address, "address", true); err != nil {
		return config, err
	}
	switch config.Auth.Method {
	case "", "cli":
		config.Auth.Method = "cli"
	case "client-secret":
		if config.Auth.TenantID == "" || config.Auth.ClientID == "" {
			return config, fmt.Errorf("provider %q: auth.tenantId and auth.clientId are required for client-secret", config.ID)
		}
		if !guidPattern.MatchString(config.Auth.ClientID) {
			return config, fmt.Errorf("provider %q: auth.clientId %q is not an application (client) ID like 00000000-0000-0000-0000-000000000000", config.ID, config.Auth.ClientID)
		}
	default:
		return config, fmt.Errorf("provider %q: unsupported auth method %q", config.ID, config.Auth.Method)
	}
	if config.Auth.TenantID != "" && !guidPattern.MatchString(config.Auth.TenantID) && !domainPattern.MatchString(config.Auth.TenantID) {
		return config, fmt.Errorf("provider %q: auth.tenantId %q is not a tenant ID or a domain like contoso.onmicrosoft.com", config.ID, config.Auth.TenantID)
	}
	return config, nil
}

// SanitizeRawConfig applies the provider-specific persistence filter.
func SanitizeRawConfig(raw map[string]any) map[string]any {
	if kind, _ := raw["type"].(string); strings.TrimSpace(kind) == TypePasswork {
		clean, _ := passworkConfigFields(raw)
		return clean
	}
	return raw
}

func passworkConfigFields(raw map[string]any) (map[string]any, error) {
	clean := map[string]any{"type": TypePasswork}
	var problem error
	for key, value := range raw {
		switch key {
		case "type", "auth", "address":
			continue
		case "id", "name":
			if text, ok := value.(string); ok {
				clean[key] = text
				continue
			}
		case "cacheTtl", "timeout":
			if _, _, err := durationField(raw, key); err != nil {
				problem = fmt.Errorf("invalid Passwork %s duration", key)
			} else if value != nil {
				clean[key] = value
			}
			continue
		}
		problem = errors.New("unsupported Passwork setting or value type in the workspace settings")
	}
	address, _ := raw["address"].(string)
	if origin, err := NormalizePassworkAddress(address); err == nil {
		clean["address"] = origin
	} else {
		problem = fmt.Errorf("Passwork address %w", err)
	}
	auth, _ := raw["auth"].(map[string]any)
	method, _ := auth["method"].(string)
	if method != "token" && method != "token-master-key" {
		problem = errors.New("Passwork auth.method must be token or token-master-key")
	} else {
		clean["auth"] = map[string]any{"method": method}
		if len(auth) != 1 {
			problem = errors.New("only auth.method is allowed in Passwork auth")
		}
	}
	return clean, problem
}

func PassworkAddressProblem(raw string) string {
	if _, err := NormalizePassworkAddress(raw); err != nil {
		return err.Error()
	}
	return ""
}

func NormalizePassworkAddress(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("is required")
	}
	if strings.ContainsAny(raw, "\\@?#%") || strings.IndexFunc(raw, asciiSpaceOrControl) >= 0 {
		return "", errors.New("must not contain credentials, whitespace, escapes, query or fragment")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" {
		return "", errors.New("must be an HTTPS address with a valid host and optional port")
	}
	if u.Path != "" && u.Path != "/" {
		return "", errors.New("must not include a path such as /api")
	}
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); err == nil && ip.Is6() && strings.HasPrefix(u.Host, "[") {
		host = "[" + ip.String() + "]"
	} else if !validPassworkHost(host) || strings.HasPrefix(u.Host, "[") {
		return "", errors.New("must use an unambiguous hostname or IP address")
	} else {
		host = strings.ToLower(host)
	}
	if strings.HasSuffix(u.Host, ":") {
		return "", errors.New("must not have an empty port")
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return "", errors.New("must use a port between 1 and 65535")
		}
		if n != 443 {
			host += ":" + strconv.Itoa(int(n))
		}
	}
	return "https://" + host, nil
}

func validPassworkHost(host string) bool {
	if len(host) > 253 {
		return false
	}
	numeric := true
	for label := range strings.SplitSeq(host, ".") {
		if !passworkHostLabel.MatchString(label) {
			return false
		}
		numeric = numeric && passworkNumericLabel.MatchString(label)
	}
	if numeric {
		ip, err := netip.ParseAddr(host)
		return err == nil && ip.Is4()
	}
	return true
}

func asciiSpaceOrControl(r rune) bool {
	return r <= ' ' || r == 0x7f
}

func stringField(item map[string]any, key string) string {
	switch value := item[key].(type) {
	case string:
		return value
	case nil:
		return ""
	default:
		return fmt.Sprint(value)
	}
}

func requireURL(config Config, value, field string, required bool) error {
	if value == "" {
		if required {
			return fmt.Errorf("provider %q: %s is required", config.ID, field)
		}
		return nil
	}
	if problem := URLProblem(value); problem != "" {
		return fmt.Errorf("provider %q: %s %s", config.ID, field, problem)
	}
	return nil
}

func URLProblem(value string) string {
	if !strings.HasPrefix(value, "https://") && !strings.HasPrefix(value, "http://") {
		return "must start with https:// or http://"
	}
	if strings.ContainsAny(value, " \t\r\n") {
		return "must not contain spaces"
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Hostname() == "" {
		return "must be a URL with a host, like https://vault.example.com"
	}
	if parsed.User != nil {
		return "must not contain a user name or password; save credentials on this device instead"
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" || strings.ContainsAny(value, "?#") {
		return "must not contain ? or #"
	}
	if port := parsed.Port(); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return "has a port outside 1-65535"
		}
	}
	return ""
}

func validateCommonFields(config Config) error {
	if len([]rune(config.Name)) > maxNameLength {
		return fmt.Errorf("provider %q: name is longer than %d characters", config.ID, maxNameLength)
	}
	if strings.ContainsAny(config.Name, "\r\n") {
		return fmt.Errorf("provider %q: name must be one line", config.ID)
	}
	for _, field := range []struct{ name, value string }{
		{"namespace", config.Namespace},
		{"account", config.Account},
		{"profile", config.Profile},
		{"project", config.Project},
		{"auth.roleId", config.Auth.RoleID},
		{"auth.role", config.Auth.Role},
		{"auth.mount", config.Auth.Mount},
		{"auth.tenantId", config.Auth.TenantID},
		{"auth.clientId", config.Auth.ClientID},
		{"auth.username", config.Auth.Username},
		{"externalId", config.ExternalID},
	} {
		if strings.ContainsAny(field.value, " \t\r\n") {
			return fmt.Errorf("provider %q: %s must not contain spaces", config.ID, field.name)
		}
	}
	for _, field := range []struct{ name, value string }{
		{"caCert", config.CACert},
		{"auth.tokenPath", config.Auth.TokenPath},
	} {
		if strings.ContainsAny(field.value, "\r\n") {
			return fmt.Errorf("provider %q: %s must be one line", config.ID, field.name)
		}
	}
	return nil
}

func CredentialProblem(name, value string) string {
	if name == "passworkToken" || name == "passworkRefreshToken" || name == "passworkMasterKey" {
		if len(value) > 16384 {
			return "is too long"
		}
		if strings.IndexFunc(value, asciiSpaceOrControl) >= 0 {
			return "must not contain spaces or control characters"
		}
		return ""
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if name == "serviceAccountKey" {
		var key struct {
			Type         string `json:"type"`
			ClientEmail  string `json:"client_email"`
			PrivateKey   string `json:"private_key"`
			RefreshToken string `json:"refresh_token"`
		}
		if err := json.Unmarshal([]byte(value), &key); err != nil {
			return "is not a JSON key file; paste the whole file downloaded from Google Cloud"
		}
		switch key.Type {
		case "service_account":
			if key.ClientEmail == "" || key.PrivateKey == "" {
				return "has no client_email or private_key"
			}
		case "authorized_user":
			if key.RefreshToken == "" {
				return "has no refresh_token"
			}
		default:
			return "must be a service_account or authorized_user key"
		}
		return ""
	}
	if name == "mfaCode" {
		if len(value) != 6 || strings.Trim(value, "0123456789") != "" {
			return "must be the 6 digits from your MFA device"
		}
		return ""
	}
	if name == "password" || name == "associationId" {
		if strings.ContainsAny(value, "\r\n") {
			return "must be one line"
		}
	} else if strings.ContainsAny(value, " \t\r\n") {
		return "must not contain spaces or line breaks"
	}
	if len(value) > 16384 {
		return "is too long"
	}
	return ""
}

func stringListField(item map[string]any, key string) []string {
	var out []string
	switch value := item[key].(type) {
	case []any:
		for _, part := range value {
			if part == nil {
				continue
			}
			if text, ok := part.(string); ok {
				out = append(out, text)
			} else {
				out = append(out, fmt.Sprint(part))
			}
		}
	case []string:
		out = append(out, value...)
	case string:
		out = strings.Fields(value)
	}
	return out
}

func boolField(item map[string]any, key string) bool {
	value, _ := item[key].(bool)
	return value
}

func durationField(item map[string]any, key string) (time.Duration, bool, error) {
	raw, ok := item[key]
	if !ok || raw == nil {
		return 0, false, nil
	}
	fromSeconds := func(seconds float64) (time.Duration, bool, error) {
		if seconds < 0 {
			return 0, false, fmt.Errorf("%s must not be negative", key)
		}
		if math.IsNaN(seconds) || seconds >= float64(math.MaxInt64)/float64(time.Second) {
			return 0, false, fmt.Errorf("%s is outside the supported duration range", key)
		}
		return time.Duration(seconds * float64(time.Second)), true, nil
	}
	switch value := raw.(type) {
	case string:
		text := strings.TrimSpace(value)
		if text == "" {
			return 0, false, nil
		}
		if text == "session" {
			if key != "cacheTtl" {
				return 0, false, fmt.Errorf("%s must be a duration like 10s or 1m", key)
			}
			return -1, true, nil
		}
		if seconds, err := strconv.Atoi(text); err == nil {
			if seconds < 0 {
				return 0, false, fmt.Errorf("%s %q must not be negative", key, text)
			}
			return fromSeconds(float64(seconds))
		}
		duration, err := time.ParseDuration(text)
		if err != nil || duration < 0 {
			return 0, false, fmt.Errorf("%s %q is not a duration like 30s, 5m or session", key, text)
		}
		return duration, true, nil
	case int:
		return fromSeconds(float64(value))
	case float64:
		return fromSeconds(value)
	default:
		return 0, false, fmt.Errorf("%s must be a duration like 30s, 5m or session", key)
	}
}
