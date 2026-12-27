package agentmode

// ThreadScope identifies the workspace and optional named workspace that own a thread.
type ThreadScope struct {
	Workspace   string `json:"workspace"`
	WorkspaceID string `json:"workspaceId"`
}

// ThreadRef identifies a thread within its owning scope.
type ThreadRef struct {
	ThreadID    string `json:"chatId"`
	Workspace   string `json:"workspace"`
	WorkspaceID string `json:"workspaceId"`
}

// Thread is the persisted metadata for one local agent conversation.
// ConnectionID is an opaque reference, never a credential.
type Thread struct {
	ID             string     `json:"id"`
	WorkspaceID    string     `json:"workspaceId"`
	Workspace      string     `json:"workspace"`
	Title          string     `json:"title"`
	Driver         string     `json:"driver,omitempty"`
	CreatedAt      int64      `json:"createdAt"`
	UpdatedAt      int64      `json:"updatedAt"`
	ArchivedAt     int64      `json:"archivedAt,omitempty"`
	Collection     string     `json:"collection"`
	Environment    string     `json:"environment"`
	ConnectionID   string     `json:"connectionId"`
	Model          string     `json:"model"`
	Usage          TokenUsage `json:"usage"`
	AllowedTools   []string   `json:"allowedTools"`
	Mode           string     `json:"mode,omitempty"`
	AllowedHosts   []string   `json:"allowedHosts,omitempty"`
	BudgetTokens   int64      `json:"budgetTokens,omitempty"`
	BudgetRequests int        `json:"budgetRequests,omitempty"`
	RequestsSent   int        `json:"requestsSent,omitempty"`
}

// ThreadSummary is the metadata listed without loading a thread's turns.
type ThreadSummary struct {
	ID          string `json:"id"`
	WorkspaceID string `json:"workspaceId"`
	Driver      string `json:"driver,omitempty"`
	Title       string `json:"title"`
	CreatedAt   int64  `json:"createdAt"`
	UpdatedAt   int64  `json:"updatedAt"`
	ArchivedAt  int64  `json:"archivedAt,omitempty"`
}

// Turn is one completed agent interaction persisted under its thread.
type Turn struct {
	ID           string     `json:"id"`
	ThreadID     string     `json:"chatId"`
	CreatedAt    int64      `json:"createdAt"`
	Messages     []Message  `json:"messages"`
	Text         string     `json:"text"`
	Usage        TokenUsage `json:"usage"`
	HasUsage     bool       `json:"hasUsage"`
	Warnings     []string   `json:"warnings"`
	RequestsSent int        `json:"requestsSent,omitempty"`
	Error        string     `json:"error,omitempty"`
}

// Message is one role-labelled entry in a turn.
type Message struct {
	Role   string         `json:"role"`
	Blocks []ContentBlock `json:"blocks"`
}

// ContentBlock is the provider-neutral content stored for a message.
type ContentBlock struct {
	Type      string `json:"type"`
	Text      string `json:"text,omitempty"`
	ID        string `json:"id,omitempty"`
	Name      string `json:"name,omitempty"`
	Input     string `json:"input,omitempty"`
	IsError   bool   `json:"isError,omitempty"`
	Signature string `json:"signature,omitempty"`
}

// TokenUsage records provider-reported usage without retaining credentials or raw responses.
type TokenUsage struct {
	Input        int64   `json:"input"`
	Output       int64   `json:"output"`
	CacheRead    int64   `json:"cacheRead"`
	CacheWrite   int64   `json:"cacheWrite"`
	Reasoning    int64   `json:"reasoning"`
	Cost         float64 `json:"cost,omitempty"`
	CostCurrency string  `json:"costCurrency,omitempty"`
}
