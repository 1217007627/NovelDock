package main

import (
	"context"
	"strings"
	"time"

	"deepseek-orca/internal/config"
	"deepseek-orca/internal/control"
	"deepseek-orca/internal/modelrouter"
)

// --- Model router / call log views for Settings ---

type ModelRouterTierView struct {
	Primary string `json:"primary"`
	Backup  string `json:"backup"`
	Floor   string `json:"floor"`
}

type ModelRouterView struct {
	Enabled          bool                 `json:"enabled"`
	FailoverEnabled  bool                 `json:"failoverEnabled"`
	DailyHealthCheck bool                 `json:"dailyHealthCheck"`
	FreeEndpoints    []string             `json:"freeEndpoints"`
	Light            ModelRouterTierView `json:"light"`
	Medium           ModelRouterTierView `json:"medium"`
	Heavy            ModelRouterTierView `json:"heavy"`
	FreeModels       []FreeModelView      `json:"freeModels"`
	Health           []ModelHealthView    `json:"health"`
	ModelOptions     []string             `json:"modelOptions"`
}

type FreeModelView struct {
	Ref       string `json:"ref"`
	ID        string `json:"id"`
	Provider  string `json:"provider"`
	Endpoint  string `json:"endpoint"`
	Status    string `json:"status"`
	FetchedAt string `json:"fetchedAt"`
	LastError string `json:"lastError"`
}

type ModelHealthView struct {
	Ref       string `json:"ref"`
	Status    string `json:"status"`
	CoolUntil string `json:"coolUntil"`
	LastCheck string `json:"lastCheck"`
	LastError string `json:"lastError"`
}

type ClassifyTestInput struct {
	Text             string               `json:"text"`
	Source           string               `json:"source"`
	FileCount        int                  `json:"fileCount"`
	ContextTokens    int                  `json:"contextTokens"`
	ExpectLongOutput bool                 `json:"expectLongOutput"`
	ToolsHint        bool                 `json:"toolsHint"`
	MultiStepHint    bool                 `json:"multiStepHint"`
	// Optional unsaved UI preview; when set, overrides saved config tiers for slot display.
	Light  *ModelRouterTierView `json:"light,omitempty"`
	Medium *ModelRouterTierView `json:"medium,omitempty"`
	Heavy  *ModelRouterTierView `json:"heavy,omitempty"`
}

type ClassifyTestResult struct {
	Difficulty string   `json:"difficulty"`
	Reasons    []string `json:"reasons"`
	Source     string   `json:"source"`
	FileCount  int      `json:"fileCount"`
	ToolsHint  bool     `json:"toolsHint"`
	LongCtx    bool     `json:"longContext"`
	LongOut    bool     `json:"longOutput"`
	BaseTier   string   `json:"baseTier"`
	Elevated   bool     `json:"elevated"`
	Primary    string   `json:"primary"`
	Backup     string   `json:"backup"`
	Floor      string   `json:"floor"`
}

type RouterCallAttemptView struct {
	Index      int    `json:"index"`
	Ref        string `json:"ref"`
	Result     string `json:"result"`
	Reason     string `json:"reason"`
	DurationMs int64  `json:"durationMs"`
	InputTok   int    `json:"inputTokens"`
	OutputTok  int    `json:"outputTokens"`
	CostType   string `json:"costType"`
	Slot       string `json:"slot"`
}

type RouterTaskView struct {
	ID           string                 `json:"id"`
	CallType     string                 `json:"callType"`
	StartedAt    string                 `json:"startedAt"`
	Project      string                 `json:"project"`
	Session      string                 `json:"session"`
	Source       string                 `json:"source"`
	Difficulty   string                 `json:"difficulty"`
	Reasons      []string               `json:"reasons"`
	PrimaryRef   string                 `json:"primaryRef"`
	FinalRef     string                 `json:"finalRef"`
	FinalCost    string                 `json:"finalCostType"`
	ModelCalls   int                    `json:"modelCalls"`
	AutoSwitched bool                   `json:"autoSwitched"`
	VisibleReply int                    `json:"visibleReply"`
	Billable     int                    `json:"billable"`
	Result       string                 `json:"result"`
	DurationMs   int64                  `json:"durationMs"`
	InputTokens  int                    `json:"inputTokens"`
	OutputTokens int                    `json:"outputTokens"`
	Attempts     []RouterCallAttemptView `json:"attempts"`
}

