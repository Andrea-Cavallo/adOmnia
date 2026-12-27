package k6

func checkoutPlan() Plan {
	return Plan{
		Collection: "Shop API",
		Test: LoadTest{
			ID:   "lt-checkout",
			Name: "Checkout flow",
			Scenarios: []LoadScenario{{
				ID: "sc-main", Name: "Flow",
				Executor: LoadExecutor{Type: "ramping-vus", Stages: []LoadStage{
					{DurationMs: 120000, Target: 100}, {DurationMs: 600000, Target: 100}, {DurationMs: 60000, Target: 0},
				}},
				Steps: []LoadStep{
					{
						ID: "st-login", RequestID: "req-login", Once: true,
						Extract: []LoadExtract{{Var: "token", From: "json", Path: "$.access_token"}},
						Checks:  []LoadCheck{{Type: "status", Value: "200"}},
					},
					{
						ID: "st-orders", RequestID: "req-orders", ThinkTimeMs: 500, ThinkJitterMs: 1000,
						Extract: []LoadExtract{{Var: "orderId", From: "json", Path: "$.items[0].id"}},
						Checks:  []LoadCheck{{Type: "jsonExists", Path: "$.items"}},
					},
					{ID: "st-order", RequestID: "req-order"},
					{
						ID: "st-create", RequestID: "req-create", Name: "create order", ThinkTimeMs: 2000,
						Checks: []LoadCheck{{Type: "status", Value: "201"}, {Type: "bodyContains", Value: "{{orderId}}"}},
					},
				},
			}},
			Thresholds: []LoadThreshold{
				{Metric: "http_req_duration", Stat: "p(95)", Op: "<", Value: 300},
				{Metric: "http_req_duration", Stat: "p(99)", Op: "<", Value: 400, Step: "st-create"},
				{Metric: "http_req_failed", Stat: "rate", Op: "<", Value: 0.01, AbortOnFail: true},
			},
			Data:     &LoadDataSource{Path: "data/users.csv", Mode: "per-vu"},
			Settings: LoadSettings{TimeoutMs: 10000},
		},
		Requests: map[string]Request{
			"req-login": {
				ID: "req-login", Name: "Login", Type: "http", Method: "POST", URL: "{{baseUrl}}/auth/login",
				BodyType: "json", Body: `{"email":"{{email}}","password":"{{password}}"}`, VerifyTLS: true, TimeoutMs: 30000,
			},
			"req-orders": {
				ID: "req-orders", Name: "List orders", Type: "http", Method: "GET", URL: "{{baseUrl}}/orders",
				Query:   []Pair{{Key: "limit", Value: "20"}, {Key: "trace", Value: "{{$guid}}"}},
				Headers: []Pair{{Key: "X-Team", Value: "checkout"}},
				Auth:    AuthConfig{Type: "bearer", Token: "{{token}}"}, VerifyTLS: true,
			},
			"req-order": {
				ID: "req-order", Name: "Order details", Type: "http", Method: "GET", URL: "{{baseUrl}}/orders/:id",
				PathParams: []Pair{{Key: "id", Value: "{{orderId}}"}},
				Auth:       AuthConfig{Type: "bearer", Token: "{{token}}"}, VerifyTLS: true,
			},
			"req-create": {
				ID: "req-create", Name: "Create order", Type: "graphql", Method: "POST", URL: "{{baseUrl}}/graphql",
				BodyType: "graphql", Body: `{"query":"mutation { createOrder { id } }"}`,
				Auth: AuthConfig{Type: "bearer", Token: "{{token}}"}, VerifyTLS: true, HasScripts: true,
			},
		},
		Variables: []Variable{
			{Name: "baseUrl", Value: "{{host}}/api"},
			{Name: "host", Value: "https://staging.shop.test"},
			{Name: "password", Value: "hunter2", Secret: true},
			{Name: "unused", Value: "never written"},
		},
		Data: []map[string]string{{"email": "ada@shop.test"}, {"email": "grace@shop.test"}},
	}
}

func authPlan() Plan {
	return Plan{
		Collection: "Partner API",
		Test: LoadTest{
			ID:   "lt-partner",
			Name: "Partner sync",
			Scenarios: []LoadScenario{{
				ID: "sc", Name: "Flow",
				Executor: LoadExecutor{Type: "constant-arrival-rate", Rate: 20, DurationMs: 90000, PreAllocatedVUs: 10, MaxVUs: 50},
				Steps: []LoadStep{
					{ID: "s1", RequestID: "oauth", Extract: []LoadExtract{
						{Var: "trace", From: "header", Path: "X-Trace-Id"},
						{Var: "cursor", From: "regex", Path: `next=(\w+)`},
					}},
					{ID: "s2", RequestID: "oauth"},
					{ID: "s3", RequestID: "basic"},
					{ID: "s4", RequestID: "apikey"},
					{ID: "s5", RequestID: "digest"},
					{ID: "s6", RequestID: "aws"},
					{ID: "s7", RequestID: "upload"},
					{ID: "s8", RequestID: "missing"},
					{ID: "s9", RequestID: "socket"},
				},
			}},
			Settings: LoadSettings{Insecure: true},
		},
		Requests: map[string]Request{
			"oauth": {ID: "oauth", Name: "Sync", Type: "http", Method: "POST", URL: "https://partner.test/sync",
				BodyType: "urlencoded", Form: []FormField{{Key: "since", Value: "{{$timestamp}}"}},
				Auth: AuthConfig{Type: "oauth2", OAuth2GrantType: "client_credentials", OAuth2TokenURL: "https://id.partner.test/token",
					OAuth2ClientID: "adOmnia", OAuth2Secret: "{{clientSecret}}", OAuth2Scope: "sync"}, VerifyTLS: true},
			"basic":  {ID: "basic", Name: "Report", Type: "http", Method: "GET", URL: "https://partner.test/report", Auth: AuthConfig{Type: "basic", Username: "ops", Password: "{{opsPassword}}"}, VerifyTLS: true},
			"apikey": {ID: "apikey", Name: "Status", Type: "http", Method: "GET", URL: "https://partner.test/status?v=2", Auth: AuthConfig{Type: "apikey", KeyName: "api_key", KeyValue: "{{apiKey}}", KeyIn: "query"}, VerifyTLS: false},
			"digest": {ID: "digest", Name: "Legacy", Type: "http", Method: "GET", URL: "https://partner.test/legacy", Auth: AuthConfig{Type: "digest", Username: "legacy", Password: "{{legacyPassword}}"}, VerifyTLS: true},
			"aws":    {ID: "aws", Name: "Bucket", Type: "http", Method: "GET", URL: "https://s3.test/bucket", Auth: AuthConfig{Type: "aws"}, VerifyTLS: true},
			"upload": {ID: "upload", Name: "Upload", Type: "http", Method: "POST", URL: "https://partner.test/upload", BodyType: "form",
				Form: []FormField{{Key: "title", Value: "report"}, {Key: "file", IsFile: true}}, VerifyTLS: true},
			"socket": {ID: "socket", Name: "Live", Type: "ws", URL: "wss://partner.test/live", VerifyTLS: true},
		},
		Variables: []Variable{
			{Name: "clientSecret", Value: "s3cret", Secret: true},
			{Name: "opsPassword", Value: "ops-pass", Secret: true},
			{Name: "apiKey", Value: "key-123", Secret: true},
		},
	}
}
