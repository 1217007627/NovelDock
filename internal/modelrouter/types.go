// Package modelrouter provides V0 automatic model routing: task difficulty
// classification, tiered primary/backup/floor chains, simple cooling, free
// endpoint discovery, health checks, and per-task call logging.
package modelrouter

import "time"

// Difficulty is the three-tier task grade used for model selection.
type Difficulty string

const (
	Light  Difficulty = "light"
	Medium Difficulty = "medium"
	Heavy  Difficulty = "heavy"
)

// TaskSource identifies the NovelDock / novel-domain feature entry that started
// a user task. Unknown or empty sources fall back to chat + request heuristics.
type TaskSource string

const (
	SourceChat               TaskSource = "chat"
	SourceTitleGen           TaskSource = "title_gen"
	SourceSummary            TaskSource = "summary"
	SourceExtract            TaskSource = "extract"
	SourceSettingTidy        TaskSource = "setting_tidy"
	SourceChapterAnalyze     TaskSource = "chapter_analyze"
	SourceCharacterAnalyze   TaskSource = "character_analyze"
	SourceWorldviewAnalyze   TaskSource = "worldview_analyze"
	SourcePlotSuggest        TaskSource = "plot_suggest"
	SourceOutline            TaskSource = "outline"
	SourceVolumePlan         TaskSource = "volume_plan"
	SourceChapterGen         TaskSource = "chapter_gen"
	SourceChapterContinue    TaskSource = "chapter_continue"
	SourceChapterRewrite     TaskSource = "chapter_rewrite"
	SourceMultiChapterAnalyz TaskSource = "multi_chapter_analyze"
	SourceFullNovel          TaskSource = "full_novel"
	SourceCompact            TaskSource = "compact"
	SourceSideChat           TaskSource = "side_chat"
	SourceSessionTitle       TaskSource = "session_title"
	SourceHealthCheck        TaskSource = "health_check"
	SourceManualModel        TaskSource = "manual_model"
)

// CostType is the coarse cost bucket for V0 validation (not bill-grade).
type CostType string

const (
	CostFree     CostType = "free"
	CostLow      CostType = "low"
	CostHigh     CostType = "high"
	CostUnknown  CostType = "unknown"
)

// ModelStatus is the four-state health/cooling machine from the V0 plan.
type ModelStatus string

const (
	StatusOK          ModelStatus = "ok"
	StatusChecking    ModelStatus = "checking"
	StatusCooling     ModelStatus = "cooling"
	StatusUnavailable ModelStatus = "unavailable"
)

// CallType distinguishes user turns from background probes.
type CallType string

const (
	CallUser   CallType = "user"
	CallHealth CallType = "health"
)

// TaskMeta is the optional metadata a frontend attaches to a Submit.
type TaskMeta struct {
	Source           TaskSource
	Project          string
	Session          string
	FileCount        int
	ContextTokens    int
	ExpectLongOutput bool
	ToolsHint        bool
	MultiStepHint    bool
	ManualModel      string // non-empty bypasses auto routing
}

// ClassifyInput feeds the rule-based difficulty classifier.
type ClassifyInput struct {
	Source           TaskSource
	Text             string
	FileCount        int
	ContextTokens    int
	ExpectLongOutput bool
	ToolsHint        bool
	MultiStepHint    bool
	ManualModel      bool
}

// ClassifyResult is the outcome of difficulty recognition (no model call).
type ClassifyResult struct {
	Difficulty Difficulty `json:"difficulty"`
	Reasons    []string   `json:"reasons"`
	Source     TaskSource `json:"source"`
	FileCount  int        `json:"file_count"`
	ToolsHint  bool       `json:"tools_hint"`
	LongCtx    bool       `json:"long_context"`
	LongOut    bool       `json:"long_output"`
	BaseTier   Difficulty `json:"base_tier"`
	Elevated   bool       `json:"elevated"`
}

