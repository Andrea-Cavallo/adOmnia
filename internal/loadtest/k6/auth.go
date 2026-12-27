package k6

// AuthConfig contains only the authentication fields consumed by the k6 generator.
// Adapters must map other adOmnia auth modes explicitly; unsupported modes are omitted with a
// warning rather than being silently treated as another mode.
type AuthConfig struct {
	Type string `json:"type"`

	Token    string `json:"token"`
	Username string `json:"username"`
	Password string `json:"password"`

	KeyName  string `json:"keyName"`
	KeyValue string `json:"keyValue"`
	KeyIn    string `json:"keyIn"`

	OAuth2GrantType  string `json:"oauth2GrantType"`
	OAuth2TokenURL   string `json:"oauth2TokenURL"`
	OAuth2ClientID   string `json:"oauth2ClientID"`
	OAuth2Secret     string `json:"oauth2Secret"`
	OAuth2Scope      string `json:"oauth2Scope"`
	OAuth2Audience   string `json:"oauth2Audience"`
	OAuth2Username   string `json:"oauth2Username"`
	OAuth2Password   string `json:"oauth2Password"`
	OAuth2ClientAuth string `json:"oauth2ClientAuth"`
}
