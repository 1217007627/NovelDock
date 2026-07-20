package modelrouter

import (
	"strings"
	"sync"
	"time"

	"deepseek-orca/internal/config"
)

// TierSlots holds primary/backup/floor model refs for one difficulty.
type TierSlots struct {
	Primary string `toml:"primary" json:"primary"`
	Backup  string `toml:"backup" json:"backup"`
	Floor   string `toml:"floor" json:"floor"`
}

// Config is the runtime view of [model_router] from TOML.
type Config struct {
	Enabled          bool              `toml:"enabled" json:"enabled"`
	FailoverEnabled  bool              `toml:"failover_enabled" json:"failover_enabled"`
	DailyHealthCheck bool              `toml:"daily_health_check" json:"daily_health_check"`
	FreeEndpoints    []FreeEndpoint    `toml:"free_endpoints" json:"free_endpoints"`
	// Legacy string list support: free_endpoints = ["https://..."]
	FreeEndpointURLs []string          `toml:"-" json:"-"`
	Light            TierSlots         `toml:"light" json:"light"`
	Medium           TierSlots         `toml:"medium" json:"medium"`
	Heavy            TierSlots         `toml:"heavy" json:"heavy"`
}

// Router is the process-wide routing helper shared by Controller and desktop settings.
type Router struct {
	mu     sync.Mutex
	cfg    Config
	cooler *Cooler
	pool   *FreePool
	store  *Store
	costOf map[string]CostType // ref → cost type overrides
}

func NewRouter(cfg Config, pool *FreePool, store *Store) *Router {
	if pool == nil {
		pool = NewFreePool("")
	}
	if store == nil {
		store = NewStore("")
	}
	return &Router{
		cfg:    cfg,
		cooler: NewCooler(),
		pool:   pool,
		store:  store,
		costOf: map[string]CostType{},
	}
}

func (r *Router) Config() Config {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

func (r *Router) SetConfig(cfg Config) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg = cfg
}

func (r *Router) Cooler() *Cooler { return r.cooler }
func (r *Router) Pool() *FreePool { return r.pool }
func (r *Router) Store() *Store   { return r.store }

func (r *Router) SetCostType(ref string, ct CostType) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.costOf[ref] = ct
}

func (r *Router) CostTypeOf(ref string, entry *config.ProviderEntry) CostType {
	r.mu.Lock()
	ct, ok := r.costOf[ref]
	r.mu.Unlock()
	if ok {
		return ct
	}
	// Free only when the model ID itself contains "free" (e.g. *-free SKUs).
	modelID := modelIDFromRef(ref)
	if entry != nil && entry.Model != "" {
		modelID = entry.Model
	}
	if IsFreeModelID(modelID) || IsFreeModelID(ref) {
		return CostFree
	}
	if entry != nil && entry.Price != nil {
		// Heuristic: cheap flash-like pricing → low; else high.
		if entry.Price.Input <= 1.5 && entry.Price.Output <= 3 {
			return CostLow
		}
		return CostHigh
	}
	return ClassifyCapability(ref, entry)
}

func (r *Router) TierFor(d Difficulty) TierSlots {
	cfg := r.Config()
	switch d {
	case Medium:
		return cfg.Medium
	case Heavy:
		return cfg.Heavy
	default:
		return cfg.Light
	}
}

// BuildChain returns up to 3 routable candidates for a difficulty.
// defaultRef is used when all slots empty or none routable.
func (r *Router) BuildChain(d Difficulty, cfg *config.Config, defaultRef string) (cands []Candidate, fallbackReason string) {
	slots := r.TierFor(d)
	type slot struct {
		ref  string
		name string
	}
	order := []slot{
		{slots.Primary, "primary"},
		{slots.Backup, "backup"},
		{slots.Floor, "floor"},
	}
	seen := map[string]bool{}
	for _, s := range order {
		ref := strings.TrimSpace(s.ref)
		if ref == "" || seen[ref] {
			continue
		}
		cand, ok := r.resolveCandidate(ref, s.name, cfg)
		if !ok {
			continue
		}
		if !r.cooler.IsRoutable(cand.Ref) {
			continue
		}
		seen[cand.Ref] = true
		cands = append(cands, cand)
		if len(cands) >= 3 {
			break
		}
	}
	if len(cands) == 0 && defaultRef != "" {
		if cand, ok := r.resolveCandidate(defaultRef, "fallback", cfg); ok {
			cands = append(cands, cand)
			fallbackReason = "default_model"
		}
	}
	return cands, fallbackReason
}

func (r *Router) resolveCandidate(ref, slot string, cfg *config.Config) (Candidate, bool) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return Candidate{}, false
	}
	// Free pool first.
	if fm, ok := r.pool.ResolveFreeRef(ref); ok {
		full := fm.Provider + "/" + fm.ID
		return Candidate{
			Ref:      full,
			Provider: fm.Provider,
			Model:    fm.ID,
			BaseURL:  fm.Endpoint,
			CostType: CostFree,
			Slot:     slot,
		}, true
	}
	if cfg == nil {
		return Candidate{}, false
	}
	entry, ok := cfg.ResolveModel(ref)
	if !ok {
		return Candidate{}, false
	}
	full := entry.Name + "/" + entry.Model
	return Candidate{
		Ref:      full,
		Provider: entry.Name,
		Model:    entry.Model,
		BaseURL:  entry.BaseURL,
		CostType: r.CostTypeOf(full, entry),
		Slot:     slot,
	}, true
}