// Candidate is one selectable model in a failover chain.
type Candidate struct {
	Ref      string   `json:"ref"` // provider/model
	Provider string   `json:"provider"`
	Model    string   `json:"model"`
	BaseURL  string   `json:"base_url"`
	CostType CostType `json:"cost_type"`
	Slot     string   `json:"slot"` // primary|backup|floor|fallback
}

// Attempt records one upstream model request inside a user task.
type Attempt struct {
	Index      int           `json:"index"`
	Ref        string        `json:"ref"`
	Provider   string        `json:"provider"`
	Model      string        `json:"model"`
	CostType   CostType      `json:"cost_type"`
	Slot       string        `json:"slot"`
	Result     string        `json:"result"` // success|failure|cancelled
	Reason     string        `json:"reason,omitempty"`
	DurationMs int64         `json:"duration_ms"`
	InputTok   int           `json:"input_tokens,omitempty"`
	OutputTok  int           `json:"output_tokens,omitempty"`
	StartedAt  time.Time     `json:"started_at"`
	EndedAt    time.Time     `json:"ended_at"`
}

// TaskRecord is one user operation (may contain multiple model attempts).
type TaskRecord struct {
	ID              string         `json:"id"`
	CallType        CallType       `json:"call_type"`
	StartedAt       time.Time      `json:"started_at"`
	EndedAt         time.Time      `json:"ended_at,omitempty"`
	Project         string         `json:"project,omitempty"`
	Session         string         `json:"session,omitempty"`
	Source          TaskSource     `json:"source"`
	Difficulty      Difficulty     `json:"difficulty"`
	Reasons         []string       `json:"reasons,omitempty"`
	PrimaryRef      string         `json:"primary_ref,omitempty"`
	FinalRef        string         `json:"final_ref,omitempty"`
	FinalCostType   CostType       `json:"final_cost_type,omitempty"`
	ModelCalls      int            `json:"model_calls"`
	AutoSwitched    bool           `json:"auto_switched"`
	VisibleReply    int            `json:"visible_reply"`
	Billable        int            `json:"billable"`
	Result          string         `json:"result"` // success|failure|cancelled|running
	DurationMs      int64          `json:"duration_ms,omitempty"`
	InputTokens     int            `json:"input_tokens,omitempty"`
	OutputTokens    int            `json:"output_tokens,omitempty"`
	Attempts        []Attempt      `json:"attempts,omitempty"`
	Classify        ClassifyResult `json:"classify,omitempty"`
	BypassRouting   bool           `json:"bypass_routing,omitempty"`
	FallbackReason  string         `json:"fallback_reason,omitempty"`
}

// FreeEndpoint is a user-configured public/free OpenAI-compatible gateway.
type FreeEndpoint struct {
	BaseURL   string `json:"base_url" toml:"base_url"`
	APIKeyEnv string `json:"api_key_env,omitempty" toml:"api_key_env"`
	Label     string `json:"label,omitempty" toml:"label"`
}

// FreeModel is a discovered model from a free endpoint cache.
type FreeModel struct {
	ID        string    `json:"id"`
	Endpoint  string    `json:"endpoint"`
	Provider  string    `json:"provider"` // logical provider name, e.g. free-opencode
	FetchedAt time.Time `json:"fetched_at"`
	Status    ModelStatus `json:"status"`
	LastCheck time.Time `json:"last_check,omitempty"`
	LastError string    `json:"last_error,omitempty"`
}

// FreePoolFile is the on-disk cache of discovered free models.
type FreePoolFile struct {
	UpdatedAt time.Time   `json:"updated_at"`
	Models    []FreeModel `json:"models"`
}

// ModelHealth is the runtime status of one routed model ref.
type ModelHealth struct {
	Ref       string      `json:"ref"`
	Status    ModelStatus `json:"status"`
	CoolUntil time.Time   `json:"cool_until,omitempty"`
	LastCheck time.Time   `json:"last_check,omitempty"`
	LastError string      `json:"last_error,omitempty"`
}