type RouterStatsView struct {
	UserTasks       int     `json:"userTasks"`
	ModelCalls      int     `json:"modelCalls"`
	VisibleReplies  int     `json:"visibleReplies"`
	Billable        int     `json:"billable"`
	FreeCalls       int     `json:"freeCalls"`
	LowCalls        int     `json:"lowCalls"`
	HighCalls       int     `json:"highCalls"`
	AutoSwitchTasks int     `json:"autoSwitchTasks"`
	SwitchSuccess   int     `json:"switchSuccess"`
	AllFailed       int     `json:"allFailed"`
	LightTasks      int     `json:"lightTasks"`
	MediumTasks     int     `json:"mediumTasks"`
	HeavyTasks      int     `json:"heavyTasks"`
	LightFreeDone   int     `json:"lightFreeDone"`
	MediumLowDone   int     `json:"mediumLowDone"`
	HeavyPrimaryOK  int     `json:"heavyPrimaryOk"`
	FreeHitRate     float64 `json:"freeHitRate"`
	LowHitRate      float64 `json:"lowHitRate"`
	AvgModelCalls   float64 `json:"avgModelCalls"`
	SwitchSuccessRate float64 `json:"switchSuccessRate"`
}

func (a *App) routerOrNew() *modelrouter.Router {
	if ctrl := a.activeCtrl(); ctrl != nil {
		if r := ctrl.Router(); r != nil {
			return r
		}
	}
	cfg, _, err := a.loadDesktopUserConfigForEdit()
	if err != nil {
		cfg = config.Default()
	}
	r := modelrouter.NewRouter(modelrouter.FromConfig(cfg.ModelRouter), modelrouter.NewFreePool(""), modelrouter.NewStore(""))
	return r
}

// ModelRouterSettings returns the model-router settings payload.
func (a *App) ModelRouterSettings() ModelRouterView {
	cfg, _, err := a.loadDesktopUserConfigForEdit()
	if err != nil {
		cfg = config.Default()
	}
	r := a.routerOrNew()
	r.SetConfig(modelrouter.FromConfig(cfg.ModelRouter))
	control.EnsureFreeProviders(cfg, r)

	mr := cfg.ModelRouter
	v := ModelRouterView{
		Enabled:          mr.Enabled,
		FailoverEnabled:  mr.FailoverOn(),
		DailyHealthCheck: mr.DailyHealthCheck,
		FreeEndpoints:    normalizeFreeEndpoints(nonNil(mr.FreeEndpoints)),
		Light:            ModelRouterTierView{Primary: mr.Tiers.Light.Primary, Backup: mr.Tiers.Light.Backup, Floor: mr.Tiers.Light.Floor},
		Medium:           ModelRouterTierView{Primary: mr.Tiers.Medium.Primary, Backup: mr.Tiers.Medium.Backup, Floor: mr.Tiers.Medium.Floor},
		Heavy:            ModelRouterTierView{Primary: mr.Tiers.Heavy.Primary, Backup: mr.Tiers.Heavy.Backup, Floor: mr.Tiers.Heavy.Floor},
		FreeModels:       []FreeModelView{},
		Health:           []ModelHealthView{},
		ModelOptions:     []string{},
	}
	for _, m := range r.Pool().Models() {
		v.FreeModels = append(v.FreeModels, FreeModelView{
			Ref:       m.Provider + "/" + m.ID,
			ID:        m.ID,
			Provider:  m.Provider,
			Endpoint:  m.Endpoint,
			Status:    string(m.Status),
			FetchedAt: m.FetchedAt.Format(time.RFC3339),
			LastError: m.LastError,
		})
	}
	for _, h := range r.Cooler().Snapshot() {
		cool := ""
		if !h.CoolUntil.IsZero() {
			cool = h.CoolUntil.Format(time.RFC3339)
		}
		check := ""
		if !h.LastCheck.IsZero() {
			check = h.LastCheck.Format(time.RFC3339)
		}
		v.Health = append(v.Health, ModelHealthView{
			Ref: h.Ref, Status: string(h.Status), CoolUntil: cool, LastCheck: check, LastError: h.LastError,
		})
	}
	seen := map[string]bool{}
	access := providerAccessSet(cfg.Desktop.ProviderAccess)
	for i := range cfg.Providers {
		p := &cfg.Providers[i]
		if !modelProviderAccessAllowed(access, p.Name) || !p.Configured() {
			continue
		}
		for _, m := range p.ChatModelList() {
			ref := p.Name + "/" + m
			if !seen[ref] {
				seen[ref] = true
				v.ModelOptions = append(v.ModelOptions, ref)
			}
		}
	}
	for _, m := range r.Pool().Models() {
		ref := m.Provider + "/" + m.ID
		if !seen[ref] {
			seen[ref] = true
			v.ModelOptions = append(v.ModelOptions, ref)
		}
	}
	return v
}