// BeginTask creates a running task record (not yet persisted until Complete).
func (r *Router) BeginTask(meta TaskMeta, text string, callType CallType) *TaskRecord {
	src := meta.Source
	if src == "" {
		src = SourceChat
	}
	cl := Classify(ClassifyInput{
		Source:           src,
		Text:             text,
		FileCount:        meta.FileCount,
		ContextTokens:    meta.ContextTokens,
		ExpectLongOutput: meta.ExpectLongOutput,
		ToolsHint:        meta.ToolsHint,
		MultiStepHint:    meta.MultiStepHint,
		ManualModel:      meta.ManualModel != "",
	})
	rec := &TaskRecord{
		ID:        r.store.NewTaskID(),
		CallType:  callType,
		StartedAt: time.Now(),
		Project:   meta.Project,
		Session:   meta.Session,
		Source:    cl.Source,
		Difficulty: cl.Difficulty,
		Reasons:   cl.Reasons,
		Result:    "running",
		Classify:  cl,
		BypassRouting: meta.ManualModel != "",
	}
	if callType == CallHealth {
		rec.Source = SourceHealthCheck
	}
	return rec
}

func (r *Router) Complete(rec *TaskRecord, result string) error {
	if rec == nil {
		return nil
	}
	rec.EndedAt = time.Now()
	rec.DurationMs = rec.EndedAt.Sub(rec.StartedAt).Milliseconds()
	rec.Result = result
	if result == "success" && rec.CallType == CallUser {
		if rec.VisibleReply == 0 {
			rec.VisibleReply = 1
		}
		if rec.Billable == 0 {
			rec.Billable = 1
		}
	}
	if result == "cancelled" || result == "failure" {
		rec.Billable = 0
		if result == "failure" {
			rec.VisibleReply = 0
		}
	}
	if rec.CallType == CallHealth {
		rec.Billable = 0
		rec.VisibleReply = 0
	}
	return r.store.Append(*rec)
}

func (r *Router) NoteAttempt(rec *TaskRecord, cand Candidate, result, reason string, dur time.Duration, inTok, outTok int) {
	if rec == nil {
		return
	}
	rec.ModelCalls++
	idx := len(rec.Attempts) + 1
	if idx > 1 {
		rec.AutoSwitched = true
	}
	if rec.PrimaryRef == "" {
		rec.PrimaryRef = cand.Ref
	}
	a := Attempt{
		Index:      idx,
		Ref:        cand.Ref,
		Provider:   cand.Provider,
		Model:      cand.Model,
		CostType:   cand.CostType,
		Slot:       cand.Slot,
		Result:     result,
		Reason:     reason,
		DurationMs: dur.Milliseconds(),
		InputTok:   inTok,
		OutputTok:  outTok,
		StartedAt:  time.Now().Add(-dur),
		EndedAt:    time.Now(),
	}
	rec.Attempts = append(rec.Attempts, a)
	rec.InputTokens += inTok
	rec.OutputTokens += outTok
	if result == "success" {
		rec.FinalRef = cand.Ref
		rec.FinalCostType = cand.CostType
	}
}

// AllRoutedRefs returns unique refs currently configured in any tier slot.
func (r *Router) AllRoutedRefs() []string {
	cfg := r.Config()
	raw := []string{
		cfg.Light.Primary, cfg.Light.Backup, cfg.Light.Floor,
		cfg.Medium.Primary, cfg.Medium.Backup, cfg.Medium.Floor,
		cfg.Heavy.Primary, cfg.Heavy.Backup, cfg.Heavy.Floor,
	}
	seen := map[string]bool{}
	var out []string
	for _, ref := range raw {
		ref = strings.TrimSpace(ref)
		if ref == "" || seen[ref] {
			continue
		}
		seen[ref] = true
		out = append(out, ref)
	}
	return out
}

// DefaultConfig returns sensible empty V0 defaults (routing off until configured).
func DefaultConfig() Config {
	return Config{
		Enabled:          false,
		FailoverEnabled:  true,
		DailyHealthCheck: false,
	}
}

// NormalizeFreeEndpoints expands string URLs into FreeEndpoint structs.
func NormalizeFreeEndpoints(cfg *Config) {
	if cfg == nil {
		return
	}
	if len(cfg.FreeEndpoints) == 0 && len(cfg.FreeEndpointURLs) > 0 {
		for _, u := range cfg.FreeEndpointURLs {
			u = strings.TrimSpace(u)
			if u == "" {
				continue
			}
			cfg.FreeEndpoints = append(cfg.FreeEndpoints, FreeEndpoint{BaseURL: u})
		}
	}
	// Dedupe by normalized API base URL.
	seen := map[string]bool{}
	var next []FreeEndpoint
	for _, ep := range cfg.FreeEndpoints {
		base := config.NormalizeOpenAIBaseURL(ep.BaseURL)
		if base == "" || seen[base] {
			continue
		}
		seen[base] = true
		ep.BaseURL = base
		next = append(next, ep)
	}
	cfg.FreeEndpoints = next
}
