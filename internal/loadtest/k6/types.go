package k6

// LoadTest describes a load test and its workload, thresholds, data and settings.
type LoadTest struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	FilesystemName string          `json:"filesystemName,omitempty"`
	Scenarios      []LoadScenario  `json:"scenarios"`
	Thresholds     []LoadThreshold `json:"thresholds,omitempty"`
	Data           *LoadDataSource `json:"data,omitempty"`
	Settings       LoadSettings    `json:"settings"`
}

// LoadScenario is one ordered flow of request steps and its executor.
type LoadScenario struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Executor LoadExecutor `json:"executor"`
	Steps    []LoadStep   `json:"steps"`
}

// LoadExecutor configures a k6 executor. The supported Type values are validated by Validate.
type LoadExecutor struct {
	Type            string      `json:"type"`
	VUs             int         `json:"vus,omitempty"`
	DurationMs      int         `json:"durationMs,omitempty"`
	Stages          []LoadStage `json:"stages,omitempty"`
	Rate            int         `json:"rate,omitempty"`
	TimeUnitMs      int         `json:"timeUnitMs,omitempty"`
	PreAllocatedVUs int         `json:"preAllocatedVUs,omitempty"`
	MaxVUs          int         `json:"maxVUs,omitempty"`
}

// LoadStage is one ramp target and duration in milliseconds.
type LoadStage struct {
	DurationMs int `json:"durationMs"`
	Target     int `json:"target"`
}

// LoadStep runs one request with optional checks, extractions and think time.
type LoadStep struct {
	ID            string        `json:"id"`
	RequestID     string        `json:"requestId"`
	Name          string        `json:"name,omitempty"`
	Once          bool          `json:"once,omitempty"`
	Extract       []LoadExtract `json:"extract,omitempty"`
	Checks        []LoadCheck   `json:"checks,omitempty"`
	ThinkTimeMs   int           `json:"thinkTimeMs,omitempty"`
	ThinkJitterMs int           `json:"thinkJitterMs,omitempty"`
}

// LoadExtract saves a response value into a template variable.
type LoadExtract struct {
	Var  string `json:"var"`
	From string `json:"from"`
	Path string `json:"path"`
}

// LoadCheck asserts a status, JSON path or response-body substring.
type LoadCheck struct {
	Type  string `json:"type"`
	Path  string `json:"path,omitempty"`
	Value string `json:"value,omitempty"`
}

// LoadThreshold declares a k6 threshold, optionally scoped to one step.
type LoadThreshold struct {
	Metric      string  `json:"metric"`
	Stat        string  `json:"stat"`
	Op          string  `json:"op"`
	Value       float64 `json:"value"`
	Step        string  `json:"step,omitempty"`
	AbortOnFail bool    `json:"abortOnFail,omitempty"`
}

// LoadDataSource identifies a workspace-relative CSV or JSON data file.
type LoadDataSource struct {
	Path string `json:"path"`
	Mode string `json:"mode"`
}

// LoadSettings configures the environment name, TLS verification and request timeout.
type LoadSettings struct {
	Environment string `json:"environment,omitempty"`
	Insecure    bool   `json:"insecure,omitempty"`
	TimeoutMs   int    `json:"timeoutMs,omitempty"`
}

// LoadTestRequest is the request identity and type needed during validation.
type LoadTestRequest struct {
	ID          string `json:"id"`
	RequestType string `json:"requestType"`
}

// ExportWarning describes a generation warning or informational runner instruction.
type ExportWarning struct {
	Level   string `json:"level"`
	Step    int    `json:"step,omitempty"`
	Message string `json:"message"`
}

// ExportStep maps a load-test step ID to its generated k6 tag.
type ExportStep struct {
	StepID string `json:"stepId"`
	Tag    string `json:"tag"`
}

// ExportFile is one generated file. Writers must use restrictive permissions because the
// content can contain secrets when InlineSecrets was explicitly enabled.
type ExportFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// LoadDataPreview is the adapter-facing preview of a load-test data file.
type LoadDataPreview struct {
	Path    string     `json:"path"`
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
	Total   int        `json:"total"`
	Error   string     `json:"error,omitempty"`
}

// ExportResult contains a generated script, optional separate files and export metadata.
type ExportResult struct {
	Files    []ExportFile    `json:"files,omitempty"`
	Script   string          `json:"script"`
	FileName string          `json:"fileName"`
	Warnings []ExportWarning `json:"warnings"`
	Steps    []ExportStep    `json:"steps"`
	Error    string          `json:"error,omitempty"`
}

// Info describes a discovered k6 binary and its version probe result.
type Info struct {
	Found   bool   `json:"found"`
	Path    string `json:"path"`
	Version string `json:"version"`
	Error   string `json:"error,omitempty"`
}