// SaveModelRouter persists router settings and refreshes the live router.
func (a *App) SaveModelRouter(v ModelRouterView) error {
	return a.applyConfigChange(func(c *config.Config) error {
		fo := v.FailoverEnabled
		c.ModelRouter = config.ModelRouterConfig{
			Enabled:          v.Enabled,
			FailoverEnabled:  &fo,
			DailyHealthCheck: v.DailyHealthCheck,
			FreeEndpoints:    normalizeFreeEndpoints(v.FreeEndpoints),
		}
		c.ModelRouter.Tiers.Light = config.ModelRouterTier{Primary: v.Light.Primary, Backup: v.Light.Backup, Floor: v.Light.Floor}
		c.ModelRouter.Tiers.Medium = config.ModelRouterTier{Primary: v.Medium.Primary, Backup: v.Medium.Backup, Floor: v.Medium.Floor}
		c.ModelRouter.Tiers.Heavy = config.ModelRouterTier{Primary: v.Heavy.Primary, Backup: v.Heavy.Backup, Floor: v.Heavy.Floor}
		return nil
	})
}

// ResetModelRouterDefaults clears tier slots and disables routing.
func (a *App) ResetModelRouterDefaults() error {
	return a.applyConfigChange(func(c *config.Config) error {
		c.ModelRouter = config.ModelRouterConfig{
			Enabled:         false,
			FailoverEnabled: boolPtr(true),
		}
		return nil
	})
}

// AutoFillModelRouterTiers previews tier slots from free pool (primary/backup)
// and paid flash models (floor). Does not persist — caller should SaveModelRouter.
func (a *App) AutoFillModelRouterTiers() ModelRouterView {
	v := a.ModelRouterSettings()
	cfg, _, err := a.loadDesktopUserConfigForEdit()
	if err != nil {
		cfg = config.Default()
	}
	var cands []modelrouter.CandidateMeta
	seen := map[string]bool{}
	access := providerAccessSet(cfg.Desktop.ProviderAccess)
	for i := range cfg.Providers {
		p := &cfg.Providers[i]
		if !modelProviderAccessAllowed(access, p.Name) || !p.Configured() {
			continue
		}
		entry := *p
		for _, m := range p.ChatModelList() {
			ref := p.Name + "/" + m
			if seen[ref] {
				continue
			}
			seen[ref] = true
			e := entry
			e.Model = m
			cands = append(cands, modelrouter.CandidateMeta{
				Ref:    ref,
				HasKey: true,
				Entry:  &e,
			})
		}
	}
	for _, m := range v.FreeModels {
		ref := m.Ref
		if ref == "" {
			ref = m.Provider + "/" + m.ID
		}
		if seen[ref] {
			continue
		}
		seen[ref] = true
		cands = append(cands, modelrouter.CandidateMeta{
			Ref:    ref,
			HasKey: true, // free gateways typically need no key
		})
	}
	light, medium, heavy := modelrouter.AutoFillTiers(cands)
	v.Light = ModelRouterTierView{Primary: light.Primary, Backup: light.Backup, Floor: light.Floor}
	v.Medium = ModelRouterTierView{Primary: medium.Primary, Backup: medium.Backup, Floor: medium.Floor}
	v.Heavy = ModelRouterTierView{Primary: heavy.Primary, Backup: heavy.Backup, Floor: heavy.Floor}
	return v
}

func boolPtr(b bool) *bool { return &b }

func normalizeFreeEndpoints(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, raw := range in {
		u := config.NormalizeOpenAIBaseURL(raw)
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		out = append(out, u)
	}
	return out
}

// RefreshFreeModels fetches models from all configured free endpoints.
func (a *App) RefreshFreeModels() (int, error) {
	cfg, _, err := a.loadDesktopUserConfigForEdit()
	if err != nil {
		return 0, err
	}
	r := a.routerOrNew()
	r.SetConfig(modelrouter.FromConfig(cfg.ModelRouter))
	eps := modelrouter.FromConfig(cfg.ModelRouter).FreeEndpoints
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	n, err := r.Pool().RefreshEndpoints(ctx, eps, modelrouter.APIKeyForEnv)
	control.EnsureFreeProviders(cfg, r)
	if ctrl := a.activeCtrl(); ctrl != nil && ctrl.Router() != nil {
		ctrl.Router().SetConfig(modelrouter.FromConfig(cfg.ModelRouter))
	}
	return n, err
}

// ProbeRouterModels runs health checks on all routed models.
func (a *App) ProbeRouterModels() ([]ModelHealthView, error) {
	cfg, _, err := a.loadDesktopUserConfigForEdit()
	if err != nil {
		return nil, err
	}
	r := a.routerOrNew()
	r.SetConfig(modelrouter.FromConfig(cfg.ModelRouter))
	control.EnsureFreeProviders(cfg, r)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	results := r.ProbeRoutedModels(ctx, cfg)
	out := make([]ModelHealthView, 0, len(results))
	for _, res := range results {
		out = append(out, ModelHealthView{
			Ref: res.Ref, Status: string(res.Status), LastError: res.Error,
			LastCheck: time.Now().Format(time.RFC3339),
		})
	}
	return out, nil
}

// ProbeRouterModel probes a single model ref.
func (a *App) ProbeRouterModel(ref string) (ModelHealthView, error) {
	cfg, _, err := a.loadDesktopUserConfigForEdit()
	if err != nil {
		return ModelHealthView{}, err
	}
	r := a.routerOrNew()
	control.EnsureFreeProviders(cfg, r)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res := r.ProbeModel(ctx, cfg, strings.TrimSpace(ref))
	return ModelHealthView{
		Ref: res.Ref, Status: string(res.Status), LastError: res.Error,
		LastCheck: time.Now().Format(time.RFC3339),
	}, nil
}

// TestModelRouterClassify runs rule-based difficulty recognition only.
// When Light/Medium/Heavy preview tiers are provided, those override saved config for slot display.
func (a *App) TestModelRouterClassify(in ClassifyTestInput) ClassifyTestResult {
	cfg, _, _ := a.loadDesktopUserConfigForEdit()
	if cfg == nil {
		cfg = config.Default()
	}
	src := modelrouter.TaskSource(strings.TrimSpace(in.Source))
	if src == "" {
		src = modelrouter.SourceChat
	}
	cl := control.ClassifyOnly(control.TaskMeta{
		Source:           src,
		FileCount:        in.FileCount,
		ContextTokens:    in.ContextTokens,
		ExpectLongOutput: in.ExpectLongOutput,
		ToolsHint:        in.ToolsHint,
		MultiStepHint:    in.MultiStepHint,
	}, in.Text)
	rtCfg := modelrouter.FromConfig(cfg.ModelRouter)
	if in.Light != nil {
		rtCfg.Light = modelrouter.TierSlots{Primary: in.Light.Primary, Backup: in.Light.Backup, Floor: in.Light.Floor}
	}
	if in.Medium != nil {
		rtCfg.Medium = modelrouter.TierSlots{Primary: in.Medium.Primary, Backup: in.Medium.Backup, Floor: in.Medium.Floor}
	}
	if in.Heavy != nil {
		rtCfg.Heavy = modelrouter.TierSlots{Primary: in.Heavy.Primary, Backup: in.Heavy.Backup, Floor: in.Heavy.Floor}
	}
	r := a.routerOrNew()
	r.SetConfig(rtCfg)
	slots := r.TierFor(cl.Difficulty)
	return ClassifyTestResult{
		Difficulty: string(cl.Difficulty),
		Reasons:    cl.Reasons,
		Source:     string(cl.Source),
		FileCount:  cl.FileCount,
		ToolsHint:  cl.ToolsHint,
		LongCtx:    cl.LongCtx,
		LongOut:    cl.LongOut,
		BaseTier:   string(cl.BaseTier),
		Elevated:   cl.Elevated,
		Primary:    slots.Primary,
		Backup:     slots.Backup,
		Floor:      slots.Floor,
	}
}

// ListRouterTasks returns recent call-log tasks.
func (a *App) ListRouterTasks(limit int, includeHealth bool) []RouterTaskView {
	r := a.routerOrNew()
	recs, err := r.Store().List(modelrouter.ListFilter{Limit: limit, IncludeHealth: includeHealth})
	if err != nil {
		return []RouterTaskView{}
	}
	out := make([]RouterTaskView, 0, len(recs))
	for _, rec := range recs {
		tv := RouterTaskView{
			ID: rec.ID, CallType: string(rec.CallType),
			StartedAt: rec.StartedAt.Format("2006-01-02 15:04:05"),
			Project: rec.Project, Session: rec.Session,
			Source: string(rec.Source), Difficulty: string(rec.Difficulty),
			Reasons: rec.Reasons, PrimaryRef: rec.PrimaryRef, FinalRef: rec.FinalRef,
			FinalCost: string(rec.FinalCostType), ModelCalls: rec.ModelCalls,
			AutoSwitched: rec.AutoSwitched, VisibleReply: rec.VisibleReply,
			Billable: rec.Billable, Result: rec.Result, DurationMs: rec.DurationMs,
			InputTokens: rec.InputTokens, OutputTokens: rec.OutputTokens,
			Attempts: []RouterCallAttemptView{},
		}
		for _, at := range rec.Attempts {
			tv.Attempts = append(tv.Attempts, RouterCallAttemptView{
				Index: at.Index, Ref: at.Ref, Result: at.Result, Reason: at.Reason,
				DurationMs: at.DurationMs, InputTok: at.InputTok, OutputTok: at.OutputTok,
				CostType: string(at.CostType), Slot: at.Slot,
			})
		}
		out = append(out, tv)
	}
	return out
}

// RouterCallStats returns aggregated call-log statistics.
func (a *App) RouterCallStats() RouterStatsView {
	r := a.routerOrNew()
	st, err := r.Store().ComputeStats(500)
	if err != nil {
		return RouterStatsView{}
	}
	v := RouterStatsView{
		UserTasks: st.UserTasks, ModelCalls: st.ModelCalls, VisibleReplies: st.VisibleReplies,
		Billable: st.Billable, FreeCalls: st.FreeCalls, LowCalls: st.LowCalls, HighCalls: st.HighCalls,
		AutoSwitchTasks: st.AutoSwitchTasks, SwitchSuccess: st.SwitchSuccess, AllFailed: st.AllFailed,
		LightTasks: st.LightTasks, MediumTasks: st.MediumTasks, HeavyTasks: st.HeavyTasks,
		LightFreeDone: st.LightFreeDone, MediumLowDone: st.MediumLowDone, HeavyPrimaryOK: st.HeavyPrimaryOK,
	}
	if st.LightTasks > 0 {
		v.FreeHitRate = float64(st.LightFreeDone) / float64(st.LightTasks)
	}
	if st.MediumTasks > 0 {
		v.LowHitRate = float64(st.MediumLowDone) / float64(st.MediumTasks)
	}
	if st.UserTasks > 0 {
		v.AvgModelCalls = float64(st.ModelCalls) / float64(st.UserTasks)
	}
	if st.AutoSwitchTasks > 0 {
		v.SwitchSuccessRate = float64(st.SwitchSuccess) / float64(st.AutoSwitchTasks)
	}
	return v
}
